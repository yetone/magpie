package edit

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A Linux file bind mount refuses a rename over it with EBUSY (#8820).
// The refusal is made here by standing in for rename, so every system
// runs it: the write goes into the file in place, the file is the same
// one, and nothing is left beside it. TestWriteAtomicBindMount does the
// same on a real mount.
func TestWriteAtomicRenameBusyWritesInPlace(t *testing.T) {
	tried := 0
	was := rename
	rename = func(from, to string) error {
		tried++
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EBUSY}
	}
	t.Cleanup(func() { rename = was })

	d := t.TempDir()
	p := filepath.Join(d, "settings.json")
	if err := os.WriteFile(p, []byte("{\"model\":\"old\",\"keep\":true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"{\"model\":\"magpie/a-much-longer-model-name\",\"keep\":true}\n", "{}\n", ""} {
		if err := WriteAtomic(p, []byte(text)); err != nil {
			t.Fatalf("writing a config whose rename is refused: %v", err)
		}
		if got := read(t, p); got != text {
			t.Fatalf("config holds %q, want %q", got, text)
		}
	}
	if tried == 0 {
		t.Fatal("rename was never tried")
	}
	now, err := os.Stat(p)
	if err != nil || !os.SameFile(before, now) {
		t.Fatalf("the config is another file now: %v", err)
	}
	if es, _ := os.ReadDir(d); len(es) != 1 {
		var names []string
		for _, e := range es {
			names = append(names, e.Name())
		}
		t.Fatalf("left beside the config: %v", names)
	}

	// Any other refusal is still an error, and the config keeps its text.
	rename = func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EACCES}
	}
	if err := WriteAtomic(p, []byte("{\"x\":1}\n")); !errors.Is(err, syscall.EACCES) {
		t.Fatalf("another rename error gave %v", err)
	}
	if got := read(t, p); got != "" {
		t.Fatalf("a refused write changed the config to %q", got)
	}
}
