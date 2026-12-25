package usageapi

import (
	"sync"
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

// An open page with an agent at work finds a source changed at every poll.
// The poll stamped the sources twice and then read them, each with a
// listing of every session folder. It stamps them once, and one listing is
// held from the stamp through the work; a summary that takes long holds
// none, since the listing held is every reader's.
func TestChangedPageListsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stubPageSummary(t, func() string { return "same" })
		clearPageSummaries()
		t.Cleanup(clearPageSummaries)
		old := oneListing
		t.Cleanup(func() { oneListing = old })
		holds, held := 0, 0
		oneListing = func() func() {
			holds++
			held++
			return sync.OnceFunc(func() { held-- })
		}
		stamp, stamps := uint64(0), 0
		var atStamp, atWork int
		pageSources = func(usage.Period, *time.Location) (uint64, bool) {
			stamps++
			atStamp = held
			return stamp, true
		}
		took := time.Duration(0)
		works := 0
		summarizePage = func(usage.Period, int, *time.Location) usage.Summary {
			works++
			atWork = held
			time.Sleep(took)
			return usage.Summary{Totals: usage.Totals{Calls: works}}
		}
		poll := func() int { return pageSummary(usage.Today, time.UTC).Calls }
		// the first: nothing to say how long it takes, so no hold
		if got := poll(); got != 1 || stamps != 1 || holds != 0 {
			t.Fatalf("the first read: summary %d, %d stamps, %d holds; want 1, 1, 0", got, stamps, holds)
		}
		for i := 2; i <= 4; i++ {
			stamp++
			time.Sleep(usagePageSummaryTTL)
			stamps, holds = 0, 0
			if got := poll(); got != i || works != i {
				t.Fatalf("poll %d with a source changed gave summary %d of %d", i, got, works)
			}
			if stamps != 1 || holds != 1 || atStamp != 1 || atWork != 1 {
				t.Fatalf("poll %d: %d stamps, %d holds, held %d at the stamp and %d at the work; want 1 each", i, stamps, holds, atStamp, atWork)
			}
			if held != 0 {
				t.Fatalf("poll %d left the listing held", i)
			}
		}
		// nothing changed: one stamp, the hold let go
		time.Sleep(usagePageSummaryTTL)
		stamps, holds = 0, 0
		if got := poll(); got != 4 || stamps != 1 || held != 0 {
			t.Fatalf("an unchanged poll: summary %d, %d stamps, held %d; want 4, 1, 0", got, stamps, held)
		}
		// one that takes longer than quickPage: the next holds no listing
		stamp++
		took = quickPage + time.Second
		time.Sleep(usagePageSummaryTTL)
		poll()
		stamp++
		time.Sleep(standFor(took))
		stamps, holds, works = 0, 0, 0
		if poll(); works != 1 || stamps != 1 || holds != 0 {
			t.Fatalf("after a slow summary: %d works, %d stamps, %d holds; want 1, 1, 0", works, stamps, holds)
		}
	})
}

// A source written while the summary is worked out must show at the next
// read: the summary keeps the stamp taken before the work, never one of
// after it.
func TestChangedMeanwhileReadNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stubPageSummary(t, func() string { return "same" })
		clearPageSummaries()
		t.Cleanup(clearPageSummaries)
		stamp := uint64(0)
		pageSources = func(usage.Period, *time.Location) (uint64, bool) { return stamp, true }
		works := 0
		summarizePage = func(usage.Period, int, *time.Location) usage.Summary {
			works++
			if works == 2 {
				stamp++ // written behind the listing
			}
			return usage.Summary{Totals: usage.Totals{Calls: works}}
		}
		poll := func() int {
			time.Sleep(usagePageSummaryTTL)
			return pageSummary(usage.Today, time.UTC).Calls
		}
		poll()
		stamp++
		if got := poll(); got != 2 {
			t.Fatalf("a changed source gave summary %d, want 2", got)
		}
		if got := poll(); got != 3 {
			t.Fatalf("what was written while the summary was worked out isn't in the next: %d, want 3", got)
		}
		if got := poll(); got != 3 {
			t.Fatalf("nothing changed, and the summary was worked out again: %d, want 3", got)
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
