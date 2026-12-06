package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A backup carries the agents' own settings only when asked for, sealed
// with the rest; putting it back writes them unless left out, and a
// backup without them leaves the files here as they are.
func TestBackupAgentFiles(t *testing.T) {
	home(t)
	h, _ := os.UserHomeDir()
	settings := filepath.Join(h, ".claude", "settings.json")
	os.MkdirAll(filepath.Dir(settings), 0o755)
	os.WriteFile(settings, []byte(`{"theme": "dark", "model": "opus"}`), 0o644)
	plain, err := Collect(false, "test")
	if err != nil {
		t.Fatal(err)
	}
	if plain.AgentFiles != nil {
		t.Fatalf("a backup not asked for them has them: %+v", plain.AgentFiles)
	}
	with := plain
	WithAgentFiles(&with)
	if with.AgentFiles == nil || len(*with.AgentFiles) != 1 {
		t.Fatalf("asked for: %+v", with.AgentFiles)
	}
	sealedWith, err := Seal(with, "pass")
	if err != nil {
		t.Fatal(err)
	}
	sealedPlain, err := Seal(plain, "pass")
	if err != nil {
		t.Fatal(err)
	}

	home(t) // another computer
	h2, _ := os.UserHomeDir()
	there := filepath.Join(h2, ".claude", "settings.json")
	os.MkdirAll(filepath.Dir(there), 0o755)
	const mine = `{"theme": "light", "model": "sonnet"}`
	// the agents' models left out: they set Claude Code's model themselves
	all := All
	all.Agents = false
	reset := func() { os.WriteFile(there, []byte(mine), 0o644) }
	read := func() string { b, _ := os.ReadFile(there); return string(b) }
	for _, c := range []struct {
		name   string
		sealed []byte
		parts  Parts
		same   bool
	}{
		{"without them", sealedPlain, all, true},
		{"left out", sealedWith, func() Parts { p := all; p.AgentFiles = false; return p }(), true},
		{"put in", sealedWith, all, false},
	} {
		reset()
		b, err := Open(c.sealed, "pass")
		if err != nil {
			t.Fatal(err)
		}
		r, err := Restore(b, c.parts)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := read()
		if c.same != (got == mine) {
			t.Errorf("%s: settings.json %s (%+v)", c.name, got, r.AgentFiles)
		}
		if !c.same && (!strings.Contains(got, `"dark"`) || !strings.Contains(got, `"sonnet"`) || r.AgentFiles == nil || r.AgentFiles.Backup == "") {
			t.Errorf("%s: settings.json %s (%+v)", c.name, got, r.AgentFiles)
		}
	}
}
