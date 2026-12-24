package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// apiSet is the set id as the management API lists it.
func apiSet(t *testing.T, id string) (SetView, *InstructionsView) {
	t.Helper()
	v, err := ReadInstructionsAPI()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.Sets {
		if s.ID == id {
			return s, v
		}
	}
	t.Fatalf("no set %q in %+v", id, v.Sets)
	return SetView{}, nil
}

// A set kept in a file of the user's is managed in magpie only: whether it
// was linked there as a set or its place in the library's folder is a link,
// the management API lists it by name, without its text, and refuses a
// change of it; the page, the CLI and the sync have it as before.
func TestLinkedSetsAreManagedInMagpieOnly(t *testing.T) {
	const text = "Kept in dotfiles."
	sp := func(s string) *string { return &s }
	for _, c := range []struct {
		name  string
		shape func(t *testing.T, dotfiles string) string // the file the text is in
		sub   bool                                       // the text is a sub-rule's
	}{
		{"linked as a set", func(t *testing.T, d string) string {
			f := filepath.Join(d, "team.md")
			write(t, f, text+"\n")
			ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "team", Name: "Team", File: f}}))
			return f
		}, false},
		{"its text is a link", func(t *testing.T, d string) string {
			f := filepath.Join(d, "team.md")
			write(t, f, text+"\n")
			ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "team", Name: "Team"}}))
			linkIn(t, f, setPath("team"))
			return f
		}, false},
		{"its text is a hard link", func(t *testing.T, d string) string {
			f := filepath.Join(d, "team.md")
			write(t, f, text+"\n")
			ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "team", Name: "Team"}}))
			if err := os.MkdirAll(filepath.Dir(setPath("team")), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(f, setPath("team")); err != nil {
				t.Skip("no hard links here:", err)
			}
			return f
		}, false},
		{"the sets' folder is a link", func(t *testing.T, d string) string {
			f := filepath.Join(d, "sets", "team.md")
			write(t, f, text+"\n")
			if _, err := os.Lstat(filepath.Dir(setPath("team"))); err == nil {
				t.Fatal("the sets' folder is there already, so it can't be a link")
			}
			linkIn(t, filepath.Join(d, "sets"), filepath.Dir(setPath("team")))
			ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "team", Name: "Team"}}))
			return f
		}, false},
		{"a sub-rule is a link", func(t *testing.T, d string) string {
			f := filepath.Join(d, "style.md")
			write(t, f, text+"\n")
			ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "team", Name: "Team"}, Texts: map[string]*string{"team": sp("Main.")}}))
			ok(t)(SaveInstructions(InstructionsChange{SubAdd: &SubChange{Set: "team", Name: "style.md", Text: "x"}}))
			if err := os.Remove(subPath("team", "style.md")); err != nil {
				t.Fatal(err)
			}
			linkIn(t, f, subPath("team", "style.md"))
			return f
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := sandbox(t)
			own := "Plain."
			// the default set: its text isn't in the sets' folder, so that one
			// isn't there yet and can be a link
			ok(t)(SaveInstructions(InstructionsChange{Shared: &own, Agents: []string{"codex"}}))
			f := c.shape(t, filepath.Join(h, "dotfiles"))

			s, v := apiSet(t, "team")
			if s.Name != "Team" || !s.Managed || s.Text != "" || s.File != "" || len(s.Subs) > 0 || len(s.Issues) > 0 {
				t.Errorf("listed as %+v", s)
			}
			if p, _ := apiSet(t, defaultSet); p.Text != own || p.Managed || v.Shared != own {
				t.Errorf("the library's own set: %+v, shared %q", p, v.Shared)
			}

			for what, ch := range map[string]InstructionsChange{
				"text":        {Texts: map[string]*string{"team": sp("New.")}},
				"emptied":     {Texts: map[string]*string{"team": sp("")}},
				"renamed":     {Rename: &InstrSet{ID: "team", Name: "Other"}},
				"removed":     {Remove: "team"},
				"switched on": {On: map[string]bool{"team": true}},
				"on alone":    {Activate: "team"},
				"its agents":  {SetAgents: map[string][]string{"team": {"codex"}}},
				"joined":      {Join: map[string]string{"codex": "team"}},
				"sub text":    {SubTexts: map[string]map[string]*string{"team": {"style.md": sp("New.")}}},
				"sub added":   {SubAdd: &SubChange{Set: "team", Name: "more.md", Text: "New."}},
				"sub moved":   {SubMove: &SubChange{Set: "team", Name: "style.md", To: "other.md"}},
				"sub removed": {SubRemove: &SubChange{Set: "team", Name: "style.md"}},
				"sub locked":  {SubLock: &SubLockChange{Set: "team", Name: "style.md", Locked: true}},
				"sub order":   {SubOrder: &SubOrderChange{Set: "team", Order: []string{"style.md"}}},
				"with others": {Texts: map[string]*string{defaultSet: sp("Half done."), "team": sp("New.")}},
			} {
				_, err := SaveInstructionsAPI(ch)
				if err == nil || !strings.Contains(err.Error(), "managed in magpie") || strings.Contains(err.Error(), "dotfiles") {
					t.Errorf("%s: %v", what, err)
				}
			}
			// a sub-rule new to the library's own set is the library's too,
			// but in a sets' folder of the user's
			_, err := SaveInstructionsAPI(InstructionsChange{SubAdd: &SubChange{Set: defaultSet, Name: "more.md", Text: "New."}})
			if c.name != "the sets' folder is a link" {
				if err != nil {
					t.Errorf("a sub-rule beside it: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "managed in magpie") {
				t.Errorf("a sub-rule in the user's folder: %v", err)
			}
			if got := read(t, f); got != text+"\n" {
				t.Errorf("the user's file: %q", got)
			}
			if p, _ := apiSet(t, defaultSet); p.Text != own {
				t.Errorf("a refused save wrote the set beside it: %q", p.Text)
			}
			// what it is already is no change
			ok(t)(SaveInstructionsAPI(InstructionsChange{On: map[string]bool{"team": false}}))

			// the page's own: with its text, and saved into the file
			page := func() SetView {
				t.Helper()
				v, err := ReadInstructions()
				if err != nil {
					t.Fatal(err)
				}
				for _, s := range v.Sets {
					if s.ID == "team" {
						return s
					}
				}
				t.Fatal("the page has no such set")
				return SetView{}
			}
			ch := InstructionsChange{Texts: map[string]*string{"team": sp("New.")}}
			had := func(s SetView) string { return s.Text }
			if c.sub {
				ch = InstructionsChange{SubTexts: map[string]map[string]*string{"team": {"style.md": sp("New.")}}}
				had = func(s SetView) string { return s.Subs[0].Text }
			}
			if s := page(); s.Managed || had(s) != text {
				t.Errorf("the page's: %+v", s)
			}
			if c.name == "its text is a hard link" {
				return // a file written anew is no longer the other's
			}
			ok(t)(SaveInstructions(ch))
			if got := read(t, f); got != "New.\n" {
				t.Errorf("saved by the page: %q", got)
			}
		})
	}
}

