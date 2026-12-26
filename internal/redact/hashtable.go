package redact

import (
	"encoding/binary"
	"math/bits"
	"slices"
)

// hashTable maps a text's hash (a sentKey, a ruleKey) to a number, which
// is 0 for nearly every text. A Go map holds a hash and its number in 20
// bytes and keeps its room by the power of two, so the 117,550 texts of a
// redact-sent took 5.2 MB as one, for 1.8 MB of hashes. Here all but the
// texts put last are in two sorted lists with no room to spare: the
// hashes of value 0, alone, and the others beside their values.
//
// The zero hashTable is an empty one. It is not to be copied and then
// put to in both places.
type hashTable struct {
	// last are the texts put since the lists were made, under
	// hashTableLast of them. What it says of a hash the lists have too
	// counts, and over is how many of those there are.
	last map[[16]byte]uint32
	over int
	none hashList
	some hashList
	vals []uint32 // some's values
}

// hashTableLast is how many texts are put in a map before they go into
// the lists, which are made again whole: at a generation's most (2^17
// hashes) that is some 2 MB copied for 2048 new texts.
const hashTableLast = 2048

// hashList is hashes in order. Those with the same first bits, some eight
// of them, are keys[at[bits]:at[bits+1]], so one is found by reading its
// place in at and a cache line or two of keys.
type hashList struct {
	keys  [][16]byte
	at    []uint32
	shift uint
}

func hashHalves(k *[16]byte) (hi, lo uint64) {
	return binary.BigEndian.Uint64(k[:8]), binary.BigEndian.Uint64(k[8:])
}

func compareHashes(a, b *[16]byte) int {
	ah, al := hashHalves(a)
	bh, bl := hashHalves(b)
	switch {
	case ah < bh || ah == bh && al < bl:
		return -1
	case ah == bh && al == bl:
		return 0
	}
	return 1
}

// hashShift is what leaves the first bits of a hash's first half that n
// hashes are told apart by, and the number of places those bits have.
func hashShift(n int) (shift uint, places int) {
	b := bits.Len(uint(n / 8))
	return uint(64 - b), 1 << b
}

// hashListOf is keys, sorted and each once, as a list.
func hashListOf(keys [][16]byte) hashList {
	if len(keys) == 0 {
		return hashList{}
	}
	shift, places := hashShift(len(keys))
	l := hashList{keys: keys, at: make([]uint32, places+1), shift: shift}
	for i := range keys {
		hi, _ := hashHalves(&keys[i])
		l.at[hi>>shift+1]++
	}
	for i := 1; i < len(l.at); i++ {
		l.at[i] += l.at[i-1]
	}
	return l
}

// find is k's place in l, -1 when it isn't there. The hashes of the same
// first bits are halved, not walked: were they not spread as a hash's
// are, all could be in one place.
func (l *hashList) find(k *[16]byte) int {
	if len(l.keys) == 0 {
		return -1
	}
	hi, _ := hashHalves(k)
	b := hi >> l.shift
	i, j := int(l.at[b]), int(l.at[b+1])
	for i < j {
		m := (i + j) / 2
		switch c := compareHashes(&l.keys[m], k); {
		case c < 0:
			i = m + 1
		case c > 0:
			j = m
		default:
			return m
		}
	}
	return -1
}

// len is how many hashes t holds.
func (t *hashTable) len() int {
	return len(t.last) - t.over + len(t.none.keys) + len(t.some.keys)
}

// get is k's value, false when t doesn't hold k.
func (t *hashTable) get(k [16]byte) (uint32, bool) {
	if v, ok := t.last[k]; ok {
		return v, true
	}
	return t.listed(&k)
}

// listed is get by the lists alone.
func (t *hashTable) listed(k *[16]byte) (uint32, bool) {
	if t.none.find(k) >= 0 {
		return 0, true
	}
	if i := t.some.find(k); i >= 0 {
		return t.vals[i], true
	}
	return 0, false
}

// put makes v k's value.
func (t *hashTable) put(k [16]byte, v uint32) {
	if _, ok := t.last[k]; !ok {
		if was, ok := t.listed(&k); ok {
			if was == v {
				return
			}
			t.over++
		}
	}
	if t.last == nil {
		t.last = make(map[[16]byte]uint32)
	}
	t.last[k] = v
	if len(t.last) >= hashTableLast {
		t.pack()
	}
}

