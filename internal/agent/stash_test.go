package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filelock"
)

func stashHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
}

// Every agent's originals are in one stash.json, and each agent's connect
// and disconnect read, change and write it: two at once (the GUI's Connect
// all, a gateway move setting every agent again) must keep both changes.
func TestStashKeepsChangesMadeAtOnce(t *testing.T) {
	stashHome(t)
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			stash(map[string]string{fmt.Sprintf("agent%d.was", i): "theirs"})
		}()
	}
	wg.Wait()
	if n := len(stashLoad()); n != 40 {
		t.Fatalf("%d of 40 agents' originals kept", n)
	}
}

// A stash.json that doesn't parse is read as no stash, and the next change
// writes over it: what it held, every agent's originals, is copied aside
// first, so it can still be got back.
func TestUnreadStashKeptAside(t *testing.T) {
	stashHome(t)
	p := stashPath()
	os.MkdirAll(filepath.Dir(p), 0o755)
	half := `{"claude.was": "sk-their-own", "codex.wa`
	if err := os.WriteFile(p, []byte(half), 0o600); err != nil {
		t.Fatal(err)
	}
	stash(map[string]string{"pi.was": "x"})
	if got := stashLoad(); got["pi.was"] != "x" {
		t.Fatalf("stash after the change: %v", got)
	}
	bad, _ := filepath.Glob(p + ".bad-*")
	if len(bad) != 1 {
		t.Fatalf("kept aside: %v", bad)
	}
	if b, _ := os.ReadFile(bad[0]); string(b) != half {
		t.Fatalf("kept aside as %q", b)
	}
	// a stash that parses is written over as before, nothing more kept
	forget("pi.was")
	if more, _ := filepath.Glob(p + ".bad-*"); len(more) != 1 {
		t.Fatalf("kept aside after a good write: %v", more)
	}
	if fi, err := os.Stat(p); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("stash.json is %v; it holds keys", fi.Mode().Perm())
	}
}

// stashLoad reads a stash.json that is valid JSON but not the stash's map
// (an array) as empty too: it is kept aside like one cut short, not taken
// as a stash because json.Valid passes it (#2263).
func TestUnreadStashArrayKeptAside(t *testing.T) {
	stashHome(t)
	p := stashPath()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(`[]`), 0o600); err != nil {
		t.Fatal(err)
	}
	stash(map[string]string{"pi.was": "x"})
	bad, _ := filepath.Glob(p + ".bad-*")
	if len(bad) != 1 {
		t.Fatalf("kept aside: %v", bad)
	}
	if b, _ := os.ReadFile(bad[0]); string(b) != `[]` {
		t.Fatalf("kept aside as %q", b)
	}
}

// The gateway that runs all day and a magpie run from a terminal each
// change stash.json, and stashMu was only this process's: the later
// whole-file write went out with what it read before the other's change,
// so claude.model_budgets went while Claude Code's modelSettings rows
// stayed, read as the user's ever after (#4574). A change now waits for
// the file's lock and reads what the other magpie wrote before it.
func TestStashKeepsWhatAnotherMagpieWroteMeanwhile(t *testing.T) {
	stashHome(t)
	stash(map[string]string{"claude.context_tokens": "1048576"})
	unlock, held := filelock.Lock(stashPath()+".lock", filelock.Wait)
	if !held {
		t.Skip("this file system holds no locks")
	}
	defer unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		stash(map[string]string{"codex.was": "theirs"})
	}()
	time.Sleep(300 * time.Millisecond)
	select {
	case <-done:
		t.Fatal("stash went on while another magpie held stash.json's lock")
	default:
	}
	// the other magpie's change lands meanwhile: Claude Code's per-model
	// windows it wrote, and their record
	other := stashLoad()
	other["claude.model_budgets"] = `{"mythos-magpie-2113000649":272000}`
	if err := stashWrite(other); err != nil {
		t.Fatal(err)
	}
	unlock()
	<-done
	got := stashLoad()
	if got["claude.model_budgets"] == "" {
		t.Errorf("the record the other magpie wrote meanwhile went: %v", got)
	}
	if got["codex.was"] != "theirs" || got["claude.context_tokens"] != "1048576" {
		t.Errorf("stash after both changes: %v", got)
	}
}
