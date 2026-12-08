package gateway

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func readCodexResetUsage(t *testing.T, users ...string) {
	t.Helper()
	// Finish post-reset reads before the fake backend and HOME are restored
	t.Cleanup(func() {
		if !provider.ReadUsageNow(context.Background(), "codex", users...) {
			t.Error("the final usage reading never came back")
		}
		for _, u := range users {
			provider.StaleAllowance("codex", u)
		}
	})
	if !provider.ReadUsageNow(t.Context(), "codex", users...) {
		t.Fatal("never read")
	}
	all := provider.Allowances("codex")
	for _, user := range users {
		if !all[user].WeekUsedUp(time.Now()) {
			t.Fatalf("the week for %s was not read used up: %+v", user, all)
		}
	}
}

func TestCodexResetUsageWaitsForRead(t *testing.T) {
	fresh(t)
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		provider.LoginUsageVia(func(_ context.Context, _ string) map[string]provider.SubscriptionQuota {
			select {
			case <-time.After(6 * time.Second):
			case <-release:
			}
			week := time.Now().Add(72 * time.Hour)
			return map[string]provider.SubscriptionQuota{"me@example.com": {Windows: []provider.QuotaWindow{
				{Used: 100, Span: 7 * 24 * time.Hour, ResetsAt: &week, Credits: true},
			}}}
		})
		t.Cleanup(func() {
			close(release)
			provider.LoginUsageVia(nil)
		})
		readCodexResetUsage(t, "me@example.com")
	})
}

func TestCodexResetUsageWaitsAtCleanup(t *testing.T) {
	fresh(t)
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		var finished atomic.Bool
		unblock := make(chan struct{})
		provider.LoginUsageVia(func(_ context.Context, _ string) map[string]provider.SubscriptionQuota {
			if calls.Add(1) > 1 {
				select {
				case <-time.After(6 * time.Second):
				case <-unblock:
				}
				finished.Store(true)
			}
			week := time.Now().Add(72 * time.Hour)
			return map[string]provider.SubscriptionQuota{"me@example.com": {Windows: []provider.QuotaWindow{
				{Used: 100, Span: 7 * 24 * time.Hour, ResetsAt: &week, Credits: true},
			}}}
		})
		t.Cleanup(func() {
			close(unblock)
			provider.LoginUsageVia(nil)
		})
		t.Cleanup(func() {
			if !finished.Load() {
				t.Error("the usage read outlived the helper's cleanup")
			}
		})
		readCodexResetUsage(t, "me@example.com")
		provider.StaleAllowance("codex", "me@example.com")
		release := provider.Unwaited()
		provider.Allowances("codex")
		release()
		synctest.Wait()
	})
}

// shangyuan0818 on X: the week used up over an hour, the turns going on
// on the account's credits, and no reset spent by itself. A turn magpie
// relays spends it first (resetBeforeCredits) with the account's usage
// read from the backend as magpie reads it, not handed to the routing:
// relayed on Codex's own sign-in, and routed to it past one held.
func TestCodexResetBeforeCreditsAsRead(t *testing.T) {
	old := allowances
	allowances = provider.Allowances // the accounts' windows as read, here
	t.Cleanup(func() { allowances = old })
	t.Run("relayed", func(t *testing.T) {
		codexSignedIn(t)
		b := newResetBackend(t, "acct-1")
		b.credits["acct-1"] = true
		if err := provider.SetCodexAutoResetCase("me@example.com", provider.ResetCaseWeek, true); err != nil {
			t.Fatal(err)
		}
		readCodexResetUsage(t, "me@example.com")
		srv := New()
		code, body := resetPost(t, srv)
		if tried, spent := b.seen(); code != 200 || !strings.Contains(body, "pong") || spent != "acct-1" {
			t.Fatalf("%d %s tried %q spent %q", code, body, tried, spent)
		}
	})
	t.Run("routed", func(t *testing.T) {
		codexSignedIn(t, "spare@example.com")
		b := newResetBackend(t, "acct-1", "acct-2")
		b.held["acct-2"] = 0
		b.credits["acct-1"] = true
		if err := provider.SetCodexAutoResetCase("me@example.com", provider.ResetCaseWeek, true); err != nil {
			t.Fatal(err)
		}
		readCodexResetUsage(t, "me@example.com", "spare@example.com")
		srv := New()
		code, body := resetPost(t, srv)
		if tried, spent := b.seen(); code != 200 || !strings.Contains(body, "pong") || spent != "acct-1" {
			t.Fatalf("%d %s tried %q spent %q", code, body, tried, spent)
		}
	})
}
