package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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
	ctx, on, other, reads, _ = agyAskedWorldWho(t)
	return ctx, on, other, reads
}

// agyAskedWorldWho is agyAskedWorld that also tells, for each usage read,
// the account it was asked for as one the user started (asked), "" for
// one magpie made by itself.
func agyAskedWorldWho(t *testing.T) (ctx context.Context, on, other string, reads, asked func() []string) {
	t.Helper()
	ctx, on, other, reads, asked, _ = agyAskedWorldHow(t)
	return ctx, on, other, reads, asked
}

// agyAskedWorldHow is agyAskedWorldWho that also tells, for each usage
// read, the account it was asked for with usageCmdOnly, "" otherwise.
func agyAskedWorldHow(t *testing.T) (ctx context.Context, on, other string, reads, asked, usageCmdOnly func() []string) {
	t.Helper()
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_ID", agyCLIID)
	var mu sync.Mutex
	var got, gotAsked, gotUsageCmdOnly []string
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.URL.Query().Get("printOnly"))
		gotAsked = append(gotAsked, r.URL.Query().Get("asked"))
		gotUsageCmdOnly = append(gotUsageCmdOnly, r.URL.Query().Get("usageCmdOnly"))
		mu.Unlock()
		if f, ok := agyFakeReply.Load().(func(http.ResponseWriter)); ok && f != nil {
			f(w)
			return
		}
		resets := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)
		fmt.Fprintf(w, `{"plan":"Antigravity Pro","windows":[{"name":"7 days","used":40,"resetsAt":%q,"span":604800,"pool":"Gemini"}]}`, resets)
	}))
	t.Cleanup(vendor.Close)
	usageURL := vendor.URL
	if agyFakeUsageHost != "" {
		usageURL = "http://" + agyFakeUsageHost + "/usage"
	}
	t.Setenv("FAKE_USAGE", usageURL)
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
		agyAuto.Lock()
		agyAuto.tried, agyAuto.failed = nil, nil
		agyAuto.Unlock()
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
		}, func() []string {
			mu.Lock()
			defer mu.Unlock()
			return append([]string(nil), gotAsked...)
		}, func() []string {
			mu.Lock()
			defer mu.Unlock()
			return append([]string(nil), gotUsageCmdOnly...)
		}
}

// agyFakeUsageHost, when set, is the name agyAskedWorld's plugin reads usage
// from in place of its local vendor: one no request reaches but through a
// proxy that answers for it (a loopback address is never sent through one).
var agyFakeUsageHost string

// agyFakeReply, when set, answers agyAskedWorld's usage reads in place of
// its 40% Gemini week.
var agyFakeReply atomic.Value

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
// account agy is on, and no other, as printOnly (agy -p /usage alone). A
// refresh naming another account reads that account alone (#8908).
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
	if q := rows[other]; q.Plan != "" || len(q.Windows) != 0 || q.Error != errAgyNotAsked.Error() {
		t.Fatalf("the other account's row: %+v, want no reading and %q", q, errAgyNotAsked.Error())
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

	// a named refresh of another account reads that account alone, printOnly
	RefreshUsage(ctx, card, other)
	if got := reads(); len(got) != 3 || got[2] != other {
		t.Fatalf("a refresh of %s read %q, want a third read, printOnly, for %s", other, got, other)
	}
	rows = LoginUsageShown(ctx, agyCLIID)
	if q := rows[other]; q.Error != "" || q.Plan != "Antigravity Pro" || q.ReadAt == nil {
		t.Fatalf("the other account's row after its own refresh: %+v", q)
	}

	// an agy-cli that could start agy acp or its TUI isn't asked
	agyPluginVersion = func(plugin.Provider) string { return "0.1.185" }
	subs, _, _ := refreshCards(oneCardAsked(ctx), card, "")
	if got := reads(); len(got) != 3 {
		t.Fatalf("an agy-cli older than %s was asked: %q", agyPrintOnlyMin, got)
	}
	if len(subs) != 1 || !strings.Contains(subs[0].Error+subs[0].ReadError, "older than "+agyPrintOnlyMin) {
		t.Fatalf("a refresh with an old agy-cli: %+v", subs)
	}
}

