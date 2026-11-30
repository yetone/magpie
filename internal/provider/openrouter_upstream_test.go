package provider

import (
	"context"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
)

type upstreamRT func(*http.Request) (*http.Response, error)

func (f upstreamRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func upstreamHome(t *testing.T) Provider {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	or, err := FromPreset("openrouter")
	if err != nil {
		t.Fatal(err)
	}
	or.ID, or.Key, or.Models = "openrouter", "sk-or-v1-test", []string{"deepseek/deepseek-chat-v3.1", "openai/gpt-5"}
	for _, p := range []Provider{or,
		{ID: "relay", Name: "Relay", Key: "k", Chat: "https://relay.example/v1", Models: []string{"deepseek/deepseek-chat-v3.1"}},
		{ID: "orr", Name: "OR by address", Key: "k", Anthropic: "https://OpenRouter.ai/api", Models: []string{"anthropic/claude-sonnet-5"}},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	p, err := Find("openrouter")
	if err != nil {
		t.Fatal(err)
	}
	return *p
}

// Only a key's provider at openrouter.ai picks an upstream for a model;
// the pick is kept by "provider/model", given back by "" or auto, and
// set from the model editor's prefs like the model's other settings.
func TestSetModelUpstream(t *testing.T) {
	or := upstreamHome(t)
	if !or.PicksUpstream() {
		t.Fatal("the OpenRouter preset picks no upstream")
	}
	if p, _ := Find("orr"); !p.PicksUpstream() {
		t.Error("a provider whose Messages API is at openrouter.ai picks no upstream")
	}
	if p, _ := Find("relay"); p.PicksUpstream() {
		t.Error("a relay picks an upstream at OpenRouter")
	}
	if err := SetModelUpstream("relay/deepseek/deepseek-chat-v3.1", "deepinfra"); err == nil {
		t.Error("a relay's model was given an upstream")
	}
	if err := SetModelUpstream("openrouter/deepseek/deepseek-chat-v3.1", "deep infra"); err == nil {
		t.Error("a slug with a space was kept")
	}
	if err := SetModelUpstream("openrouter/deepseek/deepseek-chat-v3.1", "DeepInfra/FP4"); err != nil {
		t.Fatal(err)
	}
	if got := ModelUpstream("openrouter", "deepseek/deepseek-chat-v3.1"); got != "deepinfra/fp4" {
		t.Errorf("kept %q", got)
	}
	if got := ModelUpstream("openrouter", "openai/gpt-5"); got != "" {
		t.Errorf("another model has %q", got)
	}
	auto := "auto"
	if err := SetModelPrefs("openrouter", map[string]ModelPref{"deepseek/deepseek-chat-v3.1": {Upstream: &auto}}); err != nil {
		t.Fatal(err)
	}
	if got := ModelUpstream("openrouter", "deepseek/deepseek-chat-v3.1"); got != "" {
		t.Errorf("auto left %q", got)
	}
	sf := "siliconflow/fp8"
	if err := SetModelPrefs("openrouter", map[string]ModelPref{"openai/gpt-5": {Upstream: &sf}}); err != nil {
		t.Fatal(err)
	}
	if got := ModelUpstream("openrouter", "openai/gpt-5"); got != sf {
		t.Errorf("prefs kept %q", got)
	}
	ctx := WithModel(context.Background(), "openrouter", "openai/gpt-5")
	if got := or.UpstreamOf(ctx, Chat); got != sf {
		t.Errorf("UpstreamOf chat = %q", got)
	}
	if got := or.UpstreamOf(ctx, Gemini); got != "" {
		t.Errorf("UpstreamOf gemini = %q", got)
	}
}

// The Upstream menu's list is OpenRouter's public endpoints of the
// model's own id, read from its real reply (deepseek/deepseek-chat-v3.1,
// 2026-11-30), with no key sent and nothing reaching the network.
func TestOpenRouterEndpoints(t *testing.T) {
	or := upstreamHome(t)
	fixture, err := os.ReadFile("testdata/openrouter_endpoints.json")
	if err != nil {
		t.Fatal(err)
	}
	var asked []*http.Request
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = upstreamRT(func(r *http.Request) (*http.Response, error) {
		asked = append(asked, r)
		if r.URL.Host != "openrouter.ai" || r.URL.Path != "/api/v1/models/deepseek/deepseek-chat-v3.1/endpoints" {
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(fixture))), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultClient.Transport = old })

	got, err := or.OpenRouterEndpoints(context.Background(), "deepseek/deepseek-chat-v3.1")
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0].Header.Get("Authorization") != "" {
		t.Fatalf("asked %d times, key %q", len(asked), asked[0].Header.Get("Authorization"))
	}
	var slugs []string
	for _, u := range got {
		slugs = append(slugs, u.Slug)
	}
	if !slices.Equal(slugs, []string{"deepinfra/fp4", "siliconflow/fp8", "coreweave/fp8"}) {
		t.Fatalf("slugs %v", slugs)
	}
	if u := got[0]; u.Name != "DeepInfra" || u.Quant != "fp4" || u.Context == 0 || u.Input < 0.249 || u.Input > 0.251 || u.Output <= 0 {
		t.Errorf("first %+v", u)
	}
	if _, err := or.OpenRouterEndpoints(context.Background(), "openai/gpt-5"); err == nil {
		t.Error("a 404 read as a list")
	}
	relay, err := Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	asked = nil
	if _, err := relay.OpenRouterEndpoints(context.Background(), "deepseek/deepseek-chat-v3.1"); err == nil || len(asked) != 0 {
		t.Errorf("a relay's model was looked up at OpenRouter: %v, %d asked", err, len(asked))
	}
}
