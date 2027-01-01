package agent

import (
	"os"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// piOfferedWhole is piOfferedNow as it was: the agent's whole list built,
// and ref's model found in it.
func piOfferedWhole(agentID, ref string) []string {
	for _, m := range sharedModels(agentID) {
		if m.ID == ref {
			return piSupported(piModelJSON(piAsked(agentID, m), "", true))
		}
	}
	return nil
}

// piOfferedFixture is providers on every API, groups mixing them, models
// that think with levels, without levels and not at all, and one model
// hidden from Pi.
func piOfferedFixture(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(catalog.CachePath(), []byte(`{
	  "anthropic": {"models": {
	    "claude-opus-5-5": {"id":"claude-opus-5-5","name":"Claude Opus 5.5","reasoning":true,"reasoning_options":[{"type":"effort","values":["low","medium","high","xhigh","max"]}],"limit":{"context":1000000,"output":128000}},
	    "claude-sonnet-4": {"id":"claude-sonnet-4","name":"Claude Sonnet 4","reasoning":true,"limit":{"context":200000,"output":64000}},
	    "claude-3-haiku": {"id":"claude-3-haiku","name":"Claude 3 Haiku","reasoning":false,"limit":{"context":200000}}}},
	  "google": {"models": {
	    "gemini-3-pro": {"id":"gemini-3-pro","name":"Gemini 3 Pro","reasoning":true,"reasoning_options":[{"type":"effort","values":["low","high"]}],"limit":{"context":1000000}},
	    "gemini-2.5-flash": {"id":"gemini-2.5-flash","name":"Gemini 2.5 Flash","reasoning":true,"limit":{"context":1000000}}}},
	  "openai": {"models": {
	    "gpt-5.5": {"id":"gpt-5.5","name":"GPT-5.5","reasoning":true,"reasoning_options":[{"type":"effort","values":["none","low","medium","high","xhigh"]}],"limit":{"context":400000}},
	    "gpt-4.1": {"id":"gpt-4.1","name":"GPT-4.1","reasoning":false,"limit":{"context":1000000}}}},
	  "deepseek": {"models": {
	    "deepseek-v4-pro": {"id":"deepseek-v4-pro","name":"DeepSeek V4 Pro","reasoning":true,"reasoning_options":[{"type":"toggle"},{"type":"effort","values":["low","high","max"]}],"limit":{"context":1000000}}}},
	  "moonshotai": {"models": {
	    "kimi-k3-max": {"id":"kimi-k3-max","name":"Kimi-K3-Max","reasoning":true,"limit":{"context":262144}}}}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	for _, p := range []provider.Provider{
		{ID: "anth", Name: "Anth", Key: "k", Anthropic: "http://127.0.0.1:1", Catalog: "anthropic", Models: []string{"claude-opus-5-5", "claude-sonnet-4", "claude-3-haiku"}},
		{ID: "gem", Name: "Gem", Key: "k", Gemini: "http://127.0.0.1:1", Catalog: "google", Models: []string{"gemini-3-pro", "gemini-2.5-flash"}},
		{ID: "oai", Name: "OAI", Key: "k", Responses: "http://127.0.0.1:1/v1", Chat: "http://127.0.0.1:1/v1", Catalog: "openai", Models: []string{"gpt-5.5", "gpt-4.1"}},
		{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"claude-opus-5-5", "gemini-3-pro", "gpt-5.5", "deepseek-v4-pro", "kimi-k3-max"}},
		{ID: "both", Name: "Both", Key: "k", Chat: "http://127.0.0.1:1/v1", Anthropic: "http://127.0.0.1:1", Models: []string{"claude-sonnet-4", "deepseek-v4-pro"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "opus", Name: "Opus", Members: []string{"anth/claude-opus-5-5", "relay/claude-opus-5-5"}},
		{ID: "gpt", Name: "GPT", Members: []string{"oai/gpt-5.5", "relay/gpt-5.5"}},
		{ID: "mixed", Name: "Mixed", Members: []string{"gem/gemini-3-pro", "anth/claude-sonnet-4", "relay/deepseek-v4-pro"}},
		{ID: "ds", Name: "DS", Members: []string{"both/deepseek-v4-pro", "relay/deepseek-v4-pro"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SetHiddenModels("pi", []string{"relay/kimi-k3-max"}); err != nil {
		t.Fatal(err)
	}
}

// Pi's levels for a model, found from its entry alone, are what they were
// when its whole list was built for them: for every model of every Pi-like
// agent, on every API, in groups, thinking or not, and none for a model
// the agent's list leaves out or magpie doesn't have.
func TestPiOfferedFromEntryAsFromList(t *testing.T) {
	syncHome(t)
	piOfferedFixture(t)
	refs := []string{"magpie-none/x", "relay/none", "relay/kimi-k3-max"}
	all, _ := provider.CatalogFor("omp")
	for _, e := range all {
		refs = append(refs, e.ID)
	}
	if len(all) < 15 {
		t.Fatalf("fixture lists %d models", len(all))
	}
	checked := 0
	for _, agentID := range []string{"pi", "omp", "omo", "feynman", "mu", "prime-agent", "stepcode", "aside"} {
		for _, ref := range refs {
			want, got := piOfferedWhole(agentID, ref), piOfferedNow(agentID, ref)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s %s: offers %v, the whole list said %v", agentID, ref, got, want)
			}
			if want != nil {
				checked++
			}
		}
	}
	if got := piOfferedNow("pi", "relay/kimi-k3-max"); got != nil {
		t.Errorf("a model hidden from Pi is offered %v", got)
	}
	if got := piOfferedNow("omp", "relay/kimi-k3-max"); got == nil {
		t.Error("a model hidden from Pi alone isn't offered to omp")
	}
	t.Logf("%d answers compared, %d of them levels", 8*len(refs), checked)
}

// Finding Pi's levels builds no agent's list, and takes a small part of
// what building one did.
func TestPiOfferedBuildsNoList(t *testing.T) {
	syncHome(t)
	piOfferedFixture(t)
	const ref = "group/opus"
	piOfferedWhole("pi", ref) // the catalog and its entries, as kept
	// each as it is a minute on, when the lists kept are let go
	unkept := func() {
		builtModels.Lock()
		builtModels.m = nil
		builtModels.Unlock()
	}
	whole := testenv.AllocsPerRun(20, func() { unkept(); piOfferedWhole("pi", ref) })
	lean := testenv.AllocsPerRun(20, func() { unkept(); piOfferedNow("pi", ref) })
	t.Logf("allocations per answer: whole list %.0f, entry %.0f", whole, lean)
	if lean*3 > whole {
		t.Errorf("from the entry %.0f allocations, from the whole list %.0f: a list built", lean, whole)
	}
}