// The reading a refresh of agy-cli's card makes is kept as of that
// refresh, and the card and the account rows say so: its time, in any
// zone the machine keeps (run with TZ=UTC, TZ=Asia/Shanghai and
// TZ=Pacific/Kiritimati), is the refresh's, and it is marked as the
// reading the user asked for (readWhenAsked), so the app doesn't say it
// wasn't refreshed this time. Zhenbao TONG on Discord (UTC+8) refreshed
// at 12:55 and read 「截至 2026/12/1 20:55:24，本次未主动刷新」: the time
// was 12:55 in US Pacific, the zone the page shows times in there, and
// the words said no refresh had been made. A refresh since that reads
// nothing keeps the reading, marked the same, and says why.
func TestAgyKeptReadingIsAsOfItsRefresh(t *testing.T) {
	ctx, on, _, reads := agyAskedWorld(t)
	card := PluginID(agyCLIID)
	before := time.Now()
	RefreshUsage(ctx, card, "")
	after := time.Now()
	if got := reads(); len(got) != 1 {
		t.Fatalf("the refresh read %q", got)
	}
	// what the app is sent of q: its time, and whether it is the reading
	// the user asked for
	sent := func(what string, q any) {
		t.Helper()
		b, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			AsOf          *time.Time `json:"asOf"`
			ReadWhenAsked bool       `json:"readWhenAsked"`
		}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if m.AsOf == nil || m.AsOf.Before(before.Truncate(time.Millisecond)) || m.AsOf.After(after) {
			t.Errorf("%s (%s): as of %v, want the refresh's time, %s to %s", what, time.Local, m.AsOf, before.Format(time.RFC3339Nano), after.Format(time.RFC3339Nano))
		}
		if !m.ReadWhenAsked {
			t.Errorf("%s: %s, not marked as the reading the user asked for: the app says it wasn't refreshed this time", what, b)
		}
	}
	for _, restart := range []bool{false, true} {
		if restart { // nothing in memory: the reading kept in quotas.json
			lastQuotas.Lock()
			lastQuotas.m, lastQuotas.loaded = nil, false
			lastQuotas.Unlock()
			loginUsageCache.Lock()
			loginUsageCache.m, loginUsageCache.pending = nil, nil
			loginUsageCache.Unlock()
			subscriptionUsageCache.Lock()
			subscriptionUsageCache.data = nil
			subscriptionUsageCache.Unlock()
		}
		q, ok := LoginUsageShown(ctx, agyCLIID)[on]
		if !ok || q.Plan != "Antigravity Pro" {
			t.Fatalf("the row of the account agy is on: %+v, %v", q, ok)
		}
		sent(fmt.Sprintf("the account row (restart %v)", restart), q)
		var shown []SubscriptionQuota
		for _, q := range fetchSubscriptionUsage(ctx) {
			if q.Provider == card && strings.EqualFold(q.User, on) {
				shown = append(shown, q)
			}
		}
		if len(shown) != 1 {
			t.Fatalf("agy-cli's card: %+v", shown)
		}
		sent(fmt.Sprintf("the card (restart %v)", restart), shown[0])
		if r := quotaReport(shown, nil, nil, time.Now()); len(r) == 1 {
			sent(fmt.Sprintf("the card's report (restart %v)", restart), r[0])
		} else {
			t.Fatalf("the card's report: %+v", r)
		}
	}
	if got := reads(); len(got) != 1 {
		t.Fatalf("showing the kept reading read again: %q", got)
	}

	agyPluginVersion = func(plugin.Provider) string { return "0.1.185" }
	subs, _, _ := refreshCards(oneCardAsked(ctx), card, "")
	if len(subs) != 1 || !strings.Contains(subs[0].ReadError, "older than "+agyPrintOnlyMin) {
		t.Fatalf("a refresh with an old agy-cli: %+v", subs)
	}
	sent("a refresh that read nothing", subs[0])
}

// Nothing reads agy's usage on its own: the account rows, the Usage
// page's cards, routing's allowances, a refresh of every card (the
// gateway's) or of another provider's card. Only a refresh of agy-cli's
// card does.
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

