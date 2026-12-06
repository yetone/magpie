package library

import (
	"path/filepath"
	"slices"
	"testing"
)

// A set switched on while the agents read another is for none of them
// until given some (CyberCaius on Discord: each set switched on went to
// every agent). With nothing read beside it, it is for every agent, as
// the first set always was.
func TestInstrSetOnBesideAnotherIsForNone(t *testing.T) {
	h := sandbox(t)
	md, ag := filepath.Join(h, ".claude/CLAUDE.md"), filepath.Join(h, ".codex/AGENTS.md")
	tabs, work := "Use tabs.", "Company rules."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &tabs, Agents: []string{"claude", "codex"}}))
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "work", Name: "Work"}, Texts: map[string]*string{"work": &work}}))
	ok(t)(SaveInstructions(InstructionsChange{On: map[string]bool{"work": true}}))
	if s := read(t, md); s != mpart("Use tabs.") {
		t.Errorf("a set switched on beside Default went to Claude Code:\n%q", s)
	}
	if s := read(t, ag); s != mpart("Use tabs.") {
		t.Errorf("a set switched on beside Default went to Codex:\n%q", s)
	}
	iv, _ := ReadInstructions()
	if w := iv.Sets[1]; !w.On || !w.Picked || len(w.Agents) != 0 {
		t.Errorf("work switched on: %+v", w)
	}

	// given to Codex, it is Codex's; given to both, it stays theirs
	// alone, so an agent switched on later is asked which it reads
	ok(t)(SaveInstructions(InstructionsChange{SetAgents: map[string][]string{"work": {"codex"}}}))
	if s := read(t, ag); s != mpart("Use tabs.\n\nCompany rules.") {
		t.Errorf("work given to Codex, AGENTS.md:\n%q", s)
	}
	ok(t)(SaveInstructions(InstructionsChange{SetAgents: map[string][]string{"work": {"claude", "codex"}}}))
	l := mustLoad(t)
	if w := l.instrSet("work"); !w.Picked || !slices.Equal(w.Agents, []string{"claude", "codex"}) {
		t.Errorf("work given to both beside Default: %+v", w)
	}
	// switched off and on, it is for the agents it was given to
	ok(t)(SaveInstructions(InstructionsChange{On: map[string]bool{"work": false}}))
	ok(t)(SaveInstructions(InstructionsChange{On: map[string]bool{"work": true}}))
	if w := mustLoad(t).instrSet("work"); !w.Picked || !slices.Equal(w.Agents, []string{"claude", "codex"}) {
		t.Errorf("work off and on again: %+v", w)
	}
	if s := read(t, md); s != mpart("Use tabs.\n\nCompany rules.") {
		t.Errorf("work for both, CLAUDE.md:\n%q", s)
	}

	// the one set on, every agent given it is every one, as before
	ok(t)(SaveInstructions(InstructionsChange{On: map[string]bool{"default": false}}))
	ok(t)(SaveInstructions(InstructionsChange{SetAgents: map[string][]string{"work": {"claude", "codex"}}}))
	if w := mustLoad(t).instrSet("work"); w.Picked || w.Agents != nil {
		t.Errorf("work alone, given to both: %+v", w)
	}
}

// Beside a set on that is empty, a set switched on is for every agent:
// nothing was read before it (Default's empty text).
func TestInstrSetOnBesideAnEmptyOneIsForEvery(t *testing.T) {
	h := sandbox(t)
	work := "Company rules."
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"claude", "codex"}, On: map[string]bool{"default": true}}))
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "work", Name: "Work"}}))
	ok(t)(SaveInstructions(InstructionsChange{On: map[string]bool{"work": true}, Texts: map[string]*string{"work": &work}}))
	if w := mustLoad(t).instrSet("work"); w.Picked || w.Agents != nil {
		t.Errorf("work beside an empty Default: %+v", w)
	}
	if s := read(t, filepath.Join(h, ".codex/AGENTS.md")); s != mpart("Company rules.") {
		t.Errorf("AGENTS.md:\n%q", s)
	}
}

