package provider

import "testing"

// Meta's Model API (X, onezion12344) is a vendor preset at api.meta.ai/v1,
// Chat Completions and Responses: its Messages API turns away fields Claude
// Code sends, so it is no Anthropic endpoint, and Claude Code's requests
// are translated.
func TestMetaModelAPIPreset(t *testing.T) {
	p, err := FromPreset("meta")
	if err != nil {
		t.Fatal(err)
	}
	if p.Chat != "https://api.meta.ai/v1" || p.Responses != "https://api.meta.ai/v1" || p.Anthropic != "" {
		t.Fatalf("endpoints: %q %q %q", p.Chat, p.Responses, p.Anthropic)
	}
	if p.Name != "Meta Model API" || p.Icon != "meta-color" || p.KeysURL != "https://dev.meta.ai" {
		t.Fatalf("preset: %+v", p)
	}
	pr := Preset("meta")
	if pr.Kind != KindVendor || pr.NoKey || pr.Catalog != "meta" || pr.Short != "Meta" {
		t.Fatalf("kind %q noKey %v catalog %q short %q", pr.Kind, pr.NoKey, pr.Catalog, pr.Short)
	}
	// an entry another app has at the Model API is the preset
	im, why := imported("Meta", "k", endpoints{chat: "https://api.meta.ai/v1/"}, nil)
	if why != "" || im.Preset != "meta" || im.Icon != "meta-color" || im.Anthropic != "" {
		t.Fatalf("imported: %q %+v", why, im)
	}
}
