// Package ear hears what is said to a session another model serves. Such a
// model takes no sound, so what the microphone sends (Opus, as ChatGPT's
// session takes it) is opened here, cut where the speaker pauses, and each
// piece given to a transcriber. The words then reach the model as typed
// ones do.
package ear

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pion/opus"

	"github.com/yetone/magpie/internal/skydive/contain"
)

const (
	rate    = 16000           // samples a second, what transcribers work at
	frame   = rate / 50       // 20 ms, an Opus packet's usual length
	longest = rate * 12 / 100 // 120 ms, the longest an Opus packet holds
	tick    = 48000 / rate    // RTP's clock for Opus runs at 48 kHz (RFC 7587)

	stopped = time.Second      // with no packets for this long, the microphone is off
	waits   = 8                // pieces that wait for the transcriber
	answers = 30 * time.Second // what the transcriber gets for one
	conceal = 5                // lost packets that are made up; past them it is silence
)

var errBehind = errors.New("the transcription model is too far behind")

// Options is what an Ear needs. Its functions are called from the ear's own
// goroutines, one piece at a time and in the order things were said.
type Options struct {
	Context context.Context
	// Words is asked what is said in a WAV file.
	Words func(ctx context.Context, wav []byte) (string, error)
	// Heard gets the words of one piece, Failed why there are none.
	Heard  func(text string)
	Failed func(err error)
}

type packet struct {
	seq uint16
	at  uint32
	b   []byte
}

// Ear is the listening side of one session.
type Ear struct {
	o      Options
	ctx    context.Context
	stop   context.CancelFunc
	in     chan packet
	pieces chan []int16

	// the rest is the listening goroutine's
	dec  opus.Decoder
	cut  cutter
	on   bool // a packet has come: seq and next hold
	seq  uint16
	next uint32
	out  [longest]int16
	rest []int16 // less than a frame, kept for the next packet
}

// New starts an ear, which listens until Close or its context's end.
func New(o Options) (*Ear, error) {
	dec, err := opus.NewDecoderWithOutput(rate, 1)
	if err != nil {
		return nil, err
	}
	e := &Ear{o: o, dec: dec, in: make(chan packet, 256), pieces: make(chan []int16, waits)}
	e.ctx, e.stop = context.WithCancel(o.Context)
	go e.goes(e.listen)
	go e.goes(e.transcribe)
	return e, nil
}

// goes does do. What it panics on ends the ear, and nothing else.
func (e *Ear) goes(do func()) {
	if contain.Try("an ear", do) {
		e.stop()
		contain.Try("an ear's end", func() { e.o.Failed(contain.ErrBroke) })
	}
}

// Close stops listening. What was being said is let go.
func (e *Ear) Close() { e.stop() }

// Packet takes one packet of sound with its RTP number and time. It never
// waits: a listener five seconds behind loses it.
func (e *Ear) Packet(seq uint16, at uint32, opus []byte) {
	if len(opus) == 0 {
		return
	}
	select {
	case e.in <- packet{seq, at, append([]byte(nil), opus...)}:
	default:
	}
}

func (e *Ear) listen() {
	t := time.NewTimer(stopped)
	defer t.Stop()
	for {
		select {
		case <-e.ctx.Done():
			return
		case p := <-e.in:
			e.hear(p)
			t.Reset(stopped)
		case <-t.C:
			// muted, or paused: what was said until now is all of it
			e.give(e.cut.end())
		}
	}
}

func (e *Ear) hear(p packet) {
	if e.on {
		gone := int16(p.seq - e.seq)
		if gone < 0 && gone > -1000 {
			return // late: its place was filled
		}
		// The times are the microphone's own and waver by a few samples,
		// so only half a frame or more is a hole.
		if hole := int(int32(p.at-e.next)) / tick; hole >= frame/2 {
			e.fill((hole+frame/2)/frame, gone > 0, p.b)
		}
	}
	n, err := e.open(p.b)
	if err != nil || n == 0 {
		return // the next one's time says how much is missing
	}
	e.on, e.seq, e.next = true, p.seq+1, p.at+uint32(n*tick)
	e.sound(e.out[:n], false)
}

// fill makes up for frames that didn't come: a few lost on the way are
// concealed, the last from the copy the next packet carries, and a
// microphone that was off is silence.
func (e *Ear) fill(frames int, lost bool, next []byte) {
	if !lost || frames > conceal {
		silence := make([]int16, frame)
		for range min(frames, int(stopped/(20*time.Millisecond))) {
			e.sound(silence, true)
		}
		return
	}
	for i := range frames {
		out := e.out[:frame]
		if i < frames-1 || e.try(func() error { return e.dec.DecodeFEC(next, out) }) != nil {
			if e.try(func() error { return e.dec.DecodePLC(out) }) != nil {
				clear(out)
			}
		}
		e.sound(out, false)
	}
}

// open decodes a packet into e.out.
func (e *Ear) open(b []byte) (n int, err error) {
	err = e.try(func() (err error) {
		n, err = e.dec.DecodeToInt16(b, e.out[:])
		return err
	})
	return n, err
}

// try has the decoder do something. The bytes are a client's: whatever a
// broken packet does to it costs that packet, not the gateway.
func (e *Ear) try(do func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("opus: %v", r)
			e.dec, _ = opus.NewDecoderWithOutput(rate, 1)
		}
	}()
	return do()
}

// sound hands the cutter whole frames.
func (e *Ear) sound(s []int16, made bool) {
	if len(e.rest) > 0 {
		s = append(e.rest, s...)
		e.rest = nil
	}
	for len(s) >= frame {
		e.give(e.cut.add(s[:frame], made))
		s = s[frame:]
	}
	if len(s) > 0 {
		e.rest = append([]int16(nil), s...)
	}
}

func (e *Ear) give(piece []int16) {
	if piece == nil {
		return
	}
	select {
	case e.pieces <- piece:
	default:
		e.o.Failed(errBehind)
	}
}

func (e *Ear) transcribe() {
	for {
		select {
		case <-e.ctx.Done():
			return
		case p := <-e.pieces:
			ctx, done := context.WithTimeout(e.ctx, answers)
			text, err := "", contain.ErrBroke
			contain.Try("a transcription", func() { text, err = e.o.Words(ctx, wav(p)) })
			done()
			if e.ctx.Err() != nil {
				return
			}
			if err != nil {
				e.o.Failed(err)
			} else if text = strings.TrimSpace(text); text != "" {
				e.o.Heard(text)
			}
		}
	}
}

// wav is a piece as a file: 16-bit samples, one channel.
func wav(s []int16) []byte {
	n := len(s) * 2
	b := make([]byte, 44, 44+n)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+n))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1) // PCM
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], rate)
	binary.LittleEndian.PutUint32(b[28:], rate*2)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(n))
	for _, v := range s {
		b = binary.LittleEndian.AppendUint16(b, uint16(v))
	}
	return b
}
