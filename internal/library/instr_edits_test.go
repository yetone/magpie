package library

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// editSet is the default set with one sub-rule, written for Claude Code and
// Codex; it returns their files of it.
func editSet(t *testing.T, sub string) (claude, codex string) {
	t.Helper()
	h := sandbox(t)
	main := "Read [lessons](LESSONS.md) first."
	ok(t)(SaveInstructions(InstructionsChange{
		Agents: []string{"claude", "codex"},
		Texts:  map[string]*string{defaultSet: &main},
		SubAdd: &SubChange{Set: defaultSet, Name: "LESSONS.md", Text: sub},
	}))
	at := func(dir string) string { return filepath.Join(h, dir, "magpie-rules", "default", "LESSONS.md") }
	return at(".claude"), at(".codex")
}

// inLibrary is the library's text of the default set's sub-rule.
func inLibrary(t *testing.T, name string) string {
	t.Helper()
	return readText(subPath(defaultSet, name))
}

func dropRecords(t *testing.T, agent string) {
	t.Helper()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	l.applied(agent).InstrFiles = nil
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
}

// aged makes a file's last write that long ago.
func aged(t *testing.T, p string, ago time.Duration) {
	t.Helper()
	at := time.Now().Add(-ago)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

func hasProblem(res *Result, agent string) bool {
	return slices.ContainsFunc(res.Problems, func(p Problem) bool {
		return p.Agent == agent && strings.HasPrefix(p.What, "subrule:")
	})
}

// A lesson one agent writes down in its sub-rule's file goes into the
// library, and from there to the other agents (#12087).
func TestAgentsLessonReachesTheOthers(t *testing.T) {
	claude, codex := editSet(t, "# Lessons\n\n- one")
	write(t, claude, read(t, claude)+"- two\n")
	ok(t)(Sync())
	if got := inLibrary(t, "LESSONS.md"); got != "# Lessons\n\n- one\n- two" {
		t.Errorf("the library's text: %q", got)
	}
	for _, p := range []string{claude, codex} {
		if got := read(t, p); got != "# Lessons\n\n- one\n- two\n" {
			t.Errorf("%s: %q", p, got)
		}
	}
	// and it stays magpie's: a change of the library's reaches it
	next := "# Lessons\n\n- three"
	ok(t)(SaveInstructions(InstructionsChange{SubTexts: map[string]map[string]*string{defaultSet: {"LESSONS.md": &next}}}))
	if got := read(t, claude); got != next+"\n" {
		t.Errorf("after a change in the library: %q", got)
	}
}

// Two agents write at the end of the same file: both lessons are kept, the
// earlier one first.
func TestTwoAgentsLessonsAreJoined(t *testing.T) {
	claude, codex := editSet(t, "- one\n- two")
	write(t, claude, "- one\n- two\n- by claude\n")
	write(t, codex, "- one, better\n- two\n- by codex\n")
	now := time.Now()
	for p, at := range map[string]time.Time{claude: now, codex: now.Add(-time.Hour)} {
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	ok(t)(Sync())
	want := "- one, better\n- two\n- by codex\n- by claude"
	if got := inLibrary(t, "LESSONS.md"); got != want {
		t.Errorf("the library's text: %q", got)
	}
	for _, p := range []string{claude, codex} {
		if got := read(t, p); got != want+"\n" {
			t.Errorf("%s: %q", p, got)
		}
	}
}

// Two agents change the same line: the earlier change is taken, the other
// file is left as it is, with a problem that says so.
func TestTwoAgentsOnOneLine(t *testing.T) {
	claude, codex := editSet(t, "- one\n- two")
	write(t, claude, "- one\n- 2 by claude\n")
	write(t, codex, "- one\n- 2 by codex\n")
	aged(t, claude, time.Hour)
	aged(t, codex, time.Minute)
	res, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	if got := inLibrary(t, "LESSONS.md"); got != "- one\n- 2 by claude" {
		t.Errorf("the library's text: %q", got)
	}
	if got := read(t, codex); got != "- one\n- 2 by codex\n" {
		t.Errorf("Codex's file was written over: %q", got)
	}
	if !hasProblem(res, "codex") || hasProblem(res, "claude") {
		t.Errorf("the problems: %+v", res.Problems)
	}
}

// An edit made before the page saves a change of the same text: both are
// kept when they are in other lines.
func TestLessonSurvivesAChangeOfTheText(t *testing.T) {
	claude, codex := editSet(t, "# Lessons\n\n- one\n- two")
	write(t, claude, "# Lessons\n\n- one\n- two\n- by claude\n")
	next := "# What we learned\n\n- one\n- two"
	ok(t)(SaveInstructions(InstructionsChange{SubTexts: map[string]map[string]*string{defaultSet: {"LESSONS.md": &next}}}))
	want := "# What we learned\n\n- one\n- two\n- by claude"
	if got := inLibrary(t, "LESSONS.md"); got != want {
		t.Errorf("the library's text: %q", got)
	}
	for _, p := range []string{claude, codex} {
		if got := read(t, p); got != want+"\n" {
			t.Errorf("%s: %q", p, got)
		}
	}
}

// A link in a lesson leads where the agent's own folder has the file; the
// library gets it as the set has it, and its other links stay.
func TestLessonsLinksComeBack(t *testing.T) {
	claude, codex := editSet(t, "- see [rules](CLAUDE.md)\n- one")
	cur := read(t, claude)
	if !strings.Contains(cur, "(../../CLAUDE.md)") {
		t.Fatalf("the agent's file: %q", cur)
	}
	write(t, claude, cur+"- as [rules](../../CLAUDE.md) and [this](LESSONS.md#one) say\n")
	ok(t)(Sync())
	if got := inLibrary(t, "LESSONS.md"); got != "- see [rules](CLAUDE.md)\n- one\n- as [rules](AGENTS.md) and [this](LESSONS.md#one) say" {
		t.Errorf("the library's text: %q", got)
	}
	if got := read(t, codex); !strings.Contains(got, "- as [rules](../../AGENTS.md) and [this](LESSONS.md#one) say") {
		t.Errorf("Codex's file: %q", got)
	}
}

// A sub-rule locked against edits takes none from an agent either.
func TestLockedSubRuleTakesNoLesson(t *testing.T) {
	claude, _ := editSet(t, "- one")
	ok(t)(SaveInstructions(InstructionsChange{SubLock: &SubLockChange{Set: defaultSet, Name: "LESSONS.md", Locked: true}}))
	write(t, claude, "- one\n- two\n")
	aged(t, claude, time.Minute)
	res, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	if got := inLibrary(t, "LESSONS.md"); got != "- one" {
		t.Errorf("a locked sub-rule was changed: %q", got)
	}
	if got := read(t, claude); got != "- one\n- two\n" || !hasProblem(res, "claude") {
		t.Errorf("the agent's file: %q, problems %+v", got, res.Problems)
	}
}

// A text the user keeps in a file of their own takes nothing by itself.
func TestLinkedSubRuleTakesNoLesson(t *testing.T) {
	claude, _ := editSet(t, "- one")
	if err := os.Link(subPath(defaultSet, "LESSONS.md"), filepath.Join(t.TempDir(), "mine.md")); err != nil {
		t.Skip(err)
	}
	write(t, claude, "- one\n- two\n")
	aged(t, claude, time.Minute)
	res, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	if got := inLibrary(t, "LESSONS.md"); got != "- one" {
		t.Errorf("the user's own file was changed: %q", got)
	}
	if got := read(t, claude); got != "- one\n- two\n" || !hasProblem(res, "claude") {
		t.Errorf("the agent's file: %q, problems %+v", got, res.Problems)
	}
}

// The library's file and an agent's copy both changed since the last sync,
// and the text both were before isn't kept: which lines are the agent's
// isn't known, so its copy stays as it is. The blank line is the only one
// the two texts share.
func TestBothChangedSinceTheSync(t *testing.T) {
	claude, codex := editSet(t, "- one")
	if err := os.RemoveAll(writtenDir()); err != nil {
		t.Fatal(err)
	}
	write(t, subPath(defaultSet, "LESSONS.md"), "- 1\n\n- two\n")
	write(t, claude, "- one\n\n- by claude\n")
	aged(t, claude, time.Minute)
	res, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	if got := inLibrary(t, "LESSONS.md"); got != "- 1\n\n- two" {
		t.Errorf("the library's text: %q", got)
	}
	if got := read(t, codex); got != "- 1\n\n- two\n" {
		t.Errorf("Codex's file: %q", got)
	}
	if got := read(t, claude); got != "- one\n\n- by claude\n" || !strings.Contains(subProblem(res, "claude"), "isn't kept any more") {
		t.Errorf("Claude's file: %q, problems %+v", got, res.Problems)
	}
}

// An emptied file is no edit to take: the library keeps its text.
func TestEmptiedSubRuleEmptiesNothing(t *testing.T) {
	claude, codex := editSet(t, "- one")
	write(t, claude, "\n")
	if _, err := Sync(); err != nil {
		t.Fatal(err)
	}
	if got := inLibrary(t, "LESSONS.md"); got != "- one" {
		t.Errorf("the library's text: %q", got)
	}
	if got := read(t, codex); got != "- one\n" {
		t.Errorf("Codex's file: %q", got)
	}
}

// Nor does it take away what another agent leaves in place and adds to.
func TestEmptiedSubRuleBesideALesson(t *testing.T) {
	claude, codex := editSet(t, "- one\n- two")
	write(t, claude, "\n")
	early := time.Now().Add(-time.Hour)
	if err := os.Chtimes(claude, early, early); err != nil {
		t.Fatal(err)
	}
	write(t, codex, "- one\n- two\n- three\n")
	if _, err := Sync(); err != nil {
		t.Fatal(err)
	}
	if got := inLibrary(t, "LESSONS.md"); got != "- one\n- two\n- three" {
		t.Errorf("the library's text: %q", got)
	}
}

// A file magpie has no record of that says what the library does is no
// warning: only line ends, a blank line or a link differ (#12087). One that
// says something else is left, with the warning.
func TestSameSubRuleIsNoWarning(t *testing.T) {
	for name, text := range map[string]string{
		"the same":       "- see [rules](../../CLAUDE.md)\n- one\n",
		"no line end":    "- see [rules](../../CLAUDE.md)\n- one",
		"a blank line":   "\n- see [rules](../../CLAUDE.md)\n- one\n\n",
		"windows' lines": "- see [rules](../../CLAUDE.md)\r\n- one\r\n",
		"links as is":    "- see [rules](CLAUDE.md)\n- one\n",
	} {
		t.Run(name, func(t *testing.T) {
			claude, _ := editSet(t, "- see [rules](CLAUDE.md)\n- one")
			dropRecords(t, "claude")
			write(t, claude, text)
			ok(t)(Sync())
			ok(t)(Sync())
			if got := read(t, claude); got != "- see [rules](../../CLAUDE.md)\n- one\n" {
				t.Errorf("the agent's file: %q", got)
			}
		})
	}
	t.Run("another text", func(t *testing.T) {
		claude, _ := editSet(t, "- one")
		dropRecords(t, "claude")
		write(t, claude, "- mine\n")
		aged(t, claude, time.Minute)
		res, err := Sync()
		if err != nil {
			t.Fatal(err)
		}
		if got := read(t, claude); got != "- mine\n" || !hasProblem(res, "claude") {
			t.Errorf("the agent's file: %q, problems %+v", got, res.Problems)
		}
		if got := inLibrary(t, "LESSONS.md"); got != "- one" {
			t.Errorf("taken without being asked: %q", got)
		}
	})
}

func agentRow(t *testing.T, id string) AgentInstructions {
	t.Helper()
	v, err := ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range v.Agents {
		if a.Agent == id {
			return a
		}
	}
	t.Fatalf("no row of %s", id)
	return AgentInstructions{}
}

// Asked for, an agent's edits of both its own file and a sub-rule's one
// magpie has no record of go into the library, for every agent. A line
// changed there isn't taken before (TestASubRuleWithNoRecord).
func TestTakeAnAgentsFiles(t *testing.T) {
	claude, codex := editSet(t, "- one")
	dropRecords(t, "claude")
	write(t, claude, "- 1\n- mine\n")
	if _, err := Sync(); err != nil {
		t.Fatal(err)
	}
	if !agentRow(t, "claude").Edited || agentRow(t, "codex").Edited {
		t.Error("Claude Code's row, and it alone, says its sub-rule was edited")
	}
	own := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(claude))), "CLAUDE.md")
	write(t, own, strings.Replace(read(t, own), "first.", "first.\nThen the tests.", 1))
	if _, err := Sync(); err != nil {
		t.Fatal(err)
	}
	if !agentRow(t, "claude").Edited || agentRow(t, "codex").Edited {
		t.Error("Claude Code's row, and it alone, says its file was edited")
	}
	if got := readText(setPath(defaultSet)); strings.Contains(got, "tests") {
		t.Errorf("taken without being asked: %q", got)
	}
	ok(t)(SaveInstructions(InstructionsChange{Take: []string{"claude"}}))
	if got := readText(setPath(defaultSet)); got != "Read [lessons](LESSONS.md) first.\nThen the tests." {
		t.Errorf("the set's text: %q", got)
	}
	if got := inLibrary(t, "LESSONS.md"); got != "- 1\n- mine" {
		t.Errorf("the sub-rule: %q", got)
	}
	if got := read(t, codex); got != "- 1\n- mine\n" {
		t.Errorf("Codex's sub-rule: %q", got)
	}
	if got := partOf(t, filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(codex))), "AGENTS.md")); !strings.Contains(got, "(magpie-rules/default/LESSONS.md) first.\nThen the tests.") {
		t.Errorf("Codex's part: %q", got)
	}
	if agentRow(t, "claude").Edited {
		t.Error("still said to be edited")
	}
	ok(t)(Sync())
	if _, err := SaveInstructions(InstructionsChange{Take: []string{"claude"}}); err == nil {
		t.Error("nothing to take, and no word of it")
	}
}

