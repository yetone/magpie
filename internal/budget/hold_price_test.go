package budget

import (
	"math"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// holdHome is a home of the test's own with provider relay serving m1 and
// m9, m1 at $1000 a million input tokens and m9 at no price known, and
// cheap serving m2 at $1.
func holdHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	catalog.Reset()
	Forget()
	t.Cleanup(func() { catalog.Reset(); Forget() })
	dear, cheap, zero := 1000.0, 1.0, 0.0
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"relay/m1": {Input: &dear, Output: &zero, CacheRead: &zero, CacheWrite: &zero},
		"cheap/m2": {Input: &cheap, Output: &zero, CacheRead: &zero, CacheWrite: &zero},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m9"}},
		{ID: "cheap", Name: "Cheap", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m2"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
}

// A spend-capped key holds a request that names its model bare ("m1", as
// Claude Code names one) at the price of the model it reaches, as it
// holds "relay/m1": a burst of such calls at once is let in only as far
// as the cap, where each held $0 and every one went through (#8933,
// ManTouMT's TestReserveHoldsCostOfBareModel). Small calls under the cap
// are still let in side by side.
func TestReserveHoldsCostOfBareModel(t *testing.T) {
	holdHome(t)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.Local)

	// 400 KB, ~100k tokens: ~$100 each against a $1 cap
	who := access.Identity{KeyID: "k-bare-cap", KeyName: "BareCap", Limit: &access.Limit{Period: "day", Cost: 1}}
	rel1, refused := Reserve(who, 400_000, "m1", now)
	if refused != nil {
		t.Fatalf("first bare-model call refused: %v", refused)
	}
	if rel2, refused := Reserve(who, 400_000, "m1", now); refused == nil {
		rel2()
		st := Of(access.Key{ID: who.KeyID, Name: who.KeyName, Limit: who.Limit}, now)
		t.Fatalf("second bare-model call at once was let in (ReservedCost=%.4f, cap=$1.00)", st.ReservedCost)
	}
	rel1()

	// 600 bytes, 150 tokens: $0.15 each; a call is let in while what is
	// held is under the cap, so the seventh is and the eighth not
	small := access.Identity{KeyID: "k-bare-small", KeyName: "BareSmall", Limit: &access.Limit{Period: "day", Cost: 1}}
	var rels []func()
	defer func() {
		for _, r := range rels {
			r()
		}
	}()
	for i := range 7 {
		r, refused := Reserve(small, 600, "m1", now)
		if refused != nil {
			t.Fatalf("small bare-model call %d refused under the cap: %v", i+1, refused)
		}
		rels = append(rels, r)
	}
	if r, refused := Reserve(small, 600, "m1", now); refused == nil {
		r()
		t.Fatal("an eighth $0.15 call was let in beside $1.05 held on a $1 cap")
	}
}

// Calls at once on one key, each from its own goroutine, are let in only
// as far as the cap however they interleave: the check and the hold are
// one step under the lock.
func TestReserveBareModelBurstStopsAtTheCap(t *testing.T) {
	holdHome(t)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		name  string
		body  int64
		model string
		want  int64
	}{
		{"large", 400_000, "m1", 1}, // $100 each: the first alone
		{"small", 600, "m1", 7},     // $0.15 each: in while under $1 held
		{"qualified", 600, "relay/m1", 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			who := access.Identity{KeyID: "k-burst-" + tc.name, KeyName: tc.name, Limit: &access.Limit{Period: "day", Cost: 1}}
			var (
				wg   sync.WaitGroup
				in   atomic.Int64
				mu   sync.Mutex
				rels []func()
			)
			start := make(chan struct{})
			for range 32 {
				wg.Go(func() {
					<-start
					r, refused := Reserve(who, tc.body, tc.model, now)
					if refused != nil {
						return
					}
					in.Add(1)
					mu.Lock()
					rels = append(rels, r)
					mu.Unlock()
				})
			}
			close(start)
			wg.Wait()
			if in.Load() != tc.want {
				t.Fatalf("32 calls at once: %d let in, want %d", in.Load(), tc.want)
			}
			for _, r := range rels {
				r()
			}
			st := Of(access.Key{ID: who.KeyID, Limit: who.Limit}, now)
			if st.InFlight != 0 || st.ReservedCost != 0 {
				t.Fatalf("holds left after every release: %+v", st)
			}
		})
	}
}

