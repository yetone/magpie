package appdir

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var osTemp = regexp.MustCompile(`\bos\.(MkdirTemp|CreateTemp)\((""|os\.TempDir\(\))`)

// Whatever magpie puts in the temporary folder is made by MkdirTemp and
// CreateTemp here: on Windows os's own are open to every account on the
// computer once the user moved that folder to a drive.
func TestTempsAreMadeHere(t *testing.T) {
	root := filepath.Join("..", "..")
	files := 0
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if e.IsDir() {
			switch {
			case rel != "." && strings.HasPrefix(e.Name(), "."), e.Name() == "node_modules",
				rel == "build", rel == "internal/testenv":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") ||
			strings.HasSuffix(rel, "_darwin.go") || strings.HasSuffix(rel, "_unix.go") || strings.HasSuffix(rel, "_linux.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files++
		if m := osTemp.Find(b); m != nil && !strings.HasPrefix(string(b), "//go:build !windows") {
			t.Errorf("%s: %s…): make it with appdir's, which on Windows is the user's alone wherever their temporary folder is", rel, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 1000 {
		t.Fatalf("read %d files: magpie's source isn't at %s", files, root)
	}
}

func TestTemps(t *testing.T) {
	d, err := MkdirTemp("", "magpie-x-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(d)
	f, err := CreateTemp(d, "a-*.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if filepath.Dir(d) != filepath.Clean(os.TempDir()) || filepath.Dir(f.Name()) != d ||
		!strings.HasPrefix(filepath.Base(f.Name()), "a-") || filepath.Ext(f.Name()) != ".txt" {
		t.Errorf("made %s and %s", d, f.Name())
	}
}
