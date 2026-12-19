package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// spendCapsHome is a sandbox HOME with two providers of keys: "ds" with
// a budget of $5 a day and its key "main" capped at ¥70 a month (at 7
// yuan a dollar, $10), and a second key with no cap; "plain" with no cap
// and no budget; and "off", turned off, with a budget. $2 of "ds" calls
// on "main" are on record today.
func spendCapsHome(t *testing.T) {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("APPDATA", filepath.Join(h, "AppData"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, ".data"))
	s := settings.Load()
	s.ModelPrices = map[string]settings.ModelPrice{"ds/m1": {Input: new(1.0), Output: new(1.0), CacheRead: new(0.0), CacheWrite: new(0.0)}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	cny := 70.0
	for _, p := range []provider.Provider{
		{ID: "ds", Name: "DeepSeek", Chat: "http://127.0.0.1:1/v1", Key: "sk-main", KeyName: "main", Keys: []provider.KeyAccount{{Key: "sk-other"}}, Models: []string{"m1"},
			Budgets:      []provider.SpendCap{{USD: 5, Period: provider.SpendDay}},
			KeySpendCaps: map[string]provider.SpendCap{strings.ToLower(provider.KeyID("sk-main")): {USD: 10, CNY: &cny, Rate: 7, Period: provider.SpendMonth}}},
		{ID: "plain", Name: "Plain", Chat: "http://127.0.0.1:1/v1", Key: "sk-plain", Models: []string{"m1"}},
		{ID: "off", Name: "Off", Chat: "http://127.0.0.1:1/v1", Key: "sk-off", Models: []string{"m1"}, Off: true,
			Budgets: []provider.SpendCap{{USD: 5, Period: provider.SpendDay}}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "ds", Model: "m1", ProviderKeyID: provider.KeyID("sk-main"), Input: 2e6, Status: 200})
}

// The spend caps and budgets the tray panel's Allowances tab and the menu
// bar show beside the subscriptions (Goodwu on Discord): only the ones
// set, on a provider that is on, each with what magpie counted spent of
// it, its period and when it renews; a cap typed in yuan says its spend
// in yuan at the rate it was set at.
func TestSpendCapsListOnlyTheOnesSet(t *testing.T) {
	spendCapsHome(t)
	now := time.Now()
	caps := spendCaps(now, nil)
	if len(caps) != 2 {
		t.Fatalf("listed %d, want the budget and the one key's cap: %+v", len(caps), caps)
	}
	b, k := caps[0], caps[1]
	if b.ID != "spend:ds|budget|day" || b.Key != "" || b.Name != "DeepSeek" || b.Period != provider.SpendDay || b.Held || b.Unknown || b.Reset == nil || !b.Reset.After(now) {
		t.Fatalf("budget: %+v", b)
	}
	if spent, limit, left, share := b.figures(); spent != "$2.00" || limit != "$5.00" || left != "$3.00" || share < 0.399 || share > 0.401 {
		t.Fatalf("budget figures %s %s %s %v", spent, limit, left, share)
	}
	if k.ID != "spend:ds|key|"+provider.KeyID("sk-main") || k.Key != "main" || k.Period != provider.SpendMonth || k.Held || k.Reset == nil {
		t.Fatalf("key: %+v", k)
	}
	if spent, limit, _, share := k.figures(); spent != "¥14.00" || limit != "¥70.00" || share < 0.199 || share > 0.201 {
		t.Fatalf("key figures %s %s %v", spent, limit, share)
	}
	// only the ones asked for are counted
	if got := spendCaps(now, func(id string) bool { return strings.Contains(id, "|key|") }); len(got) != 1 || got[0].Key != "main" {
		t.Fatalf("one asked for: %+v", got)
	}
}

// /api/usage/spendcaps lists them, and an empty list as [] when none is
// set, never null.
func TestSpendCapsRoute(t *testing.T) {
	get := func() string {
		t.Helper()
		mux := http.NewServeMux()
		usageRoutes(mux, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/usage/spendcaps", nil))
		if w.Code != 200 {
			t.Fatalf("status %d: %s", w.Code, w.Body)
		}
		return strings.TrimSpace(w.Body.String())
	}
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, ".data"))
	if got := get(); got != "[]" {
		t.Fatalf("none set: %s", got)
	}
	spendCapsHome(t)
	var caps []struct {
		ID     string  `json:"id"`
		Key    string  `json:"key"`
		USD    float64 `json:"usd"`
		CNY    float64 `json:"cny"`
		Period string  `json:"period"`
		Spent  float64 `json:"spent"`
		Reset  string  `json:"reset"`
	}
	if err := json.Unmarshal([]byte(get()), &caps); err != nil {
		t.Fatal(err)
	}
	if len(caps) != 2 || caps[0].USD != 5 || caps[0].Spent < 1.999 || caps[0].Reset == "" || caps[1].Key != "main" || caps[1].CNY != 70 || caps[1].Period != "month" {
		t.Fatalf("listed: %+v", caps)
	}
}

