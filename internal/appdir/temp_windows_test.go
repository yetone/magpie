package appdir

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"golang.org/x/sys/windows"
)

// A temporary folder moved to a drive (TEMP=D:\Temp) is open to every
// account on the computer; what magpie makes in it isn't, from the moment
// it is there, nor is anything put in it after.
func TestTempsOnADriveArePrivate(t *testing.T) {
	d := drive(t)
	t.Setenv("TEMP", d)
	t.Setenv("TMP", d)

	dir, err := MkdirTemp("", "magpie-x-")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(dir) != d || !regexp.MustCompile(`^magpie-x-\d+$`).MatchString(filepath.Base(dir)) {
		t.Fatalf("made %s in %s", dir, d)
	}
	in, sub := filepath.Join(dir, "callback"), filepath.Join(dir, "a", "b")
	put(t, in, filepath.Join(sub, "c"))
	f, err := CreateTemp("", "magpie-x-*.json")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(f.Name()) != d || !regexp.MustCompile(`^magpie-x-\d+\.json$`).MatchString(filepath.Base(f.Name())) {
		t.Fatalf("made %s in %s", f.Name(), d)
	}
	for _, p := range []string{dir, in, sub, filepath.Join(sub, "c"), f.Name()} {
		if openToAll(t, p) {
			t.Errorf("%s: %s", p, aclOf(t, p))
		}
	}

	// it is read and written like os.CreateTemp's
	if _, err := f.WriteString("hello"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(1, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(f); string(b) != "ello" || err != nil {
		t.Fatalf("%q %v", b, err)
	}
	if b, err := os.ReadFile(f.Name()); string(b) != "hello" || err != nil {
		t.Fatalf("while open: %q %v", b, err)
	}
	if err := f.Truncate(2); err != nil {
		t.Fatal(err)
	}
	if fi, err := f.Stat(); err != nil || fi.Size() != 2 {
		t.Fatal(fi, err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.Name(), []byte("again"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Remove(f.Name()), os.RemoveAll(dir)); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(d); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestTempErrorsAsOS(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	if _, err := MkdirTemp(gone, "x"); !errors.Is(err, fs.ErrNotExist) {
		t.Error(err)
	}
	if _, err := CreateTemp(gone, "x"); !errors.Is(err, fs.ErrNotExist) {
		t.Error(err)
	}
	if _, err := CreateTemp("", `a\b`); err == nil {
		t.Error("a pattern with a separator was taken")
	}
}

// A folder at a name anyone can guess is the user's alone when magpie makes
// it, and one another account made, or could have put something in, is told
// apart.
func TestOnlyMine(t *testing.T) {
	d := drive(t)
	if !Shared(d) {
		t.Fatal("a drive's folder isn't shared")
	}
	mine := filepath.Join(d, "mine")
	if err := MkdirPrivate(mine); err != nil {
		t.Fatal(err)
	}
	if openToAll(t, mine) || !OnlyMine(mine) || Shared(mine) {
		t.Errorf("made for the user alone: %s", aclOf(t, mine))
	}
	if err := MkdirPrivate(mine); err != nil || !OnlyMine(mine) {
		t.Errorf("made again: %v", err)
	}

	open := filepath.Join(d, "open")
	if err := os.Mkdir(open, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := MkdirPrivate(open); err != nil || OnlyMine(open) {
		t.Errorf("one there already, open to all: %v, only mine %v", err, OnlyMine(open))
	}

	theirs := filepath.Join(d, "theirs")
	if err := MkdirPrivate(theirs); err != nil {
		t.Fatal(err)
	}
	giveAway(t, theirs, windows.WinBuiltinGuestsSid)
	if OnlyMine(theirs) {
		t.Error("another account's folder is taken for the user's")
	}
	if OnlyMine(filepath.Join(d, "none")) {
		t.Error("a folder that isn't there is the user's")
	}
	if id, err := UserID(); err != nil || !regexp.MustCompile(`^\d+$`).MatchString(id) {
		t.Errorf("%q %v", id, err)
	}
}
