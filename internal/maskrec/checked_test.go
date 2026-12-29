package maskrec

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func resetChecked() {
	checked.mu.Lock()
	defer checked.mu.Unlock()
	if checked.timer != nil {
		checked.timer.Stop()
	}
	checked.days, checked.dirty, checked.timer, checked.pruned = nil, nil, nil, time.Time{}
}

// flushNow writes the counts as the timer would, and stops the timer
// Checked armed: flushChecked forgets it without stopping it, so a test
// that flushed by hand left it to fire seconds later, in another test's
// sandbox or, between two, in the real config folder.
func flushNow() {
	checked.mu.Lock()
	if checked.timer != nil {
		checked.timer.Stop()
	}
	checked.mu.Unlock()
	flushChecked()
}

// An agent's turns are counted while masking is on, nothing masked or
// not: the summary says each agent's turns looked over, those masking
// changed and those sent as written, over the days asked for, after a
// restart too (the day's file), and Clear takes them with the records.
// The file holds counts alone.
func TestCheckedCountsEachAgent(t *testing.T) {
	now := time.Date(2026, 11, 14, 15, 0, 0, 0, time.Local)
	dir := sandbox(t, now)
	resetChecked()
	t.Cleanup(resetChecked)
	for range 3 {
		Checked("pi", true, false)
	}
	Checked("pi", false, false)
	Checked("dsh", true, true)
	Checked("", true, false)
	want := map[string]Looked{"pi": {Name: "pi", Looked: 3, Whole: 1}, "dsh": {Name: "dsh", Looked: 1, Masked: 1}, "other": {Name: "other", Looked: 1}}
	check := func(when string, sum Summary) {
		t.Helper()
		if len(sum.Checked) != 3 || sum.Checked[0].Name != "pi" {
			t.Fatalf("%s: %+v", when, sum.Checked)
		}
		for _, c := range sum.Checked {
			if c != want[c.Name] {
				t.Fatalf("%s: %+v, want %+v", when, c, want[c.Name])
			}
		}
	}
	check("in memory", Sum(7))

	flushNow()
	path := filepath.Join(dir, "checked-2026-11-14.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(string(b), "\n") || !strings.Contains(string(b), `"pi"`) {
		t.Fatalf("file: %s", b)
	}
	// a restart reads the day again, and counts on from it
	resetChecked()
	check("read back", Sum(7))
	Checked("pi", true, false)
	if c := Sum(7).Checked[0]; c.Name != "pi" || c.Looked != 4 {
		t.Fatalf("counted on: %+v", c)
	}
	// a day out of the days asked for isn't counted
	clock = func() time.Time { return now.AddDate(0, 0, 3) }
	if got := Sum(1).Checked; len(got) != 0 {
		t.Fatalf("today's, with nothing counted: %+v", got)
	}
	if got := Sum(7).Checked; len(got) != 3 {
		t.Fatalf("over seven days: %+v", got)
	}
	// a file that doesn't parse counts from nothing
	resetChecked()
	os.WriteFile(path, []byte("{half"), 0o600)
	if got := Sum(7).Checked; len(got) != 0 {
		t.Fatalf("unparsed file: %+v", got)
	}

	Checked("pi", true, false)
	flushNow()
	if err := Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Clear left %s: %v", path, err)
	}
	if got := Sum(7).Checked; len(got) != 0 {
		t.Fatalf("after Clear: %+v", got)
	}
}

// A day's counts older than the records are kept goes with them.
func TestCheckedPruned(t *testing.T) {
	now := time.Date(2026, 11, 14, 15, 0, 0, 0, time.Local)
	dir := sandbox(t, now)
	resetChecked()
	t.Cleanup(resetChecked)
	old := filepath.Join(dir, "checked-2026-10-01.json")
	os.WriteFile(old, []byte(`{"pi":{"looked":2}}`), 0o600)
	kept := filepath.Join(dir, "checked-2026-11-01.json")
	os.WriteFile(kept, []byte(`{"pi":{"looked":2}}`), 0o600)
	Checked("pi", true, false)
	flushNow()
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("%s kept: %v", old, err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Fatal(err)
	}
}

// plugins#1749: a turn the rules masked alone, the local model behind, is
// counted beside the agent's checked turns, kept in the day's file.
func TestRulesAloneCounted(t *testing.T) {
	now := time.Date(2026, 11, 30, 16, 38, 0, 0, time.Local)
	sandbox(t, now)
	resetChecked()
	t.Cleanup(resetChecked)
	Checked("codex", true, false)
	Checked("codex", true, true)
	RulesAlone("codex")
	want := Looked{Name: "codex", Looked: 2, Masked: 1, Rules: 1}
	if got := Sum(1).Checked; len(got) != 1 || got[0] != want {
		t.Fatalf("in memory: %+v", got)
	}
	flushNow()
	resetChecked()
	if got := Sum(1).Checked; len(got) != 1 || got[0] != want {
		t.Fatalf("read again: %+v", got)
	}
}

// A client that calls itself something new in every request has the day
// keep a few hundred names, not one a request; none of its turns is lost,
// and an agent counted before is counted as itself.
func TestCheckedNamesBounded(t *testing.T) {
	resetChecked()
	t.Cleanup(resetChecked)
	Checked("codex", true, false)
	const n = 5000
	for i := range n {
		Checked(fmt.Sprintf("client-%d", i), true, false)
	}
	Checked("codex", true, false)
	day := clock().Local().Format(dayForm)
	checked.mu.Lock()
	defer checked.mu.Unlock()
	m := checkedDay(day)
	if len(m) > 300 {
		t.Errorf("the day keeps %d names", len(m))
	}
	looked := 0
	for _, c := range m {
		looked += c.Looked
	}
	if looked != n+2 {
		t.Errorf("counted %d turns of %d", looked, n+2)
	}
	if m["codex"] == nil || m["codex"].Looked != 2 {
		t.Errorf("codex: %+v", m["codex"])
	}
}
