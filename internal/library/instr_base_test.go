package library

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The sub-rules' files agents change while the library's own text moves on
// (#12087, xuanyi883-sudo): what magpie wrote an agent last is kept, so a
// later sync can tell the agent's change from the library's.

func syncNow(t *testing.T) *Result {
	t.Helper()
	res, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// subProblem is what the sync says of the agent's sub-rules, "" for nothing.
func subProblem(res *Result, agent string) string {
	for _, p := range res.Problems {
		if p.Agent == agent && strings.HasPrefix(p.What, "subrule:") {
			return p.Error
		}
	}
	return ""
}

// allSay is whether the library and both agents have that text.
func allSay(t *testing.T, want, claude, codex string) {
	t.Helper()
	if got := inLibrary(t, "LESSONS.md"); got != want {
		t.Errorf("the library's text: %q, want %q", got, want)
	}
	for _, p := range []string{claude, codex} {
		if got := read(t, p); got != want+"\n" {
			t.Errorf("%s: %q, want %q", p, got, want+"\n")
		}
	}
}

// An agent adds a lesson and the library's own file is changed elsewhere
// before the next sync: both changes stay, whichever of the two is newer.
func TestLessonWhileTheLibraryMovesOn(t *testing.T) {
	for _, c := range []struct {
		name string
		ago  time.Duration // of the agent's file; the library's is now
	}{{"the agent's is older", time.Hour}, {"the agent's is newer", -time.Second}} {
		t.Run(c.name, func(t *testing.T) {
			claude, codex := editSet(t, "# Lessons\n\n- one\n- two\n- three")
			write(t, claude, "# Lessons\n\n- one\n- two\n- three\n- by claude\n")
			lib := subPath(defaultSet, "LESSONS.md")
			write(t, lib, "# Lessons of ours\n\n- one\n- two\n- three\n")
			aged(t, lib, 2*time.Minute)
			aged(t, claude, 2*time.Minute+c.ago)
			if p := subProblem(syncNow(t), "claude"); p != "" {
				t.Errorf("a problem: %s", p)
			}
			allSay(t, "# Lessons of ours\n\n- one\n- two\n- three\n- by claude", claude, codex)
		})
	}
}

// The reporter's: one agent's lesson reaches the library while another's
// file, changed from the text before that, waits. It is taken by the sync
// after, its lines told from those it never had.
func TestLessonFromTheTextBefore(t *testing.T) {
	claude, codex := editSet(t, "- one\n- two\n- three")
	write(t, claude, "- one\n- two\n- three\n- by claude\n")
	aged(t, claude, time.Minute)
	codexHad := read(t, codex)
	old := recordOf(t, "codex", codex)
	syncNow(t)
	// codex wrote its copy from the text it had read before the sync, and
	// its record is the old text's still
	write(t, codex, strings.Replace(codexHad, "- one\n", "- one\n- by codex\n", 1))
	aged(t, codex, 10*time.Minute)
	setRecord(t, "codex", old)
	if p := subProblem(syncNow(t), "codex"); p != "" {
		t.Errorf("a problem: %s", p)
	}
	allSay(t, "- one\n- by codex\n- two\n- three\n- by claude", claude, codex)
}

// An agent takes a line out and changes another while the library gets one
// of its own: no more is taken for the agent's than what it did.
func TestAgentsCutWhileTheLibraryMovesOn(t *testing.T) {
	claude, codex := editSet(t, "- one\n- two\n- three\n- four\n- five\n- six")
	write(t, claude, "- one\n- three\n- four\n- FIVE\n- six\n")
	aged(t, claude, time.Minute)
	write(t, subPath(defaultSet, "LESSONS.md"), "- zero\n- one\n- two\n- three\n- four\n- five\n- six\n")
	if p := subProblem(syncNow(t), "claude"); p != "" {
		t.Errorf("a problem: %s", p)
	}
	allSay(t, "- zero\n- one\n- three\n- four\n- FIVE\n- six", claude, codex)
}

// Two agents whose files are from different texts of the library's, one of
// them left behind by a clash it has put right since: both are taken, by one
// sync.
func TestLessonsFromTwoTexts(t *testing.T) {
	claude, codex := editSet(t, "- one\n- two\n- three")
	write(t, codex, "- one\n- 2 by codex\n- three\n")
	aged(t, codex, time.Hour)
	write(t, subPath(defaultSet, "LESSONS.md"), "- one\n- two and a half\n- two and the rest\n- three\n")
	if p := subProblem(syncNow(t), "codex"); !strings.Contains(p, "same lines") {
		t.Fatalf("the clash: %q", p)
	}
	write(t, codex, "- zero\n- one\n- two\n- three\n- by codex\n")
	aged(t, codex, 10*time.Minute)
	write(t, claude, "- one\n- two and a half\n- two and the rest\n- three\n- by claude\n")
	aged(t, claude, time.Minute)
	res := syncNow(t)
	if p := subProblem(res, "claude") + subProblem(res, "codex"); p != "" {
		t.Errorf("a problem: %s", p)
	}
	allSay(t, "- zero\n- one\n- two and a half\n- two and the rest\n- three\n- by codex\n- by claude", claude, codex)
}

// The same line changed in the library and in an agent's file: neither is
// written over, and the sync says what happened and the way on from it.
func TestClashSaysWhatToDo(t *testing.T) {
	claude, codex := editSet(t, "- one\n- two\n- three")
	write(t, subPath(defaultSet, "LESSONS.md"), "- one\n- two, says the library\n- three\n")
	write(t, claude, "- one\n- two, says claude\n- three\n")
	aged(t, claude, time.Minute)
	for range 2 { // a later sync says so too, and doesn't call it the agent's own
		p := subProblem(syncNow(t), "claude")
		for _, want := range []string{"same lines", "library instructions take claude", "library instructions rewrite claude"} {
			if !strings.Contains(p, want) {
				t.Errorf("the problem %q lacks %q", p, want)
			}
		}
		if strings.Contains(p, "of its own") {
			t.Errorf("a clash is called the agent's own file: %q", p)
		}
		if got := read(t, claude); got != "- one\n- two, says claude\n- three\n" {
			t.Errorf("claude's file: %q", got)
		}
		if got := inLibrary(t, "LESSONS.md"); got != "- one\n- two, says the library\n- three" {
			t.Errorf("the library's text: %q", got)
		}
	}
	if got := read(t, codex); got != "- one\n- two, says the library\n- three\n" {
		t.Errorf("codex's file: %q", got)
	}
}

// A record from before magpie kept its texts: the library's copy kept aside
// when it was last changed tells what the agent's file was made from.
func TestLessonFromAKeptCopy(t *testing.T) {
	claude, codex := editSet(t, "- one\n- two\n- three")
	old := recordOf(t, "codex", codex)
	write(t, claude, "- one\n- two\n- three\n- by claude\n")
	aged(t, claude, time.Minute)
	syncNow(t) // keeps the library's text of before aside
	if err := os.RemoveAll(writtenDir()); err != nil {
		t.Fatal(err)
	}
	setRecord(t, "codex", old)
	write(t, codex, "- one\n- TWO\n- three\n")
	aged(t, codex, 10*time.Minute)
	if p := subProblem(syncNow(t), "codex"); p != "" {
		t.Errorf("a problem: %s", p)
	}
	allSay(t, "- one\n- TWO\n- three\n- by claude", claude, codex)
}

// The texts kept are those the records name, readable by the user alone.
func TestWrittenTextsGoWithTheirRecords(t *testing.T) {
	claude, _ := editSet(t, "- one")
	names := func() []string {
		t.Helper()
		es, err := os.ReadDir(writtenDir())
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range es {
			out = append(out, e.Name())
			if fi, err := e.Info(); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
				t.Errorf("%s: %v, %v", e.Name(), fi, err)
			}
		}
		return out
	}
	first := names()
	if len(first) != 1 || first[0] != subagentHash([]byte("- one\n")) {
		t.Errorf("kept after the first sync: %v", first)
	}
	write(t, claude, "- one\n- two\n")
	aged(t, claude, time.Minute)
	syncNow(t)
	if got := names(); len(got) != 1 || got[0] != subagentHash([]byte("- one\n- two\n")) {
		t.Errorf("kept after the text changed: %v", got)
	}
	none := []string{}
	ok(t)(SaveInstructions(InstructionsChange{Agents: none}))
	if got := names(); len(got) != 0 {
		t.Errorf("kept with no agent left: %v", got)
	}
}

