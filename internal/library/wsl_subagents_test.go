package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// chenxiang on Discord: the Subagents page gave subagents only to the
// agents on Windows, never to Claude Code or Codex in a WSL distro. Each
// is given them now in its own folder in the distro, at its defaults
// under the distro's home, as its skills and MCP servers are, and not in
// Windows' folders; unticked, the file magpie wrote there is taken out.
func TestWSLSubagents(t *testing.T) {
	h := wslSandbox(t)
	ok(t)(SaveSubagent("", Subagent{Name: "reviewer", Description: "Reviews a diff", Prompt: "Review it.", Effort: "high", Agents: []string{wslClaude, wslCodex}}))
	cl := filepath.Join(h, ".claude", "agents", "reviewer.md")
	cx := filepath.Join(h, ".codex", "agents", "reviewer.toml")
	if s := read(t, cl); !strings.Contains(s, `name: "reviewer"`) || !strings.Contains(s, "effort: high") || !strings.Contains(s, "Review it.") {
		t.Errorf("Claude Code's subagent in the distro:\n%s", s)
	}
	if s := read(t, cx); !strings.Contains(s, `name = 'reviewer'`) && !strings.Contains(s, `name = "reviewer"`) || !strings.Contains(s, "model_reasoning_effort") {
		t.Errorf("Codex's subagent in the distro:\n%s", s)
	}
	for _, d := range []string{claudeDir(), codexDir()} {
		if _, err := os.Stat(filepath.Join(d, "agents")); !os.IsNotExist(err) {
			t.Errorf("written on Windows' side too, in %s: %v", d, err)
		}
	}
	got := wslSubagentAgents(t)
	if a := got[wslClaude]; a.No != "" || a.Dir != filepath.Join(h, ".claude", "agents") || !a.Skills || !a.MCP || !a.Effort || !a.Model || !a.WSL || a.Asleep != "" {
		t.Errorf("Claude Code in WSL on the page: %+v", a)
	}
	if a := got[wslCodex]; a.No != "" || a.Dir != filepath.Join(h, ".codex", "agents") || !a.Model || !a.Effort {
		t.Errorf("Codex in WSL on the page: %+v", a)
	}
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Subagents) != 1 || len(v.Subagents[0].Problems) != 0 || v.Subagents[0].Files[wslClaude] != cl || v.Subagents[0].Files[wslCodex] != cx {
		t.Errorf("the subagent's row: %+v", v.Subagents)
	}
	ok(t)(SubagentAgentsSet("reviewer", []string{wslClaude}))
	if _, err := os.Stat(cx); !os.IsNotExist(err) {
		t.Errorf("Codex's file kept once unticked: %v", err)
	}
	ok(t)(RemoveSubagents([]string{"reviewer"}))
	if _, err := os.Stat(cl); !os.IsNotExist(err) {
		t.Errorf("Claude Code's file kept once the subagent was removed: %v", err)
	}
}

// The agents in a distro that keep everything in their own folder are
// given subagents there: Droid in ~/.factory/droids, OpenCode beside its
// opencode.json.
func TestWSLOwnFolderSubagents(t *testing.T) {
	sandbox(t)
	root := t.TempDir()
	h := filepath.Join(root, "home", "me")
	write(t, filepath.Join(h, ".factory", "settings.json"), "{}\n")
	write(t, filepath.Join(h, ".config", "opencode", "opencode.json"), "{}\n")
	t.Cleanup(agent.FakeWSL(map[string]string{
		"Ubuntu": "home:/home/me\ndir:.factory\nbin:droid\ndir:.config/opencode\nbin:opencode\n",
	}, map[string]string{"Ubuntu": root}))
	const droid, oc = "droid@wsl:Ubuntu", "opencode@wsl:Ubuntu"
	ok(t)(SaveSubagent("", Subagent{Name: "planner", Description: "Plans", Prompt: "Plan it.", Agents: []string{droid, oc}}))
	if s := read(t, filepath.Join(h, ".factory", "droids", "planner.md")); !strings.Contains(s, "Plan it.") {
		t.Errorf("Droid's subagent in the distro:\n%s", s)
	}
	if s := read(t, filepath.Join(h, ".config", "opencode", "agents", "planner.md")); !strings.Contains(s, "mode: subagent") {
		t.Errorf("OpenCode's subagent in the distro:\n%s", s)
	}
}

// A distro whose ~/.claude leads to Windows' C: has Claude Code's
// subagents written where the link leads (#4502); one whose ~/.codex is
// a link the distro couldn't resolve has nothing written through it, and
// says why once, as its skills do.
func TestWSLSubagentsBehindALink(t *testing.T) {
	_, c := wslLinked(t, "link:.codex\nlink:.claude /mnt/c/Users/me/.claude\n")
	r, err := SaveSubagent("", Subagent{Name: "reviewer", Description: "Reviews a diff", Prompt: "Review it.", Agents: []string{wslClaude, wslCodex}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c, ".claude", "agents", "reviewer.md")); err != nil {
		t.Errorf("not in C:'s .claude, where the distro's link leads: %v", err)
	}
	var got []Problem
	for _, p := range r.Problems {
		if p.Agent == wslCodex {
			got = append(got, p)
		}
	}
	if len(got) != 1 || got[0].What != "wsl" || !strings.Contains(got[0].Error, "~/.codex in WSL Ubuntu-24.04 is a link magpie couldn't follow") {
		t.Fatalf("Codex behind a link not resolved: %+v", r.Problems)
	}
	if _, err := os.Stat(filepath.Join(c, ".codex", "agents")); err == nil {
		t.Error("written to where the link was guessed to lead")
	}
}

// chenxiang on Discord: "是否考虑加个按agent批量启用". Every subagent on
// for WSL's OpenCode at once, and off again, the other agents keeping
// theirs.
func TestEverySubagentForOneAgent(t *testing.T) {
	h, wh := wslOpenCode(t)
	ok(t)(SaveSubagent("", Subagent{Name: "planner", Description: "Plans", Prompt: "Plan it.", Agents: []string{"opencode"}}))
	ok(t)(SaveSubagent("", Subagent{Name: "tester", Description: "Tests", Prompt: "Test it.", Agents: []string{}}))
	ok(t)(EverySubagentAgents([]string{wslOC}, true))
	l := loaded(t)
	if p, s := l.subagent("planner"), l.subagent("tester"); !slices.Equal(p.Agents, []string{"opencode", wslOC}) || !slices.Equal(s.Agents, []string{wslOC}) {
		t.Fatalf("%v %v", p.Agents, s.Agents)
	}
	for _, n := range []string{"planner", "tester"} {
		if read(t, filepath.Join(wh, ".config", "opencode", "agents", n+".md")) == "" {
			t.Errorf("%s isn't in the distro's OpenCode", n)
		}
	}
	ok(t)(EverySubagentAgents([]string{wslOC}, false))
	l = loaded(t)
	if p, s := l.subagent("planner"), l.subagent("tester"); !slices.Equal(p.Agents, []string{"opencode"}) || len(s.Agents) != 0 {
		t.Fatalf("%v %v", p.Agents, s.Agents)
	}
	if read(t, filepath.Join(wh, ".config", "opencode", "agents", "planner.md")) != "" || read(t, filepath.Join(h, ".config", "opencode", "agents", "planner.md")) == "" {
		t.Error("off for the distro's alone")
	}
	if _, err := EverySubagentAgents([]string{"nobody"}, true); err == nil {
		t.Error("an agent that takes no subagents")
	}
}
