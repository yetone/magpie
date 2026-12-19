package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// An agent whose folder isn't there has no config file in it: detection
// doesn't look for one, or list the folder, after finding it missing.
// Once the folder and its config are made, the agent is found.
func TestNoConfigLookInAMissingFolder(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".zzagent")
	a := &Agent{ID: "zz-gone-test", Dir: dir, Path: filepath.Join(dir, "config.json")}

	before := configLooks.Load()
	if a.detected() {
		t.Fatal("found with no folder")
	}
	if n := configLooks.Load() - before; n != 0 {
		t.Fatalf("looked for a config file in a missing folder %d times, want 0", n)
	}

	// the folder made, empty: an agent's folder is a sign (agentDirBut)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	before = configLooks.Load()
	if !a.detected() {
		t.Fatal("not found with its folder there")
	}
	if n := configLooks.Load() - before; n != 1 {
		t.Fatalf("looked for its config %d times, want 1", n)
	}
	if err := os.WriteFile(a.Path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !a.detected() {
		t.Fatal("not found with its config there")
	}

	// a config outside the folder is still looked for when the folder
	// is gone
	out := &Agent{ID: "zz-gone-test", Dir: filepath.Join(home, ".none"), Path: filepath.Join(home, ".zzrc")}
	if out.detected() {
		t.Fatal("found with nothing there")
	}
	if err := os.WriteFile(out.Path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !out.detected() {
		t.Fatal("config outside a missing folder not found")
	}

	// a folder's name that is the start of another's isn't its parent
	pre := &Agent{ID: "zz-gone-test", Dir: filepath.Join(home, ".zz"), Path: filepath.Join(home, ".zzrc")}
	if !pre.detected() {
		t.Fatal(".zzrc beside a missing .zz not found")
	}
}
