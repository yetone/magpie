package gui

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A model's Effort offers the decision models a routing group's pickers
// offer, from one list the server makes (GoldenLoaf12h on X: "里面也没有
// jev的选项", a Jev the groups offered). The page made its own from each
// provider's models, and a gateway that serves chat and System One, its
// Jev not among its chat models (Vercel AI Gateway's), was left out. Its
// URLs are a closed local port: nothing reaches the network.
func TestProvidersOfferTheGroupsDeciders(t *testing.T) {
	sandboxHome(t)
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}},
		{ID: "vercel", Name: "Vercel AI Gateway", Preset: "vercel", Key: "k", Chat: "http://127.0.0.1:1/v1", Decide: "http://127.0.0.1:1/v1/decisions"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(rs []modelRef) []string {
		out := []string{}
		for _, r := range rs {
			out = append(out, r.ID)
		}
		return out
	}
	page, groups := ids(providersState().Deciders), ids(groupsState().Deciders)
	if !slices.Contains(groups, "vercel/"+provider.JevLatest) {
		t.Fatalf("the groups' pickers don't offer Vercel's Jev: %v", groups)
	}
	if !slices.Equal(page, groups) {
		t.Fatalf("Effort's list %v, the groups' %v", page, groups)
	}
	for _, r := range providersState().Deciders {
		if r.Provider == "" || r.PName == "" || r.ID[:len(r.Provider)+1] != r.Provider+"/" {
			t.Fatalf("a decider the page can't name: %+v", r)
		}
	}
}
