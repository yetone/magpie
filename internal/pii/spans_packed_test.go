package pii

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/testenv"
)

// entry is what a cache, or its file, has of one text.
type entry struct {
	k  [32]byte
	fs []redact.Found
}

// entriesOf is what c holds, the entry used longest ago first.
func entriesOf(c *lru) []entry {
	var es []entry
	c.oldestFirst(func(s *slot) { es = append(es, entry{s.k, c.spans(c.foundIn(s))}) })
	return es
}

// decodeCache is what a cache file of the bytes b holds.
func decodeCache(b []byte) ([]entry, error) {
	var es []entry
	_, err := readEntries(b, func(k [32]byte, fs []redact.Found) { es = append(es, entry{k, slices.Clone(fs)}) })
	if err != nil {
		return nil, err
	}
	return es, nil
}

// get is used, its spans unpacked, wherever they are.
func (c *lru) get(k [32]byte) ([]redact.Found, bool) {
	p, ok := c.used(k)
	return c.spans(p), ok
}

// fileOf is the cache file of es as it has always been, written out here on
// its own so that a change of encodeCache's shows.
func fileOf(es []entry) []byte {
	b := binary.LittleEndian.AppendUint32([]byte("pfound02"), uint32(len(es)))
	for _, e := range es {
		b = append(b, e.k[:]...)
		b = binary.LittleEndian.AppendUint16(b, uint16(len(e.fs)))
		for _, f := range e.fs {
			l := f.Label[:min(len(f.Label), 255)]
			b = binary.LittleEndian.AppendUint32(b, uint32(f.Start))
			b = binary.LittleEndian.AppendUint32(b, uint32(f.End))
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(f.Score)))
			b = append(append(b, byte(len(l))), l...)
		}
	}
	return b
}

// manyFound is n texts' answers, 2 of every 5 with nine spans, as an agent's
// conversations give them: 180,000 spans for a full cache.
func manyFound(n int) []entry {
	r := rand.New(rand.NewPCG(1, 2))
	labels := []string{"private_person", "private_email", "private_url", "private_address", "private_phone", "account_number", "private_date", "secret"}
	es := make([]entry, n)
	for i := range es {
		es[i].k = sumOf(fmt.Sprint("many ", i))
		if i%5 > 1 {
			continue
		}
		at := 0
		for range 9 {
			at += r.IntN(400)
			end := at + 4 + r.IntN(30)
			es[i].fs = append(es[i].fs, redact.Found{Start: at, End: end, Label: labels[r.IntN(len(labels))], Score: float64(r.Float32())})
			at = end
		}
	}
	return es
}

// Whatever spans the cache is given are the ones it gives back.
func TestPackedSpansComeBackAsTheyWere(t *testing.T) {
	c := newLRU(10)
	long := strings.Repeat("long label ", 40)
	sets := [][]redact.Found{
		nil,
		{{Start: 0, End: 1, Label: "a", Score: 1}},
		{{Start: 0, End: 0, Label: "", Score: 0}},
		{{Start: 5, End: 90, Label: "outer", Score: 0.5}, {Start: 7, End: 9, Label: "inner", Score: 0.25}, {Start: 7, End: 200, Label: "outer", Score: 0.75}},
		{{Start: 127, End: 255, Label: "a", Score: 0.5}, {Start: 383, End: 384, Label: long, Score: 0.5}, {Start: 16768, End: 1 << 20, Label: "a", Score: 0.5}},
		{{Start: 1<<31 - 9, End: 1<<31 - 1, Label: "far", Score: float64(float32(0.98))}, {Start: 3, End: 4, Label: "near", Score: 0.5}},
		{{Start: 9, End: 2, Label: "backwards", Score: 0.5}, {Start: -4, End: 3, Label: "before", Score: 0.5}},
		// a plugin's scores are no float32s
		{{Start: 1, End: 2, Label: "a", Score: 0.9}, {Start: 3, End: 5, Label: "b", Score: 0.75}, {Start: 5, End: 6, Label: long, Score: 1.0 / 3}},
	}
	for i, fs := range sets {
		k := sumOf(fmt.Sprint("set ", i))
		c.put(k, fs)
		if got, ok := c.get(k); !ok || !slices.Equal(got, fs) {
			t.Errorf("%v came back as %v", fs, got)
		}
	}
	if got := entriesOf(c); len(got) != len(sets) {
		t.Fatalf("%d entries, want %d", len(got), len(sets))
	}

	// more names than have a place: the rest come back too, and no more
	// than labelsMost are ever kept apart
	many := newLRU(1000)
	var fs []redact.Found
	for i := range 700 {
		fs = append(fs, redact.Found{Start: i * 3, End: i*3 + 2, Label: fmt.Sprint("label ", i%600), Score: float64(i%9) / 8.5})
	}
	many.put(sumOf("many"), fs)
	if got, _ := many.get(sumOf("many")); !slices.Equal(got, fs) {
		t.Fatal("spans of 600 labels came back otherwise")
	}
	if len(many.labels) != labelsMost {
		t.Fatalf("%d labels are kept apart, want %d", len(many.labels), labelsMost)
	}
	many.reset()
	if len(many.labels) != 0 {
		t.Fatalf("%d labels are left after reset", len(many.labels))
	}
}

