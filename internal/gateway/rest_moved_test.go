package gateway

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A user on Discord: a ChatGPT account refused till its week's reset had
// the week reset early. Its usage, read at 95% before, was read at 0%, and
// the row went on saying "429 out of quota" till the old reset two days on.
// The refusal was for a week that has ended, so it ends with it. The same
// week read lower isn't one started again, and a refusal till another time
// stands (#2718).
func TestRestEndsWithTheWindowItNamed(t *testing.T) {
	far := time.Now().Add(50 * time.Hour).Truncate(time.Second)
	later := time.Now().Add(7 * 24 * time.Hour).Truncate(time.Second)
	for _, tc := range []struct {
		name  string
		until time.Time
		reset time.Time
		lifts bool
	}{
		{"its week reset early", far.Add(20 * time.Second), later, true},
		{"the same week", far, far, false},
		{"refused till another time", far.Add(3 * time.Hour), later, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			agent := fmt.Sprintf("plugin:moved-%d", easedRuns.Add(1))
			const user, model = "me@example.com", "gpt-6-luna"
			var mu sync.Mutex
			used, resets := 95.0, far
			provider.LoginUsageVia(func(_ context.Context, ag string) map[string]provider.SubscriptionQuota {
				if ag != agent {
					return map[string]provider.SubscriptionQuota{}
				}
				mu.Lock()
				defer mu.Unlock()
				r := resets
				return map[string]provider.SubscriptionQuota{user: {Provider: ag, Windows: []provider.QuotaWindow{
					{Name: "7 days", Used: used, Span: 7 * 24 * time.Hour, ResetsAt: &r},
				}}}
			})
			t.Cleanup(func() { provider.LoginUsageVia(nil) })
			readAs := func(u float64, at time.Time) {
				t.Helper()
				mu.Lock()
				used, resets = u, at
				mu.Unlock()
				provider.StaleAllowance(agent, user)
				waitFor(t, fmt.Sprintf("a reading of %v%%", u), func() bool {
					a := provider.Allowances(agent)[user]
					return len(a) > 0 && a[0].Used == u && a[0].Resets.Equal(at)
				})
			}
			readAs(95, far)
			c := candidate{p: provider.Provider{ID: "moved", Account: &provider.Account{Agent: agent, User: user}}, model: model, rest: "moved@" + user}
			id := c.restID()
			restingUntil.Lock()
			restingUntil.m[id], restingUntil.note[id] = tc.until, Rest{
				Why: failQuota, Status: http.StatusTooManyRequests, Until: tc.until, By: "resets", Key: id, Model: model,
				agent: agent, user: user,
			}
			restingUntil.Unlock()
			t.Cleanup(func() { clearRest(id) })
			readAs(0, tc.reset)
			resting := func() bool { _, ok := restOf(id); return ok }
			if tc.lifts {
				waitFor(t, "the rest till the old week's reset to end", func() bool { return !resting() })
				return
			}
			// the next reading is made only once this one's hooks were told
			readAs(1, tc.reset)
			if !resting() {
				t.Fatal("the rest ended, though no window it named has")
			}
		})
	}
}

// A ChatGPT account held whole (codexHolds) till its week's reset is let go
// with that week, and only then.
func TestCodexHoldEndsWithItsWindow(t *testing.T) {
	fresh(t)
	const user = "moved-hold@example.com"
	far := time.Now().Add(50 * time.Hour).Truncate(time.Second)
	who := strings.ToLower(user)
	codexHolds.Lock()
	if codexHolds.m == nil {
		codexHolds.m = map[string]codexHold{}
	}
	codexHolds.m[who] = codexHold{until: far, why: failQuota}
	codexHolds.Unlock()
	t.Cleanup(func() { liftCodexHold(user) })
	held := func() bool {
		codexHolds.Lock()
		defer codexHolds.Unlock()
		_, ok := codexHolds.m[who]
		return ok
	}
	windowMoved("codex", user, []time.Time{far.Add(-5 * time.Hour)})
	if !held() {
		t.Fatal("another window started again, and the hold till the week's reset ended")
	}
	windowMoved("codex", user, []time.Time{far.Add(-time.Minute)})
	if held() {
		t.Fatal("its week started again, and the account is still held till the old reset")
	}
}

// A rest that ended first, by itself or with a restart, leaves its notice,
// "429 out of quota" till the time the vendor gave: it goes with the window
// too, and stands beside a reading that says nothing of that window.
func TestLimitNoticeEndsWithTheWindowItNamed(t *testing.T) {
	said := []byte(`{"error":{"message":"You've hit your usage limit. Try again later.","type":"usage_limit_reached"}}`)
	for _, tc := range []struct {
		name  string
		told  func(agent, user string, until time.Time)
		rests bool
		stays bool
	}{
		{"its week reset early", func(a, u string, at time.Time) { windowMoved(a, u, []time.Time{at.Add(time.Minute)}) }, false, false},
		{"its week read full and started again", func(a, u string, _ time.Time) { restarted(a, u) }, false, false},
		{"another window started again", func(a, u string, at time.Time) { windowMoved(a, u, []time.Time{at.Add(-5 * time.Hour)}) }, false, true},
		{"another account's week", func(a, _ string, at time.Time) { windowMoved(a, "you@example.com", []time.Time{at}) }, false, true},
		{"only read roomier", func(a, u string, _ time.Time) { renewed(a, u) }, false, true},
		{"still resting for something else", func(a, u string, at time.Time) { windowMoved(a, u, []time.Time{at.Add(-5 * time.Hour)}) }, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := limitedAccount(t)
			id := c.restKey()
			until := time.Now().Add(50 * time.Hour).Truncate(time.Second)
			r := New().restAfter(&c, http.StatusTooManyRequests, http.Header{"X-Ratelimit-Reset": {fmt.Sprint(until.Unix())}}, said)
			n, ok := noticeOf(t, id)
			if r.Why != failQuota || !ok || n.Until.Sub(until).Abs() > time.Minute {
				t.Fatalf("rested %+v with notice %+v (%v), want one out of quota till %v", r, n, ok, until)
			}
			if !tc.rests {
				expire(id)
				restartNotices()
			}
			tc.told(c.p.Account.Agent, c.p.Account.User, until)
			if _, ok := noticeOf(t, id); ok != tc.stays {
				t.Fatalf("the notice stands: %v, want %v", ok, tc.stays)
			}
			// written, so a restart doesn't bring it back
			restartNotices()
			if _, ok := noticeOf(t, id); ok != tc.stays {
				t.Fatalf("after a restart the notice stands: %v, want %v", ok, tc.stays)
			}
		})
	}
}
