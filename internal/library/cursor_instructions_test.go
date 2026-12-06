package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// WaiooT on X: Library › Instructions couldn't be switched on for Cursor,
// which was said to keep no user-wide instructions file. Cursor keeps the
// user's own rules in its settings, but its agent reads every
// always-applied .mdc in ~/.cursor/rules for a project in the home folder:
// magpie's part goes into a rule file of its own there, under the front
// matter that makes Cursor read it, and the user's rules beside it stay
// as they are.
func TestCursorInstructionsGoToItsRules(t *testing.T) {
	h := sandbox(t)
	rules := filepath.Join(h, ".cursor", "rules")
	mine := filepath.Join(rules, "mine.mdc")
	write(t, mine, "---\nalwaysApply: true\n---\nMy own rule.\n")
	c := targetByID("cursor")
	if c == nil {
		t.Fatalf("no cursor target: %v", ids(Targets()))
	}
	p := filepath.Join(rules, "magpie.mdc")
	if c.Instructions != p {
		t.Fatalf("Cursor's instructions file is %q, want %q", c.Instructions, p)
	}
	text := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &text, Agents: []string{"cursor"}}))
	got := read(t, p)
	if !strings.HasPrefix(got, cursorFront) {
		t.Errorf("magpie.mdc doesn't open with the front matter Cursor reads it by:\n%s", got)
	}
	if !strings.Contains(got, blockBegin+"\nUse tabs.") || !strings.Contains(got, blockEnd) {
		t.Errorf("magpie.mdc lacks magpie's part:\n%s", got)
	}
	if read(t, mine) != "---\nalwaysApply: true\n---\nMy own rule.\n" {
		t.Errorf("the user's own rule was changed: %q", read(t, mine))
	}
	v, err := ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(v.Agents, func(a AgentInstructions) bool { return a.Agent == "cursor" })
	if i < 0 {
		t.Fatalf("Cursor isn't listed: %+v", v.Agents)
	}
	if a := v.Agents[i]; !a.On || a.Own != 0 || a.Edited {
		t.Errorf("Cursor's row: on %v, own %d, edited %v; the front matter is no line of the user's", a.On, a.Own, a.Edited)
	}

	// switched off, the file goes, and the user's rule stays
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{}}))
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("magpie.mdc is still there after Cursor was switched off: %v %q", err, read(t, p))
	}
	if _, err := os.Stat(mine); err != nil {
		t.Errorf("the user's own rule went: %v", err)
	}
}

// Front matter the user changed in magpie's rule file (globs added,
// alwaysApply off), and lines of their own after magpie's part, stay
// through a change of the shared text.
func TestCursorRuleKeepsTheUsersFront(t *testing.T) {
	h := sandbox(t)
	p := filepath.Join(h, ".cursor", "rules", "magpie.mdc")
	text := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &text, Agents: []string{"cursor"}}))
	front := "---\ndescription: mine\nglobs: src/**\nalwaysApply: false\n---\n"
	_, body := cutFront(read(t, p))
	write(t, p, front+body+"\nAlso mine.\n")
	text = "Use spaces."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &text}))
	got := read(t, p)
	if !strings.HasPrefix(got, front) || strings.Count(got, "---\n") != 2 {
		t.Errorf("the user's front matter wasn't kept as it was:\n%s", got)
	}
	if !strings.Contains(got, "Use spaces.") || strings.Contains(got, "Use tabs.") || !strings.Contains(got, "Also mine.") {
		t.Errorf("magpie's part not replaced, or the user's line lost:\n%s", got)
	}
	v, err := ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range v.Agents {
		if a.Agent == "cursor" && a.Own != 1 {
			t.Errorf("Cursor's own lines: %d, want 1 (the front matter isn't one)", a.Own)
		}
	}
}

func TestCutFront(t *testing.T) {
	for _, tc := range []struct{ in, front, body string }{
		{"", "", ""},
		{"text\n", "", "text\n"},
		{"---\na: 1\n---\nbody\n", "---\na: 1\n---\n", "body\n"},
		{"---\r\na: 1\r\n---\r\nbody\r\n", "---\na: 1\n---\n", "body\n"},
		{"---\n---\nbody\n", "---\n---\n", "body\n"},
		{"---\na: 1\n---", "---\na: 1\n---\n", ""},
		// a rule ending in a Markdown rule is not front matter to its end
		{"---\na: 1\n---\nbody\n\n---", "---\na: 1\n---\n", "body\n\n---"},
		{"---\nnever closed\n", "", "---\nnever closed\n"},
	} {
		front, body := cutFront(tc.in)
		if front != tc.front || body != tc.body {
			t.Errorf("cutFront(%q) = %q, %q; want %q, %q", tc.in, front, body, tc.front, tc.body)
		}
	}
}
