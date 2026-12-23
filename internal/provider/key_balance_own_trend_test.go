package provider

import (
	"testing"
	"time"
)

// spendsStub has KeySpent and KeySpends count the same calls, as package
// usage does: spends by key, each at its time.
func spendsStub(t *testing.T, spends map[string][]Spend, ok bool) {
	t.Helper()
	oldSpent, oldShared, oldSpends := KeySpent, KeySpentShared, KeySpends
	KeySpent = func(id string, start time.Time) (float64, bool) {
		v := 0.0
		for _, s := range spends[id] {
			if !s.At.Before(start) {
				v += s.USD
			}
		}
		return v, true
	}
	KeySpentShared = nil
	KeySpends = func(id string, start time.Time) ([]Spend, bool) {
		if !ok {
			return nil, false
		}
		var out []Spend
		for _, s := range spends[id] {
			if !s.At.Before(start) {
				out = append(out, s)
			}
		}
		return out, true
	}
	t.Cleanup(func() { KeySpent, KeySpentShared, KeySpends = oldSpent, oldShared, oldSpends })
}

// pointAt is what the curve says was left at t: its last point at or
// before t.
func pointAt(tr *BalanceTrend, t time.Time) (float64, bool) {
	v, ok := 0.0, false
	for _, p := range tr.Points {
		if p.At.After(t) {
			break
		}
		v, ok = p.Amount, true
	}
	return v, ok
}

// A balance typed by hand with a monthly refill has the curve every
// balance magpie reads has (TonyRL on Discord): what was typed less what
// the ledger counts spent on the key by each hour, whole again at each
// refill, ending at what the card shows is left. Its pace says when it
// runs out only when that comes before the next refill. Nothing of it is
// kept in the balance history, and with spend that can't be counted there
// is no curve.
func TestTypedBalanceHasATrend(t *testing.T) {
	probeSandbox(t)
	probeLocal = false
	day := func(d, h int) time.Time { return time.Date(2026, 11, d, h, 0, 0, 0, time.UTC) }
	k := keyID("sk-trend")
	spendsStub(t, map[string][]Spend{k: {
		{day(18, 10), 5}, // before it was typed: none of its
		{day(25, 10), 2}, // the cycle before the refill
		{day(30+3, 10), 1},
		{day(30+8, 10), 2},
		{day(30+10, 10), 1},
	}}, true)
	if err := Save(Provider{ID: "trendy", Name: "Trendy", Chat: "http://127.0.0.1:1/v1", Key: "sk-trend"}); err != nil {
		t.Fatal(err)
	}
	clockStub(t, day(20, 9))
	if err := SetKeyOwnBalance("trendy", k, &OwnBalance{USD: 10, Refill: &Refill{Every: RefillMonth, Day: 1}}); err != nil {
		t.Fatal(err)
	}
	now := day(30+11, 12) // Dec 11, 12:00
	clockStub(t, now)
	q := ownCards(t)["trendy|"]
	if q.Balance != "≈$6.00" {
		t.Fatalf("card %+v", q)
	}
	tr := q.BalanceTrend
	if tr == nil || len(tr.Points) < 3 {
		t.Fatalf("a typed balance with spend counted has no curve: %+v", tr)
	}
	for i, p := range tr.Points {
		if p.At.Before(now.Add(-balanceShowSpan)) || p.At.After(now) || i > 0 && p.At.Before(tr.Points[i-1].At) {
			t.Fatalf("point %d at %v, out of the curve's span or order", i, p.At)
		}
	}
	if last := tr.Points[len(tr.Points)-1]; !last.At.Equal(now) || last.Amount != 6 {
		t.Errorf("the curve ends at %+v, not at what the card shows", last)
	}
	for _, c := range []struct {
		at   time.Time
		want float64
	}{
		{day(28, 0), 8},     // the cycle before, less its $2
		{day(30, 23), 8},    // just before the refill
		{day(30+1, 1), 10},  // whole again
		{day(30+3, 11), 9},  // less Dec 3's $1
		{day(30+8, 11), 7},  // and Dec 8's $2
		{day(30+10, 11), 6}, // and Dec 10's $1
	} {
		if v, ok := pointAt(tr, c.at); !ok || v != c.want {
			t.Errorf("at %v the curve says %v %v, want %v", c.at, v, ok, c.want)
		}
	}
	if tr.RunsOut == nil || !tr.RunsOut.Before(*q.Estimate.Next) {
		t.Errorf("runs out %v, before the refill %v at this pace", tr.RunsOut, q.Estimate.Next)
	}
	if bh := readBalanceHist(); len(bh) != 0 {
		t.Errorf("an estimate kept in the balance history: %+v", bh)
	}

	// a refill tomorrow comes before it runs out: no day it runs out on
	if err := SetKeyBalanceRefill("trendy", k, &Refill{Every: RefillMonth, Day: 12}); err != nil {
		t.Fatal(err)
	}
	q = ownCards(t)["trendy|"]
	if q.BalanceTrend == nil || q.BalanceTrend.RunsOut != nil {
		t.Errorf("refills tomorrow, yet runs out %+v", q.BalanceTrend)
	}

	// credit that expires added Dec 5: drawn from then, what was left
	// before it can't be told from the spend alone
	clockStub(t, day(30+5, 0))
	if err := AddKeyExpiring("trendy", k, Expiring{Amount: 3, Until: "2026-12-31"}); err != nil {
		t.Fatal(err)
	}
	clockStub(t, now)
	q = ownCards(t)["trendy|"]
	if q.BalanceTrend == nil || q.BalanceTrend.Points[0].At.Before(day(30+5, 0)) {
		t.Fatalf("with credit that expires, the curve starts before it was given: %+v", q.BalanceTrend)
	}
	if last := q.BalanceTrend.Points[len(q.BalanceTrend.Points)-1]; q.Balance != ownBalanceText(last.Amount, "") {
		t.Errorf("the curve ends at %v, the card shows %s", last.Amount, q.Balance)
	}

	// synced spend that can't be read: no curve
	spendsStub(t, nil, false)
	if q := ownCards(t)["trendy|"]; q.BalanceTrend != nil {
		t.Errorf("a curve from spend that couldn't be counted: %+v", q.BalanceTrend)
	}
}