// Edits go to the text they are in: another set's, or a sub-rule's written
// after the main one; what is no shared text isn't taken, and nothing is.
func TestTakeKnowsWhichText(t *testing.T) {
	h := sandbox(t)
	one, two, extra := "One.\nLast of one.", "Two.\nLast of two.", "Only Claude's."
	ok(t)(SaveInstructions(InstructionsChange{
		Agents: []string{"claude", "codex"},
		Texts:  map[string]*string{defaultSet: &one},
		Create: &InstrSet{ID: "second", Name: "Second"},
		Extra:  map[string]*string{"claude": &extra},
	}))
	ok(t)(SaveInstructions(InstructionsChange{Texts: map[string]*string{"second": &two}, On: map[string]bool{"second": true},
		SetAgents: map[string][]string{"second": {"claude", "codex"}}}))
	own := filepath.Join(h, ".claude", "CLAUDE.md")
	was := read(t, own)
	if !strings.Contains(was, one+"\n\n"+two+"\n\n"+extra) {
		t.Fatalf("the file: %q", was)
	}
	write(t, own, strings.NewReplacer("Last of one.", "Last of one.\nMore of one.", "Two.", "Two, changed.").Replace(was))
	ok(t)(SaveInstructions(InstructionsChange{Take: []string{"claude"}}))
	if got := readText(setPath(defaultSet)); got != one+"\nMore of one." {
		t.Errorf("the first set: %q", got)
	}
	if got := readText(setPath("second")); got != "Two, changed.\nLast of two." {
		t.Errorf("the second set: %q", got)
	}
	was = read(t, own)
	write(t, own, strings.NewReplacer("One.", "One, lost.", extra, "Changed.").Replace(was))
	if _, err := SaveInstructions(InstructionsChange{Take: []string{"claude"}}); err == nil {
		t.Error("an edit of the agent's own text was taken for a shared one")
	}
	if got := readText(setPath(defaultSet)); got != one+"\nMore of one." {
		t.Errorf("half of it was taken: %q", got)
	}
}

