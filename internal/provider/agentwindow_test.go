package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// The window an agent is told for a model can be its own (ul3140773077392
// on X: dsh compacts earlier than the other agents at the same window).
// An agent's entry comes before the provider's own window, is a window the
// user typed (so Codex compacts at all of it), leaves every other agent
// alone, "*" only shortens a window that is known, and taking it away
// gives the model's own again.
func TestAgentOwnContextWindow(t *testing.T) {
	isolate(t)
	limitsHome(t)
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}, Contexts: map[string]int{"m1": 200000, "m2": 100000}}); err != nil {
		t.Fatal(err)
	}
	if err := SetAutoGroups(false); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{ID: "mix", Name: "mix", Members: []string{"relay/m1", "relay/m2"}}); err != nil {
		t.Fatal(err)
	}
	window := func(agent, id string) (int, bool) {
		shown, _ := CatalogFor(agent)
		for _, e := range shown {
			if e.ID == id {
				return e.Context, e.WindowSet
			}
		}
		t.Fatalf("%s: no %s in %v", agent, id, ids(shown))
		return 0, false
	}
	if n, set := window("dsh", "relay/m1"); n != 200000 || !set {
		t.Fatalf("to begin with: %d %v", n, set)
	}
	if err := SetAgentContexts("dsh", map[string]int{"relay/m1": 500000, "*": 150000}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		agent, id string
		n         int
		set       bool
	}{
		{"dsh", "relay/m1", 500000, true},   // its own entry, even past the model's
		{"dsh", "relay/m2", 100000, true},   // "*" only shortens: m2's 100K is shorter than 150K
		{"codex", "relay/m1", 200000, true}, // the others keep what the provider says
		{"pi", "relay/m2", 100000, true},
	} {
		if n, set := window(c.agent, c.id); n != c.n || set != c.set {
			t.Errorf("%s %s: %d %v; want %d %v", c.agent, c.id, n, set, c.n, c.set)
		}
	}
	// "*" shortens a window that is longer than it
	if err := SetAgentContexts("dsh", map[string]int{"*": 150000}); err != nil {
		t.Fatal(err)
	}
	if n, set := window("dsh", "relay/m1"); n != 150000 || !set {
		t.Errorf("* on a longer window: %d %v", n, set)
	}
	// a provider's, and a group's own entry
	if err := SetAgentContexts("dsh", map[string]int{"relay/*": 64000, "group/mix": 90000}); err != nil {
		t.Fatal(err)
	}
	if n, _ := window("dsh", "relay/m2"); n != 64000 {
		t.Errorf("provider/*: %d", n)
	}
	if n, set := window("dsh", "group/mix"); n != 90000 || !set {
		t.Errorf("the group: %d %v", n, set)
	}
	// the window typed is what Codex-style readers compact at
	shown, _ := CatalogFor("dsh")
	s := settings.Load()
	for _, e := range shown {
		if e.ID == "relay/m1" {
			if got := CompactFor(&s, e, GroupFinder()); got != 64000 {
				t.Errorf("compacts at %d; want the whole window, 64000", got)
			}
		}
	}
	if err := SetAgentContexts("dsh", map[string]int{"relay/m1": -1}); err == nil {
		t.Error("a negative window was accepted")
	}
	if err := SetAgentContexts("dsh", nil); err != nil {
		t.Fatal(err)
	}
	if n, set := window("dsh", "relay/m1"); n != 200000 || !set {
		t.Errorf("taken away: %d %v", n, set)
	}
	if got := settings.Load().AgentContexts; len(got) != 0 {
		t.Errorf("kept %v", got)
	}
}

// A routing group carries its own compaction size (NovaStudiosss on X): it
// is where agents compact on the group, before the smallest its members
// say, and with none set nothing changes.
func TestGroupOwnCompactAt(t *testing.T) {
	isolate(t)
	limitsHome(t)
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	if err := SetModelCompacts("relay", map[string]int{"m1": 250000, "m2": 300000}); err != nil {
		t.Fatal(err)
	}
	if err := SetAutoGroups(false); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{ID: "mix", Name: "mix", Members: []string{"relay/m1", "relay/m2"}}); err != nil {
		t.Fatal(err)
	}
	if got := CompactSet("group/mix"); got != 250000 {
		t.Errorf("none of its own: %d; want its smallest member's", got)
	}
	if err := SaveGroup(Group{ID: "mix", Name: "mix", Members: []string{"relay/m1", "relay/m2"}, Compact: 160000}); err != nil {
		t.Fatal(err)
	}
	if got := CompactSet("group/mix"); got != 160000 {
		t.Errorf("its own: %d", got)
	}
	if err := SetModelCompacts("relay", nil); err != nil {
		t.Fatal(err)
	}
	if got := CompactSet("group/mix"); got != 160000 {
		t.Errorf("its own with no model set: %d", got)
	}
	if err := SaveGroup(Group{ID: "mix", Name: "mix", Members: []string{"relay/m1"}, Compact: -5}); err != nil {
		t.Fatal(err)
	}
	if g, _, ok := FindGroup(GroupPrefix + "mix"); !ok || g.Compact != 0 {
		t.Errorf("a negative size was kept: %+v", g)
	}
}

