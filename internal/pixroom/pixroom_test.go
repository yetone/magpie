package pixroom

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 200 at once, some larger than all the room, never hold more than it
// between them, and every one gets its turn.
func TestRoomIsNeverPassed(t *testing.T) {
	room := New(512 << 20)
	var held, most atomic.Int64
	var wg sync.WaitGroup
	for i := range 200 {
		wg.Go(func() {
			n := (i%5*100 + 1) << 20
			if i%50 == 49 {
				n = 2 << 30
			}
			free, err := room.Take(t.Context(), n)
			if err != nil {
				t.Error(err)
				return
			}
			took := int64(min(n, 512<<20))
			now := held.Add(took)
			for {
				m := most.Load()
				if now <= m || most.CompareAndSwap(m, now) {
					break
				}
			}
			time.Sleep(time.Millisecond)
			held.Add(-took)
			free()
			free()
		})
	}
	wg.Wait()
	if most.Load() > 512<<20 {
		t.Errorf("%d MB held at once", most.Load()>>20)
	}
	if len(room.pieces) != 0 || len(room.turn) != 0 {
		t.Errorf("%d pieces and %d turns were never given back", len(room.pieces), len(room.turn))
	}
}

// One whose request ends while it waits stops waiting, and leaves no piece
// taken.
func TestWaitingEndsWithItsRequest(t *testing.T) {
	room := New(512 << 20)
	free, err := room.Take(t.Context(), 300<<20)
	if err != nil {
		t.Fatal(err)
	}
	ctx, gone := context.WithCancel(t.Context())
	ended := make(chan error, 2)
	for range 2 { // one gathers what is left, the other waits for its turn
		go func() {
			_, err := room.Take(ctx, 400<<20)
			ended <- err
		}()
	}
	for len(room.pieces) < cap(room.pieces) {
		time.Sleep(time.Millisecond)
	}
	gone()
	for range 2 {
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Errorf("it ended with %v", err)
		}
	}
	free()
	if len(room.pieces) != 0 || len(room.turn) != 0 {
		t.Errorf("%d pieces and %d turns were never given back", len(room.pieces), len(room.turn))
	}
	if free, err = room.Take(t.Context(), 1<<30); err != nil {
		t.Fatal(err)
	}
	free()
}
