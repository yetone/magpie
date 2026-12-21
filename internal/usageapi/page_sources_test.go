package usageapi

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// An open Usage page on Today summed the day's calls again at every 5s
// poll, ~0.8s of CPU each on a test Mac's history, with nothing written
// since. A summary whose sources are as they were stands on, up to
// pageHoldFor; one that moved is worked out again within the TTL, as
// before, and so is one with no stamp.
func TestPageSummaryHeldWhileSourcesStand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stubPageSummary(t, func() string { return "same" })
		clearPageSummaries()
		t.Cleanup(clearPageSummaries)
		var stamp atomic.Uint64
		stamped := atomic.Bool{}
		stamped.Store(true)
		var asked atomic.Int32
		pageSources = func(usage.Period, *time.Location) (uint64, bool) {
			asked.Add(1)
			return stamp.Load(), stamped.Load()
		}
		var calls atomic.Int32
		summarizePage = func(usage.Period, int, *time.Location) usage.Summary {
			calls.Add(1)
			return usage.Summary{Totals: usage.Totals{Calls: int(calls.Load())}}
		}
		poll := func() usage.Summary { return pageSummary(usage.Today, time.UTC) }
		start := time.Now()
		poll()
		for time.Since(start) < pageHoldFor-5*time.Second {
			time.Sleep(5 * time.Second)
			poll()
		}
		if got := calls.Load(); got != 1 {
			t.Fatalf("polls for %v with no source changed worked out %d summaries, want 1", pageHoldFor, got)
		}
		// the stamp is asked at a poll past the TTL, not at every read
		before := asked.Load()
		poll()
		poll()
		if asked.Load() != before {
			t.Fatalf("reads within the TTL asked for the stamp %d times", asked.Load()-before)
		}
		// past the hold, worked out again though nothing moved
		time.Sleep(10 * time.Second)
		poll()
		if got := calls.Load(); got != 2 {
			t.Fatalf("a read past the hold kept the summary: %d calls", got)
		}
		// a source written: the next poll past the TTL has it
		stamp.Add(1)
		time.Sleep(usagePageSummaryTTL)
		if got := poll(); calls.Load() != 3 || got.Calls != 3 {
			t.Fatalf("a changed source kept the old summary: %d calls", calls.Load())
		}
		// no stamp: worked out after the TTL as before
		stamped.Store(false)
		time.Sleep(usagePageSummaryTTL)
		poll()
		time.Sleep(usagePageSummaryTTL)
		poll()
		if got := calls.Load(); got != 5 {
			t.Fatalf("unstamped summaries: %d calls, want 5", got)
		}
	})
}

// A Month page stood open with nothing written summed the month again
// every minute (~5s of CPU each on a test Mac's history). It keeps the
// one it has for nine minutes of polls.
func TestPageSummaryHeldMinutesWhileSourcesStand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stubPageSummary(t, func() string { return "same" })
		clearPageSummaries()
		t.Cleanup(clearPageSummaries)
		pageSources = func(usage.Period, *time.Location) (uint64, bool) { return 7, true }
		var calls atomic.Int32
		summarizePage = func(usage.Period, int, *time.Location) usage.Summary {
			calls.Add(1)
			return usage.Summary{}
		}
		start := time.Now()
		for time.Since(start) < 9*time.Minute {
			pageSummary(usage.Today, time.UTC)
			time.Sleep(5 * time.Second)
		}
		if got := calls.Load(); got != 1 {
			t.Fatalf("nine minutes of polls with no source changed worked out %d summaries, want 1", got)
		}
	})
}
