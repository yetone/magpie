package gui

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #10483: memberJSON.Decides stays true for a decision member whose provider
// is switched off or whose model is unexposed on an on provider, so the
// Routing page's Add model picker does not misclassify it as a chat model.
// A chat model stays false (omitted on the wire), and a dual-purpose
// ChatsToo model (ArkDecision) stays false inside a chat group.
func TestGroupDecisionMemberOffOrUnexposed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, p := range []provider.Provider{
		{ID: "da", Name: "DA", Key: "k", Decide: "http://127.0.0.1:1/v1", Models: []string{"d1"}},
		{ID: "db", Name: "DB", Key: "k", Decide: "http://127.0.0.1:1/v1", Models: []string{"d2"}},
		{ID: "dc", Name: "DC", Key: "k", Decide: "http://127.0.0.1:1/v1", Models: []string{"other"}},
		{ID: "co", Name: "ChatOn", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"c1"}},
		{ID: "cf", Name: "ChatOff", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"c2"}},
		{ID: "ark", Name: "Ark", Preset: "volcengine", Key: "k", Chat: "https://ark.cn-beijing.volces.com/api/v3", Decide: "https://ark.cn-beijing.volces.com/api/v3", Models: []string{provider.ArkDecision}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "dec", Name: "Dec", Members: []string{"da/d1", "db/d2", "dc/d3"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "chat", Name: "Chat", Members: []string{"co/c1", "cf/c2", "ark/" + provider.ArkDecision}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "dec-ark", Name: "DecArk", Members: []string{"da/d1", "ark/" + provider.ArkDecision}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"db", "cf", "ark"} {
		if err := provider.SetOff(id, true); err != nil {
			t.Fatal(err)
		}
	}

	byGroup := map[string]map[string]memberJSON{}
	for _, g := range groupsState().Groups {
		m := map[string]memberJSON{}
		for _, info := range g.Info {
			m[info.ID] = info
		}
		byGroup[g.ID] = m
	}

	for _, id := range []string{"da/d1", "db/d2", "dc/d3"} {
		if !byGroup["dec"][id].Decides {
			t.Errorf("dec/%s: Decides=false, want true (%+v)", id, byGroup["dec"][id])
		}
	}
	if !byGroup["dec"]["db/d2"].ProviderOff {
		t.Errorf("dec/db/d2: expected ProviderOff=true")
	}
	if byGroup["dec"]["dc/d3"].ProviderOff {
		t.Errorf("dec/dc/d3: expected ProviderOff=false")
	}
	if byGroup["chat"]["cf/c2"].Decides {
		t.Errorf("chat/cf/c2: Decides=true, want false")
	}
	if b, _ := json.Marshal(byGroup["chat"]["cf/c2"]); strings.Contains(string(b), `"decides"`) {
		t.Errorf("chat/cf/c2: expected decides omitted on wire: %s", b)
	}
	if byGroup["chat"]["ark/"+provider.ArkDecision].Decides {
		t.Errorf("chat/ark/%s: Decides=true, want false in chat group", provider.ArkDecision)
	}
	if !byGroup["dec-ark"]["ark/"+provider.ArkDecision].Decides {
		t.Errorf("dec-ark/ark/%s: Decides=false, want true in decision group", provider.ArkDecision)
	}
}
