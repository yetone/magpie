package provider

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// Codex's subagent models are kept while the catalog is held: its Agents
// row asked them each poll, a copy of Codex's whole catalog and a list
// made from it each time (17 MB of forty polls with real accounts).
func TestCodexSubagentModelsKept(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	defer func(d, k time.Duration) { heldFor, keptFor = d, k }(heldFor, keptFor)
	heldFor, keptFor = time.Minute, time.Minute
	var models []string
	for i := range 200 {
		models = append(models, "m"+strconv.Itoa(i))
	}
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: models}); err != nil {
		t.Fatal(err)
	}
	defer Hold()()
	if n := len(CodexSubagentModels()); n < 200 {
		t.Fatalf("Codex's subagents may go on %d models", n)
	}
	if a, b := CodexSubagentModels(), CodexSubagentModels(); &a[0] != &b[0] {
		t.Fatal("Codex's subagent models were built again while the catalog was held")
	}
	built := allocatedBy(func() { codexSubagentModels() })
	// Every look takes StampNow, whose environSum copies os.Environ, and
	// syscall.Environ makes room for every slot its envs ever had: a
	// t.Setenv of a name that wasn't set adds one, and the Unsetenv that
	// puts it back only empties it. In a whole-package run that is ~15,000
	// slots, 240 KB a look, 900 KB in the second -count round (#5435):
	// the test binary's history, not what is kept, so it is taken out.
	stamp := allocatedBy(func() { StampNow() })
	kept := allocatedBy(func() { CodexSubagentModels() })
	if kept > stamp && (kept-stamp)*4 > built {
		t.Fatalf("asking Codex's subagent models again allocated %d bytes (%d of them the stamp), building them %d", kept, stamp, built)
	}
}

// allocatedBy is how many bytes a call of f allocates, the fewest of
// leastBytes' five rounds of ten: one round counts whatever another
// goroutine (a watcher or poll an earlier test left) allocated meanwhile
// (#5435: with one injected, a single round was red 5 times in 160).
func allocatedBy(f func()) uint64 {
	f()
	return leastBytes(10, f)
}
