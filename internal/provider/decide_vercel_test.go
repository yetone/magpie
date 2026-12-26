package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// Vercel's public /v1/models, saved on 2026-12-01, marks Jev and Drex
// as evaluation models. They answer /v1/decisions on the chat key
// (vercel.com/docs/ai-gateway/openai-compat/decisions, #8377).
func TestVercelDecisionsDiscovery(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	body, err := os.ReadFile("testdata/vercel-decisions.json")
	if err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer vercel-key" {
			http.Error(w, "wrong catalog request", http.StatusBadRequest)
			return
		}
		w.Write(body)
	}))
	defer up.Close()
	old := http.DefaultClient.Transport
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	http.DefaultClient.Transport = rewrite{up}
	p, err := FromPreset("vercel")
	if err != nil {
		t.Fatal(err)
	}
	p.Key = "vercel-key"
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	for model, window := range map[string]int{"typesafe-ai/jev": 32000, "nace-ai/drex-max-v1.2": 262144} {
		t.Run(model, func(t *testing.T) {
			ms := p.DecisionModels()
			i := slices.IndexFunc(ms, func(m catalog.Model) bool { return m.ID == model })
			if i < 0 || !ms[i].Decides || ms[i].Context != window {
				t.Fatalf("decision model %s missing or lost its window: %+v", model, ms)
			}
			if !p.OnlyDecides(model) || !IsDecider("vercel/"+model) {
				t.Fatalf("%s not recognized as a decision-only model", model)
			}
			if ds := OfferedDeciders(nil); !slices.ContainsFunc(ds, func(e Entry) bool { return e.ID == "vercel/"+model }) {
				t.Fatalf("%s missing from the classifier picker: %+v", model, ds)
			}
			if routed, got, err := RouteDecider("vercel/" + model); err != nil || routed.Key != "vercel-key" || got != model {
				t.Fatalf("decision route: %q %q %v", routed.ID, got, err)
			}
			if es := providerEntries(); slices.ContainsFunc(es, func(e Entry) bool { return e.ID == "vercel/"+model }) {
				t.Fatalf("%s offered as a conversation model", model)
			}
		})
	}
	if p.DecidesModel("anthropic/claude-sonnet-4.6") || p.DecidesModel("nace-ai/drex-unlisted") {
		t.Fatal("chat or unlisted model classified as a decision model")
	}
	p.Models = []string{"nace-ai/drex-max-v1.2"}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if ds := OfferedDeciders(nil); len(ds) != 1 || ds[0].ID != "vercel/nace-ai/drex-max-v1.2" {
		t.Fatalf("classifier picks: %+v", ds)
	}
}

func TestVercelDecisionsSavedPreset(t *testing.T) {
	p := normalize(Provider{ID: "old-vercel", Preset: "vercel", Key: "vercel-key", Chat: "https://ai-gateway.vercel.sh/v1"})
	if got, err := p.DecideURL(context.Background()); err != nil || got != "https://ai-gateway.vercel.sh/v1/decisions" || p.DecideVia() != ViaOpenAI {
		t.Fatalf("saved preset's decision endpoint: %q %q %v", p.DecideVia(), got, err)
	}
	p.Decide = "https://ai-gateway.vercel.sh/v1/decisions/"
	if got, err := p.DecideURL(context.Background()); err != nil || got != "https://ai-gateway.vercel.sh/v1/decisions" || p.DecideVia() != ViaOpenAI {
		t.Errorf("%s: %q %q %v", p.Decide, p.DecideVia(), got, err)
	}
	// a /v1 the user set for Jev stays at the TypeSafe API, as before
	p.Decide = "https://ai-gateway.vercel.sh/v1"
	if got, err := ptrTo(normalize(p)).DecideURL(context.Background()); err != nil || got != "https://ai-gateway.vercel.sh/typesafe/v1/systemone" || p.DecideVia() != ViaVercel {
		t.Errorf("user's /v1: %q %q %v", p.DecideVia(), got, err)
	}
	p.Decide = "https://decisions.example/v1"
	if got := normalize(p).Decide; got != p.Decide {
		t.Fatalf("user's decision endpoint replaced: %q", got)
	}
}
