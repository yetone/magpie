package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"unsafe"
)

// What the gateway sent each session is let go once no page asked it for
// derivedIdle, with what else those pages had read, but for the counts of
// the log's full blocks: the next ask counts on from them, with the same
// answer. An index handed out before still answers, and one asked just now
// is kept.
func TestViasLetGoWhenIdle(t *testing.T) {
	pageHome(t)
	settleLogClock(t)
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(Path())
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(f)
	now := Clock()
	for i := range 2*logBlockRows + 90 {
		r := Record{Time: now.Add(-time.Duration(i%90) * time.Hour), Agent: "pi", Session: fmt.Sprintf("s%d", i%30), Provider: fmt.Sprintf("p%d", i%7), Model: "m", Input: 10 + i, Status: 200}
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	derivedKept.off = false
	t.Cleanup(func() { derivedKept.off = true })
	kept := func() bool {
		viasCache.Lock()
		defer viasCache.Unlock()
		return viasCache.all != nil || viasCache.window.m != nil || viasCache.prefix.lists != nil
	}
	read := func(all, since ViaIndex) (out [][]Via) {
		for i := range 30 {
			key := fmt.Sprintf("pi|s%d", i)
			out = append(out, all.Of(key), since.Of(key))
		}
		return out
	}
	day := now.Add(-40 * time.Hour)

	derivedKept.last.Store(time.Now().Add(-2 * derivedIdle).UnixNano())
	all, since := Vias(time.Time{}), Vias(day)
	want := read(all, since)
	if all.Len() != 30 || len(want[0]) == 0 {
		t.Fatalf("%d sessions, the first sent %v", all.Len(), want[0])
	}
	derivedIdleCheck()
	if !kept() {
		t.Fatal("let go though asked just now")
	}

	derivedKept.last.Store(time.Now().Add(-2 * derivedIdle).UnixNano())
	derivedIdleCheck()
	if kept() {
		t.Fatal("still kept with no ask for twice derivedIdle")
	}
	if got := read(all, since); !reflect.DeepEqual(got, want) {
		t.Fatal("an index handed out before the let-go answers otherwise after it")
	}
	folds := viaFolds
	if got := read(Vias(time.Time{}), Vias(day)); !reflect.DeepEqual(got, want) {
		t.Fatal("counted again, the lists differ")
	}
	if viaFolds != folds+1 {
		t.Fatal("the whole log was counted again, not on from its full blocks")
	}
}

// Kept while nobody asks, a prefix is one array of counts and one block of
// names, whatever its sessions: small objects, each made between a page's
// garbage, hold a page of memory each from going back to the system.
func TestViasAtRestSideBySide(t *testing.T) {
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC)
	pre := &viaPrefix{n: 3, last: new(rowChunk), clients: "c", counted: map[string]viaAcc{}}
	size, n, seen := 0, 0, map[string]bool{"": true}
	for i := range 200 {
		var vs []Via
		for j := range 1 + i%3 {
			v := Via{Provider: fmt.Sprintf("p%d", j), Model: fmt.Sprintf("m%d", i%7), Calls: i + j, Tokens: i, Last: now, Credits: 0.5, Credited: 1}
			if j == 1 {
				v.Effort = "high"
			}
			for _, w := range []string{v.Provider, v.Model, v.Effort} {
				if !seen[w] {
					seen[w], size = true, size+len(w)
				}
			}
			vs = append(vs, v)
		}
		k := fmt.Sprintf("pi|s%d", i)
		pre.counted[k] = viaAcc{vs: vs, first: now.Add(-time.Duration(i) * time.Hour)}
		size, n = size+len(k), n+len(vs)
	}
	got := pre.sideBySide()
	if got.n != pre.n || got.last != pre.last || got.clients != pre.clients || got.lists != nil || !reflect.DeepEqual(got.counted, pre.counted) {
		t.Fatal("not the same counts")
	}
	var names, counts [2]uintptr // the lowest and the highest address of each
	in := func(r *[2]uintptr, at, size uintptr) {
		if r[0] == 0 || at < r[0] {
			r[0] = at
		}
		r[1] = max(r[1], at+size)
	}
	name := func(s string) {
		if s != "" {
			in(&names, uintptr(unsafe.Pointer(unsafe.StringData(s))), uintptr(len(s)))
		}
	}
	for k, a := range got.counted {
		name(k)
		if cap(a.vs) != len(a.vs) {
			t.Fatal("a session's counts can grow into the next one's")
		}
		for i := range a.vs {
			in(&counts, uintptr(unsafe.Pointer(&a.vs[i])), unsafe.Sizeof(a.vs[i]))
			name(a.vs[i].Provider)
			name(a.vs[i].Model)
			name(a.vs[i].Effort)
		}
	}
	if b := names[1] - names[0]; b != uintptr(size) {
		t.Errorf("%d bytes of names lie over %d", size, b)
	}
	if b := counts[1] - counts[0]; b != uintptr(n)*unsafe.Sizeof(Via{}) {
		t.Errorf("%d counts lie over %d bytes", n, b)
	}
}
