package provider

import "testing"

// Perplexity's Orchestrator API (burp on Discord) is a vendor preset on a
// Perplexity API key: chat completions at /orchestrator/v1 and Anthropic's
// Messages at /orchestrator, no Responses (stateless, 400 on server-state
// fields), its own Decider preset left as it is.
func TestPerplexityPreset(t *testing.T) {
	p, err := FromPreset("perplexity")
	if err != nil {
		t.Fatal(err)
	}
	if p.Chat != "https://api.perplexity.ai/orchestrator/v1" || p.Anthropic != "https://api.perplexity.ai/orchestrator" || p.Responses != "" {
		t.Fatalf("endpoints: %q %q %q", p.Chat, p.Anthropic, p.Responses)
	}
	if p.Name != "Perplexity" || p.Icon != "perplexity-color" || p.KeysURL != "https://console.perplexity.ai/project/keys" {
		t.Fatalf("preset: %+v", p)
	}
	pr := Preset("perplexity")
	if pr.Kind != KindVendor || !pr.Hosts || pr.NoKey || pr.Decide != "" {
		t.Fatalf("kind %q hosts %v noKey %v decide %q", pr.Kind, pr.Hosts, pr.NoKey, pr.Decide)
	}
	if d := Preset("perplexity-decision"); d.Decide != "https://api.perplexity.ai/v1" || d.Chat != "" {
		t.Fatalf("the Decider preset changed: %+v", d)
	}
	im, why := imported("Perplexity", "k", endpoints{chat: "https://api.perplexity.ai/orchestrator/v1/"}, nil)
	if why != "" || im.Preset != "perplexity" {
		t.Fatalf("imported: %q %+v", why, im)
	}
}
