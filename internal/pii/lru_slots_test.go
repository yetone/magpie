package pii

import (
	"container/list"
	"math/rand/v2"
	"runtime"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/redact"
)

// The cache keeps, finds and drops entries as a list of them in the order
// they were used does: the newest kept, the oldest dropped past max, a
// get or a put making an entry the newest, and the file's order oldest
// first.
func TestCacheOrderAsAList(t *testing.T) {
	for _, max := range []int{1, 2, 7, 64, -64} {
		// below nought: every hash is looked for from one of three places
		crowded := max < 0
		if crowded {
			max = -max
		}
		rng := rand.New(rand.NewPCG(uint64(max), 9))
		c := newLRU(max)
		ref := list.New() // of [32]byte, newest at the front
		find := func(k [32]byte) *list.Element {
			for e := ref.Front(); e != nil; e = e.Next() {
				if e.Value.([32]byte) == k {
					return e
				}
			}
			return nil
		}
		val := map[[32]byte][]redact.Found{}
		for step := range 4000 {
			var k [32]byte
			k[0] = byte(rng.IntN(max*3 + 2))
			if crowded {
				k[31], k[0] = k[0], 62+k[0]%3
			}
			switch rng.IntN(3) {
			case 0:
				fs, ok := c.get(k)
				e := find(k)
				if ok != (e != nil) || ok && !slices.Equal(fs, val[k]) {
					t.Fatalf("max %d step %d: get %v found %v, want %v", max, step, k[0], ok, e != nil)
				}
				if e != nil {
					ref.MoveToFront(e)
				}
			default:
				fs := []redact.Found{{Start: step, End: step + 1, Label: "private_person"}}
				if rng.IntN(3) == 0 {
					fs = nil
				}
				c.put(k, fs)
				val[k] = fs
				if e := find(k); e != nil {
					ref.MoveToFront(e)
				} else {
					ref.PushFront(k)
					if ref.Len() > max {
						ref.Remove(ref.Back())
					}
				}
			}
			var got, want [][32]byte
			for _, en := range entriesOf(c) {
				got = append(got, en.k)
				if !slices.Equal(en.fs, val[en.k]) {
					t.Fatalf("max %d step %d: %v has %v, want %v", max, step, en.k[0], en.fs, val[en.k])
				}
			}
			for e := ref.Back(); e != nil; e = e.Prev() {
				want = append(want, e.Value.([32]byte))
			}
			if !slices.Equal(got, want) || c.len() != len(want) {
				t.Fatalf("max %d step %d: order %v, want %v (len %d)", max, step, got, want, c.len())
			}
		}
		if len(c.finds) > max {
			t.Fatalf("max %d: %d places for spans", max, len(c.finds))
		}
		c.reset()
		if _, ok := c.get([32]byte{}); ok || c.len() != 0 {
			t.Fatalf("max %d: an entry is left after reset", max)
		}
		c.put([32]byte{1}, nil)
		if _, ok := c.get([32]byte{1}); !ok {
			t.Fatalf("max %d: nothing kept after reset", max)
		}
	}
}

// A full cache is two objects to the GC, the slots and the map, besides
// each entry's spans: a list gave every entry two of its own.
func TestFullCacheObjects(t *testing.T) {
	const n = foundMax
	var keys [][32]byte
	for i := range n + n/2 {
		keys = append(keys, sumOf(string(rune(i))+"text"))
	}
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	c := newLRU(n)
	for _, k := range keys {
		c.put(k, nil)
	}
	runtime.GC()
	runtime.ReadMemStats(&b)
	objs, bytes := int64(b.HeapObjects)-int64(a.HeapObjects), int64(b.HeapAlloc)-int64(a.HeapAlloc)
	t.Logf("a full cache of %d: %d objects, %d B held", n, objs, bytes)
	if c.len() != n {
		t.Fatalf("holds %d, want %d", c.len(), n)
	}
	if objs > 1000 {
		t.Errorf("a full cache is %d objects", objs)
	}
	// a hash is held once: 44 bytes a slot, and four or five to find it
	if bytes > 55*n {
		t.Errorf("a full cache is %d bytes an entry", bytes/n)
	}
	runtime.KeepAlive(c)
	runtime.KeepAlive(keys) // or its bytes are taken off the cache's
}
