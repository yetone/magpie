package pii

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/redact"
)

// diskBackend is a backend whose cache file is in a test's own folder.
func diskBackend(t testing.TB, max int) (*backend, string) {
	p := filepath.Join(t.TempDir(), "found.bin")
	return &backend{cache: newLRU(max), disk: new(diskState), path: func() string { return p }}, p
}

func foundFor(i int) []redact.Found {
	return []redact.Found{{Start: i % 7, End: i%7 + 5, Label: "private_person", Score: 0.75}}
}

func putN(b *backend, from, to int) {
	b.cache.mu.Lock()
	for i := from; i < to; i++ {
		b.cache.put(sumOf(fmt.Sprint("text ", i)), foundFor(i))
	}
	b.cache.mu.Unlock()
}

// readBack is what a backend that starts on the file at p reads.
func readBack(t *testing.T, p string, max int) map[[32]byte][]redact.Found {
	t.Helper()
	b := &backend{cache: newLRU(max), disk: new(diskState), path: func() string { return p }}
	b.loadCache()
	out := map[[32]byte][]redact.Found{}
	for _, en := range entriesOf(b.cache) {
		out[en.k] = en.fs
	}
	return out
}

// What the cache holds before its file is read stays: it is newer than
// the file's answer for the same text.
func TestCacheFileKeepsWhatIsHeld(t *testing.T) {
	b, p := diskBackend(t, 100)
	putN(b, 0, 10)
	if err := b.saveCache(); err != nil {
		t.Fatal(err)
	}
	now := []redact.Found{{Start: 1, End: 4, Label: "private_url", Score: 0.5}}
	c := &backend{cache: newLRU(100), disk: new(diskState), path: func() string { return p }}
	c.cache.put(sumOf("text 3"), now)
	c.cache.put(sumOf("text 4"), nil)
	c.loadCache()
	for i, want := range map[int][]redact.Found{3: now, 4: nil, 5: foundFor(5)} {
		if fs, ok := c.cache.get(sumOf(fmt.Sprint("text ", i))); !ok || !slices.Equal(fs, want) {
			t.Errorf("text %d has %v (%v), want %v", i, fs, ok, want)
		}
	}
	if c.cache.len() != 10 {
		t.Errorf("%d entries, want 10", c.cache.len())
	}
}

