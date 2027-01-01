package usage

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// x_iucai on X: a reader of the feed that has read every change polls with
// the cursor it was given, and each poll the memo didn't answer read the
// whole ledger again to find nothing. While nothing the ledger is made of
// changed, such a poll reads no ledger; once something did, it is read
// again and the change is told.
func TestCaughtUpFeedReadsNoLedger(t *testing.T) {
	var allocs [2]float64
	for i, n := range []int{10, 4000} {
		pageHome(t)
		settleLogClock(t)
		holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
		ResetFeedForTest()
		t.Cleanup(ResetFeedForTest)
		old := LogCalls
		LogCalls = nil // the session files as magpie reads them
		t.Cleanup(func() { LogCalls = old })
		historyLog(t, n)
		cursor, items := FeedStart, 0
		for {
			p := feedRead(t, cursor, 500)
			items += len(p.Items)
			cursor = p.Next
			if !p.More {
				break
			}
		}
		if items != n {
			t.Fatalf("%d rows: the feed told %d", n, items)
		}
		allocs[i] = testenv.AllocsPerRun(5, func() {
			if p := feedRead(t, cursor, 100); len(p.Items) != 0 || p.Next != cursor {
				t.Fatalf("nothing changed: %d items, next %q for %q", len(p.Items), p.Next, cursor)
			}
		})
		if i == 0 {
			continue
		}
		// a call made since is read, and told (a time of its own: two calls
		// alike in every key are told apart by their order, feedID)
		Append(Record{Time: Clock().Add(-time.Second / 2), Agent: "codex", Provider: "relay", Model: "m", Session: "s", Input: 7, Status: 200})
		p := feedRead(t, cursor, 100)
		if len(p.Items) != 1 || p.Items[0].Row.Input != 7 {
			t.Fatalf("a call made since: %+v", p.Items)
		}
		if again := feedRead(t, p.Next, 100); len(again.Items) != 0 {
			t.Fatalf("read again: %+v", again.Items)
		}
	}
	t.Logf("a caught-up poll: %.0f allocations over 10 rows, %.0f over 4000", allocs[0], allocs[1])
	if grown := allocs[1] - allocs[0]; grown > 1000 {
		t.Fatalf("a caught-up poll over 4000 rows made %.0f allocations more than over 10: it read the ledger again", grown)
	}
}
