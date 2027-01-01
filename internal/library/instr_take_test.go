package library

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// takeSets is two sets written for Claude Code and Codex, the second for
// Claude Code alone with its own words after them; it returns their files.
func takeSets(t *testing.T, on bool) (claude, codex string) {
	t.Helper()
	h := sandbox(t)
	one, two, own := "One.\nMiddle.\nLast of one.", "Two.\nLast of two.", "Only Claude's."
	ok(t)(SaveInstructions(InstructionsChange{
		Agents: []string{"claude", "codex"},
		Texts:  map[string]*string{defaultSet: &one},
		Create: &InstrSet{ID: "second", Name: "Second"},
		Extra:  map[string]*string{"claude": &own},
	}))
	ok(t)(SaveInstructions(InstructionsChange{Texts: map[string]*string{"second": &two}, On: map[string]bool{"second": true},
		SetAgents: map[string][]string{"second": {"claude"}}, TakeEdits: &on}))
	return filepath.Join(h, ".claude", "CLAUDE.md"), filepath.Join(h, ".codex", "AGENTS.md")
}

// change is an edit made in an agent's file, of old/new pairs.
func takeChange(t *testing.T, file string, pairs ...string) {
	t.Helper()
	was := read(t, file)
	for i := 0; i < len(pairs); i += 2 {
		if !strings.Contains(was, pairs[i]) {
			t.Fatalf("no %q in %s: %q", pairs[i], file, was)
		}
		was = strings.Replace(was, pairs[i], pairs[i+1], 1)
	}
	write(t, file, was)
}

func wantText(t *testing.T, set, want string) {
	t.Helper()
	if got := readText(setPath(set)); got != want {
		t.Errorf("the library's %s: %q, want %q", set, got, want)
	}
}

func wantIn(t *testing.T, file, want string) {
	t.Helper()
	if got := partOf(t, file); !strings.Contains(got, want) {
		t.Errorf("%s: %q, want %q in it", file, got, want)
	}
}

// tickSays is what one turn of the loop says of an edit it couldn't take.
func tickSays(t *testing.T) string {
	t.Helper()
	var said strings.Builder
	log.SetOutput(&said)
	defer log.SetOutput(os.Stderr)
	keepTaken()
	return said.String()
}

// Off, as it is until it is turned on, an edit in an agent's own file stays
// there and the library's text as it is, whatever is saved or synced.
func TestTakeEditsIsOffUntilTurnedOn(t *testing.T) {
	claude, codex := takeSets(t, false)
	takeChange(t, claude, "Last of one.", "Last of one.\nMore.")
	ok(t)(Sync())
	two := "Two, by the user.\nLast of two."
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(claude, old, old); err != nil {
		t.Fatal(err)
	}
	takeSeen.at = time.Time{}
	if said := tickSays(t); said != "" || !takeSeen.at.IsZero() {
		t.Errorf("the loop looks for edits with it off: %s", said)
	}
	wantText(t, defaultSet, "One.\nMiddle.\nLast of one.")
	wantIn(t, claude, "More.")
	if !agentRow(t, "claude").Edited {
		t.Error("the row doesn't say the file was edited")
	}
	if on, err := TakesInstrEdits(); err != nil || on {
		t.Errorf("on without being turned on: %v %v", on, err)
	}
	ok(t)(SaveInstructions(InstructionsChange{Texts: map[string]*string{"second": &two}}))
	wantText(t, defaultSet, "One.\nMiddle.\nLast of one.")
	if strings.Contains(partOf(t, codex), "More.") {
		t.Error("Codex got an edit no one took")
	}
}

// On, what an agent changed goes into the text it is in, and to the others
// that read it: with a sync, and with a change saved on the page, which
// isn't lost to it.
func TestTakeEditsReachesTheOthers(t *testing.T) {
	claude, codex := takeSets(t, true)
	takeChange(t, claude, "Last of one.", "Last of one.\nMore.", "Two.", "Two, changed.")
	ok(t)(Sync())
	wantText(t, defaultSet, "One.\nMiddle.\nLast of one.\nMore.")
	wantText(t, "second", "Two, changed.\nLast of two.")
	wantIn(t, codex, "Last of one.\nMore.")
	wantIn(t, claude, "Last of one.\nMore.\n\nTwo, changed.\nLast of two.\n\nOnly Claude's.")
	if agentRow(t, "claude").Edited {
		t.Error("still said to be edited")
	}

	// the page saves the first set's first line while Codex changed its last
	takeChange(t, codex, "More.", "More, by Codex.")
	page := "One, by the user.\nMiddle.\nLast of one.\nMore."
	ok(t)(SaveInstructions(InstructionsChange{Texts: map[string]*string{defaultSet: &page}}))
	both := "One, by the user.\nMiddle.\nLast of one.\nMore, by Codex."
	wantText(t, defaultSet, both)
	wantIn(t, claude, both)
	wantIn(t, codex, both)
}

