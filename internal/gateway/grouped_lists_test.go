package gateway

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// hidesGrouped sets providers to list all but their models in a routing
// group.
func hidesGrouped(t *testing.T, ids ...string) {
	t.Helper()
	for _, id := range ids {
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		p.HideGrouped = true
		if err := provider.Save(*p); err != nil {
			t.Fatal(err)
		}
	}
}

// #2105 (T_t__biu on X): a provider that hides its models in a routing
// group has them out of /v1/models, its one-source model in it, and every
// one still answers by its own id. A key that may use none of the groups a
// model is listed as is listed the model itself.
func TestModelsLeaveOutGroupedOnes(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	serveOn(t, "one", "k1", []string{"A", "B", "C"}, &keyed{})
	serveOn(t, "two", "k2", []string{"A", "B"}, &keyed{})
	hidesGrouped(t, "one", "two")
	keys, secrets := newCaller(t, "All", "Held")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{"one/*"}}); err != nil {
		t.Fatal(err)
	}
	// package agent lists the agents (usage.Agents), and isn't linked here
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "openbot", Names: []string{"openbot"}}, {ID: "pi", Names: []string{"pi"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = was })
	h := lanGuard(New().Handler())
	lists := func(when, secret, path string, want ...string) {
		t.Helper()
		ids := keyListedIDs(t, h, secret, path)
		slices.Sort(ids)
		if !slices.Equal(ids, want) {
			t.Errorf("%s: %s lists %v, want %v", when, path, ids, want)
		}
	}
	for _, path := range []string{"/v1/models", "/agent/pi/v1/models", "/agent/openbot/v1/models"} {
		lists("any key", secrets[0], path, "auto/A", "auto/B", "one/C")
		// held to one's models, it is given neither group
		lists("a key held to one/*", secrets[1], path, "one/A", "one/B", "one/C")
	}
	for _, id := range []string{"one/A", "two/B", "one/C", "auto/A"} {
		if w := keyDo(h, secrets[0], "POST", "/v1/chat/completions", `{"model":"`+id+`","messages":[{"role":"user","content":"hi"}]}`); w.Code != 200 {
			t.Errorf("%s: %d %s", id, w.Code, w.Body)
		}
	}
	// C joins a group, and leaves it
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{"one/C"}}); err != nil {
		t.Fatal(err)
	}
	lists("C in a group", secrets[0], "/v1/models", "auto/A", "auto/B", "group/g")
	lists("C in a group", secrets[1], "/v1/models", "one/A", "one/B", "one/C")
	if err := provider.DeleteGroup("g"); err != nil {
		t.Fatal(err)
	}
	lists("the group gone", secrets[0], "/v1/models", "auto/A", "auto/B", "one/C")
}