// A refresh the user starts tells agy-cli so (asked): an ended sign-in of
// an account only watched for its quota (nothing chats through magpie to
// renew it) is renewed by agy then, with the user there if Google asks
// them to sign in. Switch automatically reads by itself, so it never tells
// it, nor does any read without a refresh (plugins#1923).
func TestAgyRefreshTellsItIsAsked(t *testing.T) {
	ctx, on, other, reads, asked := agyAskedWorldWho(t)
	card := PluginID(agyCLIID)

	RefreshUsage(ctx, card, "")
	if got := asked(); len(got) != 1 || got[0] != on {
		t.Fatalf("a refresh of agy-cli's card read with asked %q, want once, for %s", got, on)
	}
	if qs := RefreshReport(ctx, card, "", time.Now()); len(qs) == 0 {
		t.Fatal("magpie quota refresh agy-cli answered no card")
	}
	if got := asked(); len(got) != 2 || got[1] != on {
		t.Fatalf("magpie quota refresh agy-cli read with asked %q, want a second read, asked, for %s", got, on)
	}

	// Switch automatically's reading is magpie's own: printOnly, not asked
	someLoginUsage(agySwitchReading(ctx), agyCLIID, on, other)
	got, as := reads(), asked()
	if len(got) != 4 || len(as) != 4 {
		t.Fatalf("Switch automatically read %q (asked %q), want two more reads", got, as)
	}
	for i := 2; i < 4; i++ {
		if got[i] == "" || as[i] != "" {
			t.Fatalf("Switch automatically's read %d: printOnly %q, asked %q; want printOnly and not asked", i, got[i], as[i])
		}
	}
}

// mayne_wong on X (agy-cli 0.1.204): an account refused till a reset 115h
// on had its plan upgraded, and magpie answered the refusal locally till
// it restarted. Routing reads none of agy's usage (usageWithheld), so a
// refresh the user asks for is the one reading there is: what it finds
// room for is told (OnEased) for that model's rest to be asked again,
// and what it finds full is not. A refresh that fails, or of an account
// agy isn't on, tells nothing.
func TestAgyAskedReadingTellsItsRoom(t *testing.T) {
	ctx, on, other, reads := agyAskedWorld(t)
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
		fmt.Fprintf(w, `{"plan":"Antigravity Ultra","windows":[`+
			`{"name":"Claude Opus 4.6","family":"Claude","model":"claude-opus-4-6","used":5,"resetsAt":%[1]q,"span":604800},`+
			`{"name":"Gemini 3 Pro","family":"Gemini","model":"gemini-3-pro","used":100,"resetsAt":%[1]q,"span":604800}]}`, resets)
	})
	t.Cleanup(func() { agyFakeReply.Store((func(http.ResponseWriter))(nil)) })
	card := PluginID(agyCLIID)

	RefreshUsage(ctx, card, "")
	if r := reads(); len(r) != 1 {
		t.Fatalf("the refresh read %q", r)
	}
	if g := toldNow(); len(g) != 1 || g[0] != (told{"plugin:" + agyCLIID + "/" + on, true, false}) {
		t.Fatalf("a refresh finding Opus roomy and Gemini full told %+v", g)
	}

	RefreshUsage(ctx, card, other)
	if g := toldNow(); len(g) != 2 || g[1] != (told{"plugin:" + agyCLIID + "/" + other, true, false}) {
		t.Fatalf("a refresh of %s told %+v", other, g)
	}

	agyFakeReply.Store(func(w http.ResponseWriter) { w.WriteHeader(http.StatusUnauthorized) })
	RefreshUsage(ctx, card, "")
	if r := reads(); len(r) != 3 {
		t.Fatalf("the failing refresh read %q", r)
	}
	if g := toldNow(); len(g) != 2 {
		t.Fatalf("a refresh that failed told %+v", g)
	}
}

