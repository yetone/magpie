package gui

import (
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The Gateway view's routing groups say what agents are told of them, as
// its models do — their reasoning levels, images, context and output — and
// name the models they send to, for the model list's tooltip and search
// (ARNO on Discord).
func TestGatewayGroupsSayWhatTheyTake(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, p := range []provider.Provider{
		{ID: "ra", Name: "Relay A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-5.5"}},
		{ID: "rb", Name: "Relay B", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-5.5", "glm-5"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "mix", Name: "Mix", Members: []string{"ra/gpt-5.5:high", "rb/glm-5"}}); err != nil {
		t.Fatal(err)
	}
	var entry provider.Entry
	for _, e := range provider.Catalog() {
		if e.ID == "group/mix" {
			entry = e
		}
	}
	if entry.ID == "" {
		t.Fatal("group/mix isn't in the catalog")
	}
	var got *gwGroupJSON
	for _, g := range providersState().Gateway.Groups {
		if g.ID == "group/mix" {
			got = &g
		}
	}
	if got == nil {
		t.Fatal("group/mix isn't listed")
	}
	if !slices.Equal(got.Members, []string{"ra/gpt-5.5", "rb/glm-5"}) {
		t.Errorf("members %v", got.Members)
	}
	if !slices.Equal(got.Efforts, entry.Efforts) || got.Images != entry.Images || got.Context != entry.Context || got.Output != entry.Output {
		t.Errorf("listed %v %v %d %d, the catalog says %v %v %d %d", got.Efforts, got.Images, got.Context, got.Output, entry.Efforts, entry.Images, entry.Context, entry.Output)
	}
}

// A routing group of decision models is listed for the Gateway page, as
// System One's, though the catalog keeps it from the agents: the gateway
// answers /v1/systemone for it (KaCli on Discord: "jev分类", id jev, of
// two Jev models and a third switched off, was nowhere on the page). Its
// models are those a request to it is sent to, the one off left out.
func TestGatewayListsDecisionGroups(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, p := range []provider.Provider{
		{ID: "jev", Name: "Jev", Key: "k", Decide: "http://127.0.0.1:1/v1", Models: []string{"jev-preview", "jev-latest"}},
		{ID: "unisound-jev", Name: "Unisound Jev", Key: "k", Decide: "http://127.0.0.1:1/v1", Models: []string{"u2-decision"}},
		{ID: "ra", Name: "Relay A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-5.5"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "jev", Name: "jev分类", Members: []string{"jev/jev-preview", "jev/jev-latest", "unisound-jev/u2-decision"}, Off: []string{"unisound-jev/u2-decision"}},
		{ID: "chat", Name: "Chat", Members: []string{"ra/gpt-5.5"}},
		{ID: "gone", Name: "Gone", Members: []string{"jev/jev-latest"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SwitchGroup("gone", false); err != nil {
		t.Fatal(err)
	}
	gw := providersState().Gateway
	if i := slices.IndexFunc(gw.Groups, func(g gwGroupJSON) bool { return g.ID == "group/jev" }); i >= 0 {
		t.Errorf("group/jev is among the agents' groups: %+v", gw.Groups[i])
	}
	if !slices.ContainsFunc(gw.Groups, func(g gwGroupJSON) bool { return g.ID == "group/chat" }) {
		t.Errorf("the chat group isn't listed: %+v", gw.Groups)
	}
	var ids []string
	for _, g := range gw.DecisionGroups {
		ids = append(ids, g.ID)
	}
	if !slices.Equal(ids, []string{"group/jev"}) {
		t.Fatalf("decision groups %v, want [group/jev]: one switched off is not served", ids)
	}
	g := gw.DecisionGroups[0]
	if g.Name != "jev分类" || !slices.Equal(g.Members, []string{"jev/jev-preview", "jev/jev-latest"}) || !slices.Equal(g.Providers, []string{"Jev"}) {
		t.Errorf("listed %+v", g)
	}
}
