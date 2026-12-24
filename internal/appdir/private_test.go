//go:build !windows

package appdir

import (
	"os"
	"path/filepath"
	"testing"
)

// Another account on the computer can't open magpie's folder, whatever
// mode a file in it was made with; nothing else about it changes.
func TestKeepPrivate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	dir := filepath.Join(home, "magpie")

	KeepPrivate()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("a folder that isn't there was made: %v", err)
	}

	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "library.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	mode := func(p string) os.FileMode {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return st.Mode().Perm()
	}
	// the folder's group: a Mac gives a new one its parent's, so say it
	if err := os.Chown(dir, -1, os.Getgid()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o775); err != nil {
		t.Fatal(err)
	}
	KeepPrivate()
	if m := mode(dir); m != 0o700 {
		t.Errorf("magpie's folder is %o, want 700", m)
	}
	if m := mode(home); m != 0o700 && m != 0o755 {
		t.Errorf("the folder above it is %o", m)
	}

	// one the user gave another group stays that group's
	groups, _ := os.Getgroups()
	for _, g := range groups {
		if g == os.Getgid() || os.Chown(dir, -1, g) != nil {
			continue
		}
		if err := os.Chmod(dir, 0o775); err != nil {
			t.Fatal(err)
		}
		KeepPrivate()
		if m := mode(dir); m != 0o770 {
			t.Errorf("magpie's folder given to group %d is %o, want 770", g, m)
		}
		return
	}
}