// A write after the first adds only what was learnt since to the end of
// the file, and the file read back holds every answer, a changed one as
// it is now: a burst's few answers no longer write some 2 MB again.
func TestCacheFileGrowsByWhatWasLearnt(t *testing.T) {
	b, p := diskBackend(t, 1000)
	putN(b, 0, 500)
	if err := b.saveCache(); err != nil {
		t.Fatal(err)
	}
	whole, _ := os.Stat(p)
	putN(b, 500, 503)
	changed := []redact.Found{{Start: 1, End: 4, Label: "private_url", Score: 0.5}}
	b.cache.mu.Lock()
	b.cache.put(sumOf("text 7"), changed)
	b.cache.put(sumOf("text 8"), foundFor(8)) // the same answer again: nothing to add
	b.cache.mu.Unlock()
	if err := b.saveCache(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(p)
	entry := int64(34 + 13 + len("private_person"))
	if grew := after.Size() - whole.Size(); grew != 3*entry+34+13+int64(len("private_url")) {
		t.Fatalf("the file grew %d bytes, want the 4 new answers' %d", grew, 3*entry+34+13+int64(len("private_url")))
	}
	if !os.SameFile(whole, after) {
		t.Fatal("the file was written anew, not added to")
	}
	got := readBack(t, p, 1000)
	if len(got) != 503 {
		t.Fatalf("read back %d answers, want 503", len(got))
	}
	for i := 0; i < 503; i++ {
		want := foundFor(i)
		if i == 7 {
			want = changed
		}
		if fs := got[sumOf(fmt.Sprint("text ", i))]; !reflect.DeepEqual(fs, want) {
			t.Fatalf("text %d read back as %v, want %v", i, fs, want)
		}
	}
	// nothing learnt: nothing written
	if err := b.saveCache(); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.Stat(p); again.Size() != after.Size() || !again.ModTime().Equal(after.ModTime()) {
		t.Fatal("a write with nothing learnt changed the file")
	}
}

// A file another process wrote over since is never added to: the whole
// cache is written instead, and what the other wrote isn't half kept.
func TestCacheFileOthersWriteIsNotAddedTo(t *testing.T) {
	b, p := diskBackend(t, 1000)
	putN(b, 0, 10)
	if err := b.saveCache(); err != nil {
		t.Fatal(err)
	}
	other, _ := diskBackend(t, 1000)
	putN(other, 100, 120)
	if err := writeWhole(p, encodeCache(other.cache)); err != nil {
		t.Fatal(err)
	}
	putN(b, 10, 12)
	if err := b.saveCache(); err != nil {
		t.Fatal(err)
	}
	got := readBack(t, p, 1000)
	if len(got) != 12 {
		t.Fatalf("read back %d answers, want this cache's 12", len(got))
	}
}

// A file read at the start is added to, and one of the older format
// (pfound01, no scores) is written whole instead.
func TestCacheFileReadIsAddedTo(t *testing.T) {
	b, p := diskBackend(t, 1000)
	putN(b, 0, 10)
	if err := b.saveCache(); err != nil {
		t.Fatal(err)
	}
	next := &backend{cache: newLRU(1000), disk: new(diskState), path: func() string { return p }}
	next.loadCache()
	before, _ := os.Stat(p)
	putN(next, 10, 11)
	if err := next.saveCache(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(p)
	if !os.SameFile(before, after) || after.Size() <= before.Size() {
		t.Fatal("a file read at the start was written anew, not added to")
	}
	if got := readBack(t, p, 1000); len(got) != 11 {
		t.Fatalf("read back %d answers, want 11", len(got))
	}

	old := []byte(cacheMagic1 + "\x00\x00\x00\x00")
	if err := os.WriteFile(p, old, 0o600); err != nil {
		t.Fatal(err)
	}
	third := &backend{cache: newLRU(1000), disk: new(diskState), path: func() string { return p }}
	third.loadCache()
	putN(third, 0, 2)
	if err := third.saveCache(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b[:len(cacheMagic)]) != cacheMagic {
		t.Fatalf("a pfound01 file was added to: it starts %q", b[:len(cacheMagic)])
	}
	if got := readBack(t, p, 1000); len(got) != 2 {
		t.Fatalf("read back %d answers, want 2", len(got))
	}
}

// Once the file holds half as many answers again as the cache, it is
// written whole: what the cache let go of doesn't stay in it for ever.
func TestCacheFileWrittenWholeWhenFull(t *testing.T) {
	b, p := diskBackend(t, 100)
	for i := 0; i < 400; i += 20 {
		putN(b, i, i+20)
		if err := b.saveCache(); err != nil {
			t.Fatal(err)
		}
		if b.disk.count > 150 {
			t.Fatalf("the file holds %d answers, over 150 for a cache of 100", b.disk.count)
		}
	}
	es, err := decodeCache(must(os.ReadFile(p)))
	if err != nil {
		t.Fatal(err)
	}
	if len(es) > 150 {
		t.Fatalf("the file holds %d answers", len(es))
	}
	got := readBack(t, p, 100)
	for i := 300; i < 400; i++ {
		if _, ok := got[sumOf(fmt.Sprint("text ", i))]; !ok {
			t.Fatalf("the newest answers aren't all read back: text %d is missing", i)
		}
	}
}

// A start reads the end of the file, as many answers as the cache holds.
// The texts of a conversation still going are asked for with every request,
// never learnt again, so they stood at the file's beginning and the next
// start read all of them anew with the model.
func TestCacheFileKeepsWhatIsInUse(t *testing.T) {
	for _, restart := range []bool{false, true} {
		b, p := diskBackend(t, 100)
		putN(b, 0, 20)
		wrote := 20
		for i := 20; i < 620; i += 5 {
			putN(b, i, i+5)
			putN(b, 10, 20) // read once more, with the same finds
			b.cache.mu.Lock()
			for j := range 10 {
				if _, ok := b.cache.get(sumOf(fmt.Sprint("text ", j))); !ok {
					t.Fatalf("restart %v: text %d, in use, left the cache at %d", restart, j, i)
				}
			}
			wrote += len(b.cache.fresh)
			b.cache.mu.Unlock()
			if err := b.saveCache(); err != nil {
				t.Fatal(err)
			}
			got := readBack(t, p, 100)
			for j := range 20 {
				if _, ok := got[sumOf(fmt.Sprint("text ", j))]; !ok {
					t.Fatalf("restart %v: at %d texts the next start doesn't know text %d, in use all along", restart, i+5, j)
				}
			}
			if restart {
				b = &backend{cache: newLRU(100), disk: new(diskState), path: func() string { return p }}
				b.loadCache()
			}
		}
		// 620 texts learnt, and the 20 in use once more for every 50 the
		// file grew by at most
		if wrote > 620+20*620/40 {
			t.Errorf("restart %v: %d answers were written for 620 texts", restart, wrote)
		}
	}
}

// What is asked for again isn't written again while the file's end is near.
func TestCacheFileNotWrittenForReuse(t *testing.T) {
	b, p := diskBackend(t, 1000)
	putN(b, 0, 1000)
	if err := b.saveCache(); err != nil {
		t.Fatal(err)
	}
	next := &backend{cache: newLRU(1000), disk: new(diskState), path: func() string { return p }}
	next.loadCache()
	for _, b := range []*backend{b, next} {
		b.cache.mu.Lock()
		for i := 600; i < 1000; i++ {
			b.cache.get(sumOf(fmt.Sprint("text ", i)))
		}
		if n := len(b.cache.fresh); n > 0 {
			t.Errorf("%d answers the file holds are written to it again", n)
		}
		b.cache.mu.Unlock()
	}

	// a new answer for an old text is written, and once
	next.cache.mu.Lock()
	for i := range 10 {
		next.cache.put(sumOf(fmt.Sprint("text ", i)), nil)
	}
	next.cache.mu.Unlock()
	if err := next.saveCache(); err != nil {
		t.Fatal(err)
	}
	next.cache.mu.Lock()
	defer next.cache.mu.Unlock()
	for i := range 10 {
		next.cache.get(sumOf(fmt.Sprint("text ", i)))
	}
	if n := len(next.cache.fresh); n > 0 {
		t.Errorf("%d answers just written are written again", n)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// BenchmarkCacheSaveFewNew is a full cache (20,000 answers) written
// after a burst of 10 new ones: what the live app did every few seconds.
func BenchmarkCacheSaveFewNew(b *testing.B) {
	bk, p := diskBackend(b, 20000)
	putN(bk, 0, 20000)
	if err := bk.saveCache(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	next := 20000
	for i := 0; i < b.N; i++ {
		putN(bk, next, next+10)
		next += 10
		if err := bk.saveCache(); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	info, _ := os.Stat(p)
	b.ReportMetric(float64(info.Size()), "file-bytes")
}
