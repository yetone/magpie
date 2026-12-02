package provider

import (
	"slices"
	"testing"
)

// Axel Burks on Discord: an account's windows on the Overview and in the
// menu bar follow the models it was checked for. A window of one model
// goes when that model is unchecked, a window several models share goes
// only when all of them are, and a window with no model, or one bound to
// models nothing lists, stays. The binding is the window's own (Model,
// a plugin's list, a pool's members), never its name.
func TestModelsOffRule(t *testing.T) {
	all := []string{"claude-opus-4-7", "claude-sonnet-4-6", "gemini-3-pro", "gemini-3-flash", "gpt-oss-120b"}
	shared := func(ms ...string) func(string) bool {
		return func(m string) bool { return slices.Contains(ms, m) }
	}
	// Antigravity's: a pool's own window and the per-model windows that
	// draw on it
	pool := []QuotaWindow{
		{Name: "5 hours", Pool: "Gemini"},
		{Name: "Gemini 3 Pro", Pool: "Gemini", Family: "Gemini", Model: "gemini-3-pro"},
		{Name: "Gemini 3 Flash", Pool: "Gemini", Family: "Gemini", Model: "gemini-3-flash"},
	}
	for _, c := range []struct {
		why    string
		ws     []QuotaWindow
		at     int
		serves []string
		off    bool
	}{
		{"one model's window, its model unchecked", []QuotaWindow{{Name: "7 days Opus", Model: "opus"}}, 0, []string{"claude-sonnet-4-6"}, true},
		{"one model's window, its model checked again", []QuotaWindow{{Name: "7 days Opus", Model: "opus"}}, 0, []string{"claude-opus-4-7"}, false},
		{"a list shared by two, one still checked", []QuotaWindow{{Name: "Claude & GPT", matches: shared("claude-opus-4-7", "gpt-oss-120b")}}, 0, []string{"gpt-oss-120b"}, false},
		{"a list shared by two, both unchecked", []QuotaWindow{{Name: "Claude & GPT", matches: shared("claude-opus-4-7", "gpt-oss-120b")}}, 0, []string{"claude-sonnet-4-6"}, true},
		{"a pool, one member still checked", pool, 0, []string{"gemini-3-flash"}, false},
		{"a pool, every member unchecked", pool, 0, []string{"claude-opus-4-7"}, true},
		{"a pool's member, its model unchecked", pool, 1, []string{"gemini-3-flash"}, true},
		{"the account's own window", []QuotaWindow{{Name: "5 hours"}}, 0, nil, false},
		{"a window bound to a model nothing lists", []QuotaWindow{{Name: "7 days Argon", Model: "argon"}}, 0, nil, false},
		{"a pool with no member known", []QuotaWindow{{Name: "7 days", Pool: "Gemini 4 Argon"}}, 0, nil, false},
		// named for Opus, bound to nothing: the name says nothing
		{"a window named for a model, not bound to it", []QuotaWindow{{Name: "7 days Opus"}}, 0, nil, false},
	} {
		got := modelsOff(c.ws, c.ws[c.at], all, func(m string) bool { return slices.Contains(c.serves, m) })
		if got != c.off {
			t.Errorf("%s: off %v, want %v", c.why, got, c.off)
		}
	}
}

// WithModelsOff end to end: each card judged by its own account's list
// (a key's, by KeyID), a provider with no list left whole, another
// magpie's card as sent, and the cached cards never written.
func TestWithModelsOffByAccount(t *testing.T) {
	foldHome(t)
	ms := []string{"glm-5.3", "glm-5.3-air", "deepseek-v4"}
	relay := Provider{ID: "relay", Name: "Relay", Key: "k1", KeyName: "one", Chat: "https://relay.example.com/v1", Models: ms,
		Keys:          []KeyAccount{{Name: "two", Key: "k2"}},
		AccountModels: map[string][]string{keyID("k1"): {"deepseek-v4"}, keyID("k2"): {"glm-5.3-air"}}}
	open := Provider{ID: "open", Name: "Open", Key: "k3", Chat: "https://open.example.com/v1", Models: ms}
	saveAll(t, relay, open)
	windows := func() []QuotaWindow {
		return []QuotaWindow{
			{Name: "5 hours"},
			{Name: "GLM", Model: "glm-5.3"}, // glm-5.3 and glm-5.3-air
			{Name: "DeepSeek", Model: "deepseek"},
		}
	}
	qs := []SubscriptionQuota{
		{Provider: "relay", User: "one", Windows: windows()},
		{Provider: "relay", User: "two", Windows: windows()},
		{Provider: "open", Windows: windows()},
		{Provider: "relay", User: "one", From: "other magpie", Windows: windows()},
	}
	off := func(q SubscriptionQuota) (names []string) {
		for _, w := range q.Windows {
			if w.ModelsOff {
				names = append(names, w.Name)
			}
		}
		return names
	}
	out := WithModelsOff(qs)
	for i, want := range [][]string{{"GLM"}, {"DeepSeek"}, nil, nil} {
		if got := off(out[i]); !slices.Equal(got, want) {
			t.Errorf("card %d (%s %q): off %v, want %v", i, out[i].Provider, out[i].User, got, want)
		}
	}
	for _, q := range qs {
		if got := off(q); got != nil {
			t.Fatalf("the cached cards were written: %s %q %v", q.Provider, q.User, got)
		}
	}
	shown := ModelsShown(qs)
	if got := len(shown[0].Windows); got != 2 || shown[0].Windows[1].Name != "DeepSeek" {
		t.Errorf("the menu bar's first card: %+v, want 5 hours and DeepSeek", shown[0].Windows)
	}
	if len(qs[0].Windows) != 3 {
		t.Fatalf("ModelsShown wrote the cached card: %+v", qs[0].Windows)
	}
}