// A text changed in the library since the agent's file was written isn't
// written over with the agent's older one.
func TestTakeNotOverANewerText(t *testing.T) {
	claude, _ := editSet(t, "- one")
	own := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(claude))), "CLAUDE.md")
	write(t, own, strings.Replace(read(t, own), "first.", "first.\nThen the tests.", 1))
	newer := "Read [lessons](LESSONS.md) last."
	write(t, setPath(defaultSet), newer+"\n")
	if _, err := SaveInstructions(InstructionsChange{Take: []string{"claude"}}); err == nil || !strings.Contains(err.Error(), "changed since") {
		t.Errorf("both changed: %v", err)
	}
	if got := readText(setPath(defaultSet)); got != newer {
		t.Errorf("the library's text: %q", got)
	}
}

// Writing the library's text again covers the sub-rules' files too, each
// kept aside first.
func TestRewriteCoversSubRules(t *testing.T) {
	claude, _ := editSet(t, "- one")
	dropRecords(t, "claude")
	write(t, claude, "- mine\n")
	if _, err := Sync(); err != nil {
		t.Fatal(err)
	}
	res := ok(t)(SaveInstructions(InstructionsChange{Rewrite: []string{"claude"}}))
	if got := read(t, claude); got != "- one\n" {
		t.Errorf("the agent's file: %q", got)
	}
	kept := false
	filepath.WalkDir(res.Backup, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && read(t, p) == "- mine\n" {
			kept = true
		}
		return nil
	})
	if res.Backup == "" || !kept {
		t.Errorf("the user's text isn't kept in %q", res.Backup)
	}
}

