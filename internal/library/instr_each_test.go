package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// agentFiles is every agent's instructions file as it is now, by path.
func agentFiles(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, tg := range Targets() {
		if tg.Instructions != "" {
			out[tg.Instructions] = read(t, tg.Instructions)
		}
	}
	return out
}

func mpart(text string) string { return blockBegin + "\n" + text + "\n" + blockEnd + "\n" }

// A library from before each set had a switch of its own (FremontDango on
// Discord) reads as it did: the set its agents got is the one on, for every
// agent switched on, and a write of the page leaves every agent's file as
// that magpie wrote it, byte for byte.
func TestInstrSetsFromBeforeReadTheSame(t *testing.T) {
	for _, c := range []struct {
		name, lib string
		on        []string
		claude    string // CLAUDE.md as the magpie before wrote it
		codex     string // AGENTS.md
	}{
		{
			name:   "the default set",
			lib:    `{"instructions":{"agents":["claude","codex"]}}`,
			on:     []string{"default"},
			claude: "# Mine\n\n" + mpart("Use tabs."),
			codex:  mpart("Use tabs.\n\nAnswer in French."),
		},
		{
			name:   "another set on",
			lib:    `{"instructions":{"agents":["claude","codex"],"sets":[{"id":"work","name":"Work"},{"id":"home","name":"Home"}],"active":"work"}}`,
			on:     []string{"work"},
			claude: "# Mine\n\n" + mpart("Company rules."),
			codex:  mpart("Company rules.\n\nAnswer in French."),
		},
		{
			name:   "the default set renamed, and on",
			lib:    `{"instructions":{"agents":["claude","codex"],"sets":[{"id":"default","name":"Mine"},{"id":"work","name":"Work"}]}}`,
			on:     []string{"default"},
			claude: "# Mine\n\n" + mpart("Use tabs."),
			codex:  mpart("Use tabs.\n\nAnswer in French."),
		},
		{
			name:   "a set on that is gone",
			lib:    `{"instructions":{"agents":["claude","codex"],"sets":[{"id":"work","name":"Work"}],"active":"gone"}}`,
			on:     []string{"default"},
			claude: "# Mine\n\n" + mpart("Use tabs."),
			codex:  mpart("Use tabs.\n\nAnswer in French."),
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := sandbox(t)
			write(t, path(), c.lib)
			write(t, setPath("default"), "Use tabs.\n")
			write(t, setPath("work"), "Company rules.\n")
			write(t, setPath("home"), "Home rules.\n")
			write(t, extraPath("codex"), "Answer in French.\n")
			md, ag := filepath.Join(h, ".claude/CLAUDE.md"), filepath.Join(h, ".codex/AGENTS.md")
			write(t, md, c.claude)
			write(t, ag, c.codex)
			before := agentFiles(t)

			ok(t)(SaveInstructions(InstructionsChange{}))
			if after := agentFiles(t); !mapsEqual(before, after) {
				for p, s := range after {
					if before[p] != s {
						t.Errorf("%s:\nwas %q\nnow %q", p, before[p], s)
					}
				}
			}
			if s := read(t, md); s != c.claude {
				t.Errorf("CLAUDE.md %q", s)
			}
			iv, err := ReadInstructions()
			if err != nil {
				t.Fatal(err)
			}
			var on []string
			for _, s := range iv.Sets {
				if s.On {
					on = append(on, s.ID)
				}
				if len(s.Agents) > 0 {
					t.Errorf("%s is for %v, not every agent", s.ID, s.Agents)
				}
			}
			if !slices.Equal(on, c.on) {
				t.Errorf("on: %v, want %v", on, c.on)
			}
			// written with the switches, and the set on still named for a
			// magpie from before
			var saved struct {
				Instructions Instructions `json:"instructions"`
			}
			if err := json.Unmarshal([]byte(read(t, path())), &saved); err != nil {
				t.Fatal(err)
			}
			want := c.on[0]
			if want == "default" {
				want = ""
			}
			if !saved.Instructions.Each || saved.Instructions.Active != want {
				t.Errorf("library.json: %+v", saved.Instructions)
			}
		})
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// Several sets on at once, each for every agent or for some: an agent gets
// the sets on for it, in the list's order, its own additions after them.
func TestInstrSetsEachOnWithItsAgents(t *testing.T) {
	h := sandbox(t)
	md, ag := filepath.Join(h, ".claude/CLAUDE.md"), filepath.Join(h, ".codex/AGENTS.md")
	write(t, md, "# Mine\n")
	tabs, work, style := "Use tabs.", "Company rules.", "Short answers."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &tabs, Agents: []string{"claude", "codex"}}))
	extra := "Answer in French."
	ok(t)(SaveInstructions(InstructionsChange{Extra: map[string]*string{"codex": &extra}}))
	// made in this order, the list's: work before style, though s < w
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "work", Name: "Work"}, Texts: map[string]*string{"work": &work}}))
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "style", Name: "Style"}, Texts: map[string]*string{"style": &style}}))
	if s := read(t, ag); s != mpart("Use tabs.\n\nAnswer in French.") {
		t.Errorf("a set made while another with text is on was written:\n%q", s)
	}

	// switched on beside Default, which they read, work and style are for
	// none until given agents
	ok(t)(SaveInstructions(InstructionsChange{On: map[string]bool{"work": true, "style": true}}))
	if s := read(t, ag); s != mpart("Use tabs.\n\nAnswer in French.") {
		t.Errorf("sets switched on beside Default were written:\n%q", s)
	}
	ok(t)(SaveInstructions(InstructionsChange{SetAgents: map[string][]string{"work": {"codex"}, "style": {"claude", "codex"}}}))
	if s := read(t, md); s != "# Mine\n\n"+mpart("Use tabs.\n\nShort answers.") {
		t.Errorf("CLAUDE.md:\n%q", s)
	}
	if s := read(t, ag); s != mpart("Use tabs.\n\nCompany rules.\n\nShort answers.\n\nAnswer in French.") {
		t.Errorf("AGENTS.md:\n%q", s)
	}
	iv, _ := ReadInstructions()
	if len(iv.Sets) != 3 || !iv.Sets[0].On || !iv.Sets[1].On || !slices.Equal(iv.Sets[1].Agents, []string{"codex"}) || !iv.Sets[2].Picked || !slices.Equal(iv.Sets[2].Agents, []string{"claude", "codex"}) || iv.Shared != tabs {
		t.Errorf("view: %+v", iv.Sets)
	}

	// the default set off: Claude Code's part is the one set left for it
	ok(t)(SaveInstructions(InstructionsChange{On: map[string]bool{"default": false}}))
	if s := read(t, md); s != "# Mine\n\n"+mpart("Short answers.") {
		t.Errorf("default off, CLAUDE.md:\n%q", s)
	}
	// style for Claude Code alone, work for both: beside style, both is
	// the two picked, not every one, so an agent switched on later is
	// asked which it reads
	ok(t)(SaveInstructions(InstructionsChange{SetAgents: map[string][]string{"style": {"claude"}, "work": {"codex", "claude"}}}))
	if s := read(t, ag); s != mpart("Company rules.\n\nAnswer in French.") {
		t.Errorf("AGENTS.md:\n%q", s)
	}
	if s := read(t, md); s != "# Mine\n\n"+mpart("Company rules.\n\nShort answers.") {
		t.Errorf("CLAUDE.md:\n%q", s)
	}
	l := mustLoad(t)
	if s := l.instrSet("work"); !s.Picked || !slices.Equal(s.Agents, []string{"claude", "codex"}) {
		t.Errorf("work, for both beside style: %+v", s)
	}
	// a set on can be removed: its text goes from the agents
	ok(t)(SaveInstructions(InstructionsChange{Remove: "style"}))
	if s := read(t, md); s != "# Mine\n\n"+mpart("Company rules.") {
		t.Errorf("style removed, CLAUDE.md:\n%q", s)
	}
	// every set off: the page's write takes magpie's part out, the
	// user's own stays
	ok(t)(SaveInstructions(InstructionsChange{On: map[string]bool{"work": false}}))
	if s := read(t, md); s != "# Mine\n" {
		t.Errorf("every set off, CLAUDE.md:\n%q", s)
	}
	if s := read(t, ag); s != mpart("Answer in French.") {
		t.Errorf("every set off, AGENTS.md:\n%q", s)
	}
	if _, err := SaveInstructions(InstructionsChange{On: map[string]bool{"nope": true}}); err == nil {
		t.Error("a set that isn't there switched on")
	}
	if _, err := SaveInstructions(InstructionsChange{SetAgents: map[string][]string{"work": {"../x"}}}); err == nil {
		t.Error("a set given an agent that is no agent's id")
	}
}