// A spend cap or a budget ticked for the menu bar is a card of its own,
// drawn from magpie's own count with no vendor asked: the share spent,
// and a tooltip with the amounts in the Providers page's words and when
// it renews. A click on it in the window opens the provider's editor.
func TestTraySpendCapCard(t *testing.T) {
	spendCapsHome(t)
	oldAsk := trayAsk
	t.Cleanup(func() { trayAsk = oldAsk })
	asked := 0
	trayAsk = func(context.Context) []provider.SubscriptionQuota { asked++; return nil }
	ids := []string{"spend:ds|budget|day", "spend:ds|key|" + provider.KeyID("sk-main")}
	cards := trayUsageCards(context.Background(), "en", ids)
	if asked != 0 {
		t.Fatalf("a spend cap asked the vendors %d times", asked)
	}
	if len(cards) != 2 || trayCardID(cards[0]) != ids[0] || trayCardID(cards[1]) != ids[1] {
		t.Fatalf("cards: %+v", cards)
	}
	if now, ok := trayPickedNow("en", ids); !ok || len(now) != 2 {
		t.Fatalf("drawn at once: %v %+v", ok, now)
	}
	label, tip := trayCardText("en", cards[0], time.Now(), false, false, nil)
	if label != "40%" || !strings.Contains(tip, "DeepSeek · Budget\n$2.00 of $5.00 today · $3.00 left · 40% used · resets in ") {
		t.Fatalf("budget: %q %q", label, tip)
	}
	if label, _ := trayCardText("en", cards[0], time.Now(), true, false, nil); label != "60%" {
		t.Fatalf("budget, left: %q", label)
	}
	label, tip = trayCardText("zh", cards[1], time.Now(), false, false, nil)
	if label != "20%" || !strings.HasPrefix(tip, "DeepSeek · main\n") || !strings.Contains(tip, "¥14.00") || !strings.Contains(tip, "¥70.00") {
		t.Fatalf("key, zh: %q %q", label, tip)
	}
	cells, _, _ := trayCardsView("en", cards, time.Now(), false, false, nil)
	if len(cells) != 2 || cells[0].ID != ids[0] || cells[0].Plain {
		t.Fatalf("cells: %+v", cells)
	}
	if v := quotaView(ids[1]); v != "providers&edit=ds" {
		t.Fatalf("click: %q", v)
	}
	// one taken off since it was ticked is no card, and nobody's withheld
	if cards := trayUsageCards(context.Background(), "en", []string{"spend:plain|budget|day"}); len(cards) != 0 || asked != 0 {
		t.Fatalf("a cap no longer set: %+v, asked %d", cards, asked)
	}
}

func TestSpendCapCentRounding(t *testing.T) {
	for v, want := range map[float64]string{0: "$0.00", -.001: "$0.00", -.125: "-$0.13", .005: "$0.01", .124: "$0.12", .125: "$0.13", .126: "$0.13", .875: "$0.88", 2.675: "$2.67"} {
		c := spendCap{Spent: v, SpendCap: provider.SpendCap{USD: 1}}
		if got, _, _, share := c.figures(); got != want || share != v {
			t.Errorf("%v got %s share %v, want %s", v, got, share, want)
		}
	}
	c := spendCap{Spent: .0625, SpendCap: provider.SpendCap{CNY: new(.25), Rate: 2}}
	if spent, limit, left, _ := c.figures(); spent != "¥0.13" || limit != "¥0.25" || left != "¥0.13" {
		t.Errorf("spent %s limit %s left %s", spent, limit, left)
	}
}