// all calls f with each hash and its value, in no order.
func (t *hashTable) all(f func(k [16]byte, v uint32) bool) {
	for k, v := range t.last {
		if !f(k, v) {
			return
		}
	}
	for _, k := range t.none.keys {
		if !t.isOver(k) && !f(k, 0) {
			return
		}
	}
	for i, k := range t.some.keys {
		if !t.isOver(k) && !f(k, t.vals[i]) {
			return
		}
	}
}

// isOver says last has a value for k, a hash of the lists.
func (t *hashTable) isOver(k [16]byte) bool {
	if t.over == 0 {
		return false
	}
	_, ok := t.last[k]
	return ok
}

// hashValue is a hash and its value.
type hashValue struct {
	k [16]byte
	v uint32
}

// pack puts last's texts into the lists.
func (t *hashTable) pack() {
	if len(t.last) == 0 {
		return
	}
	put := make([]hashValue, 0, len(t.last))
	some := 0
	for k, v := range t.last {
		put = append(put, hashValue{k, v})
		if v != 0 {
			some++
		}
	}
	slices.SortFunc(put, func(a, b hashValue) int { return compareHashes(&a.k, &b.k) })
	if none := len(put) - some; none > 0 || t.over > 0 {
		keys, _ := mergeHashes(t.none.keys, nil, put, none, false)
		t.none = hashListOf(keys)
	}
	if some > 0 || t.over > 0 {
		keys, vals := mergeHashes(t.some.keys, t.vals, put, some, true)
		t.some, t.vals = hashListOf(keys), vals
	}
	clear(t.last)
	t.over = 0
}

// done is pack for a table few more texts are put to: the room the last
// ones took goes too.
func (t *hashTable) done() {
	t.pack()
	t.last = nil
}

// mergeHashes is keys with put's n hashes of value 0 in their places or,
// valued, keys and vals beside them with put's n others; without what put
// says otherwise of.
func mergeHashes(keys [][16]byte, vals []uint32, put []hashValue, n int, valued bool) ([][16]byte, []uint32) {
	out := make([][16]byte, 0, len(keys)+n)
	var outVals []uint32
	if valued {
		outVals = make([]uint32, 0, len(vals)+n)
	}
	i := 0
	take := func(to int) {
		out = append(out, keys[i:to]...)
		if valued {
			outVals = append(outVals, vals[i:to]...)
		}
		i = to
	}
	for p := range put {
		k := &put[p].k
		to := i
		for to < len(keys) && compareHashes(&keys[to], k) < 0 {
			to++
		}
		take(to)
		if i < len(keys) && keys[i] == *k {
			i++ // put's word on it counts
		}
		if (put[p].v != 0) == valued {
			out = append(out, *k)
			if valued {
				outVals = append(outVals, put[p].v)
			}
		}
	}
	take(len(keys))
	return out, outVals
}

// hashTableOf is the table of the hashes key gives for 0 to len(vals)-1
// and their values: of two that are alike, the later one's counts. It
// takes a file's texts straight into the lists.
func hashTableOf(vals []uint32, key func(i uint32) *[16]byte) hashTable {
	n := len(vals)
	if n == 0 {
		return hashTable{}
	}
	// order is the texts by their hashes' first bits, those of the same
	// as they came, then each few of those sorted
	shift, places := hashShift(n)
	at := make([]uint32, places+1)
	some := 0
	for i, v := range vals {
		hi, _ := hashHalves(key(uint32(i)))
		at[hi>>shift+1]++
		if v != 0 {
			some++
		}
	}
	for i := 1; i < len(at); i++ {
		at[i] += at[i-1]
	}
	order := make([]uint32, n)
	for i := range vals {
		hi, _ := hashHalves(key(uint32(i)))
		b := hi >> shift
		order[at[b]] = uint32(i)
		at[b]++ // where the next of them goes: at the end, where b+1 begins
	}
	from := uint32(0)
	for _, to := range at[:places] {
		if to-from > 1 {
			slices.SortStableFunc(order[from:to], func(a, b uint32) int { return compareHashes(key(a), key(b)) })
		}
		from = to
	}
	none := make([][16]byte, 0, n-some)
	keys, kept := make([][16]byte, 0, some), make([]uint32, 0, some)
	for i, at := range order {
		k := key(at)
		if i+1 < n && *key(order[i+1]) == *k {
			continue
		}
		if vals[at] == 0 {
			none = append(none, *k)
		} else {
			keys, kept = append(keys, *k), append(kept, vals[at])
		}
	}
	return hashTable{none: hashListOf(none), some: hashListOf(keys), vals: kept}
}
