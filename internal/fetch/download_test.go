package fetch

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gz(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// answer is one canned HTTP answer; body is read as it is, so a truncated
// one is just shorter bytes.
func answer(code int, etag string, body []byte) *http.Response {
	h := http.Header{}
	if etag != "" {
		h.Set("ETag", etag)
	}
	return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: -1}
}

func TestDownloadFileStoresAndRevalidates(t *testing.T) {
	c := New(t.TempDir())
	const key = "imdb/x.tsv.gz"
	var seen []string
	reply := answer(200, `"v1"`, gz(t, "hello\n"))
	c.SetTransport(roundTrip(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r.Header.Get("If-None-Match"))
		return reply, nil
	}))
	ctx := context.Background()
	if changed, err := c.DownloadFile(ctx, "https://example.test/x.tsv.gz", key); !changed || err != nil {
		t.Fatalf("first: changed=%v err=%v", changed, err)
	}
	want := gz(t, "hello\n")
	if got, _ := os.ReadFile(c.Path(key)); !bytes.Equal(got, want) {
		t.Fatalf("stored %q", got)
	}
	reply = answer(304, "", nil)
	if changed, err := c.DownloadFile(ctx, "https://example.test/x.tsv.gz", key); changed || err != nil {
		t.Fatalf("304: changed=%v err=%v", changed, err)
	}
	if len(seen) != 2 || seen[0] != "" || seen[1] != `"v1"` {
		t.Errorf("If-None-Match sent: %q", seen)
	}
	if got, _ := os.ReadFile(c.Path(key)); !bytes.Equal(got, want) {
		t.Error("a 304 changed the file")
	}
}

func TestDownloadFileKeepsTheOldFileOnFailure(t *testing.T) {
	good := gz(t, "line one\nline two\n")
	cut := good[:len(good)-6] // the gzip trailer is gone
	for name, reply := range map[string]func() (*http.Response, error){
		"500":       func() (*http.Response, error) { return answer(500, `"v2"`, []byte("oops")), nil },
		"truncated": func() (*http.Response, error) { return answer(200, `"v2"`, cut), nil },
		"not gzip":  func() (*http.Response, error) { return answer(200, `"v2"`, []byte("<html>")), nil },
		"transport": func() (*http.Response, error) { return nil, errors.New("connection reset") },
	} {
		t.Run(name, func(t *testing.T) {
			c := New(t.TempDir())
			const key = "imdb/x.tsv.gz"
			if err := WriteFile(c.Path(key), good); err != nil {
				t.Fatal(err)
			}
			if err := WriteFile(c.etagPath(key), []byte(`"v1"`)); err != nil {
				t.Fatal(err)
			}
			c.SetTransport(roundTrip(func(*http.Request) (*http.Response, error) { return reply() }))
			if changed, err := c.DownloadFile(context.Background(), "https://example.test/x", key); changed || err == nil {
				t.Fatalf("changed=%v err=%v, want an error", changed, err)
			}
			if got, _ := os.ReadFile(c.Path(key)); !bytes.Equal(got, good) {
				t.Error("the old file was replaced")
			}
			if tag, _ := os.ReadFile(c.etagPath(key)); string(tag) != `"v1"` {
				t.Errorf("etag %q, want the old one", tag)
			}
			if _, err := os.Stat(c.Path(key) + ".tmp"); err == nil {
				t.Error("the temporary file was left")
			}
		})
	}
}

// A file the answer replaces is renamed over the old one only when whole.
func TestDownloadFileReplacesWithANewETag(t *testing.T) {
	c := New(t.TempDir())
	const key = "imdb/x.tsv.gz"
	if err := WriteFile(c.Path(key), gz(t, "old\n")); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(c.etagPath(key), []byte(`"v1"`)); err != nil {
		t.Fatal(err)
	}
	newer := gz(t, "new\n")
	c.SetTransport(roundTrip(func(*http.Request) (*http.Response, error) { return answer(200, `"v2"`, newer), nil }))
	if changed, err := c.DownloadFile(context.Background(), "https://example.test/x", key); !changed || err != nil {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if got, _ := os.ReadFile(c.Path(key)); !bytes.Equal(got, newer) {
		t.Error("the new file was not stored")
	}
	if tag, _ := os.ReadFile(c.etagPath(key)); string(tag) != `"v2"` {
		t.Errorf("etag %q, want v2", tag)
	}
}

func TestKeepsIMDbFiles(t *testing.T) {
	dir := t.TempDir()
	for _, k := range []string{"imdb/title.ratings.tsv.gz", "imdb/title.episode.tsv.gz", "imdb/other"} {
		if err := WriteFile(filepath.Join(dir, filepath.FromSlash(k)), []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := prune(dir, 1<<30); n != 1 {
		t.Errorf("prune deleted %d files, want only the one not on keep", n)
	}
}

// A host that takes the request and never answers is given up on once
// headerTimeout passes, not after fileTimeout.
func TestDownloadFileGivesUpWithoutHeaders(t *testing.T) {
	old := headerTimeout
	t.Cleanup(func() { headerTimeout = old })
	headerTimeout = time.Nanosecond
	c := New(t.TempDir())
	c.SetTransport(roundTrip(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done() // stalled: only the deadline ends it
		return nil, r.Context().Err()
	}))
	changed, err := c.DownloadFile(context.Background(), "https://example.test/x", "imdb/x.tsv.gz")
	if changed || err == nil || !strings.Contains(err.Error(), "no answer within") {
		t.Errorf("changed=%v err=%v, want the header deadline's error", changed, err)
	}
}

// A streamed download is synced before it replaces the file, and counted
// like WriteFile's syncs. The answer has no ETag: no other write counts.
func TestDownloadFileSyncs(t *testing.T) {
	c := New(t.TempDir())
	c.SetTransport(roundTrip(func(*http.Request) (*http.Response, error) { return answer(200, "", gz(t, "x\n")), nil }))
	before := fileSyncs.Load()
	if changed, err := c.DownloadFile(context.Background(), "https://example.test/x", "imdb/x.tsv.gz"); !changed || err != nil {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if fileSyncs.Load() == before {
		t.Error("the download wasn't synced, or its sync wasn't counted")
	}
}