func TestLineEdits(t *testing.T) {
	split := func(s string) []string { return strings.Split(s, "") }
	for _, c := range [][2]string{{"", "a"}, {"abc", "abc"}, {"abc", "axc"}, {"abc", "abcd"}, {"abc", "zabc"}, {"abcdef", "bcxxf"}, {"aabb", "abab"}, {"abc", "xyz"}} {
		e := lineEdits(split(c[0]), split(c[1]))
		if got := strings.Join(withEdits(split(c[0]), e), ""); got != c[1] {
			t.Errorf("%s to %s: %s by %+v", c[0], c[1], got, e)
		}
	}
	for _, c := range []struct{ base, a, b, want string }{
		{"abc", "xabc", "abcy", "xabcy"},
		{"abc", "abcx", "abcy", "abcxy"},
		{"abc", "abcx", "abcx", "abcx"},
		{"abc", "abcx", "abcxy", "abcxy"},
		{"abc", "abcxy", "abcx", "abcxy"},
		{"abc", "axc", "axc", "axc"},
		{"abc", "axc", "ayc", ""},
		{"abcd", "axcd", "abyd", ""},
		{"abcd", "acd", "abcxd", "acxd"},
		{"abcd", "ad", "abxcd", ""},
		{"abcd", "abxcd", "ad", ""},
	} {
		got := ""
		if e, ok := mergeEdits(lineEdits(split(c.base), split(c.a)), lineEdits(split(c.base), split(c.b))); ok {
			got = strings.Join(withEdits(split(c.base), e), "")
		}
		if got != c.want {
			t.Errorf("%s with %s and %s: %q, want %q", c.base, c.a, c.b, got, c.want)
		}
	}
}

