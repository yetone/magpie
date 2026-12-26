package fileid

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// A file put in another's place is another file, its size the same and the
// question asked only afterwards (asked before, os.Stat's would know too).
func TestStatTellsAReplacedFile(t *testing.T) {
	dir := t.TempDir()
	p, other := filepath.Join(dir, "p"), filepath.Join(dir, "other")
	for _, f := range []string{p, other} {
		if err := os.WriteFile(f, []byte("same size"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	was, err := Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, p); err != nil {
		t.Fatal(err)
	}
	now, err := Stat(p)
	if err != nil || os.SameFile(was, now) {
		t.Fatalf("the file put in its place is taken for it, %v", err)
	}
	if again, err := Stat(p); err != nil || !os.SameFile(now, again) {
		t.Fatalf("the file left alone is taken for another, %v", err)
	}
	if _, err := Stat(other); !os.IsNotExist(err) {
		t.Fatalf("a file that is gone: %v", err)
	}
}