// A device sync asks when the library last changed: a text kept for the
// agents' files isn't a change of it.
func TestWrittenTextIsNoChange(t *testing.T) {
	editSet(t, "- one")
	was := Changed()
	later := time.Now().Add(time.Hour)
	for _, p := range []string{writtenDir(), filepath.Join(writtenDir(), subagentHash([]byte("- one\n")))} {
		if err := os.Chtimes(p, later, later); err != nil {
			t.Fatal(err)
		}
	}
	if got := Changed(); !got.Equal(was) {
		t.Errorf("the library changed at %v, before at %v", got, was)
	}
}

// A sub-rule linked to a file of the user's, or locked, takes nothing from
// an agent's copy, and the sync says that this is why.
func TestWhyAnEditIsNotTaken(t *testing.T) {
	for _, c := range []struct {
		name, want string
		set        func(t *testing.T)
	}{
		{"linked", "a file of your own", func(t *testing.T) {
			if err := os.Link(subPath(defaultSet, "LESSONS.md"), filepath.Join(t.TempDir(), "mine.md")); err != nil {
				t.Skip(err)
			}
		}},
		{"locked", "is locked", func(t *testing.T) {
			l, err := load()
			if err != nil {
				t.Fatal(err)
			}
			l.instrSet(defaultSet).SubLocked = []string{"LESSONS.md"}
			if err := l.save(); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			claude, _ := editSet(t, "- one")
			c.set(t)
			write(t, claude, "- one\n- two\n")
			aged(t, claude, time.Minute)
			p := subProblem(syncNow(t), "claude")
			for _, want := range []string{c.want, "library instructions rewrite claude"} {
				if !strings.Contains(p, want) {
					t.Errorf("the problem %q lacks %q", p, want)
				}
			}
			if strings.Contains(p, "of its own") || strings.Contains(p, "instructions take") {
				t.Errorf("the problem %q", p)
			}
			if got := inLibrary(t, "LESSONS.md"); got != "- one" {
				t.Errorf("the library's text: %q", got)
			}
			if got := read(t, claude); got != "- one\n- two\n" {
				t.Errorf("claude's file: %q", got)
			}
		})
	}
}

