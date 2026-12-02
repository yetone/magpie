package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// agyAskedWorld is agy-cli's fake plugin with two accounts, on (the one
// agy is on) and other, and a vendor counting each usage read: the
// account it was asked as printOnly for, "" for one asked otherwise.
func agyAskedWorld(t *testing.T) (ctx context.Context, on, other string, reads func() []string) {
	t.Helper()
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_ID", agyCLIID)
	var mu sync.Mutex
	var got []string
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.URL.Query().Get("printOnly"))
		mu.Unlock()
		resets := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)
		fmt.Fprintf(w, `{"plan":"Antigravity Pro","windows":[{"name":"7 days","used":40,"resetsAt":%q,"span":604800,"pool":"Gemini"}]}`, resets)
	}))
	t.Cleanup(vendor.Close)
	t.Setenv("FAKE_USAGE", vendor.URL)
	t.Cleanup(plugin.Settle)
	forget := func() {
		loginUsageCache.Lock()
		loginUsageCache.m, loginUsageCache.pending = nil, nil
		loginUsageCache.Unlock()
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
		subscriptionUsageCache.Lock()
		subscriptionUsageCache.data = nil
		subscriptionUsageCache.Unlock()
	}
	forget()
	t.Cleanup(forget)
	old := agyPluginVersion
	agyPluginVersion = func(plugin.Provider) string { return agyPrintOnlyMin }
	t.Cleanup(func() { agyPluginVersion = old })
	c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(c, abs); err != nil {
		t.Fatal(err)
	}
	on, other = "on@fake", "other@fake"
	var saved []savedLogin
	for _, u := range []string{other, on} {
		k, err := plugin.Import(c, agyCLIID, map[string]any{"type": "oauth", "refresh": "r", "access": "a", "expires": 9e15, "accountId": u})
		if err != nil {
			t.Fatal(err)
		}
		saved = append(saved, savedLogin{Agent: "plugin:" + agyCLIID, User: u, Home: k, On: u == on})
	}
	saveLogins(t, saved...)
	if _, err := plugin.Providers(c); err != nil {
		t.Fatal(err)
	}
	if pp, ok := pluginOfAgent(agyCLIID); !ok || !pp.Usage || !pp.SignedIn {
		t.Fatalf("the agy-cli plugin: %+v, %v", pp, ok)
	}
	if l, why := agyOnAmong(pluginAskableLogins(agyCLIPluginOrFail(t))); why != "" || l.User != on {
		t.Fatalf("the account agy is on: %q (%s), want %s", l.User, why, on)
	}
	return c, on, other, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

func agyCLIPluginOrFail(t *testing.T) plugin.Provider {
	t.Helper()
	pp, ok := agyCLIPlugin()
	if !ok {
		t.Fatal("no agy-cli plugin")
	}
	return pp
}

// A Discord user asked to see agy's quota in magpie again. Google's
// Antigravity team asked third-party tools to run agy through ACP or its
// headless -p (plugins#1824), so a refresh the user asks for, of agy-cli's
// card (`magpie quota refresh agy-cli` reads the same) reads once: the
// account agy is on, and no other, as printOnly (agy -p /usage alone).
// The reading is kept, as of when it was made, and shown by the card and
// the account rows until the next refresh; nothing reads it again.
func TestAgyUsageReadWhenAsked(t *testing.T) {
	ctx, on, other, reads := agyAskedWorld(t)
	card := PluginID(agyCLIID)

	RefreshUsage(ctx, card, "")
	if got := reads(); len(got) != 1 || got[0] != on {
		t.Fatalf("a refresh of agy-cli's card read %q, want once, printOnly, for %s", got, on)
	}
	rows := LoginUsageShown(ctx, agyCLIID)
	q, ok := rows[on]
	if !ok || q.Error != "" || q.Plan != "Antigravity Pro" || q.ReadAt == nil {
		t.Fatalf("the row of the account agy is on after the refresh: %+v, %v", q, ok)
	}
	if q := rows[other]; q.Plan != "" || len(q.Windows) != 0 || q.Error != errAgyNotOn {
		t.Fatalf("the other account's row: %+v, want no reading and %q", q, errAgyNotOn)
	}
	var shown *SubscriptionQuota
	for _, q := range fetchSubscriptionUsage(ctx) {
		if q.Provider == card && strings.EqualFold(q.User, on) {
			shown = &q
		}
	}
	if shown == nil || shown.Plan != "Antigravity Pro" || shown.AsOf == nil {
		t.Fatalf("agy-cli's card after the refresh: %+v, want the kept reading with its time", shown)
	}
	if got := reads(); len(got) != 1 {
		t.Fatalf("showing the kept reading read again: %q", got)
	}

	// the CLI's refresh reads once more, the same way
	if qs := RefreshReport(ctx, card, "", time.Now()); len(qs) == 0 {
		t.Fatal("magpie quota refresh agy-cli answered no card")
	}
	if got := reads(); len(got) != 2 || got[1] != on {
		t.Fatalf("magpie quota refresh agy-cli read %q, want a second read, printOnly, for %s", got, on)
	}

	// a refresh of the account agy isn't on reads nothing and says why
	RefreshUsage(ctx, card, other)
	if got := reads(); len(got) != 2 {
		t.Fatalf("a refresh of %s read %q", other, got)
	}
	subs, _, _ := refreshCards(oneCardAsked(ctx), card, other)
	if len(subs) != 1 || !strings.Contains(subs[0].Error+subs[0].ReadError, "agy isn't signed in to this account") {
		t.Fatalf("a refresh of %s: %+v", other, subs)
	}

	// an agy-cli that could start agy acp or its TUI isn't asked
	agyPluginVersion = func(plugin.Provider) string { return "0.1.185" }
	subs, _, _ = refreshCards(oneCardAsked(ctx), card, "")
	if got := reads(); len(got) != 2 {
		t.Fatalf("an agy-cli older than %s was asked: %q", agyPrintOnlyMin, got)
	}
	if len(subs) != 1 || !strings.Contains(subs[0].Error+subs[0].ReadError, "older than "+agyPrintOnlyMin) {
		t.Fatalf("a refresh with an old agy-cli: %+v", subs)
	}
}

