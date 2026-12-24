package gitrepo

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Reading a folder's repository must not make macOS ask about Documents or
// another drive while magpie works on its own: by its path, by a link, or
// by a worktree whose repository is there.
func TestFoldersMacOSAsksAbout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS paths")
	}
	was := macOS
	macOS = true
	t.Cleanup(func() { macOS = was })
	h, err := filepath.EvalSymlinks(home(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", h)
	docs, code := filepath.Join(h, "Documents"), filepath.Join(h, "code")
	clone(t, filepath.Join(docs, "r"), "https://github.com/o/r")
	clone(t, filepath.Join(code, "r"), "https://github.com/o/r")
	worktree(t, filepath.Join(docs, "r"), filepath.Join(code, "wt"))
	worktree(t, filepath.Join(code, "r"), filepath.Join(code, "wt2"))
	link := func(to, at string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	link("../Documents/r", filepath.Join(code, "rel"))
	link(docs, filepath.Join(h, "d1"))
	link("d1", filepath.Join(h, "d2"))
	link(filepath.Join(docs, "r", ".git"), filepath.Join(code, "gitlink", ".git"))
	link("ring2", filepath.Join(h, "ring1"))
	link("ring1", filepath.Join(h, "ring2"))
	if err := os.MkdirAll(filepath.Join(code, "r", "Documents"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{
		filepath.Join(docs, "r"),
		filepath.Join(h, "documents", "R"),
		filepath.Join(h, "Desktop"),
		filepath.Join(h, "Downloads", "x", "y"),
		filepath.Join(h, "Library", "CloudStorage", "Drive"),
		filepath.Join(h, "Library", "Mobile Documents", "x"),
		"/System/Volumes/Data" + filepath.Join(docs, "r"),
		"/Volumes/Disk/r",
		filepath.Join(code, "rel"),
		filepath.Join(h, "d2", "r"),
		filepath.Join(code, "wt"),
		filepath.Join(code, "gitlink"),
		filepath.Join(h, "ring1", "x"),
	} {
		if !asks(d) {
			t.Errorf("%s: macOS would ask", strings.TrimPrefix(d, h))
		}
		if a := lookIn(d, false); a != (Answer{Asks: true}) {
			t.Errorf("%s was read: %+v", strings.TrimPrefix(d, h), a)
		}
	}
	for _, d := range []string{
		h,
		filepath.Join(code, "r"),
		filepath.Join(code, "wt2"),
		filepath.Join(code, "r", "Documents"),
		filepath.Join(h, "Documents2"),
		filepath.Join(h, "Library", "Logs"),
		filepath.Join(h, "nowhere", "x"),
		"/",
	} {
		if asks(d) {
			t.Errorf("%s: macOS asks nothing", strings.TrimPrefix(d, h))
		}
	}
	// with the page open, they are
	for _, d := range []string{filepath.Join(docs, "r"), filepath.Join(code, "wt"), filepath.Join(code, "rel")} {
		if a := lookIn(d, true); a.Key != "github.com/o/r" {
			t.Errorf("%s with the page open: %+v", strings.TrimPrefix(d, h), a)
		}
	}
	macOS = false
	if asks(filepath.Join(docs, "r")) {
		t.Error("another system asks nothing")
	}
}
