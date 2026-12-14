package gateway

import (
	"runtime"
	"sync"
	"testing"
	"time"
)

// TestStagesKeepArraysForTheNextReply: a long reply through ints, toolIDs
// and thinkSigs, read as passthrough reads it, allocates little once a
// reply before it gave its arrays back; each stage grew two afresh for
// every reply, ~110 KB a stage.
func TestStagesKeepArraysForTheNextReply(t *testing.T) {
	in := []byte(stageStream(3000, false))
	reply := func() {
		s := newAnthropicStages()
		for i := 0; i < len(in); i += 32 << 10 {
			s.write(in[i:min(i+32<<10, len(in))])
		}
		s.flush()
		s.free()
	}
	reply()
	// a short reply's stage is given back first, as passthrough gives it:
	// its set, kept, would leave the long reply's stage growing again
	short := func() {
		var b stageBuf
		b.add(make([]byte, 100))
		b.free()
		reply()
	}
	// on every P, as many runs as #10159 measured: in a sync.Pool, what a
	// P put first sat in its private slot, which a goroutine on another P
	// never reads, and half the runs grew ~82 KB again
	for i := range 40 {
		if n := allocBytes(short); n > 16<<10 && !raceOn {
			t.Fatalf("run %d: %d bytes allocated a %d-byte reply, want at most %d", i, n, len(in), 16<<10)
		}
	}
}

// TestStageSetsGoAfterTwoCollections: the sets finished stages gave back
// are not held for good: untaken, they go at the second collection after,
// as a sync.Pool's would, and no more than stageSetsMost are held.
func TestStageSetsGoAfterTwoCollections(t *testing.T) {
	held := func() int {
		stageSets.mu.Lock()
		defer stageSets.mu.Unlock()
		return len(stageSets.sets) + len(stageSets.old)
	}
	for range stageSetsMost + 8 {
		b := stageBuf{b: make([]byte, 0, 20<<10)} // none taken
		b.free()
	}
	if n := held(); n == 0 || n > stageSetsMost {
		t.Fatalf("%d sets held, want 1 to %d", n, stageSetsMost)
	}
	// a collection's end is seen on the finalizer goroutine, after it
	for deadline := time.Now().Add(30 * time.Second); held() > 0; {
		if time.Now().After(deadline) {
			t.Fatalf("%d sets still held after collections", held())
		}
		runtime.GC()
		time.Sleep(time.Millisecond)
	}
}

// TestStagesApartAtOnce: replies relayed at once, their stages' arrays
// given back and out again to another's, each come out as read alone,
// their edits made, in pieces of every size.
func TestStagesApartAtOnce(t *testing.T) {
	in := []byte(stageStream(400, true))
	relay := func(step int) string {
		s := newAnthropicStages()
		defer s.free()
		var got []byte
		for i := 0; i < len(in); i += step {
			got = append(got, s.write(in[i:min(i+step, len(in))])...)
		}
		got = append(got, s.flush()...)
		return string(saltedIDs.ReplaceAll(got, []byte(`"id":"SALTED"`)))
	}
	want := relay(len(in))
	var wg sync.WaitGroup
	bad := make(chan string, 16)
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 40 {
				step := []int{1, 7, 64, 1000, 4096, 32 << 10}[(g+i)%6]
				if got := relay(step); got != want {
					bad <- "a reply's stages gave another's bytes"
					return
				}
			}
		}()
	}
	wg.Wait()
	close(bad)
	for m := range bad {
		t.Fatal(m)
	}
}
