package provider

import (
	"context"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// The ChatGPT API account offers Fast and Ultrafast where OpenAI's list for
// the sign-in says it serves them, the service_tier values Codex's /fast
// sends (#7493, ciao-zh and Gaoshou101; an X report asked for Fast on it in
// model settings and groups), and nowhere else: a model it lists without
// one, and Codex's models magpie adds to its list, whose tiers are the
// ChatGPT backend's, are offered neither, so nothing is sent upstream that
// its list didn't name. The list is #7493's, as OpenAI gave it on v0.1.4445.
func TestChatGPTAPIOffersItsListsTiers(t *testing.T) {
	claudeHome(t)
	f := newFakeOpenAI(t)
	f.list = `{"models":[
		{"slug":"gpt-6.2-sol","visibility":"list","service_tiers":[{"id":"priority"},{"id":"ultrafast"}]},
		{"slug":"gpt-6.1-sol","visibility":"list","service_tiers":[{"id":"priority"}]},
		{"slug":"gpt-5.4-mini","visibility":"list"}]}`
	// Codex's list, with tiers on a model the API's list leaves out
	if err := catalog.SaveLive("codex", CodexBase, []catalog.Model{{ID: "gpt-6-luna", Tiers: []string{"priority", "ultrafast"}}}); err != nil {
		t.Fatal(err)
	}
	signInVia(t, f, "oaiapp_123", same)

	p, err := Find(ChatGPTAPIID)
	if err != nil {
		t.Fatal(err)
	}
	ms, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == "gpt-6-luna" }) {
		t.Fatal("Codex's gpt-6-luna should be added to the account's list")
	}
	ultra := UltraModels()
	for _, c := range []struct {
		model       string
		fast, ultra bool
	}{
		{"gpt-6.2-sol", true, true},
		{"gpt-6.1-sol", true, false},
		{"gpt-5.4-mini", false, false},
		{"gpt-6-luna", false, false}, // Codex's tiers, not the API's
	} {
		if got := CanFast(*p, c.model); got != c.fast {
			t.Errorf("%s: CanFast = %v, want %v", c.model, got, c.fast)
		}
		if got := UltraOn(*p, c.model, ultra); got != c.ultra {
			t.Errorf("%s: UltraOn = %v, want %v", c.model, got, c.ultra)
		}
	}
}
