package usageapi

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// An agent in a WSL distro is among the page's agents by the id its MCP
// calls are logged under (codex@wsl:Ubuntu), which agent.Clients doesn't
// list: it is named and drawn as its kind, with the distro, wherever the
// Usage page and a plugin's day name an agent (CyberCaius on Discord: the
// requests' Agent filter had the bare ids beside a blank box).
func TestWSLAgentsAreNamedAndDrawn(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	held := Clients
	Clients = func() []Client {
		return []Client{
			{ID: "codex", Name: "Codex", Icon: "codex-color"},
			{ID: "omp", Name: "omp", Icon: "omp"},
			{ID: "claude", Name: "Claude Code", Icon: "claude-color"},
			{ID: "claude#work", Name: "Claude Code · Work", Icon: "claude-color"},
		}
	}
	t.Cleanup(func() { Clients = held })

	want := map[string]Named{
		"codex":                  {Name: "Codex", Icon: "codex-color"},
		"codex@wsl:Ubuntu":       {Name: "Codex · WSL Ubuntu", Icon: "codex-color"},
		"omp@wsl:Debian-Trixie":  {Name: "omp · WSL Debian-Trixie", Icon: "omp"},
		"omp#lab@wsl:Ubuntu":     {Name: "omp · lab · WSL Ubuntu", Icon: "omp"},
		"omp#lab":                {Name: "omp · lab", Icon: "omp"},
		"claude#work@wsl:Ubuntu": {Name: "Claude Code · Work · WSL Ubuntu", Icon: "claude-color"},
		// not known, or no such id: as it is written
		"nobody@wsl:Ubuntu": {Name: "nobody@wsl:Ubuntu", Icon: "generic"},
		"codex@wsl:":        {Name: "codex@wsl:", Icon: "generic"},
		"codex#":            {Name: "codex#", Icon: "generic"},
		"node":              {Name: "node", Icon: "generic"},
	}
	who := newNamer().who
	var s usage.Summary
	for id := range want {
		s.Agents = append(s.Agents, usage.Group{ID: id})
		usage.Append(usage.Record{Time: time.Now(), Agent: id, Provider: "openai", Model: "gpt-z", Input: 10, Output: 1})
	}
	for id, w := range want {
		if got := who(id); got.ID != id || got.Name != w.Name || got.Icon != w.Icon {
			t.Errorf("a request of %s: %q with icon %q, want %q with %q", id, got.Name, got.Icon, w.Name, w.Icon)
		}
	}
	groups := stateOf(s).Agents
	if len(groups) != len(want) {
		t.Fatalf("%d agents in the totals, want %d", len(groups), len(want))
	}
	for _, g := range groups {
		if w := want[g.ID]; g.Name != w.Name || g.Icon != w.Icon {
			t.Errorf("the totals of %s: %q with icon %q, want %q with %q", g.ID, g.Name, g.Icon, w.Name, w.Icon)
		}
	}
	day, err := DayOf("", time.Local)
	if err != nil {
		t.Fatal(err)
	}
	if len(day.Agents) != len(want) {
		t.Fatalf("%d agents in the day, want %d", len(day.Agents), len(want))
	}
	for _, a := range day.Agents {
		if w := want[a.ID]; a.Name != w.Name || a.Icon != w.Icon {
			t.Errorf("the day of %s: %q with icon %q, want %q with %q", a.ID, a.Name, a.Icon, w.Name, w.Icon)
		}
	}
}