// Two sets switched on together are judged by the sets on before them,
// not by each other: beside an empty Default, both are for every agent,
// "b" as well as "a", though "a" comes first.
func TestInstrSetsOnTogetherAreBothForEvery(t *testing.T) {
	h := sandbox(t)
	a, b := "Rule A.", "Rule B."
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"codex"}, Create: &InstrSet{ID: "a", Name: "A"}, Texts: map[string]*string{"a": &a}}))
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "b", Name: "B"}, Texts: map[string]*string{"b": &b}}))
	ok(t)(SaveInstructions(InstructionsChange{Activate: "default"}))
	ok(t)(SaveInstructions(InstructionsChange{On: map[string]bool{"a": true, "b": true}}))
	l := mustLoad(t)
	for _, id := range []string{"a", "b"} {
		if s := l.instrSet(id); !s.On || !s.forEvery() {
			t.Errorf("%s switched on with another beside an empty Default: %+v", id, s)
		}
	}
	if s := read(t, filepath.Join(h, ".codex/AGENTS.md")); s != mpart("Rule A.\n\nRule B.") {
		t.Errorf("AGENTS.md:\n%q", s)
	}
}

// An agent switched on reads the one set it joins, of those on; the sets
// it leaves stay what they were for the agents that read them.
func TestInstrJoinReadsTheOneSet(t *testing.T) {
	h := sandbox(t)
	md, ag := filepath.Join(h, ".claude/CLAUDE.md"), filepath.Join(h, ".codex/AGENTS.md")
	gm := targetByID("gemini").Instructions
	tabs, work := "Use tabs.", "Company rules."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &tabs, Agents: []string{"claude"}}))
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "work", Name: "Work"}, Texts: map[string]*string{"work": &work},
		On: map[string]bool{"work": true}, SetAgents: map[string][]string{"work": {"claude"}}}))
	if s := read(t, md); s != mpart("Use tabs.\n\nCompany rules.") {
		t.Fatalf("CLAUDE.md:\n%q", s)
	}

	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"claude", "codex"}, Join: map[string]string{"codex": "work"}}))
	if s := read(t, ag); s != mpart("Company rules.") {
		t.Errorf("Codex joined Work, AGENTS.md:\n%q", s)
	}
	if s := read(t, md); s != mpart("Use tabs.\n\nCompany rules.") {
		t.Errorf("Codex joined Work, CLAUDE.md:\n%q", s)
	}
	l := mustLoad(t)
	if d := l.instrSet("default"); !d.Picked || !slices.Equal(d.Agents, []string{"claude"}) {
		t.Errorf("Default, left by Codex: %+v", d)
	}
	if w := l.instrSet("work"); !w.Picked || !slices.Equal(w.Agents, []string{"claude", "codex"}) {
		t.Errorf("Work, joined by Codex: %+v", w)
	}

	// switched on with no set picked, it reads none of the picked sets
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"claude", "codex", "gemini"}}))
	if s := string(readOr(gm)); s != "" {
		t.Errorf("Gemini CLI switched on, given no set:\n%q", s)
	}
	ok(t)(SaveInstructions(InstructionsChange{Join: map[string]string{"gemini": "default"}}))
	if s := read(t, gm); s != mpart("Use tabs.") {
		t.Errorf("Gemini CLI joined Default:\n%q", s)
	}

	for name, c := range map[string]InstructionsChange{
		"a set that isn't there":   {Join: map[string]string{"codex": "gone"}},
		"an agent not switched on": {Join: map[string]string{"cursor": "work"}},
		"no agent's id":            {Agents: []string{"../x"}, Join: map[string]string{"../x": "work"}},
	} {
		if _, err := SaveInstructions(c); err == nil {
			t.Errorf("joined %s", name)
		}
	}
}