// A key of the management API takes nothing into a set whose text is a file
// of the user's own; in magpie itself the user may.
func TestTakeFromTheAPIIntoAUsersFile(t *testing.T) {
	h := sandbox(t)
	f := filepath.Join(h, "team.md")
	write(t, f, "Main.\n")
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"claude"}, Create: &InstrSet{ID: "team", Name: "Team", File: f}, Activate: "team"}))
	own := filepath.Join(h, ".claude", "CLAUDE.md")
	write(t, own, strings.Replace(read(t, own), "Main.", "Main.\nMore.", 1))
	if _, err := SaveInstructionsAPI(InstructionsChange{Take: []string{"claude"}}); err == nil {
		t.Error("taken for a key")
	}
	if got := read(t, f); got != "Main.\n" {
		t.Fatalf("the user's file: %q", got)
	}
	ok(t)(SaveInstructions(InstructionsChange{Take: []string{"claude"}}))
	if got := strings.TrimSpace(read(t, f)); got != "Main.\nMore." {
		t.Errorf("the user's file, taken by the user: %q", got)
	}
}

// Asked for, a locked sub-rule and, for a key, one in a file of the user's
// are refused all the same.
func TestTakeRefusesALockedOrLinkedSubRule(t *testing.T) {
	claude, _ := editSet(t, "- one")
	ok(t)(SaveInstructions(InstructionsChange{SubLock: &SubLockChange{Set: defaultSet, Name: "LESSONS.md", Locked: true}}))
	write(t, claude, "- one\n- two\n")
	take := InstructionsChange{Take: []string{"claude"}}
	if _, err := SaveInstructions(take); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Errorf("a locked sub-rule: %v", err)
	}
	if got := inLibrary(t, "LESSONS.md"); got != "- one" {
		t.Errorf("a locked sub-rule was changed: %q", got)
	}
	ok(t)(SaveInstructions(InstructionsChange{SubLock: &SubLockChange{Set: defaultSet, Name: "LESSONS.md"}}))
	if got := inLibrary(t, "LESSONS.md"); got != "- one\n- two" {
		t.Errorf("unlocked, the lesson isn't taken: %q", got)
	}

	if err := os.Link(subPath(defaultSet, "LESSONS.md"), filepath.Join(t.TempDir(), "mine.md")); err != nil {
		t.Skip("no hard links here:", err)
	}
	write(t, claude, "- one\n- two\n- three\n")
	if _, err := SaveInstructionsAPI(take); !errors.Is(err, errManaged) {
		t.Errorf("a file of the user's, for a key: %v", err)
	}
	if got := inLibrary(t, "LESSONS.md"); got != "- one\n- two" {
		t.Errorf("a file of the user's was changed for a key: %q", got)
	}
}

// What the library said before an agent's edits went in is with the
// backups, taken by a sync or asked for.
func TestTakenTextIsBackedUp(t *testing.T) {
	claude, _ := editSet(t, "- one")
	kept := func(text string) bool {
		t.Helper()
		files, err := filepath.Glob(filepath.Join(BackupDir(), "*", "library", "LESSONS.md"))
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(files, func(f string) bool { return strings.TrimSpace(readText(f)) == text })
	}
	write(t, claude, "- one\n- two\n")
	ok(t)(Sync())
	if inLibrary(t, "LESSONS.md") != "- one\n- two" || !kept("- one") {
		t.Error("taken by a sync, with no backup of the text before")
	}
	dropRecords(t, "claude")
	write(t, claude, "- one\n- two\n- three\n")
	ok(t)(SaveInstructions(InstructionsChange{Take: []string{"claude"}}))
	if inLibrary(t, "LESSONS.md") != "- one\n- two\n- three" || !kept("- one\n- two") {
		t.Error("taken when asked, with no backup of the text before")
	}
}
