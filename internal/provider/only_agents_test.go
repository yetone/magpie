package provider

import (
	"slices"
	"testing"
)

// A provider kept to some agents (CyberCaius on Discord: their Claude
// subscription for Claude Code alone) is in those agents' lists and in no
// other's: its models, and a routing group on nothing but them. The agents
// are kept by their ids, a profile, a config folder and a WSL distro's
// agent as its agent; none named, or named again as "every agent", every
// agent is shown it as before; and what an editor saves over the provider
// without them is the editor's to carry.
func TestOnlyAgents(t *testing.T) {
	unservedHome(t, "deepseek-agents/deepseek-v4-pro")
	ids := func(agent string) []string {
		shown, _ := CatalogFor(agent)
		var out []string
		for _, e := range shown {
			out = append(out, e.ID)
		}
		return out
	}
	all := ids("codex")
	if !slices.Contains(all, "deepseek-agents/deepseek-v4-pro") || !slices.Contains(all, "group/deepseek-api-agents") {
		t.Fatalf("with none kept Codex is shown %v", all)
	}
	if KeptFrom("codex") != nil || BarredFor("codex") != nil || len(KeptEntries("codex")) != 0 {
		t.Fatal("with none kept, something is kept from Codex")
	}

	if err := SetOnlyAgents("deepseek-agents", []string{" Claude#work ", "claude", "omp@wsl:Ubuntu"}); err != nil {
		t.Fatal(err)
	}
	p, err := Find("deepseek-agents")
	if err != nil || !slices.Equal(p.OnlyAgents, []string{"claude", "omp"}) {
		t.Fatalf("kept to %v, %v", p.OnlyAgents, err)
	}
	if !p.KeptToSome() {
		t.Error("KeptToSome is false")
	}
	for agent, serves := range map[string]bool{
		"claude": true, "claude#home": true, "Claude@wsl:Debian": true, "omp": true, "omp#work": true,
		"codex": false, "opencode": false, "magpie": false, "other": false, "": false, "claude-desktop": false,
	} {
		if p.ServesAgent(agent) != serves {
			t.Errorf("ServesAgent(%q) = %v", agent, !serves)
		}
		if barred := slices.Contains(BarredFor(agent), "deepseek-agents"); barred == serves {
			t.Errorf("BarredFor(%q) has it: %v", agent, barred)
		}
	}
	if got := ids("claude"); !slices.Equal(got, all) {
		t.Errorf("Claude Code is shown %v, want all of %v", got, all)
	}
	if got, want := ids("codex"), []string{"xai/grok-5", "group/x-grok-agent"}; !sameSet(got, want) {
		t.Errorf("Codex is shown %v, want %v", got, want)
	}
	var kept []string
	for _, e := range KeptEntries("codex") {
		kept = append(kept, e.ID)
	}
	if want := []string{"deepseek-agents/deepseek-v4.1-flash", "deepseek-agents/deepseek-v4-pro", "group/deepseek-api-agents"}; !sameSet(kept, want) {
		t.Errorf("kept from Codex: %v, want %v", kept, want)
	}

	// a group with a member elsewhere is still offered
	if err := SaveGroup(Group{ID: "mixed", Name: "Mixed", Members: []string{"deepseek-agents/deepseek-v4-pro", "xai/grok-5"}}); err != nil {
		t.Fatal(err)
	}
	if got := shownGroups("codex"); !slices.Contains(got, "mixed") {
		t.Errorf("a group with another provider's model isn't offered: %v", got)
	}

	if err := SetOnlyAgents("deepseek-agents", []string{" ", ""}); err == nil {
		t.Error("agents with no name were taken")
	}
	if err := SetOnlyAgents("nobody", []string{"claude"}); err == nil {
		t.Error("a provider that isn't there was kept")
	}
	if err := SetOnlyAgents("deepseek-agents", nil); err != nil {
		t.Fatal(err)
	}
	if p, _ := Find("deepseek-agents"); p.OnlyAgents != nil || p.KeptToSome() {
		t.Errorf("let go, it is kept to %v", p.OnlyAgents)
	}
	if got := ids("codex"); !slices.Contains(got, "deepseek-agents/deepseek-v4-pro") || !slices.Contains(got, "group/deepseek-api-agents") {
		t.Errorf("let go, Codex is shown %v", got)
	}
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}
