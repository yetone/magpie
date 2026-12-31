package pii

import (
	"encoding/binary"
	"iter"
	"math"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/redact"
)

// packed is the spans of an entry as the cache holds them, "" for none: how
// many there are, then for each how far it starts from the last one's end,
// how long it is, its label's place in the cache's labels, and its score, a
// float32 where that is all of it. That is some 11 bytes a span with what the
// allocator adds (TestFullCacheSpansAreSmall). As redact.Found each is 40, with
// a pointer in it for the GC to follow, and a full cache can hold 180,000 of
// them for as long as magpie runs, to be read a few at a time.
type packed string

// labelsMost is how many labels a cache keeps places for. A model has a
// handful; past this many (a damaged file) a span has its label's bytes.
const labelsMost = 127

// scoreWhole marks, in the byte of its label's place, a span whose score is
// kept as the float64 it is. The built-in models' are float32s; a plugin's
// may be any number, and what is found again here is what the model answered.
const scoreWhole = 0x80

// pack adds fs to b as packed has it. c.mu is held.
func (c *lru) pack(b []byte, fs []redact.Found) []byte {
	if len(fs) == 0 {
		return b
	}
	b = binary.AppendUvarint(b, uint64(len(fs)))
	at := 0
	for _, f := range fs {
		// A span before the last one's end, or one that ends before it
		// starts, wraps round, and comes back as it was.
		b = binary.AppendUvarint(b, uint64(f.Start-at))
		b = binary.AppendUvarint(b, uint64(f.End-f.Start))
		at = f.End
		n := slices.Index(c.labels, f.Label)
		if n < 0 && len(c.labels) < labelsMost {
			n = len(c.labels)
			c.labels = append(c.labels, strings.Clone(f.Label))
		}
		short := float32(f.Score)
		place := byte(n + 1)
		if float64(short) != f.Score {
			place |= scoreWhole
		}
		b = append(b, place)
		if n < 0 {
			b = binary.AppendUvarint(b, uint64(len(f.Label)))
			b = append(b, f.Label...)
		}
		if place&scoreWhole != 0 {
			b = binary.LittleEndian.AppendUint64(b, math.Float64bits(f.Score))
		} else {
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(short))
		}
	}
	return b
}

// spans is p unpacked. c.mu is held; what it gives is the caller's.
func (c *lru) spans(p packed) []redact.Found {
	if p == "" {
		return nil
	}
	fs := make([]redact.Found, 0, p.count())
	for f := range c.each(p) {
		fs = append(fs, f)
	}
	return fs
}

// within says every span of p is inside a text of size bytes: one read from
// a damaged file that isn't is asked about again.
func (c *lru) within(p packed, size int) bool {
	for f := range c.each(p) {
		if f.Start < 0 || f.End > size || f.Start >= f.End {
			return false
		}
	}
	return true
}

// count is how many spans p has.
func (p packed) count() int {
	if p == "" {
		return 0
	}
	n, _ := p.uvarint()
	return int(n)
}

// each is p's spans, one at a time. c.mu is held.
func (c *lru) each(p packed) iter.Seq[redact.Found] {
	return func(yield func(redact.Found) bool) {
		if p == "" {
			return
		}
		n, p := p.uvarint()
		at := 0
		for range n {
			var f redact.Found
			f, p = c.next(p, at)
			if !yield(f) {
				return
			}
			at = f.End
		}
	}
}

// next is p's first span, the one before it ending at at, and p past it.
func (c *lru) next(p packed, at int) (redact.Found, packed) {
	gap, p := p.uvarint()
	size, p := p.uvarint()
	f := redact.Found{Start: at + int(gap)}
	f.End = f.Start + int(size)
	place := p[0]
	p = p[1:]
	if n := place &^ scoreWhole; n > 0 {
		f.Label = c.labels[n-1]
	} else {
		var l uint64
		l, p = p.uvarint()
		f.Label, p = string(p[:l]), p[l:]
	}
	if place&scoreWhole != 0 {
		f.Score = math.Float64frombits(uint64(p.uint32()) | uint64(p[4:].uint32())<<32)
		return f, p[8:]
	}
	f.Score = float64(math.Float32frombits(p.uint32()))
	return f, p[4:]
}

// uint32 is the number p's first four bytes are.
func (p packed) uint32() uint32 {
	return uint32(p[0]) | uint32(p[1])<<8 | uint32(p[2])<<16 | uint32(p[3])<<24
}

// uvarint is the number p starts with, and p past it: binary.Uvarint for
// bytes that are a string, and only ever pack's.
func (p packed) uvarint() (uint64, packed) {
	var v uint64
	for i := 0; ; i++ {
		b := p[i]
		v |= uint64(b&0x7f) << (7 * i)
		if b < 0x80 {
			return v, p[i+1:]
		}
	}
}