// Every way a request names a model is held at the price of what it
// reaches: Claude Code's [1m] mark and an effort of its own are the model,
// a routing group the dearest of its members, and a model whose price
// isn't known, or a request that names none, the dearest model served,
// never $0.
func TestHoldPriceOfEveryName(t *testing.T) {
	holdHome(t)
	if err := provider.SaveGroup(provider.Group{ID: "mix", Name: "Mix", Members: []string{"cheap/m2", "relay/m1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "low", Name: "Low", Members: []string{"cheap/m2"}}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.Local)
	const dear, cheap = 1000.0 / 1e6, 1.0 / 1e6
	for _, tc := range []struct {
		model string
		want  float64
	}{
		{"relay/m1", dear},
		{"m1", dear},
		{"m1[1m]", dear},
		{"m1:high", dear},
		{"relay/m1:high", dear},
		{"m2", cheap},
		{"m2[1m]", cheap},
		{"m2:high", cheap}, // not the dearest served
		{"cheap/m2:low", cheap},
		{"group/mix", dear},  // its dearer member
		{"group/low", cheap}, // one member
		{"low", cheap},       // a group by its bare id, not the dearest served
		{"relay/m9", dear},   // no price known: the dearest served
		{"m9", dear},
		{"nobody/serves-this", dear},
		{"", dear},
	} {
		if got := holdPrice(tc.model, 1000, now); math.Abs(got-tc.want) > 1e-12 {
			t.Errorf("holdPrice(%q) = %g a token, want %g", tc.model, got, tc.want)
		}
	}
}

// With no model priced at all, a request held at a price nobody knows is
// held at unknownInputPrice, not $0.
func TestHoldPriceWithNothingPriced(t *testing.T) {
	holdHome(t)
	if err := settings.Save(settings.Settings{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.Local)
	for _, model := range []string{"m1", "relay/m1", "", "nobody/serves-this"} {
		if got := holdPrice(model, 1000, now); got != unknownInputPrice/1e6 {
			t.Errorf("holdPrice(%q) with nothing priced = %g a token, want %g", model, got, unknownInputPrice/1e6)
		}
	}
}

// A request whose input is over a price's tier is held at the tier's
// price, as it is billed whole at it.
func TestHoldPriceAtTheTier(t *testing.T) {
	pr := catalog.Price{Input: 2, Tiers: []catalog.Tier{{Above: 200_000, Input: 4}}}
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.Local)
	if got := inputAt(pr, 100_000, now); got != 2.0/1e6 {
		t.Fatalf("under the tier: %g a token, want 2e-06", got)
	}
	if got := inputAt(pr, 300_000, now); got != 4.0/1e6 {
		t.Fatalf("over the tier: %g a token, want 4e-06", got)
	}
}

// What a call really cost takes over from its hold: once a bare-model call
// is settled at its price, the hold is gone and the window counts the
// call's own cost, which refuses the next call once over the cap.
func TestBareModelHoldSettlesAtTheCallsCost(t *testing.T) {
	holdHome(t)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.Local)
	lim := &access.Limit{Period: "day", Cost: 1}
	who := access.Identity{KeyID: "k-settle", KeyName: "Settle", Limit: lim}
	rel, refused := Reserve(who, 400_000, "m1", now) // held at ~$100
	if refused != nil {
		t.Fatal(refused)
	}
	if st := Of(access.Key{ID: who.KeyID, Limit: lim}, now); st.ReservedCost < 99 {
		t.Fatalf("a $100 call held %.4f", st.ReservedCost)
	}
	// it really took 600 tokens: $0.60
	Append(usage.Record{Time: now.Add(-time.Second), Provider: "relay", Model: "m1", Input: 600, Status: 200, CallerKeyID: who.KeyID})
	rel()
	st := Of(access.Key{ID: who.KeyID, Limit: lim}, now)
	if st.ReservedCost != 0 || math.Abs(st.Cost-0.6) > 1e-9 {
		t.Fatalf("after settling: held %.4f, spent %.4f; want 0 and 0.60", st.ReservedCost, st.Cost)
	}
	// under the cap, the next is let in, held at the window's own rate now
	rel, refused = Reserve(who, 400, "m1", now)
	if refused != nil {
		t.Fatalf("a call under the cap after settling refused: %v", refused)
	}
	rel()
	Append(usage.Record{Time: now.Add(-time.Second), Provider: "relay", Model: "m1", Input: 600, Status: 200, CallerKeyID: who.KeyID})
	if _, refused := Reserve(who, 400, "m1", now); refused == nil {
		t.Fatal("a key that spent $1.20 of $1 let in")
	}
}
