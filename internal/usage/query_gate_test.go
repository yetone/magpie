package usage

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// x_iucai on X (v0.1.5052): 4,437 asks of the Requests page waited in
// holdBigBuild at once, each having read its blocks first, and went on
// waiting after their readers had gone; magpie was killed for its memory
// 12 times in two days. Asks past queryRunning read nothing until they
// have a turn, past queryWaiting more are told magpie is busy, and one
// whose reader goes lets go of its place.
func TestPagesPastTheirTurnReadNothing(t *testing.T) {
	pageHome(t)
	settleLogClock(t)
	holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	historyLog(t, 1034)
	rows := bigBuildRows
	bigBuildRows = 1
	t.Cleanup(func() { bigBuildRows = rows })
	// the first big build pairs until let go; the others wait for it
	in, hold := make(chan struct{}), make(chan struct{})
	var first sync.Once
	pairing = func() { first.Do(func() { close(in); <-hold }) }
	t.Cleanup(func() { pairing = nil })
	var read atomic.Int32
	building = func() { read.Add(1) }
	t.Cleanup(func() { building = nil })
	// every ask has answered when the test ends, the pairing let go first
	var asking sync.WaitGroup
	t.Cleanup(asking.Wait)
	released := false
	t.Cleanup(func() {
		if !released {
			close(hold)
		}
	})

	const asks = 200
	base := runtime.NumGoroutine()
	errs := make(chan error, asks)
	cancels := make([]context.CancelFunc, asks)
	for i := range asks {
		ctx, cancel := context.WithCancel(context.Background())
		cancels[i] = cancel
		// each a page of its own, as different filters and offsets are:
		// none waits on another's build (pageFlight)
		f := Filter{Query: fmt.Sprintf("ask-%d", i)}
		asking.Go(func() {
			_, err := QueryPageContext(ctx, All, f, 0, 10)
			errs <- err
		})
	}
	select {
	case <-in:
	case <-time.After(time.Minute):
		t.Fatal("no page began pairing")
	}
	// every ask has reached the gate before a reader goes: those past the
	// waiting places told busy, the places full. An ask that hadn't got
	// there yet would answer its reader's going instead (#8228: 26 of 165
	// had on a macOS runner).
	answered, busy, gone := 0, 0, 0
	answer := func(err error) {
		answered++
		switch {
		case errors.Is(err, ErrQueryBusy):
			busy++
		case errors.Is(err, context.Canceled):
			gone++
		default:
			t.Errorf("an ask answered %v while the first page still paired", err)
		}
	}
	deadline := time.After(time.Minute)
	for busy < asks-queryRunning-queryWaiting || queryWaiters.Load() < queryWaiting {
		select {
		case err := <-errs:
			answer(err)
		case <-deadline:
			t.Fatalf("%d told busy and %d waiting before any reader went, want %d and %d", busy, queryWaiters.Load(), asks-queryRunning-queryWaiting, queryWaiting)
		case <-time.After(time.Millisecond):
		}
	}
	if gone != 0 || busy != asks-queryRunning-queryWaiting {
		t.Fatalf("%d told busy and %d gone before any reader went, want %d and none", busy, gone, asks-queryRunning-queryWaiting)
	}
	// every reader goes away
	for _, cancel := range cancels {
		cancel()
	}
	// all but the pages being worked out answer at once
	deadline = time.After(20 * time.Second)
	for answered < asks-queryRunning {
		select {
		case err := <-errs:
			answer(err)
		case <-deadline:
			t.Fatalf("%d of %d asks still wait after their readers went (%d goroutines over %d at the start), and %d read their blocks: want %d waiting, %d read",
				asks-answered, asks, runtime.NumGoroutine()-base, base, read.Load(), queryRunning, queryRunning)
		}
	}
	if n := read.Load(); n > queryRunning {
		t.Fatalf("%d asks read their blocks, want %d at most", n, queryRunning)
	}
	if gone != queryWaiting {
		t.Errorf("%d let go of their place when their reader went, want the %d waiting", gone, queryWaiting)
	}
	if queryWaiters.Load() != 0 {
		t.Errorf("%d still counted as waiting", queryWaiters.Load())
	}
	t.Logf("%d told busy, %d let go of their place when their reader went, %d read", busy, gone, read.Load())
	released = true
	close(hold)
	for range queryRunning {
		if err := <-errs; err != nil {
			t.Errorf("a page being worked out answered %v", err)
		}
	}
	// the turns are free again
	if _, err := QueryPageContext(context.Background(), Today, Filter{}, 0, 1); err != nil {
		t.Fatal(err)
	}
	if len(queryTurns) != 0 {
		t.Fatalf("%d turns held after every ask answered", len(queryTurns))
	}
}

// A reader whose context has ended is answered with its error, and the
// page is not read for it.
func TestGonePageAskReadsNothing(t *testing.T) {
	pageHome(t)
	holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	historyLog(t, 10)
	var read atomic.Int32
	building = func() { read.Add(1) }
	t.Cleanup(func() { building = nil })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := QueryPageContext(ctx, All, Filter{}, 0, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("page: %v, want context.Canceled", err)
	}
	if _, err := HeatmapOfContext(ctx, Filter{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("heatmap: %v, want context.Canceled", err)
	}
	if _, err := FeedReadContext(ctx, FeedRequest{Cursor: FeedStart}); !errors.Is(err, context.Canceled) {
		t.Fatalf("feed: %v, want context.Canceled", err)
	}
	if n := read.Load(); n != 0 {
		t.Fatalf("%d pages read for readers that had gone", n)
	}
}
