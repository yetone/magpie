package usage

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A typed balance on a synced computer counts the calls the other computer
// made on the same key (#8491): device B has no local usage of its own, but
// A's calls came over with usage sync, so B must show the same deduction.
func TestTypedBalanceCountsSyncedUsage(t *testing.T) {
	spendHome(t)
	key := provider.KeyID("sk-a")
	// B serves nothing itself: the local spend the balance used to read is 0.
	old := provider.KeySpent
	provider.KeySpent = func(string, time.Time) float64 { return 0 }
	t.Cleanup(func() { provider.KeySpent = old })

	if err := provider.SetKeyOwnBalance("relay", key, &provider.OwnBalance{USD: 51.71}); err != nil {
		t.Fatal(err)
	}
	p, _ := provider.Find("relay")
	b, ok := p.KeyOwnBalance(key)
	if !ok {
		t.Fatal("no typed balance")
	}
	at := b.At
	call := func(when time.Time, id string, in int) SharedCall {
		return SharedCall{Record: Record{Time: when, Agent: "codex", Provider: "relay", Model: "gpt-9", ProviderKeyID: id, Input: in, Status: 200}}
	}
	if err := KeepShared(SharedDay{Computer: "a1b2c3d4", Name: "A", Day: at.Add(time.Minute).Format(time.DateOnly), Calls: []SharedCall{
		call(at.Add(time.Minute), key, 21_390_000),                   // $21.39 on this key on A
		call(at.Add(time.Minute), provider.KeyID("sk-b"), 9_000_000), // another key
		call(at.Add(-time.Hour), key, 99_000_000),                    // before it was typed
	}}); err != nil {
		t.Fatal(err)
	}
	p, _ = provider.Find("relay")
	e, ok := p.OwnBalanceEstimate(key)
	if !ok {
		t.Fatal("no typed balance")
	}
	if math.Abs(e.Spent-21.39) > 0.005 {
		t.Fatalf("spent since the typed balance: %v, want 21.39 from A's synced call", e.Spent)
	}
	if e.Left == nil || math.Abs(*e.Left-30.32) > 0.005 {
		t.Fatalf("left of the typed balance: %v, want 30.32", e.Left)
	}
}

// A synced day that cannot be read is unknown, not a day with no calls:
// showing the whole typed balance would repeat the stale balance of #8491.
func TestTypedBalanceUnreadableSyncedUsageIsUnknown(t *testing.T) {
	spendHome(t)
	key := provider.KeyID("sk-a")
	old := provider.KeySpent
	provider.KeySpent = func(string, time.Time) float64 { return 0 }
	t.Cleanup(func() { provider.KeySpent = old })

	if err := provider.SetKeyOwnBalance("relay", key, &provider.OwnBalance{USD: 51.71}); err != nil {
		t.Fatal(err)
	}
	p, _ := provider.Find("relay")
	b, _ := p.KeyOwnBalance(key)
	dir := filepath.Join(OthersDir(), "a1b2c3d4")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, b.At.Format(time.DateOnly)+".json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	e, _ := p.OwnBalanceEstimate(key)
	if e.Left != nil {
		t.Fatalf("an unreadable synced day counted as no spend: left %v, want unknown", *e.Left)
	}
}