// An automatic write never takes the parts out of a library whose sets on
// all read empty (#5709), with two sets on as with one.
func TestInstrSetsLostWithSeveralOn(t *testing.T) {
	h := sandbox(t)
	md := filepath.Join(h, ".claude/CLAUDE.md")
	tabs, work := "Use tabs.", "Company rules."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &tabs, Agents: []string{"claude"}}))
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "work", Name: "Work"}, Texts: map[string]*string{"work": &work}, On: map[string]bool{"work": true}, SetAgents: map[string][]string{"work": {"claude"}}}))
	was := read(t, md)
	if was != mpart("Use tabs.\n\nCompany rules.") {
		t.Fatalf("CLAUDE.md %q", was)
	}
	os.Remove(setPath("default"))
	os.Remove(setPath("work"))
	if _, err := Sync(); err != nil {
		t.Fatal(err)
	}
	if s := read(t, md); s != was {
		t.Errorf("an apply with every set on empty took the part out:\n%q", s)
	}
}

// A bundle from a magpie before the switches keeps its meaning: its Active
// set alone is on. One from now carries each set's switch and agents.
func TestInstrSetsCarried(t *testing.T) {
	h := sandbox(t)
	ok(t)(Put(&Bundle{
		Instructions: Instructions{Agents: []string{"claude", "codex"}, Sets: []InstrSet{{ID: "work", Name: "Work"}}, Active: "work"},
		Texts:        map[string]string{"default": "Use tabs.", "work": "Company rules."},
		MCP:          []*Server{}, Skills: []*CarriedSkill{},
	}))
	if s := read(t, filepath.Join(h, ".claude/CLAUDE.md")); s != mpart("Company rules.") {
		t.Errorf("an older bundle, CLAUDE.md:\n%q", s)
	}
	ok(t)(SaveInstructions(InstructionsChange{On: map[string]bool{"default": true}, SetAgents: map[string][]string{"work": {"codex"}, "default": {"claude", "codex"}}}))
	b, err := Collect()
	if err != nil {
		t.Fatal(err)
	}
	j, _ := json.Marshal(b)
	var in Bundle
	if err := json.Unmarshal(j, &in); err != nil {
		t.Fatal(err)
	}
	if !in.Instructions.Each || in.Instructions.Active != "" {
		t.Errorf("bundle: %+v", in.Instructions)
	}

	h2 := sandbox(t)
	ok(t)(Put(&in))
	if s := read(t, filepath.Join(h2, ".claude/CLAUDE.md")); s != mpart("Use tabs.") {
		t.Errorf("carried, CLAUDE.md:\n%q", s)
	}
	if s := read(t, filepath.Join(h2, ".codex/AGENTS.md")); s != mpart("Use tabs.\n\nCompany rules.") {
		t.Errorf("carried, AGENTS.md:\n%q", s)
	}
	back, _ := Collect()
	if mustJSON(t, back) != mustJSON(t, b) {
		t.Errorf("carried back differs:\n%s\n%s", mustJSON(t, back), mustJSON(t, b))
	}
}

