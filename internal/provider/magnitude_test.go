package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
)

// Magnitude (github.com/magnitudedev/magnitude, read at b970130) serves its
// API on port 10100 (docs/api/overview.mdx): Chat at /inference/v1 and
// Anthropic Messages under /inference/anthropic, with no key on this
// computer. Its /inference/v1/responses keeps a tool that isn't a function
// for the reply's shape only (inference/engine/serving/src/responses.rs,
// ResponseTool::Other), so Codex's custom apply_patch would never reach the
// model: the preset names Chat and Anthropic only, and Codex goes through
// magpie's Chat translation.
func TestMagnitudePreset(t *testing.T) {
	pr := Preset(MagnitudePreset)
	if pr == nil {
		t.Fatal("no magnitude preset")
	}
	if pr.Kind != KindLocal || !pr.NoKey || pr.KeysURL != "" || pr.Icon != "magnitude" {
		t.Fatalf("kind/noKey/keysURL/icon: %q %v %q %q", pr.Kind, pr.NoKey, pr.KeysURL, pr.Icon)
	}
	if pr.Chat != "http://localhost:10100/inference/v1" || pr.Responses != "" || pr.Anthropic != "http://localhost:10100/inference/anthropic" || pr.Decide != "" {
		t.Fatalf("endpoints: chat %q responses %q anthropic %q decide %q", pr.Chat, pr.Responses, pr.Anthropic, pr.Decide)
	}
	if pr.Note != "local server, port 10100 by default" {
		t.Fatalf("note: %q", pr.Note)
	}
	// another computer's Magnitude (network access, docs/api/network-access.mdx)
	// or an SSH tunnel's port: every URL moves, keeping its /inference path
	at, err := AtAddress(*pr, "192.168.1.20:10101")
	if err != nil || at.Chat != "http://192.168.1.20:10101/inference/v1" || at.Responses != "" || at.Anthropic != "http://192.168.1.20:10101/inference/anthropic" {
		t.Fatalf("at address: %q %q %q %v", at.Chat, at.Responses, at.Anthropic, err)
	}
	p, err := FromPreset(MagnitudePreset)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "magnitude" || p.Preset != "magnitude" || p.Icon != "magnitude" || p.Name != "Magnitude" {
		t.Fatalf("from preset: %+v", p)
	}
	if b := p.BillingKind(); b != "" {
		t.Fatalf("billing: %q, want none for a server on this computer", b)
	}
	if !p.OnThisDevice() {
		t.Fatal("a Magnitude at its default address isn't kept on this computer")
	}
}

// Magnitude's /inference/v1/models, written field for field as its
// standard_models handler serializes OpenAiModel (inference/service/api/
// src/lib.rs, open_ai_model): a model from its catalog (owned_by
// "magnitude", an hf: id with slashes in it) and one found in Ollama's
// folder (a local: id, the handler's own test row), each with the context it
// is served at as context_length. Not a captured reply: no Magnitude ran.
// magpie lists both, under their ids as written, with that window, asking
// at /inference/v1/models with no key.
func TestMagnitudeModels(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	body, err := os.ReadFile("testdata/magnitude-b970130-models.json")
	if err != nil {
		t.Fatal(err)
	}
	var paths, auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		auth = append(auth, r.Header.Get("Authorization"), r.Header.Get("X-Api-Key"))
		if r.URL.Path != "/inference/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}))
	defer srv.Close()
	p, err := FromPreset(MagnitudePreset)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.AtAddress(srv.URL); err != nil {
		t.Fatal(err)
	}
	models, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		"hf:unsloth/Qwen3.6-35B-A3B-GGUF/Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf": 65536,
		"local:model-q4_k_m:abababababab":                                 8192,
	}
	var ids []string
	for _, m := range models {
		ids = append(ids, m.ID)
		if w, ok := want[m.ID]; !ok || m.Context != w || m.Draws {
			t.Errorf("%s: context %d draws %v, want %d and a chat model", m.ID, m.Context, m.Draws, w)
		}
	}
	slices.Sort(ids)
	if len(ids) != 2 {
		t.Fatalf("models %v, want both of %v", ids, want)
	}
	if !slices.Contains(paths, "/inference/v1/models") {
		t.Fatalf("asked at %v, not /inference/v1/models", paths)
	}
	for _, h := range auth {
		if h != "" {
			t.Fatalf("asked with a key: %q", auth)
		}
	}
}
