package catalog

import (
	"testing"
)

// Kelen_Yc on X (12-11): a relay's models Usage counted at no price, as
// "15 models unpriced", each a known model under the relay's own name.
// Each is offered the model it is.
func TestLikeliestFindsTheRenamedModel(t *testing.T) {
	known := []string{
		"claude-opus-5", "claude-opus-5.5", "claude-sonnet-5",
		"gemini-4-neon", "gemini-4-neon-flash",
		"gpt-6-astra", "gpt-6-astra-pro", "gpt-6",
		"mimo-v2-pro", "mimo-v2.6-pro", "mimo-v2.6-flash",
		"hy4", "qwen3-max", "deepseek-v4.1-flash", "gpt-5.5",
	}
	for id, want := range map[string]string{
		// the reporter's
		"gemini-4-neon-cc-format":         "gemini-4-neon",
		"gpt-6-astra-cc-format":           "gpt-6-astra",
		"claude-opus-5-5-medium-thinking": "claude-opus-5.5",
		"hy4std":                          "hy4",
		"hy4":                             "hy4",
		"mimo-v2.5-pro":                   "mimo-v2.6-pro",
		// a model whose own id ends in a tail word is itself
		"qwen3-max":       "qwen3-max",
		"gpt-6-astra-pro": "gpt-6-astra-pro",
		// a provider's prefix, a bracketed level, a colon, a channel word
		"relay/Gemini-4-Neon-CC-Format":  "gemini-4-neon",
		"gpt-6-astra(high)":              "gpt-6-astra",
		"gemini-4-neon-flash:free":       "gemini-4-neon-flash",
		"nyro-gpt-5.5":                   "gpt-5.5",
		"claude-deepseek-v4.1-flash":     "deepseek-v4.1-flash",
		"gemini-4-neon-flash-thinking":   "gemini-4-neon-flash",
		"gemini-4-neon-preview-thinking": "gemini-4-neon",
		// the longest known id it begins with, a word after it
		"gemini-4-neon-xyz": "gemini-4-neon",
	} {
		got, ok := Likeliest(id, known)
		if !ok || got != want {
			t.Errorf("Likeliest(%q) = %q %v, want %q", id, got, ok, want)
		}
	}
	// what follows the known id is another version, not a word about it,
	// and a name with no version in it names no model
	for _, id := range []string{"claude-opus-5-7-x", "gpt", "something-else", "", "  "} {
		if got, ok := Likeliest(id, known); ok {
			t.Errorf("Likeliest(%q) = %q, want none", id, got)
		}
	}
	if got, ok := Likeliest("gemini-4-neon", nil); ok {
		t.Errorf("nothing known, offered %q", got)
	}
}

const madeCatalog = `{
  "google": {"models": {
    "gemini-4-neon": {"id":"gemini-4-neon","name":"Gemini 4 Neon","cost":{"input":3,"output":15}},
    "gemini-free": {"id":"gemini-free","cost":{"input":0,"output":0}}
  }},
  "xiaomi": {"models": {
    "mimo-v2.6-pro": {"id":"mimo-v2.6-pro","canonical_model_id":"xiaomi/mimo-v2.6-pro","cost":{"input":0.435,"output":1.74}}
  }},
  "tencent-tokenhub": {"models": {
    "hy4": {"id":"hy4","canonical_model_id":"tencent/hy4","cost":{"input":0.2,"output":0.8}},
    "mimo-v2.5-pro": {"id":"mimo-v2.5-pro","canonical_model_id":"xiaomi/mimo-v2.5-pro","cost":{"input":9,"output":9}}
  }},
  "somerelay": {"models": {
    "gemini-4-neon": {"id":"gemini-4-neon","canonical_model_id":"google/gemini-4-neon","cost":{"input":99,"output":99}},
    "relay-only": {"id":"relay-only","canonical_model_id":"other/relay-only","cost":{"input":1,"output":1}}
  }}
}`

// The models offered are the ones their maker sells at a price: a maker
// preset's priced models, and what a maker's own API lists; never a
// reseller's price or a model only a relay names.
func TestMadeModelsAreTheMakersPriced(t *testing.T) {
	writeCatalog(t, madeCatalog)
	got := map[string]float64{}
	for _, m := range MadeModels([]string{"google"}) {
		got[m.ID] = m.Price.Input
	}
	want := map[string]float64{"gemini-4-neon": 3, "mimo-v2.6-pro": 0.435, "hy4": 0.2}
	if len(got) != len(want) {
		t.Fatalf("MadeModels = %v, want %v", got, want)
	}
	for id, in := range want {
		if got[id] != in {
			t.Errorf("%s at %v, want %v (%v)", id, got[id], in, got)
		}
	}
	// a second call is the same, and a copy the caller can't spoil
	a := MadeModels([]string{"google"})
	a[0].ID = "spoilt"
	if b := MadeModels([]string{"google"}); b[0].ID == "spoilt" {
		t.Fatal("MadeModels handed out its memo")
	}
}
