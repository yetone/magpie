package maskrec

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A day's values sit in a few blocks, whatever lines they were read from:
// each had its placeholder, kind, rule and head as strings of its own, on
// pages those lines' garbage was on. What the day says is the same.
func TestDayKeepsFewObjects(t *testing.T) {
	base := time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)
	const values = 4000
	own := func(s string) string { return strings.Clone(s) } // as a decoder makes them
	rec := func(i int) Record {
		by := "rule"
		if i%5 == 0 {
			by = "known"
		}
		v := Value{Placeholder: fmt.Sprintf("{{EMAIL_%08x}}", i%values), Kind: own("EMAIL"), By: own(by), Head: own(string(rune('a' + i%26))), Len: 10 + i%7, N: 1 + i%3}
		again := v
		again.Placeholder, again.By = own(v.Placeholder), own("yours")
		return Record{Time: base.Add(time.Duration(i) * time.Second), Agent: own("codex"), Provider: own([]string{"openai", "relay", ""}[i%3]), N: 2 * v.N, Values: []Value{v, again}}
	}

	a := newDay()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for i := range values {
		a.add(rec(i))
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	objects := int64(after.HeapObjects) - int64(before.HeapObjects)
	t.Logf("%d values kept in %d objects", len(a.vals), objects)
	if len(a.vals) != values || objects > values/4 {
		t.Fatalf("%d values kept in %d objects, want %d in at most %d", len(a.vals), objects, values, values/4)
	}

	// seen again, the same day; and as counted by hand
	kinds, agents, providers := map[string]int{}, map[string]int{}, map[string]int{}
	type val struct {
		kind, by, head   string
		len, n, requests int
		last             time.Time
	}
	vals := map[string]val{}
	for i := range 2 * values {
		r := rec(i)
		if i >= values {
			a.add(r)
		}
		for _, v := range r.Values {
			x, ok := vals[v.Placeholder]
			if !ok {
				x = val{kind: v.Kind, by: v.By, head: v.Head, len: v.Len}
			} else if x.by == "known" {
				x.by = v.By
			}
			x.n += v.N
			x.requests++
			x.last = r.Time
			vals[v.Placeholder] = x
			kinds[v.Kind] += v.N
			agents[v.Placeholder] += v.N
			if r.Provider != "" {
				providers[r.Provider+v.Placeholder] += v.N
			}
		}
	}
	if !reflect.DeepEqual(a.kinds, kinds) || !reflect.DeepEqual(a.agents, map[string]map[string]int{"codex": agents}) {
		t.Fatal("the kinds or agents differ from a count by hand")
	}
	got := map[string]int{}
	for name, m := range a.providers {
		for p, n := range m {
			got[name+p] = n
		}
	}
	if !reflect.DeepEqual(got, providers) {
		t.Fatal("the providers differ from a count by hand")
	}
	for p, x := range a.vals {
		if w := (val{x.kind, x.by, x.head, x.len, x.n, x.requests, x.last}); x.place != p || w != vals[p] {
			t.Fatalf("%s is %+v, want %+v", p, w, vals[p])
		}
	}
	if len(a.vals) != len(vals) {
		t.Fatalf("%d values, want %d", len(a.vals), len(vals))
	}
}

// A string as long as a block, or longer, is kept as it is.
func TestDayWordsKeepLongOnes(t *testing.T) {
	var w dayWords
	var want, got []string
	for i := range 400 {
		s := strings.Repeat(string(rune('a'+i%26)), i*i%(2*dayWordsBlock))
		want, got = append(want, s), append(got, w.keep(s), w.name(s))
	}
	for i, s := range want {
		if got[2*i] != s || got[2*i+1] != s {
			t.Fatalf("string %d of %d bytes came back otherwise", i, len(s))
		}
	}
}
