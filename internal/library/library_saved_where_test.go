package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A library is saved to the file it was read from. A sync or a read
// holds what it read through slow work (an agent's files in WSL, a remote
// magpie that doesn't answer) and saves at the end; with the file named
// again at the save, one begun before the folder magpie keeps its files
// in changed wrote its library, hub and all, into the new one. In the
// tests that folder changes with each test, and TestWSLOwnFolderTargets
// found the hub on in its own library on ubuntu CI (#8960).
func TestLibrarySavedWhereItWasRead(t *testing.T) {
	sandbox(t)
	ok(t)(SetMCPHub(true))
	first := path()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}

	// the next test's folder, as its sandbox makes it
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), ".config"))
	if path() == first {
		t.Fatal("the folder didn't change")
	}
	ok(t)(SaveServer("", Server{Name: "mine", Transport: "stdio", Command: "uvx", Agents: []string{"claude"}}))

	l.Skills = append(l.Skills, &Skill{Name: "late"})
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Contains(s, "mcpHub") || strings.Contains(s, "late") || !strings.Contains(s, "mine") {
		t.Fatalf("the library read from %s was saved into %s:\n%s", first, path(), s)
	}
	if b, err := os.ReadFile(first); err != nil || !strings.Contains(string(b), "late") {
		t.Fatalf("the library wasn't saved where it was read, %s: %v\n%s", first, err, b)
	}
}
