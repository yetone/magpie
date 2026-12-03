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

// agyTUIAskedWorld is agy-tui's fake plugin with two accounts, a and b,
// and a vendor counting each usage read: the account a read the user
// asked for was of, "" for one magpie made by itself.
func agyTUIAskedWorld(t *testing.T) (ctx context.Context, a, b string, reads func() []string) {
	t.Helper()
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_ID", agyTUIID)
	var mu sync.Mutex
	var got []string
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.URL.Query().Get("asked"))
		mu.Unlock()
		if f, ok := agyFakeReply.Load().(func(http.ResponseWriter)); ok && f != nil {
			f(w)
			return
		}
		resets := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)
		fmt.Fprintf(w, `{"windows":[{"name":"7 days","used":40,"resetsAt":%q,"span":604800,"pool":"Claude & GPT","aside":true}]}`, resets)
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
	c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(c, abs); err != nil {
		t.Fatal(err)
	}
	a, b = "a@fake", "b@fake"
	var saved []savedLogin
	for _, u := range []string{a, b} {
		k, err := plugin.Import(c, agyTUIID, map[string]any{"type": "oauth", "refresh": "r", "access": "a", "expires": 9e15, "accountId": u})
		if err != nil {
			t.Fatal(err)
		}
		saved = append(saved, savedLogin{Agent: "plugin:" + agyTUIID, User: u, Home: k})
	}
	saveLogins(t, saved...)
	if _, err := plugin.Providers(c); err != nil {
		t.Fatal(err)
	}
	if pp, ok := pluginOfAgent(agyTUIID); !ok || !pp.Usage || !pp.SignedIn {
		t.Fatalf("the agy-tui plugin: %+v, %v", pp, ok)
	}
	return c, a, b, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

// swag15183972801 on X asked where agy-tui's quota is: it had no card,
// as magpie read none of Antigravity's usage on its own. agy-tui runs
// each account's agy in a home of its own, so a refresh the user asks
// for, of one account's card or row (or `magpie quota refresh agy-tui
// <account>`), reads that account and no other; one naming no account
// reads each. Between refreshes each account's card and row show the
// reading kept, as of its refresh, or that a refresh reads it; nothing
// else reads it, and its reading keeps no history and routes nothing.
func TestAgyTUIUsageReadWhenAsked(t *testing.T) {
	ctx, a, b, reads := agyTUIAskedWorld(t)
	card := PluginID(agyTUIID)
	cardOf := func(user string) *SubscriptionQuota {
		for _, q := range fetchSubscriptionUsage(ctx) {
			if q.Provider == card && strings.EqualFold(q.User, user) {
				return &q
			}
		}
		return nil
	}

	// before any refresh: a card and a row for each account, saying a
	// refresh reads it, and nothing read
	for _, user := range []string{a, b} {
		if q := cardOf(user); q == nil || !UsageNotAsked(*q) || q.Name == "" {
			t.Fatalf("%s's card before a refresh: %+v, want one saying it is read when asked", user, q)
		}
		if q := LoginUsageShown(ctx, agyTUIID)[user]; !UsageNotAsked(q) {
			t.Fatalf("%s's row before a refresh: %+v", user, q)
		}
	}
	RefreshEach(ctx, []SubscriptionQuota{{Provider: card}, {Provider: card, User: a}})
	RefreshUsage(ctx, "claude", "")
	LoginUsage(ctx, agyTUIID)
	LoginUsage(ctx, "plugin:"+agyTUIID)
	if got := reads(); len(got) != 0 {
		t.Fatalf("agy-tui's usage was read with no refresh of its card: %q", got)
	}

	// a refresh of a's card reads a, as a read the user asked for
	RefreshUsage(ctx, card, a)
	if got := reads(); !slices.Equal(got, []string{a}) {
		t.Fatalf("a refresh of %s's card read %q, want %s once, asked", a, got, a)
	}
	row := LoginUsageShown(ctx, agyTUIID)
	if q := row[a]; q.Error != "" || len(q.Windows) != 1 || q.AsOf == nil || !q.ReadWhenAsked {
		t.Fatalf("%s's row after its refresh: %+v", a, q)
	}
	if q := row[b]; !UsageNotAsked(q) {
		t.Fatalf("%s's row after %s's refresh: %+v, want it still not read", b, a, q)
	}
	if q := cardOf(a); q == nil || len(q.Windows) != 1 || q.AsOf == nil || !q.ReadWhenAsked {
		t.Fatalf("%s's card after its refresh: %+v", a, q)
	}
	if got := reads(); len(got) != 1 {
		t.Fatalf("showing the kept reading read again: %q", got)
	}

	// the CLI's refresh of b reads b alone
	if qs := RefreshReport(ctx, card, b, time.Now()); len(qs) != 1 {
		t.Fatalf("magpie quota refresh agy-tui %s answered %+v", b, qs)
	}
	if got := reads(); !slices.Equal(got, []string{a, b}) {
		t.Fatalf("magpie quota refresh agy-tui %s read %q", b, got)
	}

	// a refresh naming no account reads each
	RefreshUsage(ctx, card, "")
	got := reads()[2:]
	slices.Sort(got)
	if !slices.Equal(got, []string{a, b}) {
		t.Fatalf("a refresh of agy-tui's card read %q, want each account once", got)
	}

	q := cardOf(a)
	if q == nil || !isAgyCard(*q) {
		t.Fatalf("isAgyCard doesn't tell agy-tui's card: %+v", q)
	}
	if cs := ToldRouting([]SubscriptionQuota{*q}); cs[0].Routing != nil {
		t.Fatalf("agy-tui's card is told to another magpie for routing: %+v", cs[0])
	}
	if !UsageReadWhenAsked(card) || UsageReadWhenAsked(PluginID("antigravity")) {
		t.Fatal("UsageReadWhenAsked doesn't tell agy-tui's card")
	}
	if why := UsageUnread("plugin:" + agyTUIID); !strings.Contains(why, "magpie quota refresh agy-tui") {
		t.Fatalf("UsageUnread for agy-tui: %q", why)
	}
}