// Nothing reads agy's usage on its own: the account rows, the Usage
// page's cards, routing's allowances, a refresh of every card (the
// gateway's) or of another provider's card. Only a refresh of agy-cli's
// card does, and its reading goes into no quota history.
func TestAgyUsageNotReadInBackground(t *testing.T) {
	ctx, _, _, reads := agyAskedWorld(t)
	card := PluginID(agyCLIID)
	for _, agent := range []string{agyCLIID, "plugin:" + agyCLIID} {
		if u := LoginUsage(ctx, agent); len(u) != 0 {
			t.Errorf("%s: LoginUsage read %+v", agent, u)
		}
		LoginUsageShown(ctx, agent)
		if a := Allowances(agent); len(a) != 0 {
			t.Errorf("%s: allowances %+v", agent, a)
		}
	}
	for range 2 {
		fetchSubscriptionUsage(ctx)
	}
	RefreshEach(ctx, []SubscriptionQuota{{Provider: card}, {Provider: card, User: "on@fake"}})
	RefreshUsage(ctx, "claude", "")
	endReadsOut(t, "after the background looks")
	if got := reads(); len(got) != 0 {
		t.Fatalf("agy's usage was read %d times with no refresh of its card: %q", len(got), got)
	}
	if !isAgyCard(SubscriptionQuota{Provider: card}) || isAgyCard(SubscriptionQuota{Provider: "claude"}) {
		t.Fatal("isAgyCard doesn't tell agy-cli's card apart")
	}
	if cs := ToldRouting([]SubscriptionQuota{{Provider: card, Windows: []QuotaWindow{{Name: "Gemini", Used: 10}}}}); cs[0].Routing != nil {
		t.Fatalf("agy-cli's card is told to another magpie for routing: %+v", cs[0])
	}
}

// Switch automatically, which the user turns on, reads agy's usage by
// itself: the account agy is on, and the spares once it is spent
// (nextAgyLogin). It reads as a refresh the user asks for does, as
// printOnly (agy -p /usage alone), never through agy acp or agy's TUI,
// and an agy-cli too old to be asked so isn't asked.
func TestAgySwitchReadsPrintOnly(t *testing.T) {
	ctx, on, other, reads := agyAskedWorld(t)
	u := someLoginUsage(agySwitchReading(ctx), agyCLIID, on, other)
	got := reads()
	slices.Sort(got)
	if want := []string{on, other}; !slices.Equal(got, want) {
		t.Fatalf("Switch automatically read %q, want %q: each as printOnly", got, want)
	}
	for _, user := range []string{on, other} {
		if q := u[user]; q.Error != "" || q.Plan != "Antigravity Pro" {
			t.Fatalf("Switch automatically's reading of %s: %+v", user, q)
		}
	}

	agyPluginVersion = func(plugin.Provider) string { return "0.1.185" }
	forgetLoginReading(Login{Agent: "plugin:" + agyCLIID, User: on})
	loginUsageCache.Lock()
	loginUsageCache.m, loginUsageCache.pending = nil, nil
	loginUsageCache.Unlock()
	q := someLoginUsage(agySwitchReading(ctx), agyCLIID, on)[on]
	if got := reads(); len(got) != 2 {
		t.Fatalf("an agy-cli older than %s was asked by Switch automatically: %q", agyPrintOnlyMin, got)
	}
	if !strings.Contains(q.Error+q.ReadError, "older than "+agyPrintOnlyMin) {
		t.Fatalf("Switch automatically's reading with an old agy-cli: %+v", q)
	}
}
