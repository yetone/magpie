package uninstall

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/deskentry"
)

// TestRemoveEntry: the entry goes when it starts this magpie or one that is
// gone, its path quoted or written as it was before, and another magpie's
// stays.
func TestRemoveEntry(t *testing.T) {
	root := filepath.Join(t.TempDir(), "my apps 100%")
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "share"))
	dir := filepath.Join(root, "share", "applications")
	mine, other := filepath.Join(root, "magpie"), filepath.Join(root, "other")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{mine, other} {
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	entry := filepath.Join(dir, "magpie.desktop")
	for _, c := range []struct {
		exec string
		goes bool
	}{
		{deskentry.Word(mine), true},
		{mine, true},
		{deskentry.Word(filepath.Join(root, "gone")), true},
		{deskentry.Word(other), false},
		{other, false},
	} {
		if err := os.WriteFile(entry, []byte("[Desktop Entry]\nExec="+c.exec+" %u\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gone, err := removeEntry("magpie.desktop", mine)
		_, serr := os.Stat(entry)
		if err != nil || gone != c.goes || os.IsNotExist(serr) != c.goes {
			t.Errorf("Exec=%s: gone %v (%v, %v), want %v", c.exec, gone, err, serr, c.goes)
		}
	}
}