// agy-tui's refresh is a reading routing takes none of either, so what an
// account's refresh finds room for is told (OnEased) as agy-cli's is
// (mayne_wong on X): for that account alone, the full model left out,
// and nothing for a refresh that failed. A refresh naming no account
// tells each account it read.
func TestAgyTUIReadingTellsItsRoom(t *testing.T) {
	ctx, a, b, reads := agyTUIAskedWorld(t)
	easedHooks.Lock()
	hooks := easedHooks.fs
	easedHooks.Unlock()
	t.Cleanup(func() {
		easedHooks.Lock()
		easedHooks.fs = hooks
		easedHooks.Unlock()
	})
	type told struct {
		who        string
		opus, gemi bool
	}
	var mu sync.Mutex
	var got []told
	OnEased(func(agent, user string, room func(string) bool) {
		mu.Lock()
		got = append(got, told{agent + "/" + user, room("claude-opus-4-6"), room("gemini-3-pro")})
		mu.Unlock()
	})
	toldNow := func() []told {
		mu.Lock()
		defer mu.Unlock()
		return append([]told(nil), got...)
	}
	resets := time.Now().Add(115 * time.Hour).UTC().Format(time.RFC3339)
	agyFakeReply.Store(func(w http.ResponseWriter) {
		fmt.Fprintf(w, `{"windows":[`+
			`{"name":"Claude Opus 4.6","family":"Claude","model":"claude-opus-4-6","used":5,"resetsAt":%[1]q,"span":604800},`+
			`{"name":"Gemini 3 Pro","family":"Gemini","model":"gemini-3-pro","used":100,"resetsAt":%[1]q,"span":604800}]}`, resets)
	})
	t.Cleanup(func() { agyFakeReply.Store((func(http.ResponseWriter))(nil)) })
	card := PluginID(agyTUIID)
	agent := "plugin:" + agyTUIID

	RefreshUsage(ctx, card, a)
	if g := toldNow(); len(g) != 1 || g[0] != (told{agent + "/" + a, true, false}) {
		t.Fatalf("%s's refresh finding Opus roomy and Gemini full told %+v", a, g)
	}

	agyFakeReply.Store(func(w http.ResponseWriter) { w.WriteHeader(http.StatusUnauthorized) })
	RefreshUsage(ctx, card, b)
	if r := reads(); len(r) != 2 {
		t.Fatalf("the refreshes read %q", r)
	}
	if g := toldNow(); len(g) != 1 {
		t.Fatalf("%s's refresh that failed told %+v", b, g)
	}

	agyFakeReply.Store(func(w http.ResponseWriter) {
		fmt.Fprintf(w, `{"windows":[{"name":"Claude Opus 4.6","model":"claude-opus-4-6","used":5,"resetsAt":%q,"span":604800}]}`, resets)
	})
	RefreshUsage(ctx, card, "")
	g := toldNow()[1:]
	var who []string
	for _, x := range g {
		who = append(who, x.who)
	}
	slices.Sort(who)
	if !slices.Equal(who, []string{agent + "/" + a, agent + "/" + b}) {
		t.Fatalf("a refresh of every agy-tui account told %+v", g)
	}
}