// A label the cache keeps is its own: the text its bytes were cut from isn't
// held for it.
func TestPackedLabelsAreTheirOwn(t *testing.T) {
	c := newLRU(10)
	answer := strings.Repeat("private_person", 3)
	for i := range 3 {
		label := answer[i*14:][:14]
		c.put(sumOf(fmt.Sprint(i)), []redact.Found{{Start: 1, End: 2, Label: label, Score: 0.5}})
	}
	if len(c.labels) != 1 {
		t.Fatalf("one name is kept %d times: %q", len(c.labels), c.labels)
	}
	if unsafe.StringData(c.labels[0]) == unsafe.StringData(answer) {
		t.Fatal("the label kept holds the whole answer it came in")
	}
}

// Spans that aren't inside the text they are asked for are no answer, to
// inside and to knows alike; the entry is still the one used last.
func TestSpansOutsideTheirTextAreNoAnswer(t *testing.T) {
	c := newLRU(10)
	ok := []redact.Found{{Start: 0, End: 4, Label: "a", Score: 0.5}, {Start: 6, End: 10, Label: "b", Score: 0.5}}
	for _, x := range []struct {
		fs   []redact.Found
		size int
		want bool
	}{
		{nil, 0, true},
		{ok, 10, true},
		{ok, 11, true},
		{ok, 9, false},
		{ok, 3, false},
		{[]redact.Found{{Start: 4, End: 4, Label: "a"}}, 10, false},
		{[]redact.Found{{Start: 5, End: 4, Label: "a"}}, 10, false},
		{[]redact.Found{{Start: 1, End: 2, Label: "a"}, {Start: -1, End: 4, Label: "a"}}, 10, false},
	} {
		k := sumOf("text")
		c.put(k, x.fs)
		c.put(sumOf("newer"), nil)
		if got := c.knows(k, x.size); got != x.want {
			t.Errorf("knows says %v of %v in %d bytes", got, x.fs, x.size)
		}
		if c.slot(c.head).k != k {
			t.Errorf("asked about, the text of %v isn't the one used last", x.fs)
		}
		c.put(sumOf("newer"), nil)
		c.knows(sumOf("newer"), 0)
		got, known := c.inside(k, x.size)
		if known != x.want || known && !slices.Equal(got, x.fs) || !known && got != nil {
			t.Errorf("inside gives %v, %v for %v in %d bytes", got, known, x.fs, x.size)
		}
		if c.slot(c.head).k != k {
			t.Errorf("given out, the text of %v isn't the one used last", x.fs)
		}
	}
	if _, known := c.inside(sumOf("never"), 10); known || c.knows(sumOf("never"), 10) {
		t.Error("a text never found in is known")
	}
}

// The cache file is byte for byte what it was with the spans held as
// redact.Found, written whole and added to.
func TestCacheFileKeepsItsBytes(t *testing.T) {
	es := manyFound(200)
	es[3].fs = []redact.Found{{Start: 1, End: 9, Label: strings.Repeat("x", 300), Score: 1}, {Start: 4, End: 6, Label: "", Score: 0}}
	b, p := diskBackend(t, 1000)
	for _, e := range es[:150] {
		b.cache.put(e.k, e.fs)
	}
	if err := b.saveCache(); err != nil {
		t.Fatal(err)
	}
	if want := fileOf(es[:150]); !slices.Equal(must(os.ReadFile(p)), want) {
		t.Fatal("the file written whole has other bytes")
	}
	for i := 150; i < 200; i++ {
		b.cache.put(es[i].k, es[i].fs)
		if err := b.saveCache(); err != nil {
			t.Fatal(err)
		}
	}
	if want := fileOf(es); !slices.Equal(must(os.ReadFile(p)), want) {
		t.Fatal("the file added to has other bytes")
	}
	es[3].fs[0].Label = es[3].fs[0].Label[:255]
	next := &backend{cache: newLRU(1000), disk: new(diskState), path: b.path}
	next.loadCache()
	got := entriesOf(next.cache)
	if !slices.EqualFunc(got, es, func(a, b entry) bool { return a.k == b.k && slices.Equal(a.fs, b.fs) }) {
		t.Fatal("the file is read as something else")
	}
	if !slices.Equal(encodeCache(next.cache), fileOf(es)) {
		t.Fatal("read and written again, the file has other bytes")
	}
}

