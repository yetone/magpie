package library

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// synced is a sync's result; whatever it says, it has to end.
func synced(t *testing.T) *Result {
	t.Helper()
	res, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// onRecord is whether magpie has p among the sub-rules' files it wrote for
// the agent.
func onRecord(t *testing.T, agent, p string) bool {
	t.Helper()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(l.applied(agent).InstrFiles, func(f SubagentFile) bool { return f.Path == realBelow(p) })
}

// subRuleKept is whether a backup holds a file that says text.
func subRuleKept(t *testing.T, text string) bool {
	t.Helper()
	found := false
	err := filepath.WalkDir(BackupDir(), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && readText(p) == strings.TrimSpace(text) {
			found = true
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return found
}

// A file a sync couldn't take stays on record, so a later sync takes it once
// what was in the way is gone. It was dropped, and the file was the agent's
// own from then on, whatever was added to it (#12087).
func TestALeftSubRuleIsTakenLater(t *testing.T) {
	t.Run("unlocked", func(t *testing.T) {
		claude, codex := editSet(t, "- one\n- two")
		lock := func(on bool) {
			ok(t)(SaveInstructions(InstructionsChange{SubLock: &SubLockChange{Set: defaultSet, Name: "LESSONS.md", Locked: on}}))
		}
		lock(true)
		write(t, claude, "- one\n- 2\n")
		aged(t, claude, time.Minute)
		for range 2 {
			if res := synced(t); !hasProblem(res, "claude") || !onRecord(t, "claude", claude) {
				t.Fatalf("locked: problems %+v, on record %v", res.Problems, onRecord(t, "claude", claude))
			}
		}
		lock(false)
		if res := synced(t); hasProblem(res, "claude") {
			t.Errorf("unlocked: %+v", res.Problems)
		}
		if got := inLibrary(t, "LESSONS.md"); got != "- one\n- 2" {
			t.Errorf("the library's text: %q", got)
		}
		if got := read(t, codex); got != "- one\n- 2\n" {
			t.Errorf("Codex's file: %q", got)
		}
	})
	t.Run("put right after a clash", func(t *testing.T) {
		claude, codex := editSet(t, "- one\n- two")
		write(t, claude, "- one\n- 2 by claude\n")
		write(t, codex, "- one\n- 2 by codex\n")
		aged(t, claude, time.Hour)
		aged(t, codex, time.Minute)
		if res := synced(t); !hasProblem(res, "codex") || !onRecord(t, "codex", codex) {
			t.Fatalf("the clash: problems %+v, on record %v", res.Problems, onRecord(t, "codex", codex))
		}
		write(t, codex, "- one\n- 2 by claude\n- by codex\n")
		if res := synced(t); len(res.Problems) > 0 {
			t.Errorf("put right: %+v", res.Problems)
		}
		if got := read(t, claude); got != "- one\n- 2 by claude\n- by codex\n" {
			t.Errorf("Claude's file: %q", got)
		}
	})
	// the line an agent took out isn't put back because the library's text
	// has moved on: it goes from the library too, or, with the text both
	// were before not kept, the file stays as it is
	for _, kept := range []bool{true, false} {
		t.Run(fmt.Sprintf("a line taken out, the text before kept %v", kept), func(t *testing.T) {
			claude, codex := editSet(t, "- one\n- two")
			if !kept {
				if err := os.RemoveAll(writtenDir()); err != nil {
					t.Fatal(err)
				}
			}
			write(t, claude, "- one\n")
			aged(t, claude, time.Minute)
			write(t, subPath(defaultSet, "LESSONS.md"), "- one\n- two\n- three\n")
			res := synced(t)
			if kept {
				if len(res.Problems) > 0 {
					t.Errorf("problems: %+v", res.Problems)
				}
				allSay(t, "- one\n- three", claude, codex)
				return
			}
			if !strings.Contains(subProblem(res, "claude"), "isn't kept any more") {
				t.Errorf("problems: %+v", res.Problems)
			}
			if got := read(t, claude); got != "- one\n" {
				t.Errorf("Claude's file was written over: %q", got)
			}
		})
	}
}

// A file whose record was lost is read by its lines: what was added to the
// library's text is taken, an older copy of it is written again, and any
// other is left for the user (#12087).
func TestASubRuleWithNoRecord(t *testing.T) {
	const lib = "# Lessons\n\n- one\n- two"
	for _, c := range []struct {
		name, text string
		older      bool // than the library's text
		want       string
		left       bool
	}{
		{name: "lines added", text: lib + "\n- three\n", want: lib + "\n- three"},
		{name: "added in the middle", text: "# Lessons\n\n- zero\n- one\n- two\n", want: "# Lessons\n\n- zero\n- one\n- two"},
		{name: "windows' lines", text: "# Lessons\r\n\r\n- one\r\n- two\r\n- three\r\n", want: lib + "\n- three"},
		{name: "an older copy", text: "# Lessons\n\n- one\n", older: true, want: lib},
		{name: "a line taken out", text: "# Lessons\n\n- one\n", want: lib, left: true},
		{name: "older, with a line of its own", text: lib + "\n- three\n", older: true, want: lib, left: true},
		{name: "a line changed", text: "# Lessons\n\n- one\n- 2\n", want: lib, left: true},
		{name: "older, a line changed", text: "# Lessons\n\n- one\n- 2\n", older: true, want: lib, left: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			claude, codex := editSet(t, lib)
			dropRecords(t, "claude")
			write(t, claude, c.text)
			aged(t, claude, time.Hour)
			if c.older {
				aged(t, subPath(defaultSet, "LESSONS.md"), time.Minute)
			} else {
				aged(t, subPath(defaultSet, "LESSONS.md"), 2*time.Hour)
			}
			res := synced(t)
			if got := inLibrary(t, "LESSONS.md"); got != c.want {
				t.Errorf("the library's text: %q", got)
			}
			if got := read(t, codex); got != c.want+"\n" {
				t.Errorf("Codex's file: %q", got)
			}
			if c.left {
				if got := read(t, claude); got != c.text || !hasProblem(res, "claude") || onRecord(t, "claude", claude) {
					t.Errorf("Claude's file: %q, problems %+v, on record %v", got, res.Problems, onRecord(t, "claude", claude))
				}
				if !strings.Contains(res.Problems[0].Error, "magpie library instructions take claude") {
					t.Errorf("the problem names no way to take it: %q", res.Problems[0].Error)
				}
				return
			}
			if got := read(t, claude); got != c.want+"\n" || len(res.Problems) > 0 || !onRecord(t, "claude", claude) {
				t.Errorf("Claude's file: %q, problems %+v, on record %v", got, res.Problems, onRecord(t, "claude", claude))
			}
			if c.older && !subRuleKept(t, c.text) {
				t.Error("no backup of the copy written over")
			}
		})
	}
}

// A file with no record isn't taken into a sub-rule no agent writes to, nor
// is an emptied one.
func TestASubRuleWithNoRecordIsNotForced(t *testing.T) {
	t.Run("locked", func(t *testing.T) {
		claude, _ := editSet(t, "- one")
		ok(t)(SaveInstructions(InstructionsChange{SubLock: &SubLockChange{Set: defaultSet, Name: "LESSONS.md", Locked: true}}))
		dropRecords(t, "claude")
		write(t, claude, "- one\n- two\n")
		aged(t, claude, time.Minute)
		aged(t, subPath(defaultSet, "LESSONS.md"), time.Hour)
		res := synced(t)
		if got := inLibrary(t, "LESSONS.md"); got != "- one" || !hasProblem(res, "claude") {
			t.Errorf("the library's text: %q, problems %+v", got, res.Problems)
		}
		if got := read(t, claude); got != "- one\n- two\n" {
			t.Errorf("Claude's file: %q", got)
		}
		for _, p := range res.Problems {
			if strings.Contains(p.Error, "instructions take") {
				t.Errorf("a locked sub-rule's problem says to take it: %q", p.Error)
			}
		}
	})
	t.Run("emptied", func(t *testing.T) {
		claude, _ := editSet(t, "- one")
		dropRecords(t, "claude")
		write(t, claude, "\n")
		aged(t, claude, time.Hour)
		synced(t)
		if got := inLibrary(t, "LESSONS.md"); got != "- one" {
			t.Errorf("the library's text: %q", got)
		}
	})
}

// An agent may still be writing a file changed moments ago: a sync that
// can't take it says nothing yet, and the next one does (#12087).
func TestAFileWrittenMomentsAgoIsNoProblem(t *testing.T) {
	for _, lost := range []bool{false, true} {
		claude, _ := editSet(t, "- one")
		if lost {
			dropRecords(t, "claude")
		}
		write(t, subPath(defaultSet, "LESSONS.md"), "- 1\n\n- two\n")
		write(t, claude, "- one by claude\n")
		if res := synced(t); len(res.Problems) > 0 {
			t.Errorf("lost %v, just written: %+v", lost, res.Problems)
		}
		if got := read(t, claude); got != "- one by claude\n" {
			t.Errorf("lost %v, Claude's file: %q", lost, got)
		}
		aged(t, claude, takeSettle+time.Minute)
		if res := synced(t); !hasProblem(res, "claude") {
			t.Errorf("lost %v, left alone since: %+v", lost, res.Problems)
		}
	}
}

// Turned on, taking edits by itself covers a file whose record was lost too.
func TestTakeEditsTakesASubRuleWithNoRecord(t *testing.T) {
	claude, codex := editSet(t, "- one")
	on := true
	ok(t)(SaveInstructions(InstructionsChange{TakeEdits: &on}))
	dropRecords(t, "claude")
	write(t, claude, "- one\n- two\n")
	tickSays(t)
	if got := inLibrary(t, "LESSONS.md"); got != "- one" {
		t.Fatalf("taken while it was being written: %q", got)
	}
	aged(t, subPath(defaultSet, "LESSONS.md"), time.Hour)
	aged(t, claude, time.Minute)
	tickSays(t)
	if got := inLibrary(t, "LESSONS.md"); got != "- one\n- two" {
		t.Errorf("the library's text: %q", got)
	}
	if got := read(t, codex); got != "- one\n- two\n" {
		t.Errorf("Codex's file: %q", got)
	}
}