// An agent's own instructions can go into a new set of its own, named
// after it and given to it alone (CyberCaius on Discord), or into a set
// picked; either way it reads what it read before.
func TestInstrImportIntoANewSet(t *testing.T) {
	h := sandbox(t)
	md, ag := filepath.Join(h, ".claude/CLAUDE.md"), filepath.Join(h, ".codex/AGENTS.md")
	tabs := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &tabs, Agents: []string{"claude"}}))
	write(t, ag, "Codex rules.\n")
	ok(t)(ImportInstructionsInto("codex", "", "Codex"))
	if s := read(t, ag); s != mpart("Codex rules.") {
		t.Errorf("AGENTS.md:\n%q", s)
	}
	if s := read(t, md); s != mpart("Use tabs.") {
		t.Errorf("CLAUDE.md:\n%q", s)
	}
	l := mustLoad(t)
	i := slices.IndexFunc(l.sets(), func(s InstrSet) bool { return s.Name == "Codex" })
	if i < 0 {
		t.Fatalf("no set named Codex: %+v", l.sets())
	}
	x := l.sets()[i]
	if !x.On || !x.Picked || !slices.Equal(x.Agents, []string{"codex"}) || setText(l.textPath(x.ID)) != "Codex rules." {
		t.Errorf("the new set: %+v %q", x, setText(l.textPath(x.ID)))
	}
	if d := l.instrSet("default"); !d.Picked || !slices.Equal(d.Agents, []string{"claude"}) {
		t.Errorf("Default after Codex's own moved: %+v", d)
	}

	// switched on already, an agent's own goes into the set picked, and
	// it keeps the sets it read
	write(t, md, "Claude rules.\n\n"+mpart("Use tabs."))
	ok(t)(ImportInstructionsInto("claude", x.ID, ""))
	if s := read(t, md); s != mpart("Use tabs.\n\nCodex rules.\n\nClaude rules.") {
		t.Errorf("Claude Code's own into Codex's set, CLAUDE.md:\n%q", s)
	}
	if _, err := ImportInstructionsInto("codex", "gone", ""); err == nil {
		t.Error("imported into a set that isn't there")
	}
}

// A profile keeps a set given to no agent as one for none, not every one.
func TestInstrSetPickedInASetup(t *testing.T) {
	h := sandbox(t)
	md := filepath.Join(h, ".claude/CLAUDE.md")
	tabs, work := "Use tabs.", "Company rules."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &tabs, Agents: []string{"claude", "codex"}}))
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "work", Name: "Work"}, Texts: map[string]*string{"work": &work}, On: map[string]bool{"work": true}}))
	snap, err := Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(snap.Instructions.Picked, []string{"work"}) {
		t.Errorf("snapshot's picked: %v", snap.Instructions.Picked)
	}
	// work for every agent, as a magpie before Picked has it
	l := mustLoad(t)
	l.setFor("work").Picked = false
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	ok(t)(SaveInstructions(InstructionsChange{}))
	if s := read(t, md); s != mpart("Use tabs.\n\nCompany rules.") {
		t.Fatalf("CLAUDE.md:\n%q", s)
	}
	if Holds(snap) {
		t.Error("work for every agent, and the snapshot of it for none holds")
	}
	ok(t)(Restore(snap))
	if !Holds(snap) {
		t.Error("restored, and the snapshot doesn't hold")
	}
	if s := read(t, md); s != mpart("Use tabs.") {
		t.Errorf("restored, CLAUDE.md:\n%q", s)
	}
}

// A library from before Picked reads as it did: two sets on, each for
// every agent, are both read by every one.
func TestInstrSetsBeforePickedReadTheSame(t *testing.T) {
	h := sandbox(t)
	write(t, path(), `{"instructions":{"agents":["claude","codex"],"each":true,"sets":[{"id":"default","name":"Default","on":true},{"id":"work","name":"Work","on":true},{"id":"home","name":"Home","on":true,"agents":["codex"]}]}}`)
	write(t, setPath("default"), "Use tabs.\n")
	write(t, setPath("work"), "Company rules.\n")
	write(t, setPath("home"), "Home rules.\n")
	ok(t)(SaveInstructions(InstructionsChange{}))
	if s := read(t, filepath.Join(h, ".claude/CLAUDE.md")); s != mpart("Use tabs.\n\nCompany rules.") {
		t.Errorf("CLAUDE.md:\n%q", s)
	}
	if s := read(t, filepath.Join(h, ".codex/AGENTS.md")); s != mpart("Use tabs.\n\nCompany rules.\n\nHome rules.") {
		t.Errorf("AGENTS.md:\n%q", s)
	}
}
