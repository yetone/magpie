package provider

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// setClaudeEnds writes side back with its refresh token ending at ends,
// or saying no end when ends is zero.
func setClaudeEnds(t *testing.T, side savedLogin, now, ends time.Time) {
	t.Helper()
	o := map[string]any{"accessToken": "old-access", "refreshToken": "old-refresh",
		"expiresAt": now.Add(time.Hour).UnixMilli(), "subscriptionType": "max"}
	if !ends.IsZero() {
		o["refreshTokenExpiresAt"] = ends.UnixMilli()
	}
	side.Auth = mustJSONRaw(t, map[string]any{"claudeAiOauth": o})
	setSideClaude(t, side)
}

// rowEnds is the SignInEnds of user's row among the Claude accounts.
func rowEnds(t *testing.T, user string) *time.Time {
	t.Helper()
	for _, l := range Logins("claude") {
		if strings.EqualFold(l.User, user) {
			return l.SignInEnds
		}
	}
	t.Fatalf("no row for %s", user)
	return nil
}

// A Claude account's row and card say when its sign-in ends only within
// a week of it, or once it is past (DIYgod on X: two idle accounts on a
// remote magpie ended at their 30 days with nothing said); further off,
// with no end said, or signed out already (the row says that), nothing.
func TestClaudeSignInEndsOnRowAndCard(t *testing.T) {
	_, side := claudeAuthFixture(t, "")
	now := time.Now()
	card := func() *time.Time {
		t.Helper()
		qs := withSignInEnds([]SubscriptionQuota{{Provider: "claude", User: strings.ToUpper(side.User)}}, now)
		return qs[0].SignInEnds
	}
	for _, c := range []struct {
		name  string
		ends  time.Time
		shown bool
	}{
		{"30 days off", now.Add(30 * 24 * time.Hour), false},
		{"8 days off", now.Add(8 * 24 * time.Hour), false},
		{"6 days off", now.Add(6 * 24 * time.Hour), true},
		{"an hour off", now.Add(time.Hour), true},
		{"past", now.Add(-time.Hour), true},
		{"no end said", time.Time{}, false},
	} {
		setClaudeEnds(t, side, now, c.ends)
		row, cd := rowEnds(t, side.User), card()
		if !c.shown {
			if row != nil || cd != nil {
				t.Errorf("%s: row %v card %v, want nothing", c.name, row, cd)
			}
			continue
		}
		want := time.UnixMilli(c.ends.UnixMilli())
		if row == nil || !row.Equal(want) || cd == nil || !cd.Equal(want) {
			t.Errorf("%s: row %v card %v, want %v", c.name, row, cd, want)
		}
	}

	// signed out: its row says Sign in again, not when it ends
	side.Lapsed = claudeAuthLapse
	setClaudeEnds(t, side, now, now.Add(2*24*time.Hour))
	if row := rowEnds(t, side.User); row != nil {
		t.Errorf("a signed-out row says its end: %v", row)
	}
}

// The end a card says is this computer's to say: a card a Remote magpie
// told keeps the end it told, and a card here whose account no longer
// ends soon (signed in anew) says none, though the array it came in had
// one. The array given is never written into.
func TestWithSignInEndsKeepsRemoteCards(t *testing.T) {
	_, side := claudeAuthFixture(t, "")
	now := time.Now()
	setClaudeEnds(t, side, now, now.Add(30*24*time.Hour))
	told, stale := now.Add(3*24*time.Hour).UTC(), now.Add(time.Hour).UTC()
	in := []SubscriptionQuota{
		{Provider: "mini/claude", User: side.User, From: "mini", SignInEnds: &told},
		{Provider: "claude", User: side.User, SignInEnds: &stale},
		{Provider: "codex", User: side.User},
	}
	out := withSignInEnds(in, now)
	if out[0].SignInEnds == nil || !out[0].SignInEnds.Equal(told) {
		t.Errorf("a remote's told end: %v, want %v", out[0].SignInEnds, told)
	}
	if out[1].SignInEnds != nil {
		t.Errorf("a card signed in anew says an end: %v", out[1].SignInEnds)
	}
	if out[2].SignInEnds != nil {
		t.Errorf("a Codex card says a Claude end: %v", out[2].SignInEnds)
	}
	if in[1].SignInEnds != &stale {
		t.Error("the array given was written into")
	}
}

// The cards another magpie is told (CachedCards, read through
// /v1/magpie/quotas) carry the end as signInEnds, so a Remote magpie's
// account says it on the computer reading it.
func TestCachedCardsTellSignInEnds(t *testing.T) {
	_, side := claudeAuthFixture(t, "")
	now := time.Now()
	ends := now.Add(5 * 24 * time.Hour)
	setClaudeEnds(t, side, now, ends)
	reset := func() {
		subscriptionUsageCache.Lock()
		subscriptionUsageCache.data = nil
		subscriptionUsageCache.Unlock()
	}
	t.Cleanup(reset)
	readAt := now
	subscriptionUsageCache.Lock()
	subscriptionUsageCache.data = []SubscriptionQuota{{Provider: "claude", Name: "Claude Code", User: side.User, ReadAt: &readAt,
		Windows: []QuotaWindow{{Name: "5 hours", Used: 10}}}}
	subscriptionUsageCache.Unlock()
	q := cardOf(CachedCards(now), "claude", side.User)
	if q == nil {
		t.Fatal("no Claude card told")
	}
	if q.SignInEnds == nil || !q.SignInEnds.Equal(time.UnixMilli(ends.UnixMilli())) {
		t.Fatalf("told card's end: %v, want %v", q.SignInEnds, ends)
	}
	b, err := json.Marshal(q)
	if err != nil || !strings.Contains(string(b), `"signInEnds":"`) {
		t.Fatalf("told as %s (%v)", b, err)
	}
	var back SubscriptionQuota
	if err := json.Unmarshal(b, &back); err != nil || back.SignInEnds == nil || !back.SignInEnds.Equal(*q.SignInEnds) {
		t.Fatalf("read back: %v (%v)", back.SignInEnds, err)
	}
	// and the rows `magpie quota` and the gateway's quota report draw
	// (KeptQuotaReport) carry it too
	var row *Quota
	for _, r := range keptQuotaReport(now, false) {
		if r.Provider == "claude" && r.User == side.User {
			row = &r
		}
	}
	if row == nil || row.SignInEnds == nil || !row.SignInEnds.Equal(*q.SignInEnds) {
		t.Fatalf("quota report's row: %+v", row)
	}
	// and a read asked for now (QuotaReport, RefreshReport) the same
	if got := withSignInEnds([]SubscriptionQuota{{Provider: "claude", User: side.User}}, now); got[0].SignInEnds == nil {
		t.Fatal("a fresh read's card has no end")
	}
}