// recordOf is what magpie has on record of the agent's file at path.
func recordOf(t *testing.T, agent, path string) SubagentFile {
	t.Helper()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range l.applied(agent).InstrFiles {
		if f.Path == realBelow(path) {
			return f
		}
	}
	t.Fatalf("no record of %s", path)
	return SubagentFile{}
}

// setRecord puts a record back as it was.
func setRecord(t *testing.T, agent string, f SubagentFile) {
	t.Helper()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	l.applied(agent).InstrFiles = []SubagentFile{f}
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
}

// A line the library took out isn't brought back by an agent's copy that
// still has it: the two changes are of the same lines.
func TestRemovedLinesStayRemoved(t *testing.T) {
	claude, codex := editSet(t, "- one\n- two\n- three\n- four")
	had := "- one\n- two\n- by claude\n- three\n- four\n"
	write(t, claude, had)
	aged(t, claude, time.Hour)
	write(t, subPath(defaultSet, "LESSONS.md"), "- one\n- four\n")
	if p := subProblem(syncNow(t), "claude"); !strings.Contains(p, "same lines") {
		t.Errorf("the sync says %q", p)
	}
	if got := inLibrary(t, "LESSONS.md"); got != "- one\n- four" {
		t.Errorf("the library's text: %q", got)
	}
	if got := read(t, claude); got != had {
		t.Errorf("Claude's file: %q", got)
	}
	if got := read(t, codex); got != "- one\n- four\n" {
		t.Errorf("Codex's file: %q", got)
	}
}
