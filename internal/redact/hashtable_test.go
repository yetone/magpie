package redact

import (
	"maps"
	"math/rand/v2"
	"testing"
)

// A hashTable says what a Go map put the same way does, whatever is put
// again, with a value where it had none or none where it had one, and
// however alike the hashes are.
func TestHashTableAsAMap(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	spread := func(i int) (k [16]byte) { // as a hash's halves are
		h := rand.New(rand.NewPCG(uint64(i), 7))
		for j := range k {
			k[j] = byte(h.Uint32())
		}
		return k
	}
	for name, key := range map[string]func(i int) [16]byte{
		"hashes": spread,
		"alike": func(i int) (k [16]byte) { // told apart by their ends only
			k[14], k[15] = byte(i>>8), byte(i)
			return k
		},
		"halves": func(i int) (k [16]byte) { // the first half shared by many
			k[0], k[1], k[15] = byte(i>>3), byte(i>>11), byte(i&7)
			return k
		},
	} {
		t.Run(name, func(t *testing.T) {
			const texts = 9000
			var table hashTable
			want := map[[16]byte]uint32{}
			check := func(when string) {
				t.Helper()
				if table.len() != len(want) {
					t.Fatalf("%s: holds %d hashes, want %d", when, table.len(), len(want))
				}
				got := map[[16]byte]uint32{}
				for k, v := range table.all {
					if _, twice := got[k]; twice {
						t.Fatalf("%s: %x is given twice", when, k)
					}
					got[k] = v
				}
				if !maps.Equal(got, want) {
					t.Fatalf("%s: all gives other hashes or values than were put", when)
				}
				for i := range texts + 500 {
					k := key(i)
					v, ok := table.get(k)
					if w, had := want[k]; ok != had || v != w {
						t.Fatalf("%s: text %d is %d %v, want %d %v", when, i, v, ok, w, had)
					}
				}
			}
			check("empty")
			for n := range 4 * texts {
				i, v := r.IntN(texts), uint32(0)
				if r.IntN(4) == 0 {
					v = 1 + r.Uint32N(1000)
				}
				table.put(key(i), v)
				want[key(i)] = v
				if n%(texts-1) == 700 {
					check("as put")
				}
			}
			if len(table.last) >= hashTableLast {
				t.Fatalf("%d hashes are in the map", len(table.last))
			}
			check("at the end")
			table.pack()
			check("packed")
			table.done()
			if table.last != nil {
				t.Fatal("a table that is done keeps its map")
			}
			check("done")

			// and all at once, as a file gives them
			order := r.Perm(texts)
			vals, keys := make([]uint32, 0, 2*texts), make([][16]byte, 0, 2*texts)
			clear(want)
			for n := range 2 * texts {
				k, v := key(order[n%texts]), uint32((n+n/texts)%5)
				if n >= texts && n%3 > 0 {
					continue // two in three are there once
				}
				keys, vals = append(keys, k), append(vals, v)
				want[k] = v
			}
			table = hashTableOf(vals, func(i uint32) *[16]byte { return &keys[i] })
			check("made of a file's")
			table.put(key(3), 77)
			want[key(3)] = 77
			check("put to after")
		})
	}
}

// A text whose value turns from 0, or to it, leaves the list it was in,
// also where nothing else of the texts put with it goes there.
func TestHashTableTurnsAText(t *testing.T) {
	k := [16]byte{1, 2, 3}
	var table hashTable
	for _, v := range []uint32{0, 5, 0, 7} {
		table.put(k, v)
		table.pack()
		if got, ok := table.get(k); !ok || got != v || table.len() != 1 {
			t.Fatalf("put as %d it is %d, %v, one of %d", v, got, ok, table.len())
		}
	}
}

// A full generation of the texts sent becomes the older one, and holds
// its texts in the lists alone.
func TestFullSentGenerationIsPacked(t *testing.T) {
	resetSent()
	defer resetSent()
	sentMemo.Lock()
	defer sentMemo.Unlock()
	for i := range sentEntries + 1 {
		sentAdd(sentKey{byte(i), byte(i >> 8), byte(i >> 16)}, nil)
	}
	old, cur := &sentMemo.old.texts, &sentMemo.cur.texts
	if old.len() != sentEntries || cur.len() != 1 {
		t.Fatalf("%d texts in the older generation, %d in the newer", old.len(), cur.len())
	}
	if old.last != nil {
		t.Fatalf("the older generation keeps a map of %d texts", len(old.last))
	}
}

// all stops when it is told to, in each of its lists.
func TestHashTableAllStops(t *testing.T) {
	var table hashTable
	for i := range 3 {
		table.put([16]byte{byte(i), 1}, 0)
		table.put([16]byte{byte(i), 2}, 5)
	}
	table.pack()
	table.put([16]byte{9}, 0)
	for stop := 1; stop <= table.len(); stop++ {
		n := 0
		for range table.all {
			if n++; n == stop {
				break
			}
		}
		if n != stop {
			t.Fatalf("went on to %d, told to stop at %d", n, stop)
		}
	}
}

// A generation filled a text at a time holds its hashes and little more:
// 131,072 of them took 3.3 to 5.5 MB as a map.
func TestHashTableHeldSmall(t *testing.T) {
	before := heapInUse()
	table := new(hashTable)
	r := rand.New(rand.NewPCG(3, 4))
	for table.len() < sentEntries {
		var k [16]byte
		for j := range k {
			k[j] = byte(r.Uint32())
		}
		v := uint32(0)
		if k[3] < 16 { // one in sixteen has a value
			v = uint32(k[4]) + 1
		}
		table.put(k, v)
	}
	held := int64(heapInUse()) - int64(before)
	if held > 2_500_000 {
		t.Fatalf("%d hashes hold %.2f MB", table.len(), float64(held)/1e6)
	}
	t.Logf("%d hashes hold %.2f MB", table.len(), float64(held)/1e6)
}

func BenchmarkHashTable(b *testing.B) {
	keys := make([][16]byte, sentEntries)
	r := rand.New(rand.NewPCG(5, 6))
	for i := range keys {
		for j := range keys[i] {
			keys[i][j] = byte(r.Uint32())
		}
	}
	b.Run("put", func(b *testing.B) { // a whole generation, per text
		b.ReportAllocs()
		for b.Loop() {
			var t hashTable
			for i := range keys {
				t.put(keys[i], uint32(max(0, i%16-14)))
			}
		}
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(len(keys)), "ns/text")
	})
	b.Run("put-map", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			t := map[[16]byte]uint32{}
			for i := range keys {
				t[keys[i]] = uint32(max(0, i%16-14))
			}
		}
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(len(keys)), "ns/text")
	})
	var t hashTable
	m := map[[16]byte]uint32{}
	for i := range keys {
		t.put(keys[i], uint32(max(0, i%16-14)))
		m[keys[i]] = uint32(max(0, i%16-14))
	}
	at := 0
	b.Run("get", func(b *testing.B) {
		for b.Loop() {
			at = (at + 7919) % len(keys)
			t.get(keys[at])
		}
	})
	b.Run("get-map", func(b *testing.B) {
		for b.Loop() {
			at = (at + 7919) % len(keys)
			_ = m[keys[at]]
		}
	})
}
