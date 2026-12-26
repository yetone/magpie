package provider

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// toldMoved registers an OnMoved hook for the test alone and gives what it
// was told so far.
func toldMoved(t *testing.T) func() []time.Time {
	t.Helper()
	movedHooks.Lock()
	hooks := movedHooks.fs
	movedHooks.Unlock()
	t.Cleanup(func() {
		movedHooks.Lock()
		movedHooks.fs = hooks
		movedHooks.Unlock()
	})
	var mu sync.Mutex
	var told []time.Time
	OnMoved(func(_, _ string, was []time.Time) {
		mu.Lock()
		told = append(told, was...)
		mu.Unlock()
	})
	return func() []time.Time {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(told)
	}
}

// A user on Discord: two of four ChatGPT accounts had their week reset, the
// Usage page's refresh read them at 0%, and routing went on weighing them at
// the 95% it had. What the page reads reaches routing at once, with nothing
// more asked of the vendor.
func TestRefreshedCardsReachRouting(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	startWithNoAllowancesRead(t)
	moved := toldMoved(t)
	const agent, user, other = "plugin:landsco", "Me@fake", "other@fake"
	old := time.Now().Add(50 * time.Hour).Truncate(time.Second)
	later := time.Now().Add(7 * 24 * time.Hour).Truncate(time.Second)
	card := func(user string, used float64, resets time.Time) SubscriptionQuota {
		at := time.Now()
		return SubscriptionQuota{Provider: agent, User: user, ReadAt: &at, Windows: []QuotaWindow{
			{Name: "Weekly", Used: used, Span: 7 * 24 * time.Hour, ResetsAt: &resets}}}
	}
	var asked atomic.Int32
	LoginUsageVia(func(_ context.Context, a string) map[string]SubscriptionQuota {
		if a != agent {
			return map[string]SubscriptionQuota{}
		}
		asked.Add(1)
		return map[string]SubscriptionQuota{user: card(user, 95, old), other: card(other, 30, old)}
	})
	t.Cleanup(func() { LoginUsageVia(nil) })
	used := func(user string) float64 {
		t.Helper()
		usedCache.Lock()
		defer usedCache.Unlock()
		a := usedCache.m[agent][user]
		if len(a) != 1 {
			t.Fatalf("routing holds %+v for %s", a, user)
		}
		return a[0].Used
	}

	// routing hasn't read this agent: its first reading is of all its
	// accounts, so a card alone doesn't stand for it
	landCards([]SubscriptionQuota{card(user, 95, old)}, allowancesBegan())
	usedCache.Lock()
	m := usedCache.m[agent]
	usedCache.Unlock()
	if m != nil {
		t.Fatalf("one card made up routing's whole reading: %+v", m)
	}

	readAllowancesAgain(t, agent)
	if used(user) != 95 || used(other) != 30 {
		t.Fatal("the first reading isn't routing's")
	}
	n := asked.Load()
	// the same week, read lower: told to routing, nothing started again
	landCards([]SubscriptionQuota{card(user, 94, old)}, allowancesBegan())
	if got := used(user); got != 94 {
		t.Fatalf("the refreshed card said 94%%, routing weighs %v%%", got)
	}
	if got := moved(); len(got) != 0 {
		t.Fatalf("the same week, told of windows started again: %v", got)
	}
	// its week reset early
	landCards([]SubscriptionQuota{card(user, 0, later)}, allowancesBegan())
	if got := used(user); got != 0 {
		t.Fatalf("the refreshed card said 0%%, routing weighs %v%%", got)
	}
	if got := moved(); len(got) != 1 || !got[0].Equal(old) {
		t.Fatalf("its week started again: told %v, want [%v]", got, old)
	}
	if used(other) != 30 {
		t.Fatal("the account not read lost its reading")
	}

	// a refresh that failed shows an earlier reading; an older card and one
	// read by an account's name since aren't news either
	failed := card(user, 60, later)
	before := time.Now().Add(-time.Minute)
	failed.ReadAt, failed.AsOf = nil, &before
	landCards([]SubscriptionQuota{failed}, allowancesBegan())
	stale := card(user, 60, later)
	stale.ReadAt = &before
	landCards([]SubscriptionQuota{stale}, allowancesBegan())
	landCards([]SubscriptionQuota{{Provider: agent, User: user, Error: "502 Bad Gateway"}}, allowancesBegan())
	if got := used(user); got != 0 {
		t.Fatalf("an older reading stood over the newer one: %v%%", got)
	}
	if n != asked.Load() {
		t.Fatalf("the cards had the vendor asked %d times more", asked.Load()-n)
	}
}

