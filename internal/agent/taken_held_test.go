package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A state poll asks Taken of every agent's folder, most of them missing
// from the same home: while the request holds the catalog what that home
// is was asked once, not once an agent. The answers stay Taken's.
func TestTakenAsksAFolderOnceAPoll(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		p    string
		want bool
	}{
		{filepath.Join(home, ".none"), false},
		{filepath.Join(home, ".none", "deeper"), false},
		{filepath.Join(home, "dir"), false},
		{filepath.Join(home, "dir", ".none"), false},
		{filepath.Join(home, "file"), true},
		{filepath.Join(home, "file", "sub"), true},
		{filepath.Join(home, "file", "sub", "deeper"), true},
	}
	check := func(when string) {
		t.Helper()
		for _, c := range cases {
			if got := Taken(c.p); got != c.want {
				t.Fatalf("%s: Taken(%s) = %v, want %v", when, c.p, got, c.want)
			}
		}
	}
	check("unheld")

	func() {
		defer provider.Hold()()
		before := takenUpLooks.Load()
		for i := range 30 {
			if Taken(filepath.Join(home, ".agent"+string(rune('a'+i%26)))) {
				t.Fatal("a missing folder in a folder is taken")
			}
		}
		if n := takenUpLooks.Load() - before; n != 1 {
			t.Fatalf("30 missing folders in one home asked what it is %d times, want 1", n)
		}
		check("held")
	}()

	// a write magpie makes (Changed) drops what was held: the next poll
	// sees the change
	if err := os.Remove(filepath.Join(home, "file")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".none"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	provider.Changed()
	defer provider.Hold()()
	if Taken(filepath.Join(home, "file", "sub")) {
		t.Fatal("file removed: still taken")
	}
	if !Taken(filepath.Join(home, ".none", "deeper")) {
		t.Fatal(".none made a file: not taken")
	}
}

// A folder that isn't there is no agent's folder, answered without
// another look; a file is not one either, an empty folder is.
func TestAgentDirButMissing(t *testing.T) {
	home := t.TempDir()
	none := func(os.DirEntry) bool { return false }
	if agentDirBut(filepath.Join(home, ".none"), none) {
		t.Fatal("missing folder counted")
	}
	f := filepath.Join(home, "f")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if agentDirBut(f, none) {
		t.Fatal("a file counted as a folder")
	}
	if agentDirBut(filepath.Join(f, "sub"), none) {
		t.Fatal("under a file counted")
	}
	if err := os.Mkdir(filepath.Join(home, "d"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !agentDirBut(filepath.Join(home, "d"), none) {
		t.Fatal("empty folder not counted")
	}
}