// #10904: codexListedIf previously passed a stub Group{} finder to CompactFor,
// silently dropping a routing group's own Compact at (g.Compact) in
// CodexCatalog and CodexListed.
func TestGroupOwnCompactAtInCodexCatalog(t *testing.T) {
	isolate(t)
	limitsHome(t)
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}, Contexts: map[string]int{"*": 1000000}}); err != nil {
		t.Fatal(err)
	}
	if err := SetCompactAt(256000); err != nil {
		t.Fatal(err)
	}
	if err := SetModelCompacts("relay", map[string]int{"m1": 200000}); err != nil {
		t.Fatal(err)
	}
	if err := SetAutoGroups(false); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{ID: "mix", Name: "mix", Members: []string{"relay/m1", "relay/m2"}, Context: 512000, Compact: 400000}); err != nil {
		t.Fatal(err)
	}
	shown, _ := CatalogFor("codex")
	findCompact := func(list []catalog.Model) int {
		for _, m := range list {
			if m.ID == GroupPrefix+"mix" {
				return m.Compact
			}
		}
		t.Fatalf("group/mix missing from %v", list)
		return 0
	}
	if got := findCompact(CodexCatalog(shown)); got != 400000 {
		t.Fatalf("CodexCatalog group/mix Compact = %d, want group's own 400000", got)
	}
	if got := findCompact(CodexListed()); got != 400000 {
		t.Fatalf("CodexListed group/mix Compact = %d, want group's own 400000", got)
	}
}

// A "*" at or past a model's known window is the user's pick for it too
// (Discord, 12-03: Claude Desktop's sheet set to 1M, a 1M DeepSeek and a
// 400K GPT still compacted at 272K): it is told its own window as typed,
// so Codex runs it to that window, not magpie's 272K. A model of no known
// window is told none still.
func TestAgentWindowPastTheModelsIsTyped(t *testing.T) {
	isolate(t)
	limitsHome(t)
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"ds", "gpt", "odd"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("relay", "http://127.0.0.1:1/v1", []catalog.Model{{ID: "ds", Context: 1048576}, {ID: "gpt", Context: 400000}, {ID: "odd"}}); err != nil {
		t.Fatal(err)
	}
	entry := func(agent, id string) Entry {
		shown, _ := CatalogFor(agent)
		for _, e := range shown {
			if e.ID == id {
				return e
			}
		}
		t.Fatalf("%s: no %s in %v", agent, id, ids(shown))
		return Entry{}
	}
	s := settings.Load()
	if e := entry("codex", "relay/gpt"); e.WindowSet || CompactFor(&s, e, GroupFinder()) != 0 {
		t.Fatalf("nothing set: %+v", e)
	}
	if err := SetAgentContexts("codex", map[string]int{"*": 1000000}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id      string
		n       int
		set     bool
		compact int
	}{
		{"relay/ds", 1000000, true, 1000000}, // shortened, as before
		{"relay/gpt", 400000, true, 400000},  // its own, typed
		{"relay/odd", 0, false, 0},           // unknown stays unknown
	} {
		e := entry("codex", c.id)
		if e.Context != c.n || e.WindowSet != c.set || CompactFor(&s, e, GroupFinder()) != c.compact {
			t.Errorf("%s: %d %v compacts %d; want %d %v %d", c.id, e.Context, e.WindowSet, CompactFor(&s, e, GroupFinder()), c.n, c.set, c.compact)
		}
	}
	if !WindowTypedFor("codex", "relay/gpt") || WindowTypedFor("pi", "relay/gpt") || WindowTypedFor("codex", "relay/odd") {
		t.Errorf("WindowTypedFor: codex gpt %v, pi gpt %v, codex odd %v", WindowTypedFor("codex", "relay/gpt"), WindowTypedFor("pi", "relay/gpt"), WindowTypedFor("codex", "relay/odd"))
	}
}

// TestWindowTold: the window a request's prompt is shown in is the one the
// agent was told for what it asked for: a group's own size before its
// member's, the agent's setting before both (#7893).
func TestWindowTold(t *testing.T) {
	isolate(t)
	limitsHome(t)
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}, Contexts: map[string]int{"m1": 200000, "m2": 400000}}); err != nil {
		t.Fatal(err)
	}
	if err := SetAutoGroups(false); err != nil {
		t.Fatal(err)
	}
	for _, g := range []Group{
		{ID: "sized", Name: "sized", Members: []string{"relay/m1"}, Context: 900000},
		{ID: "plain", Name: "plain", Members: []string{"relay/m1", "relay/m2"}},
		{ID: "small", Name: "small", Members: []string{"relay/m1", "relay/m2"}, Context: ContextSmallest},
	} {
		if err := SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	for agent, own := range map[string]map[string]int{
		"dsh":   {"group/sized": 300000, "relay/m1": 150000},
		"codex": {"*": 100000},
	} {
		if err := SetAgentContexts(agent, own); err != nil {
			t.Fatal(err)
		}
	}
	p, err := Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		agent, asked, model string
		window, want        int
	}{
		{"pi", "group/sized", "m1", 200000, 900000},
		{"pi", "group/plain", "m2", 400000, 400000}, // the member that answers
		{"pi", "group/small", "m2", 400000, 400000},
		{"pi", "group/gone", "m1", 200000, 200000}, // no such group
		{"pi", "relay/m1", "m1", 200000, 200000},
		{"pi", "relay/new", "new", 0, 0}, // unknown stays unknown
		{"", "group/sized", "m1", 200000, 900000},
		{"dsh", "group/sized", "m1", 200000, 300000},
		{"dsh", "group/plain", "m1", 200000, 150000},
		{"dsh", "relay/m1", "m1", 200000, 150000},
		{"dsh", "relay/m2", "m2", 400000, 400000},
		{"codex", "group/sized", "m1", 200000, 100000},
		{"codex", "relay/m2", "m2", 400000, 100000},
	} {
		if n := WindowTold(c.agent, c.asked, p, c.model, c.window); n != c.want {
			t.Errorf("%q asking for %s, answered by %s of %d: %d, want %d", c.agent, c.asked, c.model, c.window, n, c.want)
		}
	}
}