// The one text of the instructions (shared) is the first set on's: with
// that one kept in a file of the user's, the management API neither tells
// nor takes it, and what an agent gets besides is held the same.
func TestLinkedTextsAreManagedInMagpieOnly(t *testing.T) {
	h := sandbox(t)
	f, x := filepath.Join(h, "dotfiles", "instructions.md"), filepath.Join(h, "dotfiles", "codex.md")
	write(t, f, "Kept in dotfiles.\n")
	write(t, x, "For Codex, in dotfiles.\n")
	linkIn(t, f, setPath(defaultSet))
	linkIn(t, x, extraPath("codex"))
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"codex"}, On: map[string]bool{defaultSet: true}}))

	s, v := apiSet(t, defaultSet)
	if !s.Managed || !s.On || s.Text != "" || v.Shared != "" {
		t.Errorf("listed as %+v, shared %q", s, v.Shared)
	}
	for _, a := range v.Agents {
		if a.Extra != "" {
			t.Errorf("%s's besides: %q", a.Agent, a.Extra)
		}
	}
	text := "New."
	for what, c := range map[string]InstructionsChange{
		"shared":           {Shared: &text},
		"what Codex gets":  {Extra: map[string]*string{"codex": &text}},
		"another on alone": {Create: &InstrSet{ID: "plain", Name: "Plain"}, Activate: "plain"},
		"Codex to another": {Create: &InstrSet{ID: "plain", Name: "Plain"}, Join: map[string]string{"codex": "plain"}},
		"linked to a file": {Create: &InstrSet{ID: "plain", Name: "Plain", File: filepath.Join(h, "dotfiles", "other.md")}},
	} {
		if _, err := SaveInstructionsAPI(c); err == nil || !strings.Contains(err.Error(), "in magpie") {
			t.Errorf("%s: %v", what, err)
		}
	}
	if a, b := read(t, f), read(t, x); a != "Kept in dotfiles.\n" || b != "For Codex, in dotfiles.\n" {
		t.Errorf("the user's files: %q, %q", a, b)
	}
	if pv, err := ReadInstructions(); err != nil || pv.Shared != "Kept in dotfiles." || len(pv.Sets) != 1 || pv.Sets[0].Managed {
		t.Errorf("the page's: %+v %v", pv, err)
	}

	// emptied by the user, it is on with nothing to give: a set with text
	// is switched on beside it, and it stays as it is
	write(t, f, "")
	ok(t)(SaveInstructionsAPI(InstructionsChange{Create: &InstrSet{ID: "plain", Name: "Plain"}, Texts: map[string]*string{"plain": &text}}))
	if s, _ := apiSet(t, defaultSet); !s.On {
		t.Errorf("switched off: %+v", s)
	}
	if s, _ := apiSet(t, "plain"); !s.On || s.Text != text {
		t.Errorf("the new set: %+v", s)
	}
}

// A library folder that is a link as a whole is the library's all the
// same: its sets are the management API's to change.
func TestLinkedLibraryFolderIsTheLibrarys(t *testing.T) {
	h := sandbox(t)
	d := filepath.Join(h, "dotfiles", "library")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	linkIn(t, d, Dir())
	text := "Plain."
	ok(t)(SaveInstructionsAPI(InstructionsChange{Shared: &text}))
	ok(t)(SaveInstructionsAPI(InstructionsChange{Create: &InstrSet{ID: "team", Name: "Team"}, Texts: map[string]*string{"team": &text}}))
	ok(t)(SaveInstructionsAPI(InstructionsChange{SubAdd: &SubChange{Set: "team", Name: "style.md", Text: "Style."}}))
	if s, v := apiSet(t, "team"); s.Managed || s.Text != text || len(s.Subs) != 1 || v.Shared != text {
		t.Errorf("listed as %+v, shared %q", s, v.Shared)
	}
	if got := read(t, filepath.Join(d, "instructions.md")); got != text+"\n" {
		t.Errorf("written: %q", got)
	}
}
