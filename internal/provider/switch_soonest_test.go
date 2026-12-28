package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// nidhogg1024 on X: with only-switch on, the sign-in can go to the account
// whose week resets soonest instead of the next in the list. An account
// whose five hours are spent, or that is past the cap the user set, is
// passed over as ever, and nothing changes for who never asked for it.
func TestSwitchNextSoonest(t *testing.T) {
	home := signIn(t) // me@example.com, acct-1
	rememberLogins(true)
	// by name, as magpie keeps them
	users := []string{"late@example.com", "over@example.com", "soon@example.com", "spent@example.com"}
	for _, u := range users {
		codexSignIn(t, home, u, "r-"+u)
		rememberLogins(true)
	}
	codexSignIn(t, home, "me@example.com", "r-1")
	rememberLogins(true)
	now := time.Now()
	type reading struct {
		five, week float64
		resets     time.Duration
	}
	read := map[string]reading{
		"me@example.com":    {100, 60, 12 * time.Hour},
		"late@example.com":  {10, 20, 6 * 24 * time.Hour},
		"soon@example.com":  {10, 50, 2 * 24 * time.Hour},
		"spent@example.com": {100, 50, 24 * time.Hour},
		"over@example.com":  {10, 50, 30 * time.Hour},
	}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := read[strings.TrimPrefix(r.Header.Get("chatgpt-account-id"), "acct-")]
		_ = json.NewEncoder(w).Encode(map[string]any{"plan_type": "plus", "rate_limit": map[string]any{
			"primary_window":   map[string]any{"used_percent": q.five, "limit_window_seconds": 18000, "reset_at": now.Add(2 * time.Hour).Unix()},
			"secondary_window": map[string]any{"used_percent": q.week, "limit_window_seconds": 604800, "reset_at": now.Add(q.resets).Unix()}}})
	}))
	defer fake.Close()
	old := CodexBase
	CodexBase = fake.URL + "/backend-api/codex"
	t.Cleanup(func() { CodexBase = old })
	next := func() string {
		t.Helper()
		loginUsageCache.Lock()
		loginUsageCache.m = nil
		loginUsageCache.Unlock()
		_, to, _, _ := NextLogin(context.Background(), "codex")
		return to
	}

	for _, u := range users {
		if err := SetLoginOn("codex", u, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetSwitchNext("codex", SwitchSoonest); err == nil {
		t.Fatal("set without only-switch, where the accounts' Routing says which is used")
	}
	if err := SetSwitchOnly("codex", true); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountCap("codex", "over@example.com", 40); err != nil {
		t.Fatal(err)
	}
	if to := next(); to != "late@example.com" {
		t.Fatalf("by default it goes to the next in the list, not %q", to)
	}
	if m := SignInMovesOf("codex"); m == nil || m.Soonest {
		t.Fatalf("the page says soonest for who never asked: %+v", m)
	}

	if err := SetSwitchNext("codex", "whatever"); err == nil {
		t.Fatal("an order magpie doesn't know was saved")
	}
	if err := SetSwitchNext("codex", SwitchSoonest); err != nil {
		t.Fatal(err)
	}
	if to := next(); to != "soon@example.com" {
		t.Fatalf("soonest goes to %q, want soon@example.com: spent's five hours are used up and over is past its cap", to)
	}
	if m := SignInMovesOf("codex"); m == nil || m.Mode != "moves" || !m.Soonest || m.Back {
		t.Fatalf("the page doesn't say it: %+v", m)
	}
	// the cap was what held it back
	if err := SetAccountCap("codex", "over@example.com", 0); err != nil {
		t.Fatal(err)
	}
	if to := next(); to != "over@example.com" {
		t.Fatalf("with no cap, the one that resets in 30 hours is next, not %q", to)
	}
	// In order says the first comes first again; soonest, asked for since,
	// does not go back to it
	if err := SetRouting("codex", Ordered); err != nil {
		t.Fatal(err)
	}
	if returnsToFirst("codex") {
		t.Fatal("it goes back to the first, whichever resets soonest")
	}

	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"switchNext": "soonest"`) {
		t.Fatal("the choice was not saved")
	}
	// unticked, the accounts' Routing says which is used, and the choice
	// waits
	if err := SetSwitchOnly("codex", false); err != nil {
		t.Fatal(err)
	}
	if switchesSoonest("codex") {
		t.Fatal("soonest without only-switch")
	}
	if err := SetSwitchOnly("codex", true); err != nil {
		t.Fatal(err)
	}
	if err := SetSwitchNext("codex", ""); err != nil {
		t.Fatal(err)
	}
	if to := next(); to != "late@example.com" {
		t.Fatalf("back in order it goes to %q", to)
	}
	if err := SetSwitchNext("copilot", ""); err == nil {
		t.Fatal("taken for a subscription whose sign-in magpie doesn't move")
	}
}

// Claude Code's sign-in goes the same way, by the limits Claude Code's own
// replies told of each account.
func TestClaudeSwitchNextSoonest(t *testing.T) {
	home := claudeHome(t)
	claudeSignIn(t, home, time.Now().Add(time.Hour)) // a@example.com
	writeFile(t, home+"/.claude.json", map[string]any{"oauthAccount": map[string]any{"emailAddress": "a@example.com", "accountUuid": "u-a"}})
	rememberLogins(true)
	loginsMu.Lock()
	ls := readLogins()
	for _, n := range []string{"b", "c", "d"} {
		ls = upsertLogin(ls, savedLogin{Agent: "claude", User: n + "@example.com", Plan: "team", On: true, Seen: time.Now().UTC(),
			Auth: mustJSONRaw(t, map[string]any{"claudeAiOauth": map[string]any{"accessToken": "sk-ant-oat01-" + n, "refreshToken": "sk-ant-ort01-" + n,
				"expiresAt": time.Now().Add(time.Hour).UnixMilli(), "subscriptionType": "team", "scopes": []string{"user:inference", "user:profile"}}}),
			Profile: mustJSONRaw(t, map[string]any{"emailAddress": n + "@example.com", "accountUuid": "u-" + n})})
	}
	if err := writeLogins(ls); err != nil {
		t.Fatal(err)
	}
	loginsMu.Unlock()
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("usage endpoint read: %s", r.URL)
	}))
	defer fake.Close()
	claudeBase = fake.URL // claudeHome puts it back
	next := func() string {
		t.Helper()
		loginUsageCache.Lock()
		loginUsageCache.m = nil
		loginUsageCache.Unlock()
		claudeUsage.Lock()
		claudeUsage.m = nil
		claudeUsage.Unlock()
		now := time.Now()
		for user, q := range map[string]struct{ five, week, days float64 }{
			"a@example.com": {1, .5, 1}, "b@example.com": {.1, .2, 6}, "c@example.com": {.1, .5, 2}, "d@example.com": {1, .5, 1}} {
			NoteClaudeLimits(user, []ClaudeLimit{{Kind: "five_hour", Used: q.five, ResetsAt: now.Add(time.Hour).Unix()},
				{Kind: "seven_day", Used: q.week, ResetsAt: now.Add(time.Duration(q.days*24) * time.Hour).Unix()}})
		}
		_, to, _, _ := NextLogin(context.Background(), "claude")
		return to
	}
	if err := SetSwitchOnly("claude", true); err != nil {
		t.Fatal(err)
	}
	if to := next(); to != "b@example.com" {
		t.Fatalf("by default it goes to the next in the list, not %q", to)
	}
	if err := SetSwitchNext("claude", SwitchSoonest); err != nil {
		t.Fatal(err)
	}
	if to := next(); to != "c@example.com" {
		t.Fatalf("soonest goes to %q, want c@example.com: d's five hours are used up", to)
	}
}

// soonestFirst goes by the longest window that stops an account, puts one
// it knows no coming reset of last, and keeps the list's order between two
// it can't tell apart.
func TestSoonestFirst(t *testing.T) {
	now := time.Now()
	at := func(d time.Duration) *time.Time { r := now.Add(d); return &r }
	const week = 7 * 24 * time.Hour
	u := map[string]SubscriptionQuota{
		"passed": {Windows: []QuotaWindow{{Span: week, ResetsAt: at(-time.Hour)}}},
		"three":  {Windows: []QuotaWindow{{Span: 5 * time.Hour, ResetsAt: at(time.Hour)}, {Span: week, ResetsAt: at(72 * time.Hour)}}},
		"nil":    {Windows: []QuotaWindow{{Span: week}}},
		"same":   {Windows: []QuotaWindow{{Span: week, ResetsAt: at(72 * time.Hour)}}},
		// a model's own week, an aside one and an unlimited one stop no account
		"one": {Windows: []QuotaWindow{{Span: week, ResetsAt: at(24 * time.Hour)}, {Span: 30 * 24 * time.Hour, Aside: true, ResetsAt: at(time.Hour)},
			{Span: 30 * 24 * time.Hour, Model: "opus", ResetsAt: at(time.Hour)}, {Span: 30 * 24 * time.Hour, Unlimited: true, ResetsAt: at(time.Hour)}}},
		// a workspace seat's month is what it loses
		"month": {Windows: []QuotaWindow{{Span: week, ResetsAt: at(time.Hour)}, {Span: 30 * 24 * time.Hour, ResetsAt: at(48 * time.Hour)}}},
	}
	var ls []Login
	for _, n := range []string{"unread", "passed", "three", "nil", "same", "one", "month"} {
		ls = append(ls, Login{User: n})
	}
	soonestFirst(ls, u, now)
	var got []string
	for _, l := range ls {
		got = append(got, l.User)
	}
	if want := []string{"one", "month", "three", "same", "unread", "passed", "nil"}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
}
