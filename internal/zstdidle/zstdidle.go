// Package zstdidle holds a zstd encoder only while it is used.
//
// An encoder keeps one coder for each EncodeAll that ran at once, and
// each coder keeps its tables and history for as long as the encoder is
// held: 7.3 MB for Codex's turns (two coders at level 3, a 2 MiB window)
// and 1.8 MB for masking's records, kept for the life of the process
// though most of it a magpie spends idle. Made again, an encoder costs
// about 0.45 ms and 5 MB that the next GC takes back (BenchmarkFresh), and
// EncodeAll writes the same bytes from a new encoder as from one that has
// run before.
package zstdidle

import (
	"bytes"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
)

// Encoder is an encoder made at its first EncodeAll and let go once no
// EncodeAll has run for its idle time. It is safe to share.
type Encoder struct {
	make func() *zstd.Encoder
	idle time.Duration

	// after and now are time.AfterFunc and time.Now, which tests hold
	after func(time.Duration, func())
	now   func() time.Time

	mu    sync.Mutex
	z     *zstd.Encoder
	room  []byte    // EncodeAllCopy's, kept with z
	busy  int       // EncodeAlls running
	last  time.Time // when the latest ended
	armed bool      // a check is due
	drops int       // encoders let go, for the tests
}

// New is an encoder that make makes when it is wanted, let go after
// idle with no EncodeAll.
func New(idle time.Duration, make func() *zstd.Encoder) *Encoder {
	return &Encoder{make: make, idle: idle,
		after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }, now: time.Now}
}

// EncodeAll is zstd.Encoder's EncodeAll.
func (e *Encoder) EncodeAll(src, dst []byte) []byte {
	e.mu.Lock()
	if e.z == nil {
		e.z = e.make()
	}
	z := e.z
	e.busy++
	e.mu.Unlock()
	defer e.done()
	return z.EncodeAll(src, dst)
}

// roomKept is the most room EncodeAllCopy keeps between calls.
const roomKept = 256 << 10

// EncodeAllCopy is EncodeAll(src, nil) in a slice of the frame's own
// size. The frame is written into room the encoder keeps for the next
// call, and copied out: with no dst, EncodeAll grew one from nothing
// (an encoder WithLowerEncoderMem makes none the size of src), twice
// the frame or more in garbage on every call, and as much again for a
// block that doesn't compress (a screenshot's base64). The room goes
// with the encoder once it is idle; a call that finds it taken (one
// running at once) makes its own.
func (e *Encoder) EncodeAllCopy(src []byte) []byte {
	e.mu.Lock()
	if e.z == nil {
		e.z = e.make()
	}
	z, room := e.z, e.room
	e.room = nil
	e.busy++
	e.mu.Unlock()
	room = z.EncodeAll(src, room[:0])
	out := bytes.Clone(room)
	e.mu.Lock()
	if e.room == nil && e.z == z && cap(room) <= roomKept {
		e.room = room
	}
	e.mu.Unlock()
	e.done()
	return out
}

func (e *Encoder) done() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.busy--
	e.last = e.now()
	if !e.armed {
		e.armed = true
		e.after(e.idle, e.check)
	}
}

// check lets the encoder go when nothing has used it for idle, or looks
// again when that will be.
func (e *Encoder) check() {
	e.mu.Lock()
	defer e.mu.Unlock()
	left := e.idle
	if e.busy == 0 {
		left = e.idle - e.now().Sub(e.last)
	}
	if left > 0 {
		e.after(left, e.check)
		return
	}
	e.armed = false
	if e.z != nil {
		e.z, e.room, e.drops = nil, nil, e.drops+1
	}
}

// Held says whether the encoder is held now.
func (e *Encoder) Held() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.z != nil
}
