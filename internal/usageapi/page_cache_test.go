package usageapi

import (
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
	oldSummary, oldState := summarizePage, summaryState
	t.Cleanup(func() { summarizePage, summaryState = oldSummary, oldState })
	summaryState = func(*time.Location) string { return state() }
}

func clearPageSummaries() {
	pageSummaries.Lock()
	pageSummaries.entries = nil
	pageSummaries.flights = nil
	pageSummaries.Unlock()
}
