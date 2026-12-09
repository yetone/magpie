package provider

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// bigBalanceHist writes a history like a real one of ~370 KB: keys keys
// of n points each, ending an hour before t0.
func bigBalanceHist(tb testing.TB, t0 time.Time, keys, n int) {
	tb.Helper()
	h := balanceHist{}
	for k := range keys {
		pts := make([]BalancePoint, n)
		for i := range pts {
			pts[i] = BalancePoint{At: t0.Add(-time.Hour - time.Duration(n-i)*10*time.Minute), Amount: float64(1000 - i)}
		}
		h[quotaHistKey("relay", fmt.Sprintf("acct-%d", k))] = pts
	}
	balanceHistMu.Lock()
	writeBalanceHist(h)
	balanceHistMu.Unlock()
}

// TestBalanceHistoryMoveKeptThenWritten: a reading that only moves a
// key's last point is the history at once, to every reader, but isn't
// written until balanceHistWriteEvery has passed since the last write,
// or a point is added; the file written has every move.
func TestBalanceHistoryMoveKeptThenWritten(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t0 := time.Date(2026, 10, 3, 8, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	key := quotaHistKey("deepseek", "main")
	file := func() []BalancePoint {
		t.Helper()
		b, err := os.ReadFile(balanceHistPath())
		if err != nil {
			t.Fatal(err)
		}
		h := balanceHist{}
		if err := json.Unmarshal(b, &h); err != nil {
			t.Fatal(err)
		}
		return h[key]
	}
	noteBalanceHistory([]SubscriptionQuota{balCard("Main", "¥10.00")}, at(0))
	noteBalanceHistory([]SubscriptionQuota{balCard("Main", "¥10.00")}, at(10)) // added: written
	if got := file(); len(got) != 2 || !got[1].At.Equal(at(10)) {
		t.Fatalf("file = %+v, want the second point written", got)
	}
	qs := []SubscriptionQuota{balCard("Main", "¥10.00")}
	noteBalanceHistory(qs, at(12)) // moves the run's end: kept
	if got := file(); !got[1].At.Equal(at(10)) {
		t.Fatalf("a move within %v of the last write was written: %+v", balanceHistWriteEvery, got)
	}
	if got := readBalanceHist()[key]; len(got) != 2 || !got[1].At.Equal(at(12)) {
		t.Fatalf("history = %+v, want the end moved to %v", got, at(12))
	}
	if tr := qs[0].BalanceTrend; tr == nil || !tr.Points[len(tr.Points)-1].At.Equal(at(12)) {
		t.Fatalf("trend = %+v, want the moved end", tr)
	}
	noteBalanceHistory([]SubscriptionQuota{balCard("Main", "¥10.00")}, at(14))
	if got := file(); !got[1].At.Equal(at(10)) {
		t.Fatalf("written early: %+v", got)
	}
	noteBalanceHistory([]SubscriptionQuota{balCard("Main", "¥10.00")}, at(15)) // 5 min since the write
	if got := file(); len(got) != 2 || !got[1].At.Equal(at(15)) {
		t.Fatalf("file = %+v, want the end at %v", got, at(15))
	}

	// a write by anyone else is read, and the move kept is not taken over it
	noteBalanceHistory([]SubscriptionQuota{balCard("Main", "¥10.00")}, at(16))
	if err := os.WriteFile(balanceHistPath(), []byte(`{"`+key+`":[{"at":"2026-10-03T08:00:00Z","amount":7}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readBalanceHist()[key]; len(got) != 1 || got[0].Amount != 7 {
		t.Fatalf("after another's write: %+v", got)
	}
}

// TestBalanceHistoryMoveCopiesNothingElse: a reading that only moves one
// key's last point, over a history of hundreds of KB, copies, writes and
// parses none of the rest.
func TestBalanceHistoryMoveCopiesNothingElse(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t0 := time.Date(2026, 10, 3, 8, 0, 0, 0, time.UTC)
	bigBalanceHist(t, t0, 60, 120)
	noteBalanceHistory([]SubscriptionQuota{balCard("Main", "¥10.00")}, t0)
	noteBalanceHistory([]SubscriptionQuota{balCard("Main", "¥10.00")}, t0.Add(10*time.Minute))
	s := 0
	allocs := testing.AllocsPerRun(20, func() {
		s++ // within balanceHistWriteEvery of the last write
		noteBalanceHistory([]SubscriptionQuota{balCard("Main", "¥10.00")}, t0.Add(10*time.Minute+time.Duration(s)*time.Second))
	})
	// a copy of the map's 60 keys is one or two allocations; a copy of
	// each key's points was 60, the file's parse thousands
	if allocs > 40 {
		t.Fatalf("a move made %v allocations, want under 40", allocs)
	}
}

// BenchmarkNoteBalanceHistory is a minute's reading of one card over a
// history of ~370 KB.
func BenchmarkNoteBalanceHistory(b *testing.B) {
	testenv.SetHome(b, b.TempDir())
	b.Setenv("XDG_CONFIG_HOME", b.TempDir())
	t0 := time.Date(2026, 10, 3, 8, 0, 0, 0, time.UTC)
	bigBalanceHist(b, t0, 60, 120)
	noteBalanceHistory([]SubscriptionQuota{balCard("Main", "¥10.00")}, t0)
	noteBalanceHistory([]SubscriptionQuota{balCard("Main", "¥10.00")}, t0.Add(10*time.Minute))
	fi, _ := os.Stat(balanceHistPath())
	b.Logf("history file: %d bytes", fi.Size())
	m := 10.0
	b.ReportAllocs()
	for b.Loop() {
		m++ // a minute a reading
		noteBalanceHistory([]SubscriptionQuota{balCard("Main", "¥10.00")}, t0.Add(time.Duration(m)*time.Minute))
	}
}
