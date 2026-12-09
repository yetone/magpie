package gui

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
)

// A routing group an agent's model picker doesn't offer comes with the
// field, with why, as the agent's picker would take it: Codex's and
// Claude Code's group/<id>, OpenCode's magpie/group/<id>. One switched off can't
// be picked; one only the agent's lists leave out (shown only its picks)
// can, and is put back in them (@CHENGJIAHEGOXIS on X: DeepSeek-API-Agents
// was in no section of Codex's picker, without a word).
func TestModelFieldSaysWhichGroupsItLacks(t *testing.T) {
	sandboxHome(t)
	for _, p := range []provider.Provider{
		{ID: "deepseek-agents", Name: "DeepSeek-Agents", Key: "k", Chat: "https://api.deepseek.com/v1", Anthropic: "https://api.deepseek.com/anthropic",
			Models: []string{"deepseek-v4.1-flash", "deepseek-v4-pro"}},
		{ID: "xai", Name: "xAI", Preset: "xai", Chat: "https://api.x.ai/v1", Responses: "https://api.x.ai/v1", Anthropic: "https://api.x.ai", Key: "k", Models: []string{"grok-5"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "x-grok-agent", Name: "X-Grok-Agent", Members: []string{"xai/grok-5"}},
		{ID: "deepseek-api-agents", Name: "DeepSeek-API-Agents", Members: []string{"deepseek-agents/deepseek-v4.1-flash"}},
		{ID: "open-chatgpt", Name: "Open-ChatGPT", Members: []string{"xai/grok-5"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SwitchGroup("open-chatgpt", false); err != nil {
		t.Fatal(err)
	}
	// Codex shown only its picks, made before the DeepSeek group was
	if err := provider.SetOnlyPicked("codex", true); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetPickedModels("codex", []string{"group/x-grok-agent", "xai/grok-5"}); err != nil {
		t.Fatal(err)
	}
	unserved := func(id string) map[string]unservedJSON {
		t.Helper()
		a, err := agent.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		fs := agentFields(a, a.Values())
		if len(fs) == 0 {
			t.Fatalf("%s has no fields", id)
		}
		out := map[string]unservedJSON{}
		for _, u := range fs[0].Unserved {
			out[u.Ref] = u
		}
		return out
	}
	cx := unserved("codex")
	if u := cx["group/deepseek-api-agents"]; u.Value != "group/deepseek-api-agents" || u.Why != provider.WhyGroupNotPicked || !u.Pick {
		t.Errorf("Codex's DeepSeek-API-Agents: %+v", u)
	}
	if u := cx["group/open-chatgpt"]; u.Value != "group/open-chatgpt" || u.Why != provider.WhyGroupOff || u.Pick {
		t.Errorf("Codex's Open-ChatGPT: %+v", u)
	}
	if _, ok := cx["group/x-grok-agent"]; ok {
		t.Error("Codex's picker offers X-Grok-Agent, yet says it lacks it")
	}
	cl := unserved("claude")
	if u := cl["group/open-chatgpt"]; u.Value != "group/open-chatgpt" || u.Why != provider.WhyGroupOff {
		t.Errorf("Claude Code's Open-ChatGPT: %+v", u)
	}
	if _, ok := cl["group/deepseek-api-agents"]; ok {
		t.Error("Claude Code isn't shown only its picks, yet lacks DeepSeek-API-Agents")
	}
	if u := unserved("opencode")["group/open-chatgpt"]; u.Value != "magpie/group/open-chatgpt" || u.Why != provider.WhyGroupOff {
		t.Errorf("OpenCode's Open-ChatGPT: %+v", u)
	}
}

// A found group the user saved as theirs keeps the id agents are given it
// by, auto/<model>: its row in a picker that offers it is that one alone,
// with no grey group/auto-<slug> twin saying the agent can't use its
// models (#9362: leohxj on Pi, JJasonSun on Codex, DeepSeek Harness and
// Qoder CN). One the agent's lists leave out is offered under that id, so
// picking it puts it back in them.
func TestSavedFoundGroupIsOneRowInEveryPicker(t *testing.T) {
	sandboxHome(t)
	const model = "deepseek-v4.1-flash"
	const public = "auto/" + model
	const id = "auto-deepseek-v4-1-flash"
	for _, p := range []string{"relay-a", "relay-b"} {
		if err := provider.Save(provider.Provider{ID: p, Name: p, Key: "k", Chat: "http://127.0.0.1:1/v1", Anthropic: "http://127.0.0.1:1",
			Models: []string{model}}); err != nil {
			t.Fatal(err)
		}
	}
	// the found group, renamed: saved as the user's, its id and members kept
	if err := provider.SaveGroup(provider.Group{ID: id, Name: "Saved Flash", Members: []string{"relay-a/" + model, "relay-b/" + model}}); err != nil {
		t.Fatal(err)
	}
	field := func(agentID string) fieldJSON {
		t.Helper()
		a, err := agent.Find(agentID)
		if err != nil {
			t.Fatal(err)
		}
		fs := agentFields(a, a.Values())
		if len(fs) == 0 {
			t.Fatalf("%s has no fields", agentID)
		}
		return fs[0]
	}
	saved := func(ref string) bool { return strings.HasSuffix(ref, model) || strings.HasSuffix(ref, id) }
	for _, agentID := range []string{"pi", "codex", "dsh", "qoder-cn"} {
		f := field(agentID)
		if !slices.ContainsFunc(f.Options, func(o agent.Option) bool { return o.Ref == public && o.Group == agent.RoutingGroups }) {
			t.Errorf("%s's picker doesn't offer %s", agentID, public)
			continue
		}
		for _, u := range f.Unserved {
			if saved(u.Ref) {
				t.Errorf("%s offers %s, and also lists %s as unavailable: %s", agentID, public, u.Value, u.Why)
			}
		}
	}
	// Codex shown only its picks, the group not among them
	if err := provider.SetOnlyPicked("codex", true); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetPickedModels("codex", []string{"relay-a/" + model}); err != nil {
		t.Fatal(err)
	}
	var row unservedJSON
	for _, u := range field("codex").Unserved {
		if saved(u.Ref) {
			row = u
		}
	}
	if row.Ref != public || row.Value != public || row.Why != provider.WhyGroupNotPicked || !row.Pick {
		t.Fatalf("Codex's row for the group it isn't shown: %+v", row)
	}
	// as the picker does: put back in the lists, then set
	if err := provider.ShowFor("codex", row.Ref); err != nil {
		t.Fatal(err)
	}
	f := field("codex")
	if !slices.ContainsFunc(f.Options, func(o agent.Option) bool { return o.Ref == public }) {
		t.Errorf("picking %s didn't put it back in Codex's lists: %+v", row.Ref, f.Unserved)
	}
	if slices.ContainsFunc(f.Unserved, func(u unservedJSON) bool { return saved(u.Ref) }) {
		t.Errorf("Codex still lists the group it was given as unavailable: %+v", f.Unserved)
	}
	// DeepSeek Harness with the group taken out of its list, under the id
	// magpie keeps it by
	if err := provider.SetHiddenModels("dsh", []string{provider.GroupPrefix + id}); err != nil {
		t.Fatal(err)
	}
	row = unservedJSON{}
	for _, u := range field("dsh").Unserved {
		if saved(u.Ref) {
			row = u
		}
	}
	if row.Ref != public || row.Why != provider.WhyGroupTakenOut || !row.Pick {
		t.Fatalf("DeepSeek Harness's row for the group taken out: %+v", row)
	}
	if err := provider.ShowFor("dsh", row.Ref); err != nil {
		t.Fatal(err)
	}
	if f := field("dsh"); !slices.ContainsFunc(f.Options, func(o agent.Option) bool { return o.Ref == public }) {
		t.Errorf("picking %s didn't put it back in DeepSeek Harness's list: %+v", row.Ref, f.Unserved)
	}
}
