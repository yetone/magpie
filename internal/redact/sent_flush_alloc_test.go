package redact

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// sentGens is two generations of a memo as a busy magpie holds them:
// n entries each, a quarter of the older's keys in the newer too, with
// other spans there.
func sentGens(n int) (cur, old map[sentKey][]span) {
	cur, old = make(map[sentKey][]span, n), make(map[sentKey][]span, n)
	key := func(i int) (k sentKey) {
		binary.LittleEndian.PutUint64(k[:], uint64(i))
		k[15] = 7
		return k
	}
	for i := range n {
		var sp []span
		for j := range i % 3 {
			sp = append(sp, span{start: i + j*40, end: i + j*40 + 300, kind: "SECRET", by: ByRule, score: float64(j) / 3, bare: j == 1})
		}
		old[key(i)] = sp
	}
	for i := 3 * n / 4; i < 3*n/4+n; i++ {
		cur[key(i)] = []span{{start: i, end: i + 1 + i%200, kind: fmt.Sprint("K", i%5), by: ByModel, score: 0.9}}
	}
	return cur, old
}

// The file written from both generations is the one written from them
// merged, the newer's entry winning, and is made in one buffer of its
// size.
func TestSentGensAsMerged(t *testing.T) {
	cur, old := sentGens(3000)
	gc, gold := sentGenOf(cur), sentGenOf(old)
	all := map[sentKey][]span{}
	for k, sp := range old {
		all[k] = sp
	}
	for k, sp := range cur {
		all[k] = sp
	}
	b := encodeSentGens(&gc, &gold, 0)
	if again := encodeSentGens(&gc, &gold, len(b)); len(again) != len(b) || cap(again) > len(b)+len(b)/16 {
		t.Errorf("encoded again at its size: %d bytes, first %d", len(again), len(b))
	}
	got, err := decodeSpans(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(all) {
		t.Fatalf("%d entries, want %d", len(got), len(all))
	}
	for k, sp := range all {
		g := got[k]
		if len(g) != len(sp) {
			t.Fatalf("%x: %v, want %v", k[:8], g, sp)
		}
		for i := range sp {
			if g[i] != sp[i] {
				t.Fatalf("%x: %v, want %v", k[:8], g, sp)
			}
		}
	}
	if e := encodeSent(all); len(e) != len(b) {
		t.Errorf("the merged map encodes to %d bytes, the generations to %d", len(e), len(b))
	}
	if got, err := decodeSpans(encodeSentGens(&sentGen{}, &sentGen{}, 0)); err != nil || len(got) != 0 {
		t.Errorf("nothing remembered: %v %v", got, err)
	}
}

// A write of what was sent allocates about the file it writes, not a
// copy of the memo and a buffer grown by doubling besides: the old way
// allocated ~4× the file each write, every 5s while requests came.
func TestFlushSentAllocatesTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "redact-sent")
	cur, old := sentGens(40000)
	gc, gold := sentGenOf(cur), sentGenOf(old)
	sentMemo.Lock()
	keepCur, keepOld := sentMemo.cur, sentMemo.old
	sentMemo.cur, sentMemo.old = gc, gold
	sentMemo.Unlock()
	SetSentPath(path)
	sentFile.Lock()
	sentFile.loaded = true
	sentFile.Unlock()
	t.Cleanup(func() {
		SetSentPath("")
		sentMemo.Lock()
		sentMemo.cur, sentMemo.old = keepCur, keepOld
		sentMemo.Unlock()
	})
	// the first write guesses the file's size; the ones after it know it
	var most uint64
	for i := range 4 {
		sentFile.Lock()
		sentFile.dirty, sentFile.lost = true, true // the whole memo written
		sentFile.Unlock()
		var a, z runtime.MemStats
		runtime.ReadMemStats(&a)
		FlushSent()
		runtime.ReadMemStats(&z)
		if i > 0 {
			most = max(most, z.TotalAlloc-a.TotalAlloc)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if limit := uint64(info.Size()) * 5 / 4; most > limit || most == 0 {
		t.Fatalf("a write of a %d-byte file allocated %d bytes", info.Size(), most)
	}
	t.Logf("a %d-byte file, %d bytes allocated", info.Size(), most)
}

func BenchmarkFlushSent(b *testing.B) {
	path := filepath.Join(b.TempDir(), "redact-sent")
	cur, old := sentGens(40000)
	gc, gold := sentGenOf(cur), sentGenOf(old)
	sentMemo.Lock()
	keepCur, keepOld := sentMemo.cur, sentMemo.old
	sentMemo.cur, sentMemo.old = gc, gold
	sentMemo.Unlock()
	SetSentPath(path)
	sentFile.Lock()
	sentFile.loaded = true
	sentFile.Unlock()
	defer func() {
		SetSentPath("")
		sentMemo.Lock()
		sentMemo.cur, sentMemo.old = keepCur, keepOld
		sentMemo.Unlock()
	}()
	b.Run("write", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			sentFile.Lock()
			sentFile.dirty, sentFile.lost = true, true
			sentFile.Unlock()
			FlushSent()
		}
	})
	// a turn's 10 new texts written after the whole memo was: what a
	// write is while requests come
	b.Run("add10", func(b *testing.B) {
		sentFile.Lock()
		sentFile.dirty, sentFile.lost = true, true
		sentFile.Unlock()
		FlushSent()
		b.ReportAllocs()
		i := 1 << 30
		for b.Loop() {
			sentMemo.Lock()
			for range 10 {
				i++
				var k sentKey
				binary.LittleEndian.PutUint64(k[:], uint64(i))
				k[15] = 9
				pl, _ := sentPlaces([]span{{start: i % 50, end: i%50 + 30, kind: "SECRET", by: ByRule, score: 1}})
				sentAdd(k, pl)
				sentChanged(k)
			}
			sentMemo.Unlock()
			FlushSent()
		}
	})
	// the memo's lock alone: what a request waits for while a write is made
	b.Run("held", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			sentMemo.Lock()
			encodeSentGens(&sentMemo.cur, &sentMemo.old, 4055042)
			sentMemo.Unlock()
		}
	})
	// what a write does but the write: the CPU it takes
	b.Run("encode", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			encodeSentGens(&sentMemo.cur, &sentMemo.old, 4055042)
		}
	})
}
