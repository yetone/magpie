package redact

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// sentOnDisk sets the memo to cur and old, kept in a file of the test's
// own, and writes it whole; the memo and path are put back as the test
// ends.
func sentOnDisk(t *testing.T, cur, old map[sentKey][]span) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "redact-sent")
	gc, gold := sentGenOf(cur), sentGenOf(old)
	sentMemo.Lock()
	keepCur, keepOld := sentMemo.cur, sentMemo.old
	sentMemo.cur, sentMemo.old = gc, gold
	sentMemo.Unlock()
	SetSentPath(path)
	sentFile.Lock()
	sentFile.loaded, sentFile.dirty, sentFile.lost = true, true, true
	sentFile.Unlock()
	t.Cleanup(func() {
		SetSentPath("")
		sentMemo.Lock()
		sentMemo.cur, sentMemo.old = keepCur, keepOld
		sentMemo.Unlock()
		sentFile.Lock()
		sentFile.fresh, sentFile.lost = nil, false
		sentFile.Unlock()
	})
	FlushSent()
	return path
}

func sentKeyOf(i int) (k sentKey) {
	binary.LittleEndian.PutUint64(k[:], uint64(i))
	k[15] = 3
	return k
}

// sendNew remembers texts from..to as sentSpans does a text it found
// spans in: each new to the file.
func sendNew(from, to int) map[sentKey][]span {
	out := map[sentKey][]span{}
	sentMemo.Lock()
	defer sentMemo.Unlock()
	for i := from; i < to; i++ {
		k := sentKeyOf(i)
		sp := []span{{start: i % 9, end: i%9 + 12, kind: "SECRET", by: ByRule, score: 1}}
		if i%4 == 0 {
			sp = nil
		}
		pl, _ := sentPlaces(sp)
		sentAdd(k, pl)
		sentChanged(k)
		out[k] = sp
	}
	return out
}

