package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// 光明 (12-13): a provider added by its address alone at Volcengine Ark's
// Agent Plan asked /api/plan/v3/models, which the plan's key is answered
// 401 there, and showed no models but the error. A provider at one of
// Ark's plans lists that plan's models as the preset's own provider does,
// asking nothing; one at Ark's pay as you go, or at another vendor, still
// asks its list.
func TestCustomArkPlanListsThePlan(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.Header.Get("X-Host") == "ark.cn-beijing.volces.com" && r.URL.Path != "/api/v3/models" {
			// the plans' paths: what the Agent Plan's key is answered
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":{"code":"AuthenticationError","message":"the API key is invalid"}}`))
			return
		}
		w.Write([]byte(`{"data":[{"id":"doubao-seed-2-0-pro-260215"}]}`))
	}))
	t.Cleanup(srv.Close)
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = rewrite{srv}
	t.Cleanup(func() { http.DefaultClient.Transport = old })

	pr := Preset("volcengine")
	var coding, agent Region
	for _, r := range pr.Regions {
		switch r.ID {
		case "coding":
			coding = r
		case "agent":
			agent = r
		}
	}
	for _, c := range []struct {
		name                     string
		chat, responses, anthrop string
		want                     []string
		asks                     bool
	}{
		{"agent chat", agent.Chat, "", "", agent.Models, false},
		{"agent chat and responses", agent.Chat, agent.Responses, "", agent.Models, false},
		{"agent messages", "", "", agent.Anthropic, agent.Models, false},
		{"coding chat", coding.Chat, "", "", coding.Models, false},
		{"pay as you go", "https://ark.cn-beijing.volces.com/api/v3", "", "", []string{"doubao-seed-2-0-pro-260215"}, true},
		{"another vendor", "https://api.example.com/api/plan/v3", "", "", []string{"doubao-seed-2-0-pro-260215"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := Provider{ID: "ark-custom", Name: "Ark", Key: "plan-key", Chat: c.chat, Responses: c.responses, Anthropic: c.anthrop}
			if p.Preset != "" {
				t.Fatal("not a custom provider")
			}
			before := asked.Load()
			for _, step := range []struct {
				name string
				do   func() ([]catalog.Model, error)
			}{
				{"list", func() ([]catalog.Model, error) { return p.List(context.Background()) }},
				{"fetch", func() ([]catalog.Model, error) { return p.Fetch(context.Background()) }},
			} {
				ms, err := step.do()
				if err != nil || !slices.Equal(modelIDs(ms), c.want) {
					t.Errorf("%s: models %v, err %v; want %v", step.name, modelIDs(ms), err, c.want)
				}
			}
			if got := modelIDs(p.Available()); !slices.Equal(got, c.want) {
				t.Errorf("available %v, want %v", got, c.want)
			}
			if n := asked.Load() - before; (n > 0) != c.asks {
				t.Errorf("made %d model requests; want some: %v", n, c.asks)
			}
			if p.ListAsks() != c.asks {
				t.Errorf("ListAsks %v, want %v", p.ListAsks(), c.asks)
			}
		})
	}
	// the Agent Plan's embedding, drawing and video models come with it,
	// as the preset's provider has them
	p := Provider{ID: "ark-agent", Name: "Ark", Key: "plan-key", Chat: agent.Chat}
	if got := modelIDs(p.PlanEmbeddings()); !slices.Equal(got, agent.Embeddings) {
		t.Errorf("embeddings %v, want %v", got, agent.Embeddings)
	}
	if got := modelIDs(p.PlanDrawers()); !slices.Equal(got, agent.Drawers) {
		t.Errorf("drawers %v, want %v", got, agent.Drawers)
	}
	// a list the user pointed at is still asked
	p.ModelsURL = "https://ark.cn-beijing.volces.com/api/v3/models"
	ms, err := p.Fetch(context.Background())
	if err != nil || !slices.Equal(modelIDs(ms), []string{"doubao-seed-2-0-pro-260215"}) {
		t.Errorf("explicit list URL: %v, %v", modelIDs(ms), err)
	}
}