// Each agy-cli account with its own isolated agyHome (or any account when
// Only switch agy's sign-in is off) can be refreshed manually on demand,
// while background reads stay off, bare refresh still asks only the active
// account, and a displaced keyring-only entry under SwitchOnly stays refused.
func TestAgyCLIManualRefreshPerAccount(t *testing.T) {
	w := agyWorld(t, true)
	live := w.kr.value
	// Add a third displaced keyring-only account (no metadata.agyHome) beside
	// a@x.com (keyring active) and b@x.com (isolated metadata.agyHome).
	writePluginAuth(t, map[string]any{
		agyCLIID:             map[string]any{"type": "api", "key": "agy", "metadata": map[string]any{"email": "a@x.com"}},
		agyCLIID + "#bbbbbb": map[string]any{"type": "api", "key": "agy:homeb0001", "metadata": map[string]any{"email": "b@x.com", "agyHome": "homeb0001"}},
		agyCLIID + "#cccccc": map[string]any{"type": "api", "key": "agy", "metadata": map[string]any{"email": "stale@x.com"}},
	})
	plugin.UseCached([]plugin.Provider{{
		ID:       agyCLIID,
		Name:     "Antigravity CLI",
		Spec:     agyCLIPackage,
		Usage:    true,
		SignedIn: true,
		Accounts: []plugin.Account{
			{Key: agyCLIID, AccountID: "a@x.com"},
			{Key: agyCLIID + "#bbbbbb", AccountID: "b@x.com"},
			{Key: agyCLIID + "#cccccc", AccountID: "stale@x.com"},
		},
	}})
	oldVer := agyPluginVersion
	agyPluginVersion = func(plugin.Provider) string { return agyPrintOnlyMin }
	t.Cleanup(func() { agyPluginVersion = oldVer })
	var readUsers []string
	resets := time.Now().Add(72 * time.Hour).UTC()
	oldRead := agyReadLoginQuota
	agyReadLoginQuota = func(ctx context.Context, l Login) SubscriptionQuota {
		if !isAgyAsked(ctx) {
			t.Errorf("agyReadLoginQuota called without agyAskedKey for %s", l.User)
		}
		readUsers = append(readUsers, l.User)
		return SubscriptionQuota{
			Provider: PluginID(agyCLIID),
			Plan:     "Antigravity Pro",
			User:     l.User,
			Windows:  []QuotaWindow{{Name: "7 days", Used: 20, ResetsAt: &resets, Span: 604800, Pool: "Gemini"}},
		}
	}
	t.Cleanup(func() { agyReadLoginQuota = oldRead })
	easedHooks.Lock()
	oldHooks := easedHooks.fs
	easedHooks.Unlock()
	t.Cleanup(func() {
		easedHooks.Lock()
		easedHooks.fs = oldHooks
		easedHooks.Unlock()
	})
	var eased []string
	OnEased(func(agent, user string, room func(string) bool) {
		eased = append(eased, agent+"/"+user)
	})

	ctx := context.Background()
	card := PluginID(agyCLIID)

	// 1. SwitchOnly ON: a@x.com (keyring) and b@x.com (isolated agyHome) show
	// errAgyNotAsked; displaced keyring-only stale@x.com still shows errAgyNotOn.
	// Background fetches and RefreshEach make zero reads.
	rows := LoginUsageShown(ctx, agyCLIID)
	if rows["a@x.com"].Error != errAgyNotAsked.Error() {
		t.Fatalf("SwitchOnly a@x.com row = %+v, want errAgyNotAsked", rows["a@x.com"])
	}
	if rows["b@x.com"].Error != errAgyNotAsked.Error() {
		t.Fatalf("SwitchOnly b@x.com (with agyHome) row = %+v, want errAgyNotAsked", rows["b@x.com"])
	}
	if rows["stale@x.com"].Error != errAgyNotOn {
		t.Fatalf("SwitchOnly stale@x.com (no agyHome) row = %+v, want errAgyNotOn", rows["stale@x.com"])
	}
	_ = fetchSubscriptionUsage(ctx)
	RefreshEach(ctx, []SubscriptionQuota{{Provider: card, User: "a@x.com"}, {Provider: card, User: "b@x.com"}})
	if len(readUsers) != 0 {
		t.Fatalf("background/RefreshEach read %v, want none", readUsers)
	}

	// Manual refresh of isolated-home b@x.com under SwitchOnly reads only b@x.com and eases it.
	RefreshUsage(ctx, card, "b@x.com")
	if !slices.Equal(readUsers, []string{"b@x.com"}) {
		t.Fatalf("manual refresh b@x.com read %v, want [b@x.com]", readUsers)
	}
	if !slices.Equal(eased, []string{"plugin:" + agyCLIID + "/b@x.com"}) {
		t.Fatalf("eased = %v, want b@x.com", eased)
	}
	rows = LoginUsageShown(ctx, agyCLIID)
	if rows["b@x.com"].Error != "" || rows["b@x.com"].Plan != "Antigravity Pro" || rows["b@x.com"].AsOf == nil {
		t.Fatalf("b@x.com kept row = %+v", rows["b@x.com"])
	}
	if rows["a@x.com"].Error != errAgyNotAsked.Error() {
		t.Fatalf("a@x.com must stay unread after refreshing b@x.com: %+v", rows["a@x.com"])
	}

	// Displaced keyring-only stale@x.com under SwitchOnly is still refused with zero reads.
	subs, _, _ := refreshCards(oneCardAsked(ctx), card, "stale@x.com")
	if len(readUsers) != 1 {
		t.Fatalf("displaced stale@x.com under SwitchOnly triggered read %v", readUsers)
	}
	if len(subs) != 1 || subs[0].Error != errAgyNotOn {
		t.Fatalf("displaced stale@x.com refresh = %+v, want errAgyNotOn", subs)
	}

	// Bare refresh (user == "") still reads only a@x.com, never bursting every account.
	RefreshUsage(ctx, card, "")
	if !slices.Equal(readUsers, []string{"b@x.com", "a@x.com"}) {
		t.Fatalf("bare refresh read %v, want [b@x.com a@x.com]", readUsers)
	}

	// none of these reads switched agy's sign-in or renewed one through Google
	if w.kr.value != live || len(w.kr.writes) != 0 || w.google.Load() != 0 {
		t.Fatalf("a refresh touched agy's sign-in: keyring changed %v, writes %d, Google asked %d", w.kr.value != live, len(w.kr.writes), w.google.Load())
	}

	// 2. Gateway mode (SwitchOnly OFF): all listed accounts are manually refreshable
	// one by one without switching active account.
	if err := SetSwitchOnly(agyCLIID, false); err != nil {
		t.Fatal(err)
	}
	forgetAgyOn()
	rows = LoginUsageShown(ctx, agyCLIID)
	if rows["stale@x.com"].Error != errAgyNotAsked.Error() {
		t.Fatalf("gateway mode stale@x.com row = %+v, want errAgyNotAsked", rows["stale@x.com"])
	}
	RefreshUsage(ctx, card, "stale@x.com")
	if !slices.Equal(readUsers, []string{"b@x.com", "a@x.com", "stale@x.com"}) {
		t.Fatalf("gateway mode manual refresh read %v", readUsers)
	}

	// 3. Old agy-cli (< 0.1.186) is still refused on named refresh with zero reads.
	agyPluginVersion = func(plugin.Provider) string { return "0.1.185" }
	subs, _, _ = refreshCards(oneCardAsked(ctx), card, "b@x.com")
	if len(readUsers) != 3 {
		t.Fatalf("old agy-cli triggered read %v", readUsers)
	}
	if len(subs) != 1 || !strings.Contains(subs[0].Error+subs[0].ReadError, "older than "+agyPrintOnlyMin) {
		t.Fatalf("old agy-cli refresh = %+v", subs)
	}
}

