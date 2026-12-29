package usage

import (
	"fmt"
	"testing"
	"time"
)

// loggedBlock is a packed block of the log of n calls, one second apart
// before cut, with a last call of millis.
func loggedBlock(tb testing.TB, cut time.Time, n int, millis int64) *rowChunk {
	c := &rowChunk{}
	for i := range n {
		r := Row{Record: Record{
			Time: cut.Add(-time.Hour - time.Duration(n-i)*time.Second), Agent: "claude", Provider: fmt.Sprint("p", i%5),
			Model: fmt.Sprint("m", i%7), Session: fmt.Sprint("s", i%97), Input: i, Output: i * 3, Millis: 5,
		}}
		if i == n-1 {
			r.Millis = millis
		}
		c.add(r, "", int64(i), false)
	}
	c = c.freeze()
	if len(c.Archive) == 0 {
		tb.Fatal("the block isn't packed: nothing is tested")
	}
	return c
}

// stubOf is packed among the settled days, as a page lists it.
func stubOf(packed *rowChunk) *rowChunk {
	return &rowChunk{Count: packed.Count, Latest: packed.Latest, serial: packed.serial, raw: packed}
}

func settledKeyOf(tb testing.TB, cut time.Time, set ...*rowChunk) string {
	k, ok := heatSettledKey(heatDiskRef{root: "r", meta: "m"}, cut, time.Time{}, Filter{}, nil, [3][]*rowChunk{set}, heatSum{})
	if !ok {
		tb.Fatal("not named")
	}
	return k
}

// A gateway block among the settled days is named by its rows, which are
// decoded for the first key made and for none after: a page made a key of
// every settled block of the log on each ask of another period (#8455).
func TestHeatSettledKeyReadsABlockOnce(t *testing.T) {
	cut := time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)
	block, same := loggedBlock(t, cut, 600, 10), loggedBlock(t, cut, 600, 10)
	a := settledKeyOf(t, cut, stubOf(block))
	if settledKeyOf(t, cut, stubOf(same)) != a {
		t.Fatal("the same rows in another block, another key")
	}
	if settledKeyOf(t, cut, stubOf(loggedBlock(t, cut, 600, 11))) == a {
		t.Fatal("other rows, the same key")
	}
	block.Archive = []byte("not a pack") // read again, it would not open
	if settledKeyOf(t, cut, stubOf(block)) != a {
		t.Fatal("a block named once was read again for the next key")
	}
}

// A block still written to is named anew for each key.
func TestHeatSettledKeyReadsAnOpenBlockAgain(t *testing.T) {
	cut := time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)
	open := &rowChunk{}
	add := func(i int) {
		open.add(Row{Record: Record{Time: cut.Add(time.Duration(i-9) * time.Hour), Agent: "claude", Model: "m", Input: i}}, "", int64(i), false)
	}
	add(1)
	stub := stubOf(open)
	a := settledKeyOf(t, cut, stub)
	add(2)
	if settledKeyOf(t, cut, stub) == a {
		t.Fatal("a call was added to the block and the key is the same")
	}
}

// The digests kept have a bound, and a block past it is still named.
func TestBlockDigestsAreBounded(t *testing.T) {
	t.Cleanup(func() {
		blockDigests.Lock()
		blockDigests.by = nil
		blockDigests.Unlock()
	})
	cut := time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)
	first := loggedBlock(t, cut, 600, 10)
	a := settledKeyOf(t, cut, stubOf(first))
	held := make([]*rowChunk, 0, blockDigestsKept+8) // alive, so no two are one pointer
	for range blockDigestsKept + 8 {
		c := *first
		held = append(held, &c)
	}
	rows := lentRows()
	defer rows.release()
	for _, c := range held {
		blockDigest(c, &rows)
	}
	blockDigests.Lock()
	n := len(blockDigests.by)
	blockDigests.Unlock()
	if n > blockDigestsKept || n == 0 {
		t.Fatalf("%d digests kept, want 1 to %d", n, blockDigestsKept)
	}
	if settledKeyOf(t, cut, stubOf(first)) != a {
		t.Fatal("named otherwise once the digests were let go")
	}
}

// BenchmarkHeatSettledKeyOfTheLog makes the key of a long log's settled
// days: 200 blocks of 4,096 calls.
func BenchmarkHeatSettledKeyOfTheLog(b *testing.B) {
	cut := time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)
	set := make([]*rowChunk, 200)
	for i := range set {
		set[i] = stubOf(loggedBlock(b, cut, 4096, int64(i)))
	}
	b.ReportAllocs()
	for b.Loop() {
		settledKeyOf(b, cut, set...)
	}
}
