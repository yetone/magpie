package provider

import (
	"fmt"
	"runtime"
	"slices"
	"testing"
	"unsafe"
)

// NewestFirst sorts where each entry stands, not the entries: rows that
// held a whole Entry each were copied in and moved by the sort, for every
// agent's picker each minute. It allocates its answer and a little a row,
// not a second Entry a row.
func TestNewestFirstCopiesEachEntryOnce(t *testing.T) {
	releasedHome(t)
	ps := []*Provider{{ID: "a", Name: "A"}, {ID: "b", Name: "B"}, {ID: "c", Name: "C"}}
	es := make([]Entry, 600)
	for i := range es {
		p := ps[i%len(ps)]
		es[i] = Entry{ID: fmt.Sprintf("%s/model-%03d", p.ID, i), Model: fmt.Sprintf("model-%03d", i), Name: fmt.Sprintf("model %03d", i), Provider: p}
		if i%7 == 0 {
			es[i].Released = fmt.Sprintf("2026-%02d-%02d", 1+i%12, 1+i%28)
		}
	}
	// the order itself is TestNewestFirst's; the list given stays as it was
	was := slices.Clone(es)
	NewestFirst(es)
	if !slices.EqualFunc(es, was, func(a, b Entry) bool { return a.ID == b.ID }) {
		t.Fatal("NewestFirst reordered the list it was given")
	}
	allocs := func(f func()) uint64 {
		least := ^uint64(0)
		var a, b runtime.MemStats
		for range 5 {
			runtime.ReadMemStats(&a)
			f()
			runtime.ReadMemStats(&b)
			least = min(least, b.TotalAlloc-a.TotalAlloc)
		}
		return least
	}
	// what finding each day takes (a model models.dev doesn't know asks
	// the user's settings) is ReleaseDate's, not the sort's
	dates := allocs(func() {
		for _, e := range es {
			_ = e.ReleaseDate()
		}
	})
	least := allocs(func() { NewestFirst(es) })
	entry := uint64(unsafe.Sizeof(Entry{}))
	answer := uint64(len(es)) * entry
	t.Logf("%d entries of %d B: %d B allocated, the answer %d B, the days %d B", len(es), entry, least, answer, dates)
	if least > dates+answer+uint64(len(es))*128+16<<10 {
		t.Errorf("NewestFirst of %d entries allocated %d B, the answer is %d B and the days %d B: entries copied into its rows", len(es), least, answer, dates)
	}
}
