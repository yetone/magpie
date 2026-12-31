package sessions

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A rollout Codex holds open and writes to is read as it is now by the page's
// poll, by the pass over the changed ones and by the look before one is
// deleted. On Windows a folder's entry has it as it was when it was opened:
// a session running now was listed as hours old, was left out of the changed
// ones and could be deleted under Codex (#12048).
func TestHeldOpenRolloutReadAsItIs(t *testing.T) {
	// Each reader gets a rollout of its own, looked at by nothing before it:
	// an lstat brings the folder's entry up to date on Windows.
	held := func() (root, day, p string) {
		root = filepath.Join(t.TempDir(), "sessions")
		day = filepath.Join(root, "2026", "11", "06")
		if err := os.MkdirAll(day, 0o755); err != nil {
			t.Fatal(err)
		}
		p = filepath.Join(day, "rollout-2026-11-06T09-00-00-0199c0de-1111-7222-8333-444455556666.jsonl")
		if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		was := time.Now().Add(-3 * time.Hour)
		if err := os.Chtimes(p, was, was); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		if _, err := f.WriteString("{\"type\":\"turn_context\"}\n"); err != nil {
			t.Fatal(err)
		}
		return root, day, p
	}
	as := func(how, p string, got []file) {
		t.Helper()
		if len(got) != 1 {
			t.Errorf("%s: %d files, want the one", how, len(got))
			return
		}
		fi, err := os.Lstat(p)
		if err != nil {
			t.Fatal(err)
		}
		if at := got[0].mod.Time(); got[0].size != fi.Size() || !at.Equal(fi.ModTime()) || time.Since(at) > time.Hour {
			t.Errorf("%s: %d bytes, %v old; the file has %d, %v old", how,
				got[0].size, time.Since(at).Round(time.Second), fi.Size(), time.Since(fi.ModTime()).Round(time.Second))
		}
	}

	root, _, p := held()
	if got, ok := listedRollouts(root); ok {
		as("listedRollouts", p, got)
	}
	_, _, p = held()
	as("statFiles", p, statFiles([]file{{agent: "codex", key: "codex:x", path: p, main: true}}, false))
	root, _, _ = held()
	var changed []string
	if rolloutsChangedSince(root, time.Now().Add(-time.Hour), func(p string) { changed = append(changed, p) }) && len(changed) != 1 {
		t.Errorf("rolloutsChangedSince: %q, want the rollout", changed)
	}
	_, day, _ := held()
	was := time.Now().Add(-3 * time.Hour) // the folder's own time would answer for it
	if err := os.Chtimes(day, was, was); err != nil {
		t.Fatal(err)
	}
	if !recent(day, time.Now()) {
		t.Error("recent: a folder with a session being written to isn't in use")
	}
}
