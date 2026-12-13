package fetch

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// maxFile: a streamed download larger than this is refused. The biggest
// one today (IMDb's episode list) is 56 MB.
const maxFile = 1 << 30

// fileTimeout: the whole of a streamed download.
const fileTimeout = 30 * time.Minute

// headerTimeout: how long a streamed download waits for the answer's
// headers. A host that takes the request and stalls is given up on here,
// not at fileTimeout. A variable: a test shortens it.
var headerTimeout = 30 * time.Second

// Path returns the file a cache key is stored in.
func (c *Client) Path(key string) string { return c.path(key) }

// DownloadFile saves the gzipped file at url as cache key key, streaming it
// to disk (not through memory, so it may be bigger than maxBody). The ETag
// saved next to the file is sent as If-None-Match: a 304 keeps the file and
// returns false. A 200 is written to a temporary file first, which becomes
// key only once it is whole and gunzips to its end; any failure leaves the
// file and its ETag as they were. Not safe to call twice at once for one
// key. No throttle, no cache TTL: the caller decides when to ask.
func (c *Client) DownloadFile(ctx context.Context, url, key string) (changed bool, err error) {
	path := c.path(key)
	tag := c.revalidation(Request{Key: key, Revalidate: true})
	ctx, cancel := context.WithTimeout(ctx, fileTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		redactURLError(err)
		return false, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept-Encoding", "identity") // the file is the gzip itself: no transparent unpacking
	if tag != "" {
		req.Header.Set("If-None-Match", tag)
	}
	long := *c.http // same transport; the 30 second timeout would cut a big file off
	long.Timeout = 0
	headers := time.AfterFunc(headerTimeout, cancel) //lint:allow goroutine: it runs only cancel, which can't panic
	resp, err := long.Do(req)
	if !headers.Stop() { // the deadline came first: the request, and its body, are cancelled
		if err == nil {
			resp.Body.Close()
		}
		return false, fmt.Errorf("download of %s: no answer within %s", key, headerTimeout)
	}
	if err != nil {
		redactURLError(err)
		return false, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotModified && tag != "":
		return false, nil
	case resp.StatusCode != http.StatusOK:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return false, &StatusError{Code: resp.StatusCode, URL: Redact(url), Body: body}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return false, err
	}
	tmp := path + ".tmp" // the name prune treats as a file that may be in use
	if err := saveGzip(tmp, resp.Body); err != nil {
		_ = os.Remove(tmp)
		return false, fmt.Errorf("download of %s: %w", key, err)
	}
	if err := c.replace(key, resp.Header.Get("ETag"), func() error { return rename(tmp, path) }); err != nil {
		_ = os.Remove(tmp)
		return false, err
	}
	return true, nil
}

// saveGzip writes r to path, synced, and checks that it gunzips to its end
// (a cut-off or corrupt download fails here, before it can replace a file).
func saveGzip(path string, r io.Reader) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666) //lint:allow writes: the temp file of DownloadFile, renamed over the old one only once it is whole
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(r, maxFile+1))
	if err == nil && n > maxFile {
		err = fmt.Errorf("larger than %d MB", maxFile>>20)
	}
	if err == nil {
		err = syncFile(f)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	f, err = os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("not gzip: %w", err)
	}
	if _, err := io.Copy(io.Discard, zr); err != nil {
		return fmt.Errorf("cut off or corrupt: %w", err)
	}
	return nil
}
