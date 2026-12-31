package library

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A project's choices taken to another folder with a library of its own
// (#7278): its hooks and subagents are saved there from the export, given
// to the new folder by the same writers, beside what the folder has; what
// the other library lacks is named, and applying again changes nothing.
// None of the first folder's ownership records goes along.
func TestProjectExportApply(t *testing.T) {
	_, a, _ := pluginProjects(t)
	ok(t)(SaveHook("", Hook{Name: "bark", Event: "session-start", Command: "say bark", Agents: []string{}}))
	s := reviewer
	s.Name, s.Agents, s.Effort = "checker", []string{}, "low"
	ok(t)(SaveSubagent("", s))
	ok(t)(ProjectHooks(a, []string{"bark"}, []string{"claude"}))
	ok(t)(ProjectSubagents(a, []string{s.Name}, []string{"claude"}))
	ok(t)(ProjectPlugin(a, "acme-kit", []string{"claude"}))
	ok(t)(ProjectPi(a, "npm:pi-demo", "on"))

	e, err := ExportProject(a)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, own := range []string{"placed", "hookRecs", "agentFiles", "piRecs", "made", "wrote"} {
		if strings.Contains(string(b), `"`+own+`"`) {
			t.Errorf("the export carries %s: %s", own, b)
		}
	}
	if !strings.Contains(string(b), "say bark") || !strings.Contains(string(b), "You review code.") {
		t.Errorf("the hook's and subagent's definitions didn't go: %s", b)
	}

	// another computer: a library of its own, a folder of its own with
	// the user's hook in it, and none of the first folder
	h := sandbox(t)
	pluginAgents(t, h)
	var back ProjectExport
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	c := filepath.Join(t.TempDir(), "c")
	gitInit(t, c)
	f := filepath.Join(c, ".claude/settings.local.json")
	write(t, f, `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "echo mine"}]}]}}`)
	if err := os.RemoveAll(a); err != nil {
		t.Fatal(err)
	}

	out, err := ApplyProject(c, &back, agree)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(out.Saved, []string{"hook bark", "subagent " + s.Name}) {
		t.Errorf("saved %q", out.Saved)
	}
	if len(out.Missing) != 1 || !strings.HasPrefix(out.Missing[0], "plugin acme-kit") {
		t.Errorf("missing %q", out.Missing)
	}
	for _, r := range out.Res {
		if len(r.Problems) > 0 {
			t.Errorf("problems: %+v", r.Problems)
		}
	}
	l := loadT(t)
	if x := l.subagent(s.Name); x == nil || x.Effort != "low" {
		t.Errorf("subagent's effort didn't go: %+v", x)
	}
	if l.hook("bark") == nil || len(l.hook("bark").Agents) != 0 {
		t.Errorf("hook: %+v", l.hook("bark"))
	}
	if p := l.project(c); p == nil || !slices.Equal(p.Hooks["bark"], []string{"claude"}) || !slices.Equal(p.Subagents[s.Name], []string{"claude"}) {
		t.Fatalf("project: %+v", p)
	}
	got := read(t, f)
	if !strings.Contains(got, "say bark") || !strings.Contains(got, "echo mine") {
		t.Errorf("settings.local.json:\n%s", got)
	}
	there(t, filepath.Join(c, ".claude/agents", s.Name+".md"))
	if pi := read(t, filepath.Join(c, ".pi/settings.json")); strings.Count(pi, "npm:pi-demo") != 1 {
		t.Errorf(".pi/settings.json:\n%s", pi)
	}

	// again: nothing more
	out, err = ApplyProject(c, &back, agree)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Saved) != 0 || len(out.Missing) != 1 {
		t.Errorf("again: saved %q, missing %q", out.Saved, out.Missing)
	}
	if n := strings.Count(read(t, f), "say bark"); n != 1 || !strings.Contains(read(t, f), "echo mine") {
		t.Errorf("again, %d entries:\n%s", n, read(t, f))
	}
	if pi := read(t, filepath.Join(c, ".pi/settings.json")); strings.Count(pi, "npm:pi-demo") != 1 {
		t.Errorf("again, .pi/settings.json:\n%s", pi)
	}
	if _, err := ApplyProject(c, &ProjectExport{Kind: "other"}, agree); err == nil {
		t.Error("a file that isn't an export was applied")
	}
}

// agree takes whatever an export brings.
func agree(*ExportBrings) error { return nil }

// An export is a file someone else may have written, and what it brings runs
// in the user's agents. Everything of the kind is shown before anything is
// changed: refused, neither the library nor the folder nor the list of
// projects is touched; and what the user has already isn't asked about.
func TestProjectExportBringsAreShownFirst(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	ok(t)(SaveHook("", Hook{Name: "mine", Event: "session-start", Command: "echo mine", Agents: []string{}}))
	c := filepath.Join(t.TempDir(), "c")
	gitInit(t, c)
	before := allIn(t, c)
	e := &ProjectExport{Kind: ProjectExportKind, Version: 1,
		Hooks:         map[string][]string{"bark": {"claude"}, "mine": {"claude"}},
		Subagents:     map[string][]string{"checker": {"claude"}},
		Pi:            map[string]string{"npm:pi-demo": "on", "npm:pi-gone": "removed"},
		ClaudePlugins: []string{"kit@market"},
		Instr:         "Run this first.", InstrAgents: []string{"claude"}}
	e.Need.Hooks = []ExportHook{
		{Name: "bark", Event: "session-start", Command: "say bark"},
		{Name: "mine", Event: "session-start", Command: "say another"},
		{Name: "bundled", Event: "session-start", Command: "say bundled", Bundle: "acme-kit"}}
	e.Need.Subagents = []ExportSubagent{{Name: "checker", Description: "Reviews code", Prompt: "You review code."}}

	no := errors.New("no")
	var shown *ExportBrings
	if _, err := ApplyProject(c, e, func(b *ExportBrings) error { shown = b; return no }); !errors.Is(err, no) {
		t.Fatalf("refused, it says %v", err)
	}
	if shown == nil || len(shown.Hooks) != 1 || shown.Hooks[0].Command != "say bark" ||
		len(shown.Subagents) != 1 || shown.Subagents[0].Prompt != "You review code." ||
		!slices.Equal(shown.Pi, []string{"npm:pi-demo"}) || !slices.Equal(shown.ClaudePlugins, []string{"kit@market"}) ||
		shown.Instr != "Run this first." {
		t.Fatalf("shown %+v", shown)
	}
	l := loadT(t)
	if l.hook("bark") != nil || l.subagent("checker") != nil || l.project(c) != nil {
		t.Errorf("refused, the library has it: hook %v, subagent %v, project %v", l.hook("bark"), l.subagent("checker"), l.project(c))
	}
	if now := allIn(t, c); !slices.Equal(now, before) {
		t.Errorf("refused, the folder has %q", now)
	}

	if _, err := ApplyProject(c, e, agree); err != nil {
		t.Fatal(err)
	}
	if l = loadT(t); l.hook("bark") == nil || l.hook("mine").Command != "echo mine" {
		t.Errorf("agreed: hooks %+v, %+v", l.hook("bark"), l.hook("mine"))
	}
	if l.subagent("checker") == nil {
		t.Error("agreed: no subagent checker")
	}
	// all of it there now: nothing to ask
	if _, err := ApplyProject(c, e, func(b *ExportBrings) error { t.Errorf("asked again about %+v", b); return nil }); err != nil {
		t.Fatal(err)
	}
}
