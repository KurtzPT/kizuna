//go:build !windows

package fetch

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// WriteFile asks for the full modes, so UMASK alone decides the result: 002
// gives a group-writable file and folder. Not parallel, and the umask is put
// back: it belongs to the whole process.
func TestWriteFileFollowsUmask(t *testing.T) {
	old := syscall.Umask(0o002)
	t.Cleanup(func() { syscall.Umask(old) })
	dir := filepath.Join(t.TempDir(), "sub")
	path := filepath.Join(dir, "file")
	if err := WriteFile(path, []byte("x")); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{path: 0o664, dir: 0o775} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := st.Mode().Perm(); got != want {
			t.Errorf("%s: mode %o, want %o", p, got, want)
		}
	}
}