func readSentFile(t *testing.T, path string) map[sentKey][]span {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := decodeSpans(b)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func sameSpans(a, b []span) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A write after the first adds only the texts sent since to the end of
// the file and counts them in its head: a turn's few texts no longer
// write the whole memo (some 1.5 MB) again. The file read back, by this
// magpie or one before it (binary.Uvarint), holds every text.
func TestSentFileGrowsByWhatWasSent(t *testing.T) {
	cur, old := sentGens(2000)
	path := sentOnDisk(t, cur, old)
	whole, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	added := sendNew(1<<20, 1<<20+12)
	var want int
	sentMemo.Lock()
	for k := range added {
		pl, _ := sentMemo.cur.get(k)
		want += len(appendSentEntry(nil, k, pl))
	}
	sentMemo.Unlock()
	FlushSent()
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(whole, after) {
		t.Fatal("the file was written anew, not added to")
	}
	if grew := after.Size() - whole.Size(); grew != int64(want) {
		t.Fatalf("the file grew %d bytes, want the 12 new texts' %d", grew, want)
	}
	got := readSentFile(t, path)
	for k, sp := range added {
		if g, ok := got[k]; !ok || !sameSpans(g, sp) {
			t.Fatalf("%x read back as %v (%v), want %v", k[:8], g, ok, sp)
		}
	}
	for k := range cur {
		if _, ok := got[k]; !ok {
			t.Fatalf("%x, written whole before, is gone", k[:8])
		}
	}
	// nothing new sent: nothing written
	FlushSent()
	if again, _ := os.Stat(path); again.Size() != after.Size() || !again.ModTime().Equal(after.ModTime()) {
		t.Fatal("a write with nothing new changed the file")
	}
}

// Started again on a file texts were added to, magpie reads them all,
// and adds to the file from there.
func TestSentFileAddedToOutlivesARestart(t *testing.T) {
	cur, old := sentGens(500)
	path := sentOnDisk(t, cur, old)
	first := sendNew(1<<20, 1<<20+5)
	FlushSent()
	before, _ := os.Stat(path)

	sentMemo.Lock()
	sentMemo.cur, sentMemo.old = sentGen{}, sentGen{}
	sentMemo.Unlock()
	SetSentPath("")
	SetSentPath(path)
	sentMemo.Lock()
	loadSent()
	for k, sp := range first {
		pl, ok := sentMemo.old.get(k)
		if !ok || !sameSpans(sentSpansOf(pl), sp) {
			sentMemo.Unlock()
			t.Fatalf("%x read back as %v (%v), want %v", k[:8], sentSpansOf(pl), ok, sp)
		}
	}
	sentMemo.Unlock()
	next := sendNew(1<<21, 1<<21+3)
	FlushSent()
	after, _ := os.Stat(path)
	if !os.SameFile(before, after) || after.Size() <= before.Size() {
		t.Fatal("the file read at the start was written anew, not added to")
	}
	got := readSentFile(t, path)
	for k := range next {
		if _, ok := got[k]; !ok {
			t.Fatalf("%x, added after the restart, is not in the file", k[:8])
		}
	}
}

// An add cut off before it was counted (magpie or the computer stopped
// between the two) leaves the file's texts as they were with more after
// them: they are read, and the next write is the whole memo.
func TestSentFileUncountedAddIsLeft(t *testing.T) {
	cur, old := sentGens(300)
	path := sentOnDisk(t, cur, old)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	k := sentKeyOf(77)
	pl, _ := sentPlaces([]span{{start: 1, end: 5, kind: "SECRET", by: ByRule}})
	if err := os.WriteFile(path, append(b, appendSentEntry(nil, k, pl)...), 0o600); err != nil {
		t.Fatal(err)
	}
	sentMemo.Lock()
	sentMemo.cur, sentMemo.old = sentGen{}, sentGen{}
	sentMemo.Unlock()
	SetSentPath("")
	SetSentPath(path)
	sentMemo.Lock()
	loadSent()
	n := sentMemo.old.texts.len()
	_, uncounted := sentMemo.old.get(k)
	sentMemo.Unlock()
	if n != len(readSentFileBytes(t, b)) || uncounted {
		t.Fatalf("read %d texts (the uncounted one: %v), want the %d counted", n, uncounted, len(readSentFileBytes(t, b)))
	}
	sendNew(1<<20, 1<<20+2)
	FlushSent()
	if _, err := decodeSpans(must(os.ReadFile(path))); err != nil {
		t.Fatalf("written after an uncounted add, the file isn't whole: %v", err)
	}
}

func readSentFileBytes(t *testing.T, b []byte) map[sentKey][]span {
	t.Helper()
	m, err := decodeSpans(b)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// What a turnover let go of leaves the file at the next whole write: the
// file never holds a quarter more texts than the memo (and 256), nor
// more than a magpie reads.
func TestSentFileWrittenWholeAfterATurnover(t *testing.T) {
	path := sentOnDisk(t, map[sentKey][]span{}, map[sentKey][]span{})
	for i := 0; i < 20; i++ {
		sendNew(i*1000, i*1000+1000)
		sentMemo.Lock()
		if i%5 == 4 {
			// a turnover: the older generation let go of
			sentMemo.old, sentMemo.cur = sentMemo.cur, sentGen{}
		}
		live := sentMemo.cur.texts.len() + sentMemo.old.texts.len()
		sentMemo.Unlock()
		FlushSent()
		if c := len(readSentFile(t, path)); c > live+live/4+256 {
			t.Fatalf("after %d texts the file holds %d, the memo %d", (i+1)*1000, c, live)
		}
	}
}

// A file another process wrote over since is not added to: the whole
// memo is written.
func TestSentFileOthersWriteIsNotAddedTo(t *testing.T) {
	cur, old := sentGens(100)
	// the same texts by other keys: a file as long as ours
	theirs := func(m map[sentKey][]span) map[sentKey][]span {
		out := make(map[sentKey][]span, len(m))
		for k, sp := range m {
			k[14] = 9
			out[k] = sp
		}
		return out
	}
	var asLong []byte
	t.Run("theirs", func(t *testing.T) {
		b, err := os.ReadFile(sentOnDisk(t, theirs(cur), theirs(old)))
		if err != nil {
			t.Fatal(err)
		}
		asLong = b
	})
	for name, other := range map[string][]byte{
		"a shorter one": encodeSent(map[sentKey][]span{sentKeyOf(5): nil}),
		"one as long":   asLong,
	} {
		t.Run(name, func(t *testing.T) {
			path := sentOnDisk(t, cur, old)
			if fi, err := os.Stat(path); err != nil || name == "one as long" && fi.Size() != int64(len(other)) {
				t.Fatalf("ours isn't as long as theirs, %d: %v, %v", len(other), fi, err)
			}
			if err := writeSent(path, other); err != nil {
				t.Fatal(err)
			}
			sendNew(1<<20, 1<<20+1)
			FlushSent()
			got := readSentFile(t, path)
			for k := range cur {
				if _, ok := got[k]; !ok {
					t.Fatalf("the file holds %d texts and not ours: added to another's", len(got))
				}
			}
		})
	}
}