// Turning it on takes what waits in the files; turning it off leaves what
// is there from then on.
func TestTakeEditsTakesWhatWaits(t *testing.T) {
	claude, codex := takeSets(t, false)
	takeChange(t, claude, "Last of one.", "Last of one.\nMore.")
	ok(t)(Sync())
	ok(t)(SetTakeInstrEdits(true))
	if on, err := TakesInstrEdits(); err != nil || !on {
		t.Errorf("not on: %v", err)
	}
	says := func(want bool) {
		t.Helper()
		v, err := ReadInstructions()
		if err != nil {
			t.Fatal(err)
		}
		if v.TakeEdits != want {
			t.Errorf("the page is told %v, want %v", v.TakeEdits, want)
		}
	}
	says(true)
	wantText(t, defaultSet, "One.\nMiddle.\nLast of one.\nMore.")
	wantIn(t, codex, "More.")
	takeChange(t, codex, "More.", "More, by Codex.")
	ok(t)(SetTakeInstrEdits(false))
	says(false)
	wantText(t, defaultSet, "One.\nMiddle.\nLast of one.\nMore.")
	wantIn(t, codex, "More, by Codex.")
}

// Two agents' changes to one text are put together; to the same line,
// neither is taken, and neither file is written over.
func TestTakeEditsOfTwoAgents(t *testing.T) {
	claude, codex := takeSets(t, true)
	takeChange(t, claude, "One.", "One, by Claude.")
	takeChange(t, codex, "Last of one.", "Last of one.\nBy Codex.")
	ok(t)(Sync())
	both := "One, by Claude.\nMiddle.\nLast of one.\nBy Codex."
	wantText(t, defaultSet, both)
	wantIn(t, claude, both)
	wantIn(t, codex, both)

	takeChange(t, claude, "Middle.", "Middle, by Claude.")
	takeChange(t, codex, "Middle.", "Middle, by Codex.")
	ok(t)(Sync())
	wantText(t, defaultSet, both)
	wantIn(t, claude, "Middle, by Claude.")
	wantIn(t, codex, "Middle, by Codex.")
	// nor the other text Claude changed: its file is taken whole or not at all
	takeChange(t, claude, "Two.", "Two, by Claude.")
	ok(t)(Sync())
	wantText(t, "second", "Two.\nLast of two.")
	takeChange(t, claude, "Two, by Claude.", "Two.")
	// one of them settled by hand, as with it off
	ok(t)(SaveInstructions(InstructionsChange{Take: []string{"claude"}}))
	wantText(t, defaultSet, strings.Replace(both, "Middle.", "Middle, by Claude.", 1))
}

// An edit that can't be taken, here one of the agent's own words, stays in
// its file, and so does another agent's to a text that file has in it:
// written, it would take the first one's with it. The one to the text it
// doesn't hold goes on.
func TestTakeEditsLeavesWhatItCantTake(t *testing.T) {
	claude, codex := takeSets(t, true)
	takeChange(t, claude, "Only Claude's.", "Claude's, changed.", "Two.", "Two, changed.")
	takeChange(t, codex, "Last of one.", "Last of one.\nBy Codex.")
	ok(t)(Sync())
	wantText(t, defaultSet, "One.\nMiddle.\nLast of one.")
	wantText(t, "second", "Two.\nLast of two.")
	wantIn(t, claude, "Claude's, changed.")
	wantIn(t, claude, "Two, changed.")
	wantIn(t, codex, "By Codex.")
	// with Claude Code's written again, Codex's goes in
	ok(t)(SaveInstructions(InstructionsChange{Rewrite: []string{"claude"}}))
	wantText(t, defaultSet, "One.\nMiddle.\nLast of one.\nBy Codex.")
	wantText(t, "second", "Two.\nLast of two.")
	wantIn(t, claude, "By Codex.")
	wantIn(t, claude, "Only Claude's.")
}

// A text an agent cleared isn't cleared for every other agent by itself.
func TestTakeEditsNeverClearsAText(t *testing.T) {
	claude, _ := takeSets(t, true)
	takeChange(t, claude, "Two.\nLast of two.\n\n", "")
	ok(t)(Sync())
	wantText(t, "second", "Two.\nLast of two.")
	if strings.Contains(partOf(t, claude), "Two.") {
		t.Error("the agent's file was written over")
	}

	// Codex's part is that one text alone
	claude, codex := takeSets(t, true)
	all := "One.\nMiddle.\nLast of one."
	takeChange(t, codex, all, "")
	ok(t)(Sync())
	wantText(t, defaultSet, all)
	if strings.Contains(partOf(t, codex), "One.") {
		t.Error("Codex's file was written over")
	}

	// nor two agents that take out a half each
	claude, codex = takeSets(t, true)
	takeChange(t, claude, "One.\n", "")
	takeChange(t, codex, "Middle.\nLast of one.", "")
	ok(t)(Sync())
	wantText(t, defaultSet, all)
	wantIn(t, codex, "One.")
	if strings.Contains(partOf(t, claude), "One.") || strings.Contains(partOf(t, codex), "Middle.") {
		t.Error("an agent's file was written over")
	}

	// nor halves apart, which both fit
	claude, codex = takeSets(t, true)
	apart := "One.\n\nTwo."
	ok(t)(SaveInstructions(InstructionsChange{Texts: map[string]*string{defaultSet: &apart}}))
	takeChange(t, claude, "One.\n", "")
	takeChange(t, codex, "Two.", "")
	ok(t)(Sync())
	wantText(t, defaultSet, apart)
	wantIn(t, codex, "One.")
}

