package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// ApocalypseYun on X: a plan capped at 90% held its free models too. A
// plugin that marks a model free but tells its windows without models
// (Command Code's, CatPaw's) has them count the paid ones alone: at the
// cap, or used up, the paid model is held and the free one goes on.
func TestFreeModelsLeaveAPluginsWindows(t *testing.T) {
	now := time.Now()
	read := func(windows string, models ...plugin.Model) Allowance {
		t.Helper()
		var u plugin.Usage
		if err := json.Unmarshal([]byte(`{"windows":[`+windows+`]}`), &u); err != nil {
			t.Fatal(err)
		}
		return allowanceOf(spareFreeModels(quotaOfPlugin(SubscriptionQuota{Provider: "plugin:x"}, u), models).Windows, now)
	}
	paid, free := plugin.Model{ID: "paid-1"}, plugin.Model{ID: "free-1", Free: true}
	caps := WindowCaps{All: 90}
	held := func(a Allowance, model string) bool { return a.CapHeld(model, caps, now) != nil }
	full := func(a Allowance, model string) bool { return !a.Full(model, 100, now).IsZero() }
	reset := `"resetsAt":"` + now.Add(20*time.Hour).UTC().Format(time.RFC3339) + `","span":604800`
	week := func(used string) string { return `{"name":"Week","used":` + used + `,` + reset + `}` }

	a := read(week("95"), paid, free)
	if !held(a, "paid-1") || held(a, "free-1") || held(a, "FREE-1") {
		t.Errorf("at the cap: paid held %v, want true; free held %v, want false", held(a, "paid-1"), held(a, "free-1"))
	}
	if used, _ := a.For("", now); used != 95 {
		t.Errorf("the account itself reads %v%% used, want 95", used)
	}
	a = read(week("100"), paid, free)
	if !full(a, "paid-1") || full(a, "free-1") {
		t.Errorf("used up: paid %v, want true; free %v, want false", full(a, "paid-1"), full(a, "free-1"))
	}

	// a free model's own window holds it still, and only it
	own := `{"name":"Free tokens","used":100,` + reset + `,"models":["free-1"]}`
	a = read(week("20")+","+own, paid, free)
	if full(a, "paid-1") || !full(a, "free-1") || !held(a, "free-1") {
		t.Errorf("the free model's own window: paid used up %v, free %v", full(a, "paid-1"), full(a, "free-1"))
	}

	// no model marked free, or every one: the window is about all of them
	other := plugin.Model{ID: "free-2", Free: true}
	for _, a := range []Allowance{read(week("95"), paid, plugin.Model{ID: "free-1"}), read(week("95"), free, other)} {
		if !held(a, "free-1") {
			t.Error("a window about every model holds one no longer")
		}
	}
}

// What the window leaves out is written down with it, so a reading that
// fails after it still lets the free model go on.
func TestFreeModelsLeaveAKeptWindow(t *testing.T) {
	claudeHome(t)
	forget := func() {
		lastQuotas.Lock()
		defer lastQuotas.Unlock()
		lastQuotas.m, lastQuotas.loaded = nil, false
	}
	forget()
	t.Cleanup(forget)
	models := []plugin.Model{{ID: "paid-1"}, {ID: "free-1", Free: true}}
	q := SubscriptionQuota{Provider: "plugin:x", User: "a@x", Windows: []QuotaWindow{{Name: "Week", Used: 95, Span: 7 * 24 * time.Hour, ResetSecs: 7200}}}
	keepLast(spareFreeModels(q, models), "a@x")
	forget()
	got := keepLast(SubscriptionQuota{Provider: "plugin:x", User: "a@x", Error: "HTTP 503"}, "a@x")
	if len(got.Windows) != 1 {
		t.Fatalf("kept %+v", got)
	}
	now := time.Now()
	a, caps := allowanceOf(got.Windows, now), WindowCaps{All: 90}
	if a.CapHeld("paid-1", caps, now) == nil || a.CapHeld("free-1", caps, now) != nil {
		t.Errorf("after a failed reading: paid held %v, want true; free held %v, want false",
			a.CapHeld("paid-1", caps, now) != nil, a.CapHeld("free-1", caps, now) != nil)
	}
}

// Through the plugin host: fake-1 is marked free, deepseek-v4-pro is not,
// and the plugin's window says no models.
func TestPluginHostFreeModelLeavesTheWindow(t *testing.T) {
	windows := filepath.Join(t.TempDir(), "windows.json")
	if err := os.WriteFile(windows, []byte(`{"a@fake": [{"name": "Week", "used": 95, "span": 604800}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_DEEPSEEK", "1")
	q, now := fakePluginUsage(t, windows)["a@fake"], time.Now()
	a, ok := routedAllowance("plugin:fakeco", "a@fake", q, now)
	if !ok {
		t.Fatalf("no allowance from %+v", q)
	}
	caps := WindowCaps{All: 90}
	if a.CapHeld("deepseek-v4-pro", caps, now) == nil || a.CapHeld("fake-1", caps, now) != nil {
		t.Errorf("deepseek-v4-pro held %v, want true; fake-1 held %v, want false",
			a.CapHeld("deepseek-v4-pro", caps, now) != nil, a.CapHeld("fake-1", caps, now) != nil)
	}
}

// The card still says a used-up week leaves its five hours nothing to
// spend, both counting the paid models; a window of another set isn't held.
func TestFreeModelsLeaveHeldWindowsHeld(t *testing.T) {
	now := time.Now()
	soon, later := now.Add(time.Hour), now.Add(72*time.Hour)
	five := QuotaWindow{Name: "5 hours", Used: 20, Span: 5 * time.Hour, ResetsAt: &soon}
	week := QuotaWindow{Name: "Week", Used: 100, Span: 7 * 24 * time.Hour, ResetsAt: &later}
	q := spareFreeModels(SubscriptionQuota{Provider: "plugin:x", User: "a@x", Windows: []QuotaWindow{five, week}},
		[]plugin.Model{{ID: "paid-1"}, {ID: "free-1", Free: true}})
	own := five
	own.Name = "Free tokens"
	own.matches, own.models, own.notModels = windowMatches([]string{"free-1"}, nil)
	q.Windows = append(q.Windows, own)
	got := WithHeldWindows([]SubscriptionQuota{q}, now)[0].Windows
	if got[0].HeldBy != "Week" || got[1].HeldBy != "" || got[2].HeldBy != "" {
		t.Errorf("held by %q, %q, %q; want Week and none", got[0].HeldBy, got[1].HeldBy, got[2].HeldBy)
	}
}
