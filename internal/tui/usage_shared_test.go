package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// The Usage page of the TUI tells an account's balance once too, its keys
// on one line (#4413); keys that merely may be of one account keep theirs.
func TestQuotaLinesTellAnAccountsBalanceOnce(t *testing.T) {
	now := time.Now()
	hour := now.Add(-time.Hour)
	card := func(user, balance, shared string, asOf *time.Time) provider.SubscriptionQuota {
		return provider.SubscriptionQuota{Provider: "relay", Name: "Relay", User: user, Balance: balance, SharedBalance: shared, AsOf: asOf, MaybeShared: shared == ""}
	}
	lines := quotaLines([]provider.SubscriptionQuota{
		card("k1", "$8.80", "k1", &hour), card("k2", "$8.39", "k1", nil), card("k3", "$8.39", "k1", nil),
		card("m1", "$5.00", "", nil), card("m2", "$5.00", "", nil),
		card("p1", "$2.00", "p1", nil), card("p2", "$2.00", "p1", nil),
	}, true, false, 200, now)
	got := strings.Join(lines[1:], "\n") // no terminal here, so no colour
	if len(lines) != 5 || !strings.Contains(got, "k1 +2 keys") || !strings.Contains(got, "p1 +1 key ") ||
		strings.Count(got, "$8.39") != 1 || strings.Contains(got, "$8.80") || strings.Count(got, "$5.00") != 2 {
		t.Fatalf("%d lines:\n%s", len(lines), got)
	}
}
