package provider

import (
	"slices"
	"testing"
)

// chen on Discord: a Routing seat of a WorkBuddy AI account routed
// minimax-m4 said the deepseek-v4.1-flash day's tokens, a window the
// plugin binds to that model alone. The card now says which of its
// account's models each such window counts, so the seat shows its own
// model's: the plugin's list and a Model word each bind theirs, a window
// with no binding (the credits) or one bound to a model nothing lists
// says nothing, and a model listed by an id of the user's is named by
// both ids. Another magpie's card and a card with no bound window are as
// they were, and the cached cards are never written.
func TestWithModelScope(t *testing.T) {
	foldHome(t)
	wb := Provider{ID: "wb", Name: "WB", Key: "k1", KeyName: "one", Chat: "https://wb.example.com/v1",
		Models: []string{"minimax-m4", "deepseek-v4.1-flash", "claude-opus-4-7", "glm-5.3"}}
	plain := Provider{ID: "plain", Name: "Plain", Key: "k2", Chat: "https://plain.example.com/v1", Models: []string{"glm-5.3"}}
	saveAll(t, wb, plain)
	liveFree(t, "wb", `{"models":[{"id":"deepseek-v4.1-flash","free":true},{"id":"minimax-m4"},{"id":"claude-opus-4-7"},{"id":"glm-5.3"}]}`)
	if _, _, err := SetModelID("wb/glm-5.3", "my-glm"); err != nil {
		t.Fatal(err)
	}
	windows := func() []QuotaWindow {
		tokens := QuotaWindow{Name: "deepseek-v4.1-flash tokens (est.)"}
		tokens.matches, tokens.models, tokens.notModels = windowMatches([]string{"deepseek-v4.1-flash"}, nil)
		glm := QuotaWindow{Name: "GLM"}
		glm.matches, glm.models, glm.notModels = windowMatches([]string{"glm-5.3"}, nil)
		return []QuotaWindow{
			{Name: "Total credits"},
			tokens,
			{Name: "7 days Opus", Model: "opus"},
			glm,
			{Name: "7 days Argon", Model: "argon"},
		}
	}
	qs := []SubscriptionQuota{
		{Provider: "wb", User: "one", Plan: "Free", Windows: windows()},
		{Provider: "wb", User: "one", From: "other magpie", Windows: windows()},
		{Provider: "plain", Windows: []QuotaWindow{{Name: "5 hours"}}},
	}
	out := WithModelScope(qs)
	got := map[string][]string{}
	for _, w := range out[0].Windows {
		got[w.Name] = w.ForModels
	}
	for name, want := range map[string][]string{
		"Total credits":                     nil,
		"deepseek-v4.1-flash tokens (est.)": {"deepseek-v4.1-flash"},
		"7 days Opus":                       {"claude-opus-4-7"},
		"GLM":                               {"my-glm", "glm-5.3"},
		"7 days Argon":                      nil,
	} {
		if !slices.Equal(got[name], want) {
			t.Errorf("%s counts %q, want %q", name, got[name], want)
		}
	}
	if m := out[0].Models; !slices.Contains(m, "minimax-m4") || !slices.Contains(m, "deepseek-v4.1-flash") ||
		!slices.Contains(m, "my-glm") || !slices.Contains(m, "glm-5.3") {
		t.Errorf("the card's models %q: want minimax-m4, deepseek-v4.1-flash and both of glm's ids", m)
	}
	if !slices.Equal(out[0].FreeModels, []string{"deepseek-v4.1-flash"}) {
		t.Errorf("the card's freeModels %q, want [%q]", out[0].FreeModels, "deepseek-v4.1-flash")
	}
	for i := 1; i < len(out); i++ {
		if out[i].Models != nil || slices.ContainsFunc(out[i].Windows, func(w QuotaWindow) bool { return w.ForModels != nil }) {
			t.Errorf("card %d (%s %q) was marked: %+v", i, out[i].Provider, out[i].From, out[i])
		}
	}
	for _, q := range qs {
		if q.Models != nil || slices.ContainsFunc(q.Windows, func(w QuotaWindow) bool { return w.ForModels != nil }) {
			t.Fatalf("the cached cards were written: %s %q", q.Provider, q.From)
		}
	}
}
