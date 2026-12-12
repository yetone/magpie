package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// plugins#2380: the model picker marks a model by the window prompt and
// reply share, as the Providers list does: gpt-6.2-sol's 1,050,000 beside
// its 922,000 input limit. A model with one window in models.dev, or a
// window the user set, has no Whole.
func TestPickerOptionCarriesWholeWindow(t *testing.T) {
	syncHome(t)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "openai":{"id":"openai","name":"OpenAI","npm":"@ai-sdk/openai","models":{
	    "gpt-6.2-sol":{"id":"gpt-6.2-sol","name":"GPT-6.2 Sol","tool_call":true,"release_date":"2026-11-10","modalities":{"input":["text","image"],"output":["text"]},"limit":{"context":1050000,"input":922000,"output":128000}}}},
	  "anthropic":{"id":"anthropic","name":"Anthropic","npm":"@ai-sdk/anthropic","models":{
	    "claude-opus-5-5":{"id":"claude-opus-5-5","name":"Claude Opus 5.5","tool_call":true,"release_date":"2026-10-01","modalities":{"input":["text"],"output":["text"]},"limit":{"context":1000000,"output":128000}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-6.2-sol", "claude-opus-5-5"}},
		{ID: "mine", Name: "Mine", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-6.2-sol"}, Contexts: map[string]int{"gpt-6.2-sol": 272000}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string][2]int{
		"relay/gpt-6.2-sol":     {922000, 1050000},
		"relay/claude-opus-5-5": {1000000, 0},
		"mine/gpt-6.2-sol":      {272000, 0},
	}
	seen := 0
	for _, o := range viaMagpie("opencode", "") {
		w, ok := want[o.Ref]
		if !ok {
			continue
		}
		seen++
		if o.Context != w[0] || o.Whole != w[1] {
			t.Errorf("%s: context %d whole %d; want %d and %d", o.Ref, o.Context, o.Whole, w[0], w[1])
		}
	}
	if seen != len(want) {
		t.Fatalf("saw %d of %d models in the picker", seen, len(want))
	}
}
