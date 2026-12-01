package provider

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// Fireworks Nexus (CNSA0422 on X) is the platform's /inference API with a
// key from nexus.fireworks.ai, on all three APIs. Pro and Team refuse every
// model but `auto` (docs.fireworks.ai/nexus/open-models: 403), so `auto` is
// its list, and no list is asked for: the platform's would offer models the
// plan refuses.
func TestFireworksNexusPreset(t *testing.T) {
	detectHome(t)
	p, err := FromPreset("fireworks-nexus")
	if err != nil {
		t.Fatal(err)
	}
	if p.Chat != "https://api.fireworks.ai/inference/v1" || p.Responses != "https://api.fireworks.ai/inference/v1" ||
		p.Anthropic != "https://api.fireworks.ai/inference" {
		t.Fatalf("endpoints %q %q %q", p.Chat, p.Responses, p.Anthropic)
	}
	if p.KeysURL != "https://nexus.fireworks.ai/settings/api-keys" {
		t.Fatalf("keys at %q", p.KeysURL)
	}
	if pr := Preset("fireworks-nexus"); !slices.Equal(pr.HeaderHints, []string{"x-anthropic-api-key", "x-openai-api-key"}) {
		t.Fatalf("header hints %v", pr.HeaderHints)
	}
	asked := false
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = true
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"object":"list","data":[{"id":"accounts/fireworks/models/glm-5p3","object":"model"}]}`))
	}))
	defer up.Close()
	p.Key = "fw_test"
	p.Chat, p.Responses, p.Anthropic = up.URL+"/inference/v1", up.URL+"/inference/v1", up.URL+"/inference"
	for name, list := range map[string]func() ([]string, error){
		"fetch": func() ([]string, error) { ms, err := p.fetch(t.Context()); return modelIDs(ms), err },
		"all":   func() ([]string, error) { ms, err := p.ListAll(t.Context()); return modelIDs(ms), err },
	} {
		got, err := list()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.Equal(got, []string{"auto"}) {
			t.Fatalf("%s: models %v", name, got)
		}
	}
	if asked {
		t.Fatal("the platform's /models was asked")
	}
}

// Nexus Auto holds 1,048,575 tokens, replies with up to 131,072 and takes
// images, as Fireworks' Nexus CLI writes it into OpenCode, VS Code and
// DeepSeek Harness (docs.fireworks.ai/nexus/harnesses/*). models.dev gives
// no window for a model named auto, so agents were told none and fell back
// on their own defaults: Kimi Code's 128K (CNSA0422 on X). The catalog's
// entry, which every agent's config and /v1/models read, says Fireworks'
// numbers; a window and Max output the user set still win; another
// provider's `auto` is left as it was.
func TestFireworksNexusAutoLimits(t *testing.T) {
	detectHome(t)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	p, err := FromPreset("fireworks-nexus")
	if err != nil {
		t.Fatal(err)
	}
	p.ID, p.Key = "fireworks-nexus", "fw_test"
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	// a relay of the user's own serving a router it calls auto
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example.invalid/v1", Key: "k", Models: []string{"auto"}}); err != nil {
		t.Fatal(err)
	}
	entry := func(id string) Entry {
		t.Helper()
		for _, e := range Catalog() {
			if e.ID == id {
				return e
			}
		}
		t.Fatalf("no catalog entry %s", id)
		return Entry{}
	}
	if e := entry("fireworks-nexus/auto"); e.Context != 1_048_575 || e.Output != 131_072 || !e.Images {
		t.Fatalf("Nexus auto told agents context %d, output %d, images %v; want 1048575, 131072, true", e.Context, e.Output, e.Images)
	}
	if e := entry("relay/auto"); e.Context != 0 || e.Output != 0 || e.Images {
		t.Fatalf("another provider's auto told agents context %d, output %d, images %v; want Nexus's facts kept to Nexus", e.Context, e.Output, e.Images)
	}

	// the user's own window and Max output stand over Fireworks'
	q, err := Find("fireworks-nexus")
	if err != nil {
		t.Fatal(err)
	}
	q.Contexts = map[string]int{"auto": 200_000}
	if err := Save(*q); err != nil {
		t.Fatal(err)
	}
	if err := SetModelOutput("fireworks-nexus/auto", 64_000); err != nil {
		t.Fatal(err)
	}
	if e := entry("fireworks-nexus/auto"); e.Context != 200_000 || e.Output != 64_000 {
		t.Fatalf("with the user's 200000 / 64000 set, Nexus auto told agents %d / %d", e.Context, e.Output)
	}
}