// Refresh on one account's card, as the page asks it: routing weighs what it
// read with no reading of its own.
func TestRefreshUsageReachesRouting(t *testing.T) {
	home := claudeHome(t)
	claudeSignIn(t, home, time.Now().Add(time.Hour))
	writeFile(t, filepath.Join(home, ".claude.json"), map[string]any{"oauthAccount": map[string]any{"emailAddress": "lands@example.com", "accountUuid": "u-lands"}})
	rememberLogins(true)
	user := ""
	for _, l := range Logins("claude") {
		if l.Active {
			user = l.User
		}
	}
	if user == "" {
		t.Fatalf("no Claude account signed in: %+v", Logins("claude"))
	}
	var out atomic.Value
	runs := fakeClaudeUsage(t, &out, nil)
	startWithNoAllowancesRead(t)
	moved := toldMoved(t)
	at := func(in time.Duration) string {
		return time.Now().UTC().Add(in).Format("Jan 2 at 3:04pm") + " (UTC)"
	}
	used := func() float64 {
		t.Helper()
		usedCache.Lock()
		defer usedCache.Unlock()
		for _, l := range usedCache.m["claude"][user] {
			if l.Span == 7*24*time.Hour {
				return l.Used
			}
		}
		t.Fatalf("routing holds no week: %+v", usedCache.m["claude"][user])
		return 0
	}
	out.Store("Current week (all models): 95% used · resets " + at(50*time.Hour) + "\n")
	AskClaudeUsage()
	readAllowancesAgain(t, "claude")
	if got := used(); got != 95 {
		t.Fatalf("routing first reads %v%%", got)
	}
	out.Store("Current week (all models): 3% used · resets " + at(160*time.Hour) + "\n")
	claudeUsage.Lock()
	for k, e := range claudeUsage.m { // past the least time between two runs
		e.tried = e.tried.Add(-time.Minute)
		claudeUsage.m[k] = e
	}
	claudeUsage.Unlock()
	n := runs.Load()
	RefreshUsage(context.Background(), "claude", user)
	if runs.Load() != n+1 {
		t.Fatalf("/usage ran %d times for one refresh", runs.Load()-n)
	}
	if got := used(); got != 3 {
		t.Fatalf("the refresh read 3%%, routing still weighs %v%%", got)
	}
	if got := moved(); len(got) != 1 {
		t.Fatalf("its week started again: told %v", got)
	}
}

// movedFrom: a window clearly started again before its reset, and nothing
// that only looks it.
func TestAllowanceMovedFrom(t *testing.T) {
	now := time.Now()
	week := func(used float64, in time.Duration) Allowance {
		return Allowance{{Name: "Weekly", Used: used, Resets: now.Add(in), Span: 7 * 24 * time.Hour}}
	}
	for _, tc := range []struct {
		name    string
		was, is Allowance
		want    int
	}{
		{"reset early", week(95, 50*time.Hour), week(0, 168*time.Hour), 1},
		{"the plan upgraded, the same reset", week(90, 115*time.Hour), week(5, 115*time.Hour+time.Minute), 0},
		{"used more, its reset later", week(20, 50*time.Hour), week(40, 60*time.Hour), 0},
		{"unused, its reset going on with the clock", week(0, 50*time.Hour), week(0, 60*time.Hour), 0},
		{"still full", week(100, 50*time.Hour), week(99, 168*time.Hour), 0},
		{"its old reset gone by", week(95, -time.Hour), week(0, 167*time.Hour), 0},
		{"no such window now", week(95, 50*time.Hour), Allowance{{Name: "5 hours", Resets: now.Add(168 * time.Hour)}}, 0},
	} {
		if got := tc.is.movedFrom(tc.was, 98, now); len(got) != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}