// Writing the library's text again over an agent's edit drops the edit, as
// it says, and doesn't take it first.
func TestTakeEditsNotOverARewrite(t *testing.T) {
	claude, codex := takeSets(t, true)
	takeChange(t, claude, "Last of one.", "Last of one.\nMore.")
	ok(t)(SaveInstructions(InstructionsChange{Rewrite: []string{"claude"}}))
	wantText(t, defaultSet, "One.\nMiddle.\nLast of one.")
	if strings.Contains(partOf(t, claude)+partOf(t, codex), "More.") {
		t.Error("the edit is still there")
	}
}

// With it on, the button takes an edit once, and a sub-rule written in an
// agent's main file goes to the sub-rule's own text.
func TestTakeEditsBesideTheButton(t *testing.T) {
	claude, codex := takeSets(t, true)
	takeChange(t, claude, "Last of one.", "Last of one.\nMore.")
	ok(t)(SaveInstructions(InstructionsChange{Take: []string{"claude"}}))
	wantText(t, defaultSet, "One.\nMiddle.\nLast of one.\nMore.")
	wantIn(t, codex, "More.")
}

// While magpie runs, an edit is taken once its file has been left alone for
// a while, and one that can't be is tried once, not every tick.
func TestTakeEditsWhileRunning(t *testing.T) {
	claude, codex := takeSets(t, true)
	takeChange(t, claude, "Last of one.", "Last of one.\nMore.")
	keepTaken()
	wantText(t, defaultSet, "One.\nMiddle.\nLast of one.")
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(claude, old, old); err != nil {
		t.Fatal(err)
	}
	// by the loop magpie runs, not by a call of ours
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); KeepLinked(ctx, 10*time.Millisecond) }()
	for end := time.Now().Add(30 * time.Second); !strings.Contains(read(t, codex), "More.") && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	stop()
	<-done
	wantText(t, defaultSet, "One.\nMiddle.\nLast of one.\nMore.")
	wantIn(t, codex, "More.")

	takeChange(t, claude, "Only Claude's.", "Claude's, changed.")
	if err := os.Chtimes(claude, old, old); err != nil {
		t.Fatal(err)
	}
	if tickSays(t) == "" {
		t.Error("an edit that can't be taken isn't said")
	}
	if said := tickSays(t); said != "" {
		t.Errorf("an edit that can't be taken is tried again with every tick: %s", said)
	}
	wantIn(t, claude, "Claude's, changed.")
}

// A backup or another computer's library neither turns it on nor off, and
// the management API can't.
func TestTakeEditsIsThisComputersChoice(t *testing.T) {
	takeSets(t, true)
	b, err := Collect()
	if err != nil {
		t.Fatal(err)
	}
	if b.Instructions.TakeEdits {
		t.Error("the bundle turns it on elsewhere")
	}
	ok(t)(Put(b))
	if on, _ := TakesInstrEdits(); !on {
		t.Error("a bundle turned it off")
	}
	ok(t)(SetTakeInstrEdits(false))
	b.Instructions.TakeEdits = true
	ok(t)(Put(b))
	if on, _ := TakesInstrEdits(); on {
		t.Error("a bundle turned it on")
	}
	on := true
	if _, err := saveInstructions(InstructionsChange{TakeEdits: &on}, true); err == nil {
		t.Error("the management API turned it on")
	}
	if on, _ := TakesInstrEdits(); on {
		t.Error("on after the management API was refused")
	}
}

// A set locked against edits, or in a file of the user's own, isn't written
// by an agent's edit.
func TestTakeEditsNotIntoALockedSubRule(t *testing.T) {
	_, codex := editSet(t, "- one")
	on := true
	ok(t)(SaveInstructions(InstructionsChange{TakeEdits: &on}))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	l.instrSet(defaultSet).SubLocked = []string{"LESSONS.md"}
	if got := l.takesText([2]string{defaultSet, "LESSONS.md"}); got == nil {
		t.Error("a locked sub-rule takes an edit")
	}
	if got := l.takesText([2]string{defaultSet, "gone.md"}); got == nil {
		t.Error("a sub-rule that is gone takes an edit")
	}
	if got := l.takesText([2]string{defaultSet, ""}); got != nil {
		t.Errorf("the main text doesn't: %v", got)
	}
	file := filepath.Join(t.TempDir(), "mine.md")
	write(t, file, "Mine.\n")
	l.instrSet(defaultSet).File = file
	if got := l.takesText([2]string{defaultSet, ""}); got == nil {
		t.Error("the user's own file takes an edit")
	}
	if !slices.Contains(l.Instructions.Agents, "codex") || codex == "" {
		t.Error("the fixture lost its agents")
	}
}