// A profile keeps which sets are on and for whom, and puts them back; one
// taken before the switches puts its one set back on alone.
func TestInstrSetsInASetup(t *testing.T) {
	h := sandbox(t)
	ag := filepath.Join(h, ".codex/AGENTS.md")
	tabs, work := "Use tabs.", "Company rules."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &tabs, Agents: []string{"claude", "codex"}}))
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "work", Name: "Work"}, Texts: map[string]*string{"work": &work},
		On: map[string]bool{"work": true}, SetAgents: map[string][]string{"work": {"codex"}}}))
	snap, err := Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !Holds(snap) {
		t.Fatal("a library doesn't hold its own snapshot")
	}
	ok(t)(SaveInstructions(InstructionsChange{Activate: "default"}))
	if Holds(snap) {
		t.Error("work switched off, and the snapshot holds")
	}
	// switched off and on, a set is for the agents it was for
	ok(t)(SaveInstructions(InstructionsChange{On: map[string]bool{"work": true}}))
	if !Holds(snap) {
		t.Error("work on again, for Codex, and the snapshot doesn't hold")
	}
	ok(t)(SaveInstructions(InstructionsChange{SetAgents: map[string][]string{"work": {"claude"}}}))
	if Holds(snap) {
		t.Error("work for Claude Code, and the snapshot holds")
	}
	ok(t)(Restore(snap))
	if !Holds(snap) {
		t.Error("restored, and the snapshot doesn't hold")
	}
	if s := read(t, ag); s != mpart("Use tabs.\n\nCompany rules.") {
		t.Errorf("restored, AGENTS.md:\n%q", s)
	}
	if s := read(t, filepath.Join(h, ".claude/CLAUDE.md")); s != mpart("Use tabs.") {
		t.Errorf("restored, CLAUDE.md:\n%q", s)
	}

	// a profile from before: work, on alone
	old := &Setup{Instructions: SetupInstructions{Set: "work", Shared: work, Agents: []string{"codex"}}, MCP: map[string][]string{}, Skills: map[string][]string{}}
	ok(t)(Restore(old))
	if s := read(t, ag); s != mpart("Company rules.") {
		t.Errorf("an older profile, AGENTS.md:\n%q", s)
	}
	if !Holds(old) {
		t.Error("an older profile restored doesn't hold")
	}
}

