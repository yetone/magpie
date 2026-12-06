package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

func llamaCppFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// llama-server b13004's answers to GET /v1/models and POST /v1/systemone,
// with ggml-org-dev/tinylaya-for-testing-gguf loaded under --alias tinylaya
// (captured by qq01-hub for #9009).
func fakeLlamaCpp(t *testing.T) (string, func() []string) {
	t.Helper()
	models := llamaCppFixture(t, "llamacpp-decisions-models.json")
	systemone := llamaCppFixture(t, "llamacpp-systemone.json")
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write(models)
		case "/v1/systemone":
			var q struct {
				Model string `json:"model"`
			}
			if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
				t.Errorf("decode System One request: %v", err)
				return
			}
			mu.Lock()
			asked = append(asked, q.Model)
			mu.Unlock()
			_, _ = w.Write(systemone)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(asked)
	}
}

// A llama.cpp provider saved before its preset had System One gets its chat
// base as its decision base, at whatever address the user gave.
func TestLlamaCppSavedProviderGetsDecisionAPI(t *testing.T) {
	detectHome(t)
	base, _ := fakeLlamaCpp(t)
	if err := Save(Provider{ID: "llamacpp", Name: "llama.cpp", Preset: "llamacpp", Chat: base + "/v1"}); err != nil {
		t.Fatal(err)
	}
	p, err := Find("llamacpp")
	if err != nil {
		t.Fatal(err)
	}
	if p.Decide != base+"/v1" || !p.Decides() || p.DecideOnly() {
		t.Fatalf("saved llama.cpp provider: %+v", p)
	}
	// a System One URL the user gave stays theirs
	if err := Save(Provider{ID: "llamacpp-2", Name: "llama.cpp 2", Preset: "llamacpp", Chat: base + "/v1", Decide: "http://192.168.1.9:9931/v1"}); err != nil {
		t.Fatal(err)
	}
	if p, err := Find("llamacpp-2"); err != nil || p.Decide != "http://192.168.1.9:9931/v1" {
		t.Fatalf("user's System One URL: %+v %v", p, err)
	}
}

// The models llama-server marks as decision models are the provider's
// decision models, kept out of the agents' chat models, and asked at
// /v1/systemone.
func TestLlamaCppDecisionModels(t *testing.T) {
	detectHome(t)
	base, asked := fakeLlamaCpp(t)
	listed, err := listedLlamaCppDecide(llamaCppFixture(t, "llamacpp-decisions-models.json"))
	if err != nil || len(listed) != 1 || listed[0].ID != "tinylaya" {
		t.Fatalf("llama.cpp list parser: %+v %v", listed, err)
	}
	p := Provider{ID: "llamacpp", Name: "llama.cpp", Preset: "llamacpp", Chat: base + "/v1", Decide: base + "/v1"}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	found, err := Find("llamacpp")
	if err != nil {
		t.Fatal(err)
	}
	p = *found
	if !p.DecidesModel("tinylaya") || p.DecidesModel("chat-gguf") {
		t.Fatalf("decision models: decision=%v chat=%v", p.DecidesModel("tinylaya"), p.DecidesModel("chat-gguf"))
	}
	if got := p.DecisionModels(); len(got) != 1 || got[0].ID != "tinylaya" || ListedWindow(got[0]) != 4096 {
		t.Fatalf("listed decision models: %+v", got)
	}
	var deciders []string
	for _, e := range Deciders() {
		deciders = append(deciders, e.ID)
	}
	if !slices.Equal(deciders, []string{"llamacpp/tinylaya"}) {
		t.Fatalf("deciders: %v", deciders)
	}
	var agents []string
	for _, e := range providerEntries() {
		agents = append(agents, e.Model)
	}
	if len(agents) != 0 {
		t.Fatalf("agents' models: %v", agents)
	}
	if err := p.AskSystemOne(context.Background(), "tinylaya"); err != nil {
		t.Fatal(err)
	}
	if got := asked(); !slices.Equal(got, []string{"tinylaya"}) {
		t.Fatalf("System One requests: %v", got)
	}
}

func TestListedLlamaCppDecideBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name    string
		body    string
		want    []string
		wantErr bool
	}{
		{
			name: "no decisions",
			body: `{"object":"list","data":[{"id":"chat","architecture":{"output_modalities":["text"]}}]}`,
			want: []string{},
		},
		{
			name: "empty list",
			body: `{"object":"list","data":[]}`,
			want: []string{},
		},
		{
			name:    "missing data",
			body:    `{"object":"list"}`,
			wantErr: true,
		},
		{
			name:    "invalid JSON",
			body:    `{`,
			wantErr: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := listedLlamaCppDecide([]byte(tt.body))
			if (err != nil) != tt.wantErr {
				t.Fatalf("listedLlamaCppDecide() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			var ids []string
			for _, model := range got {
				ids = append(ids, model.ID)
			}
			if !slices.Equal(ids, tt.want) {
				t.Fatalf("model IDs: %v, want %v", ids, tt.want)
			}
		})
	}
}

func TestLlamaCppAddressMovesDecisionURL(t *testing.T) {
	pr, err := AtAddress(*Preset(LlamaCppPreset), "192.168.1.8:9931")
	if err != nil {
		t.Fatal(err)
	}
	if pr.Decide != "http://192.168.1.8:9931/v1" {
		t.Fatalf("preset decision URL: %q", pr.Decide)
	}
	p, _ := FromPreset(LlamaCppPreset)
	if err := p.AtAddress("192.168.1.8:9931"); err != nil {
		t.Fatal(err)
	}
	if p.Decide != "http://192.168.1.8:9931/v1" {
		t.Fatalf("provider decision URL: %q", p.Decide)
	}
}
