package provider

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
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
		got := modelsOff(c.ws, c.ws[c.at], all, func(m string) bool { return slices.Contains(c.serves, m) }, localIDs{})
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

// FakeshadowzZ on X: Devin's day and week count every model but its free
// ones (a plugin's notModels), and an account that serves only free ones
// had both marked, so its one card went from the tray panel, the Overview
// and the menu bar, and the panel's Arrange called it hidden with a Show
// that did nothing. The marks never take a provider away: a provider whose
// every card would be left with nothing is drawn whole, while an account
// beside another of its provider that still shows goes as before (Axel
// Burks), and so does one beside a card with a balance or an error.
func TestWithModelsOffKeepsTheProvider(t *testing.T) {
	foldHome(t)
	ms := []string{"swe-1.5", "claude-sonnet-4.6", "gpt-5.3"}
	free := []string{"swe-1.5"}
	// solo stands for Devin, whose id a test can't take
	solo := Provider{ID: "solo", Name: "Solo", Key: "d1", KeyName: "me", Chat: "https://solo.example.com/v1", Models: ms,
		AccountModels: map[string][]string{keyID("d1"): free}}
	pair := Provider{ID: "pair", Name: "Pair", Key: "p1", KeyName: "one", Chat: "https://pair.example.com/v1", Models: ms,
		Keys:          []KeyAccount{{Name: "two", Key: "p2"}},
		AccountModels: map[string][]string{keyID("p1"): free}}
	bal := Provider{ID: "bal", Name: "Bal", Key: "b1", KeyName: "one", Chat: "https://bal.example.com/v1", Models: ms,
		Keys:          []KeyAccount{{Name: "two", Key: "b2"}},
		AccountModels: map[string][]string{keyID("b1"): free, keyID("b2"): free}}
	saveAll(t, solo, pair, bal)
	paid := func() []QuotaWindow {
		var ws []QuotaWindow
		for _, n := range []string{"1 day", "7 days"} {
			w := QuotaWindow{Name: n}
			w.matches, w.models, w.notModels = windowMatches(nil, free)
			ws = append(ws, w)
		}
		return ws
	}
	qs := []SubscriptionQuota{
		{Provider: "solo", Windows: paid()},
		{Provider: "pair", User: "one", Windows: paid()},
		{Provider: "pair", User: "two", Windows: paid()},
		{Provider: "bal", User: "one", Windows: paid()},
		{Provider: "bal", User: "two", Balance: "$3.00"},
	}
	off := func(q SubscriptionQuota) (n int) {
		for _, w := range q.Windows {
			if w.ModelsOff {
				n++
			}
		}
		return n
	}
	out := WithModelsOff(qs)
	for i, want := range []int{0, 2, 0, 2, 0} {
		if got := off(out[i]); got != want {
			t.Errorf("card %d (%s %q): %d windows off, want %d", i, out[i].Provider, out[i].User, got, want)
		}
	}
	var shown []string
	for _, q := range ModelsShown(qs) {
		shown = append(shown, fmt.Sprintf("%s %q %d", q.Provider, q.User, len(q.Windows)))
	}
	if want := []string{`solo "" 2`, `pair "two" 2`, `bal "two" 0`}; !slices.Equal(shown, want) {
		t.Errorf("the menu bar's cards (provider, account, windows): %q, want %q", shown, want)
	}
	for _, q := range qs {
		if off(q) != 0 {
			t.Fatalf("the cached cards were written: %s %q", q.Provider, q.User)
		}
	}
}

