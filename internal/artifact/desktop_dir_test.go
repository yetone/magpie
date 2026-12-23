package artifact

import (
	"os"
	"path/filepath"
	"testing"
)

// The folder and the path may come by different links (macOS's /var is
// /private/var); a path that leaves the folder has no place in it.
func TestRelInDir(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(filepath.Join(real, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(base, filepath.Join(real, "up")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		dir, path, rel string
		ok             bool
	}{
		{real, filepath.Join(real, "sub", "a.txt"), filepath.Join("sub", "a.txt"), true},
		{link, filepath.Join(real, "sub", "new", "a.txt"), filepath.Join("sub", "new", "a.txt"), true},
		{real, filepath.Join(link, "a.txt"), "a.txt", true},
		{link, real, ".", true},
		{real, real, ".", true},
		{real, base, "", false},
		{real, filepath.Join(base, "real2"), "", false},
		{link, filepath.Join(link, "..", "x"), "", false},
		{"", real, "", false},
		{real, "sub", "", false},
	} {
		if rel, ok := RelInDir(c.dir, c.path); rel != c.rel || ok != c.ok {
			t.Errorf("RelInDir(%s, %s) = %q %v, want %q %v", c.dir, c.path, rel, ok, c.rel, c.ok)
		}
	}
}
