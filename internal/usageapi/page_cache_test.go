package usageapi

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// A page opened by many readers while the ledger is being written works out
// one summary, and the next few seconds reuse it. They don't each fold the
// whole period while usage.jsonl keeps changing. It reads pageSummary,
// which PageIn wraps: PageIn's stateOf reads the providers, and on Windows
// steady.Stat waits out a file not there with a real sleep under a lock the
// other readers wait on, which isn't a durable block, so the bubble's clock
// never moved and the test hung there for its whole 45m.
func TestPageSummaryCacheCoalescesAndExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stubPageSummary(t, func() string { return "same" })
		clearPageSummaries()
		t.Cleanup(clearPageSummaries)
		var calls atomic.Int32
		release := make(chan struct{})
		summarizePage = func(usage.Period, int, *time.Location) usage.Summary {
			calls.Add(1)
			<-release
			return usage.Summary{Totals: usage.Totals{Calls: 1}}
		}

		const readers = 12
		var wg sync.WaitGroup
		for range readers {
			wg.Go(func() {
				pageSummary(usage.Today, time.UTC)
			})
		}
		synctest.Wait()
		during := calls.Load()
		close(release)
		wg.Wait()
		if during != 1 {
			t.Fatalf("%d concurrent readers worked out %d summaries, want 1", readers, during)
		}

		pageSummary(usage.Today, time.UTC)
		if got := calls.Load(); got != 1 {
			t.Fatalf("the next read within the TTL worked out another summary: %d calls", got)
		}
		time.Sleep(usagePageSummaryTTL - time.Nanosecond)
		pageSummary(usage.Today, time.UTC)
		if got := calls.Load(); got != 1 {
			t.Fatalf("a read just before the TTL worked out another summary: %d calls", got)
		}
		time.Sleep(time.Nanosecond)
		pageSummary(usage.Today, time.UTC)
		if got := calls.Load(); got != 2 {
			t.Fatalf("a read after the TTL used the old summary: %d calls", got)
		}
	})
}

// The page itself (PageIn) reads through that cache: a second open within
// the two seconds works nothing out again.
func TestPageInReadsTheKeptSummary(t *testing.T) {
	stubPageSummary(t, func() string { return "same" })
	clearPageSummaries()
	t.Cleanup(clearPageSummaries)
	calls := 0
	summarizePage = func(usage.Period, int, *time.Location) usage.Summary {
		calls++
		return usage.Summary{Totals: usage.Totals{Calls: 1}}
	}
	PageIn(usage.Today, time.UTC)
	PageIn(usage.Today, time.UTC)
	if calls != 1 {
		t.Fatalf("two opens of the page worked out %d summaries, want 1", calls)
	}
}

func TestPageSummaryCacheSeparatesKeys(t *testing.T) {
	var cache usagePageSummaryCache
	shanghai := time.FixedZone("test-shanghai", 8*60*60)
	newYork := time.FixedZone("test-new-york", -5*60*60)
	keys := []usagePageSummaryKey{
		{root: "/one/usage.jsonl", period: usage.Today, zone: shanghai},
		{root: "/two/usage.jsonl", period: usage.Today, zone: shanghai},
		{root: "/one/usage.jsonl", period: usage.All, zone: shanghai},
		{root: "/one/usage.jsonl", period: usage.Today, zone: newYork},
	}
	calls := 0
	for i, key := range keys {
		for range 2 {
			got := cache.get(key, func() usage.Summary {
				calls++
				return usage.Summary{Totals: usage.Totals{Calls: calls}}
			})
			if got.Calls != i+1 {
				t.Fatalf("key %d got calls %d, want %d", i, got.Calls, i+1)
			}
		}
	}
	if calls != len(keys) {
		t.Fatalf("four keys worked out %d summaries, want %d", calls, len(keys))
	}
}

// A change the summary depends on besides the log (a clear, a price, a
// provider, the day) is not held behind the two seconds: the next read
// works it out again. And each reader owns what it is given: one changing
// its summary doesn't change the next reader's.
func TestPageSummaryCacheKeysOnState(t *testing.T) {
	state := "before"
	stubPageSummary(t, func() string { return state })
	clearPageSummaries()
	t.Cleanup(clearPageSummaries)
	calls := 0
	summarizePage = func(usage.Period, int, *time.Location) usage.Summary {
		calls++
		return usage.Summary{Totals: usage.Totals{Calls: calls}, Models: []usage.Group{{ID: "m"}}}
	}
	first := pageSummary(usage.Today, time.UTC)
	first.Models[0].ID = "changed by a reader"
	if again := pageSummary(usage.Today, time.UTC); calls != 1 || again.Models[0].ID != "m" {
		t.Fatalf("second read: %d summaries, model %q; want 1 and the cached one unchanged", calls, again.Models[0].ID)
	}
	state = "after" // e.g. the user cleared usage in Settings
	if got := pageSummary(usage.Today, time.UTC); calls != 2 || got.Calls != 2 {
		t.Fatalf("a read after the state changed got the old summary (%d calls worked out, Calls %d)", calls, got.Calls)
	}
}

