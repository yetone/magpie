package redact

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

// sentGenOf is a generation holding m.
func sentGenOf(m map[sentKey][]span) sentGen {
	sentMemo.Lock()
	defer sentMemo.Unlock()
	g := sentGen{texts: make(map[sentKey]uint32, len(m))}
	for k, sp := range m {
		pl, ok := sentPlaces(sp)
		if !ok || !g.put(k, pl) {
			panic("not kept")
		}
	}
	return g
}

func encodeSent(m map[sentKey][]span) []byte {
	g := sentGenOf(m)
	sentMemo.Lock()
	defer sentMemo.Unlock()
	return encodeSentGens(&g, &sentGen{}, 0)
}

// decodeSpans is what a file holds, as spans.
func decodeSpans(b []byte) (map[sentKey][]span, error) {
	sentMemo.Lock()
	defer sentMemo.Unlock()
	g, err := decodeSent(b)
	if err != nil {
		return nil, err
	}
	out := make(map[sentKey][]span, len(g.texts))
	for k := range g.texts {
		pl, _ := g.get(k)
		out[k] = sentSpansOf(pl)
	}
	return out, nil
}

// sentV1Spans is text i's places in sentFileV1.
func sentV1Spans(i int) []span {
	kinds := []string{"EMAIL", "PERSON", "SECRET", "ADDRESS", "ACCOUNT", "PHONE"}
	bys := []string{ByKnown, ByModel, ByRule}
	c := 0
	if i%100 >= 91 {
		c = 1 + (i/100)%7
	}
	var sp []span
	for j := range c {
		at := 40*j + i%300
		s := span{start: at, end: at + 12 + j, kind: kinds[(i+j)%len(kinds)], by: bys[(i+j)%len(bys)], bare: j%2 == 1}
		if s.by == ByModel {
			s.score = 0.5 + float64(j)/16
		}
		sp = append(sp, s)
	}
	return sp
}

// sentFileV1 is a file of n texts as magpie-sent 1 wrote it, spread as a
// live magpie's was (51,928 texts, 17,319 places): nine in ten with
// nothing masked, the rest about four places each.
func sentFileV1(n int) []byte {
	b := []byte(sentMagicV1)
	b = binary.AppendUvarint(b, uint64(n))
	for i := range n {
		k := sha256.Sum256(binary.LittleEndian.AppendUint64(nil, uint64(i)))
		b = append(b, k[:]...)
		sp := sentV1Spans(i)
		b = binary.AppendUvarint(b, uint64(len(sp)))
		for _, s := range sp {
			b = binary.AppendUvarint(b, uint64(s.start))
			b = binary.AppendUvarint(b, uint64(s.end))
			b = binary.AppendUvarint(b, uint64(len(s.kind)))
			b = append(b, s.kind...)
			b = binary.AppendUvarint(b, uint64(len(s.by)))
			b = append(b, s.by...)
			b = binary.LittleEndian.AppendUint64(b, math.Float64bits(s.score))
			if s.bare {
				b = append(b, 1)
			} else {
				b = append(b, 0)
			}
		}
	}
	return b
}