// Linked to files of the user's, two sets on are both watched: an edit to
// either is written into the agents. B, switched on beside A, which Codex
// reads, is for none until given Codex.
func TestInstrSetsLinkedBothWatched(t *testing.T) {
	h := sandbox(t)
	ag := filepath.Join(h, ".codex/AGENTS.md")
	a, b := filepath.Join(h, "notes/a.md"), filepath.Join(h, "notes/b.md")
	write(t, a, "Rule A.\n")
	write(t, b, "Rule B.\n")
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"codex"}, Create: &InstrSet{ID: "a", Name: "A", File: a}}))
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "b", Name: "B", File: b}, On: map[string]bool{"a": true, "b": true}, SetAgents: map[string][]string{"b": {"codex"}}}))
	if s := read(t, ag); s != mpart("Rule A.\n\nRule B.") {
		t.Fatalf("AGENTS.md %q", s)
	}
	SyncLinked() // the first look notes them
	// a size of its own: no wait on the clock
	write(t, b, "Rule B, edited.\n")
	if res, err := SyncLinked(); err != nil || res == nil {
		t.Fatalf("the second set's file changed and nothing was written: %v %v", res, err)
	}
	if s := read(t, ag); s != mpart("Rule A.\n\nRule B, edited.") {
		t.Errorf("AGENTS.md %q", s)
	}
}