// The state key is usage's: a cleared usage (settings.json) or a price
// changed in it moves it.
func TestSummaryStateKeyMovesWithSettings(t *testing.T) {
	before := usage.SummaryStateKey(time.UTC)
	st := settings.Load()
	one := 1.0
	st.ModelPrices = map[string]settings.ModelPrice{"m": {Input: &one}}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if usage.SummaryStateKey(time.UTC) == before {
		t.Fatal("a price set in settings left the page summary's key as it was")
	}
}

func stubPageSummary(t *testing.T, state func() string) {
	t.Helper()
	oldSummary, oldState, oldSources := summarizePage, summaryState, pageSources
	t.Cleanup(func() { summarizePage, summaryState, pageSources = oldSummary, oldState, oldSources })
	summaryState = func(*time.Location) string { return state() }
	pageSources = func(usage.Period, *time.Location) (uint64, bool) { return 0, false }
}

func clearPageSummaries() {
	pageSummaries.Lock()
	pageSummaries.entries = nil
	pageSummaries.flights = nil
	pageSummaries.Unlock()
}

func clearHeatmaps() {
	heatmaps.Lock()
	heatmaps.entries = nil
	heatmaps.flights = nil
	heatmaps.Unlock()
}

func stubHeatmap(t *testing.T, state func() string) {
	t.Helper()
	oldHeat, oldState := heatmapOf, summaryState
	t.Cleanup(func() { heatmapOf, summaryState = oldHeat, oldState })
	summaryState = func(*time.Location) string { return state() }
}

// #10229: concurrent /api/usage/heatmap polls coalesce into one computation,
// reuse the answer for usagePageSummaryTTL while the log grows, share keys
// across Filter.Day (which the heatmap ignores), and isolate per-reader slices.
func TestHeatmapCacheCoalescesExpiresAndIsolates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		state := "before"
		stubHeatmap(t, func() string { return state })
		clearHeatmaps()
		t.Cleanup(clearHeatmaps)

		var calls atomic.Int32
		release := make(chan struct{})
		heatmapOf = func(ctx context.Context, f usage.Filter) (usage.Heatmap, error) {
			n := int(calls.Add(1))
			if n == 1 {
				<-release
			}
			return usage.Heatmap{
				From: "2025-12-15",
				To:   "2026-12-15",
				Days: []usage.Day{{Date: "2026-12-15", Calls: n}},
			}, nil
		}

		const readers = 10
		var wg sync.WaitGroup
		for range readers {
			wg.Go(func() {
				if _, err := HeatmapContext(context.Background(), usage.Filter{Zone: time.UTC}); err != nil {
					t.Errorf("HeatmapContext: %v", err)
				}
			})
		}
		synctest.Wait()
		during := calls.Load()
		close(release)
		wg.Wait()
		if during != 1 {
			t.Fatalf("%d concurrent readers built %d heatmaps, want 1", readers, during)
		}

		// Filter.Day is ignored by heatmaps, so picking a day shares the entry,
		// and mutating one reader's Days slice does not affect subsequent readers.
		first, err := HeatmapContext(context.Background(), usage.Filter{Zone: time.UTC, Day: "2026-12-15"})
		if err != nil || calls.Load() != 1 {
			t.Fatalf("read within TTL: calls=%d err=%v, want 1 nil", calls.Load(), err)
		}
		first.Days[0].Calls = 999
		second, err := HeatmapContext(context.Background(), usage.Filter{Zone: time.UTC})
		if err != nil || calls.Load() != 1 || second.Days[0].Calls != 1 {
			t.Fatalf("second read: calls=%d day=%+v err=%v", calls.Load(), second.Days, err)
		}

		// Different filter dimension separates keys.
		if _, err := HeatmapContext(context.Background(), usage.Filter{Zone: time.UTC, Provider: "relay"}); err != nil || calls.Load() != 2 {
			t.Fatalf("distinct provider filter: calls=%d err=%v, want 2 nil", calls.Load(), err)
		}

		// TTL expiration triggers a fresh build.
		time.Sleep(usagePageSummaryTTL)
		third, err := HeatmapContext(context.Background(), usage.Filter{Zone: time.UTC})
		if err != nil || calls.Load() != 3 || third.Days[0].Calls != 3 {
			t.Fatalf("after TTL: calls=%d day=%+v err=%v", calls.Load(), third.Days, err)
		}

		// SummaryStateKey change bypasses TTL immediately.
		state = "after"
		fourth, err := HeatmapContext(context.Background(), usage.Filter{Zone: time.UTC})
		if err != nil || calls.Load() != 4 || fourth.Days[0].Calls != 4 {
			t.Fatalf("after state change: calls=%d day=%+v err=%v", calls.Load(), fourth.Days, err)
		}
	})
}