// A refresh of agy's card read the account's usage through the provider's
// proxy alone: loginQuota sets the account's own (accountProxies), but
// agy-tui's and agy-cli's refresh and Switch automatically's read call
// pluginLoginQuota directly (#10413).
func TestAgyRefreshReadsThroughTheAccountsOwnProxy(t *testing.T) {
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	agyFakeUsageHost = "vendor.invalid"
	t.Cleanup(func() { agyFakeUsageHost = "" })
	ctx, on, other, _ := agyAskedWorld(t)
	card := PluginID(agyCLIID)
	own, ownSaw := recordingProxy(t)
	setProxies(t, card, "", map[string]string{accountKey(on): own.URL})

	// the account with a proxy of its own is read through it: the proxy
	// answers for the vendor, whom no one reaches direct
	RefreshUsage(ctx, card, "")
	if got := ownSaw(); len(got) != 1 {
		t.Fatalf("a refresh of %s went through its own proxy %d times (%q), want once", on, len(got), got)
	}

	// Switch automatically's read of it is magpie's own, and goes the same way
	someLoginUsage(agySwitchReading(ctx), agyCLIID, on)
	if got := ownSaw(); len(got) != 2 {
		t.Fatalf("Switch automatically's read of %s went through its proxy %d times (%q), want twice in all", on, len(got), got)
	}

	// an account with none is not sent through it
	RefreshUsage(ctx, card, other)
	if got := ownSaw(); len(got) != 2 {
		t.Fatalf("a refresh of %s went through %s's proxy: %q", other, on, got)
	}
}
