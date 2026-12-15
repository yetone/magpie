package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// lmio07426558 on X: GPT-6.3 Astra's Persistent, which Codex offers, wasn't
// in magpie, and then (after v0.1.6375) wasn't at a relay's Astra either.
// Codex's catalog lists it on gpt-6.3-astra alone, and Codex offers it on
// every provider it asks on Responses but Bedrock and Vertex; magpie offers
// it the same: at OpenAI's own API and a relay or custom URL asking it on
// Responses (a ChatGPT account's list says it already), and nowhere else:
// not GPT-6.2 Astra, a Sol or Terra, a relay asking it on Chat or
// Anthropic's Messages only, Copilot, Bedrock or Vertex.
func TestPersistentOnAstraOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))

	for id, want := range map[string]bool{
		"gpt-6.3-astra": true, "openai/gpt-6.3-astra": true, "GPT-6.3-Astra": true, "gpt-6.3-astra-2026-12-10": true,
		"gpt-6.4-astra": true, "gpt-7-astra": true,
		"gpt-6.2-astra": false, "gpt-6-astra": false, "gpt-6.3-sol": false, "gpt-6.3-terra": false,
		"gpt-6.3-luna": false, "gpt-6.3-astra-mini": false, "claude-opus-5-5": false, "": false,
	} {
		if OffersPersistent(id) != want {
			t.Errorf("OffersPersistent(%q) = %v", id, !want)
		}
	}

	levels := []string{"low", "medium", "high", "xhigh", "max"}
	withUltra := append(slices.Clone(levels), "ultra")
	s := settings.Load()
	openai := Provider{ID: "openai", Responses: "https://api.openai.com/v1", Chat: "https://api.openai.com/v1"}
	if e := entryFor(openai, catalog.Model{ID: "gpt-6.3-astra", Efforts: levels}, s); !slices.Equal(e.Efforts, append(slices.Clone(withUltra), "persistent")) {
		t.Fatalf("openai/gpt-6.3-astra: %v", e.Efforts)
	}
	// the reporter's: a relay asked on Responses and Anthropic's Messages,
	// with Auto as its API; and one on Responses alone
	relay := Provider{ID: "relay", Responses: "https://relay.example/v1", Anthropic: "https://relay.example"}
	for _, p := range []Provider{relay, {ID: "custom", Responses: "https://llm.example.com/v1"}} {
		if e := entryFor(p, catalog.Model{ID: "gpt-6.3-astra", Efforts: levels}, s); !slices.Equal(e.Efforts, append(slices.Clone(withUltra), "persistent")) {
			t.Errorf("%s/gpt-6.3-astra: %v", p.ID, e.Efforts)
		}
		// the levels the provider editor offers to keep, and the
		// gateway's
		m := catalog.Model{ID: "gpt-6.3-astra", Efforts: levels}
		if got := p.ListedEfforts(m); !slices.Equal(got, append(slices.Clone(levels), "persistent")) {
			t.Errorf("%s: the editor's levels %v", p.ID, got)
		}
	}
	// the rest as they were: another model at OpenAI, the same model at a
	// relay asked on Chat or Anthropic's Messages only, Copilot, Bedrock
	// and Vertex
	for _, c := range []struct {
		p  Provider
		id string
	}{
		{openai, "gpt-6.2-astra"}, {openai, "gpt-6.3-sol"}, {relay, "gpt-6.3-sol"},
		{Provider{ID: "chatrelay", Chat: "https://relay.example/v1"}, "gpt-6.3-astra"},
		{Provider{ID: "msgrelay", Anthropic: "https://relay.example"}, "gpt-6.3-astra"},
		{Provider{ID: "copilot", Account: &Account{Agent: "copilot"}}, "gpt-6.3-astra"},
		{Provider{ID: "bedrock", Preset: "bedrock-mantle", Responses: "https://bedrock-mantle.us-east-1.api.aws/v1"}, "gpt-6.3-astra"},
		{Provider{ID: "vertex", Preset: VertexPreset, Chat: "https://aiplatform.googleapis.com/v1"}, "gpt-6.3-astra"},
	} {
		if e := entryFor(c.p, catalog.Model{ID: c.id, Efforts: levels}, s); !slices.Equal(e.Efforts, withUltra) {
			t.Errorf("%s/%s: %v", c.p.ID, c.id, e.Efforts)
		}
	}
	// the user set the relay's Astra to be asked on Anthropic's Messages,
	// which can't say it
	set := settings.Load()
	set.ModelAPIs = map[string]string{"relay/gpt-6.3-astra": "anthropic"}
	if err := settings.Save(set); err != nil {
		t.Fatal(err)
	}
	if e := entryFor(relay, catalog.Model{ID: "gpt-6.3-astra", Efforts: levels}, set); !slices.Equal(e.Efforts, withUltra) {
		t.Errorf("relay/gpt-6.3-astra on Messages: %v", e.Efforts)
	}
	if e := entryFor(openai, catalog.Model{ID: "gpt-6.3-astra"}, s); len(e.Efforts) != 0 {
		t.Errorf("openai/gpt-6.3-astra with no levels: %v", e.Efforts)
	}
	// a ChatGPT account's: as the backend lists it, once
	codex := Provider{ID: "codex", Account: &Account{Agent: "codex"}}
	own := append(slices.Clone(withUltra), "persistent")
	if e := entryFor(codex, catalog.Model{ID: "gpt-6.3-astra", Efforts: own}, s); !slices.Equal(e.Efforts, own) {
		t.Fatalf("codex/gpt-6.3-astra: %v", e.Efforts)
	}
}

// Codex sends Persistent to the ChatGPT backend as reasoning.effort
// "disabled"; another agent that read "persistent" in the account's list
// sends it as listed, which the backend doesn't take.
func TestCodexBodyPersistentIsDisabled(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(`{"models":[{"slug":"gpt-6.3-astra","model_messages":{"instructions_template":"You are Codex."}}]}`), 0o644)

	for in, want := range map[string]string{"persistent": "disabled", "disabled": "disabled", "max": "max", "ultra": "max", "high": "high"} {
		out := codexBody([]byte(`{"model":"gpt-6.3-astra","reasoning":{"effort":"` + in + `"},"input":"hi"}`))
		var m struct {
			Reasoning map[string]any `json:"reasoning"`
		}
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatal(err)
		}
		if m.Reasoning["effort"] != want {
			t.Errorf("%s: sent %v, want %s (%s)", in, m.Reasoning["effort"], want, out)
		}
	}
}