// A canceled waiter returns ctx.Err() without blocking on the in-flight build;
// if the leader itself cancels, a still-live waiter retries and completes.
func TestHeatmapCacheContextCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stubHeatmap(t, func() string { return "same" })
		clearHeatmaps()
		t.Cleanup(clearHeatmaps)

		started := make(chan struct{}, 2)
		var calls atomic.Int32
		heatmapOf = func(ctx context.Context, f usage.Filter) (usage.Heatmap, error) {
			n := int(calls.Add(1))
			started <- struct{}{}
			if n == 1 {
				<-ctx.Done()
				return usage.Heatmap{}, ctx.Err()
			}
			return usage.Heatmap{Days: []usage.Day{{Date: "2026-12-15", Calls: n}}}, nil
		}

		leaderCtx, cancelLeader := context.WithCancel(context.Background())
		var leaderErr error
		var wg sync.WaitGroup
		wg.Go(func() {
			_, leaderErr = HeatmapContext(leaderCtx, usage.Filter{Zone: time.UTC})
		})
		<-started

		waiterCtx, cancelWaiter := context.WithCancel(context.Background())
		var waiterErr error
		wg.Go(func() {
			_, waiterErr = HeatmapContext(waiterCtx, usage.Filter{Zone: time.UTC})
		})
		var liveRes usage.Heatmap
		var liveErr error
		wg.Go(func() {
			liveRes, liveErr = HeatmapContext(context.Background(), usage.Filter{Zone: time.UTC})
		})
		synctest.Wait()

		// Cancel waiter first: it leaves immediately.
		cancelWaiter()
		synctest.Wait()

		// Cancel leader: live waiter retries and succeeds.
		cancelLeader()
		wg.Wait()

		if !errors.Is(leaderErr, context.Canceled) {
			t.Fatalf("leader err=%v, want context.Canceled", leaderErr)
		}
		if !errors.Is(waiterErr, context.Canceled) {
			t.Fatalf("waiter err=%v, want context.Canceled", waiterErr)
		}
		if liveErr != nil || len(liveRes.Days) != 1 || liveRes.Days[0].Calls != 2 {
			t.Fatalf("live waiter got res=%+v err=%v, want Calls=2 nil", liveRes, liveErr)
		}
	})
}

func TestPageAllInSeparatesCacheFromPageIn(t *testing.T) {
	stubPageSummary(t, func() string { return "same" })
	clearPageSummaries()
	t.Cleanup(clearPageSummaries)
	oldAll := summarizePageAll
	t.Cleanup(func() { summarizePageAll = oldAll })

	gwCalls, allCalls := 0, 0
	summarizePage = func(usage.Period, int, *time.Location) usage.Summary {
		gwCalls++
		return usage.Summary{Totals: usage.Totals{Calls: 2}}
	}
	summarizePageAll = func(usage.Period, int, *time.Location) usage.Summary {
		allCalls++
		return usage.Summary{Totals: usage.Totals{Calls: 5}}
	}

	g1 := PageIn(usage.Today, time.UTC)
	a1 := PageAllIn(usage.Today, time.UTC)
	g2 := PageIn(usage.Today, time.UTC)
	a2 := PageAllIn(usage.Today, time.UTC)
	if g1.Calls != 2 || g2.Calls != 2 || a1.Calls != 5 || a2.Calls != 5 {
		t.Fatalf("calls gw=(%d,%d) all=(%d,%d), want (2,2) and (5,5)", g1.Calls, g2.Calls, a1.Calls, a2.Calls)
	}
	if gwCalls != 1 || allCalls != 1 {
		t.Fatalf("cache builds gw=%d all=%d, want 1 each", gwCalls, allCalls)
	}
}
