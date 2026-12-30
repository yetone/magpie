// Package textkeep keeps the texts of the latest requests in memory, each
// 32 KiB of them once and compressed. The Recent-calls ring, the prompts
// the Routing page unfolds and the Masking page's requests as sent each
// keep the last ones, and a conversation's next request repeats the one
// before with a turn added.
package textkeep

import (
	"hash/maphash"
	"runtime"
	"sync"
	"time"
	"unsafe"
	"weak"

	"github.com/klauspost/compress/zstd"

	"github.com/yetone/magpie/internal/zstdidle"
)

// blockLen is the size a text is cut into, zstd each: the blocks it
// shares with a kept text, from their first byte on, are kept once. A
// smaller one compresses worse, and a larger one leaves more of a grown
// text to compress again.
const blockLen = 32 << 10

// Text is a kept text: its whole blocks, in order, then the rest of it,
// zstd. It is never written once made, so copies of the pointer may be
// read anywhere; a block goes once no Text has it.
type Text struct {
	blocks []*block
	tail   []byte
	n      int
}

// block is a blockLen of one or more Texts, zstd.
type block struct{ z []byte }

// key is the hash of a text up to the end of one of its blocks, with two
// seeds: a block is shared only by texts the same from their first byte
// to its last, so a key never hands one request's text to another.
type key struct{ a, b uint64 }

var seeds = [2]maphash.Seed{maphash.MakeSeed(), maphash.MakeSeed()}

// kept is every block some Text has, held weakly: the Texts keep them.
var kept struct {
	mu     sync.Mutex
	blocks map[key]weak.Pointer[block]
}

var (
	// enc is let go a minute after the last text (zstdidle)
	enc = zstdidle.New(time.Minute, func() *zstd.Encoder {
		e, _ := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithEncoderCRC(false),
			zstd.WithWindowSize(1<<20), zstd.WithEncoderConcurrency(2), zstd.WithLowerEncoderMem(true))
		return e
	})
	dec = sync.OnceValue(func() *zstd.Decoder {
		d, _ := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true))
		return d
	})
)

// keysOf is the key of each whole block of b.
func keysOf(b []byte) []key {
	n := len(b) / blockLen
	if n == 0 {
		return nil
	}
	keys := make([]key, n)
	var x, y maphash.Hash
	x.SetSeed(seeds[0])
	y.SetSeed(seeds[1])
	for i := range keys {
		part := b[i*blockLen : (i+1)*blockLen]
		x.Write(part)
		y.Write(part)
		keys[i] = key{x.Sum64(), y.Sum64()}
	}
	return keys
}

// Keep is b, kept. Only the blocks no kept text has are compressed: a
// conversation's next request is mostly the one before. b is only read,
// and nothing of it is held. An empty b is nil.
func Keep(b []byte) *Text {
	if len(b) == 0 {
		return nil
	}
	t := &Text{n: len(b)}
	if keys := keysOf(b); len(keys) > 0 {
		t.blocks = make([]*block, len(keys))
		missing := 0
		kept.mu.Lock()
		for i, k := range keys {
			if t.blocks[i] = kept.blocks[k].Value(); t.blocks[i] == nil {
				missing++
			}
		}
		kept.mu.Unlock()
		if missing > 0 {
			keepNew(t, b, keys)
		}
	}
	if rest := b[len(t.blocks)*blockLen:]; len(rest) > 0 {
		t.tail = enc.EncodeAllCopy(rest)
	}
	return t
}

// keepNew compresses the blocks t misses, with no lock held, and keeps
// them, or the ones another text brought since.
func keepNew(t *Text, b []byte, keys []key) {
	made := make([]*block, len(keys))
	for i := range keys {
		if t.blocks[i] == nil {
			made[i] = &block{enc.EncodeAllCopy(b[i*blockLen : (i+1)*blockLen])}
		}
	}
	kept.mu.Lock()
	defer kept.mu.Unlock()
	if kept.blocks == nil {
		kept.blocks = map[key]weak.Pointer[block]{}
	}
	for i, k := range keys {
		if made[i] == nil {
			continue
		}
		if t.blocks[i] = kept.blocks[k].Value(); t.blocks[i] == nil {
			t.blocks[i] = made[i]
			kept.blocks[k] = weak.Make(made[i])
			runtime.AddCleanup(made[i], forget, k)
		}
	}
}

// forget drops k once its block is gone, unless a new one took its place.
func forget(k key) {
	kept.mu.Lock()
	defer kept.mu.Unlock()
	if p, ok := kept.blocks[k]; ok && p.Value() == nil {
		delete(kept.blocks, k)
	}
}

// KeepString is Keep for a string, read in place.
func KeepString(s string) *Text {
	return Keep(unsafe.Slice(unsafe.StringData(s), len(s)))
}

// Len is the text's length.
func (t *Text) Len() int {
	if t == nil {
		return 0
	}
	return t.n
}

// Bytes is the text, in a copy of its own.
func (t *Text) Bytes() []byte {
	if t == nil {
		return nil
	}
	b := make([]byte, 0, t.n)
	for _, k := range t.blocks {
		b, _ = dec().DecodeAll(k.z, b)
	}
	if len(t.tail) > 0 {
		b, _ = dec().DecodeAll(t.tail, b)
	}
	return b
}

// String is Bytes as a string.
func (t *Text) String() string {
	b := t.Bytes()
	return unsafe.String(unsafe.SliceData(b), len(b))
}

// Tally counts what some Texts take, a block they share once. The zero
// Tally is of none.
type Tally struct {
	blocks map[*block]int
	size   int
}

// Add counts t.
func (y *Tally) Add(t *Text) {
	if t == nil {
		return
	}
	if y.blocks == nil {
		y.blocks = map[*block]int{}
	}
	y.size += len(t.tail)
	for _, k := range t.blocks {
		if y.blocks[k]++; y.blocks[k] == 1 {
			y.size += len(k.z)
		}
	}
}

// Drop takes t, added before, out again.
func (y *Tally) Drop(t *Text) {
	if t == nil {
		return
	}
	y.size -= len(t.tail)
	for _, k := range t.blocks {
		if y.blocks[k]--; y.blocks[k] == 0 {
			delete(y.blocks, k)
			y.size -= len(k.z)
		}
	}
}

// Size is the bytes the Texts take together, as stored, and Blocks how
// many blocks they have.
func (y *Tally) Size() int   { return y.size }
func (y *Tally) Blocks() int { return len(y.blocks) }
