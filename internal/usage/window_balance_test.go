package usage

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// chenMeoo is chen's Meoo card (Discord, v0.1.5874) as /api/quotas told
// it, with an account name added (the report had them taken out): its
// "0 积分" balance is what its 积分用量 window has left, told again.
const chenMeoo = `{"provider":"meoo","name":"Meoo","plan":"个人版","windows":[{"name":"积分用量","used":100,"display":"5,533 / 5,533 积分","amount":5533,"limit":5533,"unit":"积分","trayKind":"name:积分用量"},{"name":"每日登录","used":0,"display":"500 积分/日","text":true,"aside":true}],"balance":"0 积分","readAt":"2026-12-07T14:00:09.701499223+08:00","lastServedAt":"2026-12-01T11:49:42.885127085Z"}`

// chenMeooReadings is that card's 积分用量 readings, as kept.
const chenMeooReadings = `[{"at":"2026-12-01T11:50:36Z","left":0},{"at":"2026-12-07T02:16:37Z","left":0},{"at":"2026-12-07T02:20:44Z","left":0,"limit":5533},{"at":"2026-12-07T06:01:17Z","left":0,"limit":5533}]`

// chen on Discord (v0.1.5874): a routing group of four Meoo accounts
// said "not reckoned yet" on every one, for good. Each card tells a
// balance, and any card with a balance was left out with no reason, so
// the row could neither reckon it nor say why. Meoo's balance is its
// 积分用量 window's own left, not a purse beside it: the window is tried
// like any other, and tells what stands in its way (no reset clock, too
// few readings).
func TestWithWindowHoldsTriesAWindowItsBalanceRetells(t *testing.T) {
	holdsHome(t)
	now := holdClock(t, time.Date(2026, 12, 7, 6, 5, 0, 0, time.UTC))
	var q provider.SubscriptionQuota
	if err := json.Unmarshal([]byte(chenMeoo), &q); err != nil {
		t.Fatal(err)
	}
	q.User = "m1@example.com"
	var pts []provider.QuotaPoint
	if err := json.Unmarshal([]byte(chenMeooReadings), &pts); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]map[string][]provider.QuotaPoint{"meoo|m1@example.com": {"积分用量": pts}})
	if err := provider.MergeQuotaHistory(b, now); err != nil {
		t.Fatal(err)
	}
	w := WithWindowHolds([]provider.SubscriptionQuota{q}, now)[0].Windows[0]
	if w.HoldsWhy != provider.HoldsNoClock || w.SpendWhy != provider.SpendFew {
		t.Errorf("积分用量: holds why %q, spend why %q, want %q and %q", w.HoldsWhy, w.SpendWhy, provider.HoldsNoClock, provider.SpendFew)
	}
}

// A balance of its own beside a card's windows (Codex's credits) may
// have paid for its calls, so no window of it is reckoned, and each one
// says so rather than nothing.
func TestWithWindowHoldsSaysABalanceBesideIsWhy(t *testing.T) {
	holdsHome(t)
	now := holdClock(t, time.Date(2026, 12, 7, 6, 5, 0, 0, time.UTC))
	reset := now.Add(3 * time.Hour)
	q := provider.SubscriptionQuota{Provider: "codex", User: "sam@example.com", Balance: "12 credits", ReadAt: &now,
		Windows: []provider.QuotaWindow{{Name: "5 hours", Used: 40, ResetsAt: &reset, Span: 5 * time.Hour}}}
	Append(Record{Time: now.Add(-time.Hour), Provider: "codex", ProviderAccount: "sam@example.com", Model: "gpt-5.5", Input: 1000, Output: 1000, Status: 200})
	// a key's card, its provider's only one, whose spend alone is tried:
	// a ClinePass key with its balance beside its limits
	key := provider.SubscriptionQuota{Provider: "clinepass", Balance: "$4.20", ReadAt: &now,
		Windows: []provider.QuotaWindow{{Name: "Monthly", Used: 40, ResetsAt: &reset, Span: 30 * 24 * time.Hour}}}
	got := WithWindowHolds([]provider.SubscriptionQuota{q, key}, now)
	if w := got[0].Windows[0]; w.Holds != nil || w.Spend != nil || w.HoldsWhy != provider.HoldsBalance || w.SpendWhy != provider.SpendBalance {
		t.Errorf("beside a balance: %+v %+v, holds why %q, spend why %q", w.Holds, w.Spend, w.HoldsWhy, w.SpendWhy)
	}
	if w := got[1].Windows[0]; w.Spend != nil || w.HoldsWhy != "" || w.SpendWhy != provider.SpendBalance {
		t.Errorf("a key's card beside its balance: %+v, holds why %q, spend why %q", w.Spend, w.HoldsWhy, w.SpendWhy)
	}
}

func TestPaidApart(t *testing.T) {
	meoo := []provider.QuotaWindow{{Name: "积分用量", Used: 100, Amount: 5533, Limit: 5533, Unit: "积分"}, {Name: "每日登录", Text: true, Aside: true}}
	pool := []provider.QuotaWindow{{Name: "Pool", Used: 40, Amount: 4000, Limit: 10000, Unit: "credits"}}
	five := []provider.QuotaWindow{{Name: "5 hours", Used: 40}}
	for _, c := range []struct {
		balance string
		windows []provider.QuotaWindow
		apart   bool
	}{
		{"", five, false},
		{"0 积分", meoo, false},          // chen's Meoo: its window's left
		{"6,000 credits", pool, false}, // 10000 − 4000
		{"6k credits", pool, false},
		{"6,050 Credits", pool, false}, // rounded within 1% of the whole
		{"5,000 credits", pool, true},  // another number: a purse beside
		{"6,000 积分", pool, true},       // another unit
		{"12 credits", five, true},     // Codex: windows in percent only
		{"$6000", pool, true},          // money, not the window's credits
		{"credits left", pool, true},   // no number
		{"6000", pool, true},           // no unit to match
	} {
		if got := paidApart(provider.SubscriptionQuota{Balance: c.balance, Windows: c.windows}); got != c.apart {
			t.Errorf("%q beside %s: apart %v, want %v", c.balance, c.windows[0].Name, got, c.apart)
		}
	}
}
