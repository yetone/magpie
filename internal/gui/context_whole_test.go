package gui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// mysterysqwq (plugins#2380): no GPT model was marked 1M. models.dev
// gives GPT-5.4 and later {context:1050000, input:922000}, and the window
// magpie keeps is the input limit, so the context badge (from 1M up) never
// showed. A model's row now carries the whole window beside it, what the
// badge says. Claude's 1M and Gemini's 1,048,576, one window each in
// models.dev, carry none and are marked as before, and so does a window
// the user set that models.dev gives as no model's input limit.
func TestProviderModelCarriesWholeWindow(t *testing.T) {
	sandboxHome(t)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "openai":{"id":"openai","name":"OpenAI","npm":"@ai-sdk/openai","models":{
	    "gpt-6.2-sol":{"id":"gpt-6.2-sol","name":"GPT-6.2 Sol","tool_call":true,"release_date":"2026-11-10","modalities":{"input":["text","image"],"output":["text"]},"limit":{"context":1050000,"input":922000,"output":128000}},
	    "gpt-5.5-mini":{"id":"gpt-5.5-mini","name":"GPT-5.5 Mini","tool_call":true,"release_date":"2026-05-10","modalities":{"input":["text"],"output":["text"]},"limit":{"context":400000,"input":272000,"output":128000}}}},
	  "anthropic":{"id":"anthropic","name":"Anthropic","npm":"@ai-sdk/anthropic","models":{
	    "claude-opus-5-5":{"id":"claude-opus-5-5","name":"Claude Opus 5.5","tool_call":true,"release_date":"2026-10-01","modalities":{"input":["text"],"output":["text"]},"limit":{"context":1000000,"output":128000}}}},
	  "google":{"id":"google","name":"Google","npm":"@ai-sdk/google","models":{
	    "gemini-3.5-pro":{"id":"gemini-3.5-pro","name":"Gemini 3.5 Pro","tool_call":true,"release_date":"2026-09-01","modalities":{"input":["text"],"output":["text"]},"limit":{"context":1048576,"input":1048576,"output":65536}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)

	ids := []string{"gpt-6.2-sol", "gpt-5.5-mini", "claude-opus-5-5", "gemini-3.5-pro"}
	relay := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: ids}
	mine := provider.Provider{ID: "mine", Name: "Mine", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-6.2-sol"},
		Contexts: map[string]int{"gpt-6.2-sol": 272000}}
	for _, p := range []provider.Provider{relay, mine} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	rows := func(p provider.Provider) map[string]modelJSON {
		out := map[string]modelJSON{}
		for _, m := range providerInfo(p, nil).Models {
			out[m.ID] = m
		}
		return out
	}
	got := rows(relay)
	for id, want := range map[string][2]int{
		"gpt-6.2-sol":     {922000, 1050000},
		"gpt-5.5-mini":    {272000, 400000},
		"claude-opus-5-5": {1000000, 0},
		"gemini-3.5-pro":  {1048576, 0},
	} {
		if m := got[id]; m.Context != want[0] || m.Whole != want[1] {
			t.Errorf("relay/%s: context %d whole %d; want %d and %d", id, m.Context, m.Whole, want[0], want[1])
		}
	}
	if m := rows(mine)["gpt-6.2-sol"]; m.Context != 272000 || m.Whole != 0 {
		t.Errorf("a window the user set: context %d whole %d; want 272000 and none", m.Context, m.Whole)
	}
}
