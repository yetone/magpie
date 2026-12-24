package ear

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/pion/opus"
)

// packets is a tape as a microphone sends it: Opus at 48 kHz.
func packets(t *testing.T, x *tape) (out [][]byte) {
	t.Helper()
	enc, err := opus.NewEncoder(opus.WithBitrate(32000))
	if err != nil {
		t.Fatal(err)
	}
	pcm, b := make([]float32, 3*frame), make([]byte, 1500)
	for s := x.s; len(s) >= frame; s = s[frame:] {
		for i := range pcm {
			pcm[i] = float32(s[i/3]) / 32768
		}
		n, err := enc.EncodeFloat32(pcm, b)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, append([]byte(nil), b[:n]...))
	}
	return out
}

type heard struct {
	wav  []byte
	text string
	err  error
}

// listening is an ear whose transcriber answers as asked.
func listening(t *testing.T, words func(ctx context.Context, wav []byte) (string, error)) (*Ear, chan heard) {
	t.Helper()
	got := make(chan heard, 32)
	var last []byte
	e, err := New(Options{
		Context: t.Context(),
		Words: func(ctx context.Context, wav []byte) (string, error) {
			last = wav
			return words(ctx, wav)
		},
		Heard:  func(s string) { got <- heard{wav: last, text: s} },
		Failed: func(err error) { got <- heard{err: err} },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e, got
}

func next(t *testing.T, got chan heard) heard {
	t.Helper()
	select {
	case h := <-got:
		return h
	case <-time.After(20 * time.Second):
		t.Fatal("nothing was heard")
		return heard{}
	}
}

func none(t *testing.T, got chan heard) {
	t.Helper()
	select {
	case h := <-got:
		t.Fatalf("heard %q (%v) as well", h.text, h.err)
	case <-time.After(300 * time.Millisecond):
	}
}

// play sends packets with a microphone's clock, which wavers a little, and
// waits for the ear to keep up.
func play(e *Ear, seq uint16, at uint32, ps [][]byte) (uint16, uint32) {
	for i, p := range ps {
		for len(e.in) > cap(e.in)/2 {
			time.Sleep(time.Millisecond)
		}
		e.Packet(seq, at+uint32(i%3), p)
		seq, at = seq+1, at+3*frame
	}
	return seq, at
}

func hi(context.Context, []byte) (string, error) { return " open the page \n", nil }

func said(sec float64) *tape { return newTape().noise(0.5, -62).voice(sec, -25, -62).noise(1, -62) }

func samples(t *testing.T, wav []byte) []int16 {
	t.Helper()
	le := binary.LittleEndian
	if len(wav) < 44 || string(wav[:4]) != "RIFF" || string(wav[8:16]) != "WAVEfmt " || string(wav[36:40]) != "data" ||
		int(le.Uint32(wav[4:])) != len(wav)-8 || int(le.Uint32(wav[40:])) != len(wav)-44 ||
		le.Uint32(wav[24:]) != rate || le.Uint16(wav[22:]) != 1 || le.Uint16(wav[34:]) != 16 {
		t.Fatalf("not a WAV file of 16-bit samples: % x", wav[:min(44, len(wav))])
	}
	s := make([]int16, (len(wav)-44)/2)
	for i := range s {
		s[i] = int16(le.Uint16(wav[44+2*i:]))
	}
	return s
}

func TestHears(t *testing.T) {
	e, got := listening(t, hi)
	play(e, 65500, 1<<32-40000, packets(t, said(1.25))) // both numbers turn over on the way
	h := next(t, got)
	if h.text != "open the page" {
		t.Errorf("heard %q (%v)", h.text, h.err)
	}
	s := samples(t, h.wav)
	about(t, "what the transcriber got", secs(s), 0.3+1.25+0.2, 0.15)
	var c cutter
	about(t, "its loudness", c.level(s), -26, 3)
	if !toned(s) {
		t.Error("the voice didn't survive")
	}
	none(t, got)
}

func TestMutedMidSentenceIsHeard(t *testing.T) {
	e, got := listening(t, hi)
	ps := packets(t, newTape().noise(0.5, -62).voice(1.25, -25, -62))
	play(e, 1, 0, ps) // and nothing more: the microphone is off
	about(t, "what was said until then", secs(samples(t, next(t, got).wav)), 0.3+1.25, 0.15)
}

func TestMicrophoneOffAWhile(t *testing.T) {
	e, got := listening(t, hi)
	x := newTape().noise(0.5, -62).voice(1.25, -25, -62)
	seq, at := play(e, 1, 0, packets(t, x))
	play(e, seq, at+5*48000, packets(t, said(0.75))) // on again five seconds later
	about(t, "before", secs(samples(t, next(t, got).wav)), 0.3+1.25+0.2, 0.15)
	about(t, "after", secs(samples(t, next(t, got).wav)), 0.3+0.75+0.2, 0.15)
	none(t, got)
}

func TestLostAndLatePackets(t *testing.T) {
	e, got := listening(t, hi)
	ps := packets(t, said(2))
	seq, at := uint16(7), uint32(960)
	for i, p := range ps {
		for len(e.in) > cap(e.in)/2 {
			time.Sleep(time.Millisecond)
		}
		n, when := seq+uint16(i), at+uint32(i)*3*frame
		switch {
		case i == 40, i >= 60 && i < 63: // lost
		case i == 41: // the one before comes after it
			e.Packet(n, when, p)
			e.Packet(n-1, when-3*frame, ps[i-1])
		case i > 65 && i < 90: // twice
			e.Packet(n, when, p)
			e.Packet(n, when, p)
		default:
			e.Packet(n, when, p)
		}
	}
	s := samples(t, next(t, got).wav)
	about(t, "with four lost", secs(s), 0.3+2+0.2, 0.15)
	none(t, got)
}

func TestBrokenPacketsCostThemselvesAlone(t *testing.T) {
	e, got := listening(t, hi)
	rng := rand.New(rand.NewPCG(3, 4))
	seq, at := uint16(0), uint32(0)
	junk := make([][]byte, 2000)
	for i := range junk {
		junk[i] = make([]byte, 1+rng.IntN(200))
		for j := range junk[i] {
			junk[i][j] = byte(rng.Uint32())
		}
	}
	seq, at = play(e, seq, at, junk)
	e.Packet(seq, at, nil)
	time.Sleep(stopped + 200*time.Millisecond)
	for len(got) > 0 {
		<-got // noise may pass for a voice
	}
	play(e, seq, at+48000*20, packets(t, newTape().noise(3.5, -62).voice(1.25, -25, -62).noise(1, -62)))
	h := next(t, got)
	if h.text == "" || !toned(samples(t, h.wav)) {
		t.Errorf("the voice after them: %q (%v)", h.text, h.err)
	}
}

// A packet that breaks the decoder doesn't take the gateway with it.
func TestADecoderThatPanics(t *testing.T) {
	e, got := listening(t, hi)
	err := e.try(func() error { panic("index out of range") })
	if err == nil {
		t.Error("nothing is said of it")
	}
	if n, err := e.open(packets(t, said(0.1))[0]); n != frame || err != nil {
		t.Errorf("the next one: %d samples, %v", n, err)
	}
	play(e, 1, 0, packets(t, said(1.25)))
	if h := next(t, got); h.text != "open the page" {
		t.Errorf("heard %q (%v)", h.text, h.err)
	}
}

func TestPiecesAreHeardInOrder(t *testing.T) {
	n := 0
	e, got := listening(t, func(context.Context, []byte) (string, error) {
		switch n++; n {
		case 1:
			time.Sleep(200 * time.Millisecond)
			return "one", nil
		case 2:
			return "", errors.New("no credit")
		case 3:
			return "  ", nil // nobody said anything
		}
		return fmt.Sprint(n), nil
	})
	seq, at := uint16(0), uint32(0)
	ps := packets(t, said(0.75))
	for range 4 {
		seq, at = play(e, seq, at, ps)
	}
	if h := next(t, got); h.text != "one" {
		t.Errorf("first %q (%v)", h.text, h.err)
	}
	if h := next(t, got); h.err == nil || h.err.Error() != "no credit" {
		t.Errorf("then %q (%v), want the error", h.text, h.err)
	}
	if h := next(t, got); h.text != "4" {
		t.Errorf("then %q (%v): an empty answer is nothing said", h.text, h.err)
	}
}

func TestATranscriberThatHangs(t *testing.T) {
	asked := make(chan context.Context, 1)
	e, got := listening(t, func(ctx context.Context, _ []byte) (string, error) {
		asked <- ctx
		<-ctx.Done()
		return "late", nil
	})
	voice := make([]int16, rate)
	e.give(voice)
	ctx := <-asked
	if d, ok := ctx.Deadline(); !ok || time.Until(d) > answers {
		t.Error("it may take for ever")
	}
	for range waits {
		e.give(voice)
	}
	none(t, got)
	e.give(voice)
	if h := next(t, got); !errors.Is(h.err, errBehind) {
		t.Errorf("one more than waits: %q (%v)", h.text, h.err)
	}
	e.Close()
	<-ctx.Done()
	none(t, got) // what was said last is let go
}