// Axel Burks on Discord: a model listed by an id of the user's
// (SetModelID: the plugin's openrouter-4o listed as claude-opus-5.5) is
// checked on an account whose week the plugin binds to its own ids. The
// week counts it, so it stays on that account's card; read by the listed
// id alone it counted only openrouter-max, unchecked, and went. A quota
// group picked from the list binds the listed id, and holds as before.
func TestModelsOffReadsAModelByItsOwnID(t *testing.T) {
	foldHome(t)
	relay := Provider{ID: "relay", Name: "Relay", Key: "k1", KeyName: "one", Chat: "https://relay.example.com/v1",
		Models: []string{"openrouter-4o", "openrouter-mini", "openrouter-max"},
		Keys:   []KeyAccount{{Name: "two", Key: "k2"}},
		AccountModels: map[string][]string{
			keyID("k1"): {"openrouter-4o"},
			keyID("k2"): {"openrouter-mini"},
		}}
	saveAll(t, relay)
	if _, _, err := SetModelID("relay/openrouter-4o", "claude-opus-5.5"); err != nil {
		t.Fatal(err)
	}
	if p, err := Find("relay"); err != nil || !slices.Contains(p.AccountModels[keyID("k1")], "claude-opus-5.5") {
		t.Fatalf("key one's list after SetModelID: %v (%v)", p.AccountModels, err)
	}
	windows := func() []QuotaWindow {
		week := QuotaWindow{Name: "Week"}
		week.matches, week.models, week.notModels = windowMatches([]string{"openrouter-4o", "openrouter-max"}, nil)
		// a quota group's, as quotaGroupWindow binds it
		g := QuotaWindow{Name: "Opus"}
		g.matches, g.models, g.notModels = windowMatches([]string{"claude-opus-5.5"}, nil)
		return []QuotaWindow{{Name: "5 hours"}, week, g}
	}
	qs := []SubscriptionQuota{
		{Provider: "relay", User: "one", Windows: windows()},
		{Provider: "relay", User: "two", Windows: windows()},
	}
	out := WithModelsOff(qs)
	for i, want := range [][]string{nil, {"Week", "Opus"}} {
		var got []string
		for _, w := range out[i].Windows {
			if w.ModelsOff {
				got = append(got, w.Name)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("key %q: off %v, want %v", out[i].User, got, want)
		}
	}
	if ws := ModelsShown(qs)[0].Windows; len(ws) != 3 {
		t.Errorf("the menu bar's card of key one: %+v, want 5 hours, Week and Opus", ws)
	}
}

// plugins#1891 (keleus, Antigravity on Google AI Ultra): the menu bar
// showed one figure, "Gemini · Orchestrator (Argon)" at Gemini's week, for
// a card whose Usage shows two pools of a 5 hours and a 7 days each. The
// account's picks served neither pool's models, so both pools went, and so
// did every model's window but Orchestrator's, which the plugin made for a
// model the provider doesn't list: bound to nothing known, it stayed, and
// kept the provider from being drawn whole. A pool draws on what its
// members do, so a member whose models aren't known keeps its pool: what
// it spends isn't known either. The card is agy-cli's 0.1.192, as its
// usage made it of the account's groups.
func TestModelsOffKeepsAPoolAMemberStaysIn(t *testing.T) {
	foldHome(t)
	ms := []string{"gemini-4-hydrogen", "gemini-3.8-flash", "claude-opus-5-5", "gpt-oss-120b", "gemini-3.1-flash-image"}
	agy := Provider{ID: "agy", Name: "Antigravity (local agy CLI)", Key: "k1", KeyName: "API key", Chat: "https://agy.example.com/v1", Models: ms,
		AccountModels: map[string][]string{keyID("k1"): {"gemini-3.1-flash-image"}}}
	saveAll(t, agy)
	bound := func(w QuotaWindow, models ...string) QuotaWindow {
		w.matches, w.models, w.notModels = windowMatches(models, nil)
		return w
	}
	gemini := []string{"gemini-3.8-flash", "gemini-4-hydrogen", "gemini-pro-orchestrator-argon"}
	third := []string{"claude-opus-5-5", "gpt-oss-120b"}
	card := SubscriptionQuota{Provider: "agy", Plan: "Google AI Ultra", Windows: []QuotaWindow{
		bound(QuotaWindow{Name: "Claude Opus 5.5", Model: "claude-opus-5-5", Family: "Claude", Pool: "Claude & GPT"}, "claude-opus-5-5"),
		bound(QuotaWindow{Name: "Gemini 3.8 Flash", Model: "gemini-3.8-flash", Family: "Gemini", Pool: "Gemini", Used: 20.6}, "gemini-3.8-flash"),
		bound(QuotaWindow{Name: "Gemini 4 Hydrogen", Model: "gemini-4-hydrogen", Family: "Gemini", Pool: "Gemini", Used: 20.6}, "gemini-4-hydrogen"),
		bound(QuotaWindow{Name: "GPT-OSS 120B", Model: "gpt-oss-120b", Family: "GPT-OSS", Pool: "Claude & GPT"}, "gpt-oss-120b"),
		bound(QuotaWindow{Name: "Orchestrator (Argon)", Model: "gemini-pro-orchestrator-argon", Family: "Gemini", Pool: "Gemini", Used: 20.6}, "gemini-pro-orchestrator-argon"),
		bound(QuotaWindow{Name: "7 days", Pool: "Gemini", Aside: true, Used: 20.6, Span: 7 * 24 * time.Hour}, gemini...),
		bound(QuotaWindow{Name: "5 hours", Pool: "Gemini", Aside: true, Used: 2.8, Span: 5 * time.Hour}, gemini...),
		bound(QuotaWindow{Name: "7 days", Pool: "Claude & GPT", Aside: true, Span: 7 * 24 * time.Hour}, third...),
		bound(QuotaWindow{Name: "5 hours", Pool: "Claude & GPT", Aside: true, Span: 5 * time.Hour}, third...),
	}}
	var shown []string
	for _, w := range ModelsShown([]SubscriptionQuota{card})[0].Windows {
		shown = append(shown, w.LineName())
	}
	if want := []string{"Gemini · Orchestrator (Argon)", "Gemini · 7 days", "Gemini · 5 hours"}; !slices.Equal(shown, want) {
		t.Errorf("the menu bar's windows of the card: %q, want %q", shown, want)
	}
	// the same pool with its every member's models known and unpicked goes
	known := card
	known.Windows = slices.DeleteFunc(slices.Clone(card.Windows), func(w QuotaWindow) bool { return w.Model == "gemini-pro-orchestrator-argon" })
	for i, w := range known.Windows {
		if w.PoolWindow() && w.Pool == "Gemini" {
			known.Windows[i] = bound(w, gemini[:2]...)
		}
	}
	shown = nil
	for _, w := range ModelsShown([]SubscriptionQuota{known})[0].Windows {
		shown = append(shown, w.LineName())
	}
	// every window off: the provider is drawn whole (keepEachProvider)
	if len(shown) != len(known.Windows) {
		t.Errorf("with no member left unknown: %q, want the card whole", shown)
	}
}

// TonyRL on Discord: a provider set to Usage only (Select none, NoModels)
// serves no model on purpose, while its balance and usage are still read
// and shown (Provider.NoModels). Treating ServesNone as every model
// unchecked hid Claude Code's 7 days · Fable (and Opus / Sonnet) from the
// Overview and menu bar while 5 hours and 7 days stayed to keep the card
// from being drawn whole by keepEachProvider.
func TestWithModelsOffKeepsUsageOnly(t *testing.T) {
	foldHome(t)
	avail := []catalog.Model{
		{ID: "claude-opus-5-5"},
		{ID: "claude-sonnet-5-5"},
		{ID: "claude-fable-5-2"},
	}
	usageOnly := Provider{
		ID:            "cc",
		Name:          "Claude",
		Key:           "k1",
		KeyName:       "me",
		Chat:          "https://cc.example.invalid/v1",
		NoModels:      true,
		AccountModels: map[string][]string{keyID("k1"): {"claude-sonnet-5-5"}},
	}
	picked := Provider{
		ID:      "cc-picked",
		Name:    "Claude picked",
		Key:     "k2",
		KeyName: "me",
		Chat:    "https://cc-picked.example.invalid/v1",
		Models:  []string{"claude-sonnet-5-5"},
	}
	saveAll(t, usageOnly, picked)
	if err := catalog.SaveLive(usageOnly.ID, usageOnly.Chat, avail); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(picked.ID, picked.Chat, avail); err != nil {
		t.Fatal(err)
	}
	windows := func() []QuotaWindow {
		return []QuotaWindow{
			{Name: "5 hours"},
			{Name: "7 days"},
			{Name: "7 days · Opus", Model: "opus"},
			{Name: "7 days · Sonnet", Model: "sonnet"},
			{Name: "7 days · Fable", Model: "fable"},
		}
	}
	qs := []SubscriptionQuota{
		{Provider: usageOnly.ID, Windows: windows()},
		{Provider: picked.ID, Windows: windows()},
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
	if got := off(out[0]); got != nil {
		t.Errorf("usage-only provider marked windows off: %v, want none", got)
	}
	if got := len(ModelsShown(qs)[0].Windows); got != 5 {
		t.Errorf("usage-only ModelsShown kept %d windows, want all 5", got)
	}
	if got, want := off(out[1]), []string{"7 days · Opus", "7 days · Fable"}; !slices.Equal(got, want) {
		t.Errorf("picked provider off %v, want %v", got, want)
	}
}