// A file the last version wrote, each text keyed by its whole hash, is
// read with its keys cut to the half the memo keeps and every place as
// it was; written again, it is the new version's, and reads back the
// same.
func TestSentFileV1IsRead(t *testing.T) {
	const n = 5000
	v1 := sentFileV1(n)
	got, err := decodeSpans(v1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != n {
		t.Fatalf("%d texts, want %d", len(got), n)
	}
	for i := range n {
		h := sha256.Sum256(binary.LittleEndian.AppendUint64(nil, uint64(i)))
		sp, ok := got[sentKey(h[:16])]
		if !ok || !slices.Equal(sp, sentV1Spans(i)) {
			t.Fatalf("text %d: %v %v, want %v", i, ok, sp, sentV1Spans(i))
		}
	}
	v2 := encodeSent(got)
	if !bytes.HasPrefix(v2, []byte(sentMagic)) || len(v2) >= len(v1) {
		t.Fatalf("written again: %q…, %d bytes (was %d)", v2[:len(sentMagic)], len(v2), len(v1))
	}
	again, err := decodeSpans(v2)
	if err != nil || len(again) != n {
		t.Fatalf("read again: %d, %v", len(again), err)
	}
	for k, sp := range got {
		if !slices.Equal(again[k], sp) {
			t.Fatalf("%x: %v, want %v", k, again[k], sp)
		}
	}
}

// A place is kept as it was found, every field; one that can't be kept
// so (past 4 GB, before the text) leaves the text not remembered,
// found again the next time, never remembered wrong.
func TestSentPlacesKeepWhatWasFound(t *testing.T) {
	sp := []span{
		{start: 0, end: math.MaxUint32, kind: "MY_OWN_RULE", by: ByRule, score: 0.123456789, bare: true},
		{start: 7, end: 7, kind: "EMAIL", by: ByModel, score: math.SmallestNonzeroFloat64},
	}
	sentMemo.Lock()
	pl, ok := sentPlaces(sp)
	var g sentGen
	put := ok && g.put(sentKey{9}, pl)
	back, _ := g.get(sentKey{9})
	got := sentSpansOf(back)
	_, far := sentPlaces([]span{{start: 1, end: math.MaxUint32 + 1, kind: "EMAIL", by: ByRule}})
	_, before := sentPlaces([]span{{start: -1, end: 3, kind: "EMAIL", by: ByRule}})
	_, backwards := sentPlaces([]span{{start: 5, end: 3, kind: "EMAIL", by: ByRule}})
	sentMemo.Unlock()
	if !put || !slices.Equal(got, sp) {
		t.Fatalf("kept %v %v: %v, want %v", ok, put, got, sp)
	}
	if far || before || backwards {
		t.Fatalf("kept a place it can't: past 4 GB %v, before the text %v, backwards %v", far, before, backwards)
	}
}

// What the memo holds of a live magpie's texts, read from its file: 5.8
// MB as a map of whole hashes to slices of spans.
func TestSentMemoHeldSmall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "redact-sent")
	if err := os.WriteFile(path, sentFileV1(51928), 0o600); err != nil {
		t.Fatal(err)
	}
	sentMemo.Lock()
	keepCur, keepOld := sentMemo.cur, sentMemo.old
	sentMemo.cur, sentMemo.old = sentGen{}, sentGen{}
	sentMemo.Unlock()
	t.Cleanup(func() {
		SetSentPath("")
		sentMemo.Lock()
		sentMemo.cur, sentMemo.old = keepCur, keepOld
		sentMemo.Unlock()
	})
	SetSentPath("")
	before := heapInUse()
	SetSentPath(path)
	sentMemo.Lock()
	loadSent()
	n := len(sentMemo.old.texts)
	sentMemo.Unlock()
	held := int64(heapInUse()) - int64(before)
	if n != 51928 {
		t.Fatalf("%d texts read", n)
	}
	if held > 3<<20 {
		t.Fatalf("51,928 texts hold %.2f MB", float64(held)/1e6)
	}
	t.Logf("51,928 texts hold %.2f MB", float64(held)/1e6)
}

func heapInUse() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// What the memo holds once a file of the texts sent is read: at a live
// magpie's size, and at the most it keeps (two full generations).
func BenchmarkSentHeld(b *testing.B) {
	for _, c := range []struct {
		name string
		n    int
	}{{"live", 51928}, {"full", 2 * sentEntries}} {
		b.Run(c.name, func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "redact-sent")
			if err := os.WriteFile(path, sentFileV1(c.n), 0o600); err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() { SetSentPath(""); resetSent() })
			var held int64
			var took time.Duration
			runs := 0
			for b.Loop() {
				SetSentPath("")
				resetSent()
				before := heapInUse()
				SetSentPath(path)
				t0 := time.Now()
				sentMemo.Lock()
				loadSent()
				sentMemo.Unlock()
				took += time.Since(t0)
				held += max(0, int64(heapInUse())-int64(before))
				runs++
			}
			b.ReportMetric(float64(held)/float64(runs)/1e6, "held-MB")
			b.ReportMetric(float64(took.Microseconds())/float64(runs)/1e3, "load-ms")
		})
	}
}

// A write of the file, once read: what every 5s of requests costs.
func BenchmarkSentWrite(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "redact-sent")
	if err := os.WriteFile(path, sentFileV1(51928), 0o600); err != nil {
		b.Fatal(err)
	}
	SetSentPath("")
	resetSent()
	SetSentPath(path)
	sentMemo.Lock()
	loadSent()
	sentMemo.Unlock()
	b.Cleanup(func() { SetSentPath(""); resetSent() })
	b.ReportAllocs()
	for b.Loop() {
		sentFile.Lock()
		sentFile.dirty = true
		sentFile.Unlock()
		FlushSent()
	}
	if st, err := os.Stat(path); err == nil {
		b.ReportMetric(float64(st.Size())/1e6, "file-MB")
	}
}