// A file cut short anywhere keeps nothing: not the entries before the cut.
func TestCacheFileCutShortKeepsNothing(t *testing.T) {
	whole := fileOf(manyFound(6))
	dir := t.TempDir()
	for n := range len(whole) + 2 {
		b := whole[:min(n, len(whole))]
		if n > len(whole) {
			b = append(slices.Clone(whole), 0) // or with more than it says
		}
		p := filepath.Join(dir, fmt.Sprint(n))
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		c := &backend{cache: newLRU(100), disk: new(diskState), path: func() string { return p }}
		c.loadCache()
		want := 0
		if n == len(whole) {
			want = 6
		}
		if c.cache.len() != want || c.cache.filed != want || c.disk.count != want {
			t.Fatalf("%d of %d bytes: %d entries kept, %d filed, %d counted, want %d", n, len(whole), c.cache.len(), c.cache.filed, c.disk.count, want)
		}
	}
}

// heldBy is what f leaves on the heap, and what it allocated on the way.
func heldBy(f func()) (held, made int64) {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&a)
	f()
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&b)
	return int64(b.HeapAlloc) - int64(a.HeapAlloc), int64(b.TotalAlloc) - int64(a.TotalAlloc)
}

// A full cache's spans are held in a quarter of what they were as
// redact.Found, 40 bytes each and 24 for the slice: they stay for as long as
// magpie runs.
func TestFullCacheSpansAreSmall(t *testing.T) {
	es := manyFound(foundMax)
	spans := 0
	for _, e := range es {
		spans += len(e.fs)
	}
	var none, full *lru
	base, _ := heldBy(func() {
		none = newLRU(foundMax)
		for _, e := range es {
			none.put(e.k, nil)
		}
	})
	held, _ := heldBy(func() {
		full = newLRU(foundMax)
		for _, e := range es {
			// As a model gives them: slices nobody else holds.
			full.put(e.k, slices.Clone(e.fs))
		}
	})
	per := float64(held-base) / float64(spans)
	t.Logf("%d spans: %d KB held, %.1f B each, beside %d KB for the texts", spans, (held-base)>>10, per, base>>10)
	if per > 14 {
		t.Errorf("a span is held in %.1f bytes", per)
	}
	runtime.KeepAlive(none)
	runtime.KeepAlive(full)
	runtime.KeepAlive(es)
}

// Reading the cache file makes little beside the file's own bytes and what
// the cache then holds: every entry was made as a slice first.
func TestCacheFileReadMakesLittle(t *testing.T) {
	b, p := diskBackend(t, foundMax)
	func() {
		if err := os.WriteFile(p, fileOf(manyFound(foundMax*3/2)), 0o600); err != nil {
			t.Fatal(err)
		}
	}()
	size := must(os.Stat(p)).Size()
	held, made := heldBy(b.loadCache)
	t.Logf("a file of %d KB: %d KB made to read it, %d KB of them held", size>>10, made>>10, held>>10)
	if b.cache.len() != foundMax {
		t.Fatalf("%d entries read, want %d", b.cache.len(), foundMax)
	}
	if more := made - size - held; more > 4<<20 {
		t.Errorf("reading the file made %d KB besides its bytes and what is held", more>>10)
	}
	runtime.KeepAlive(b)
}

// Whether a text is known is asked of every part of every request: that
// makes nothing.
func TestKnownTextMakesNothing(t *testing.T) {
	c := newLRU(10)
	fs := manyFound(1)[0].fs
	k := sumOf("text")
	c.put(k, fs)
	size := fs[len(fs)-1].End
	if n := testenv.AllocsPerRun(100, func() {
		if !c.knows(k, size) {
			t.Fatal("not known")
		}
	}); n > 0 {
		t.Errorf("asking whether a text is known makes %v objects", n)
	}
	if n := testenv.AllocsPerRun(100, func() { c.inside(k, size) }); n > 1 {
		t.Errorf("a text's %d spans are given in %v objects", len(fs), n)
	}
}

func BenchmarkKnownText(b *testing.B) {
	c := newLRU(10)
	fs := manyFound(1)[0].fs
	k := sumOf("text")
	c.put(k, fs)
	size := fs[len(fs)-1].End
	b.Run("knows", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			c.knows(k, size)
		}
	})
	b.Run("inside", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			c.inside(k, size)
		}
	})
}
