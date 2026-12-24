package ear

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// tape is sound at 16 kHz put together from stretches.
type tape struct {
	s   []int16
	rng *rand.Rand
}

func newTape() *tape { return &tape{rng: rand.New(rand.NewPCG(1, 2))} }

func full(db float64) float64 { return 32768 * math.Pow(10, db/20) }

// noise is a room, a fan, a knock: it repeats nothing.
func (t *tape) noise(sec, db float64) *tape {
	for range int(sec * rate) {
		t.s = append(t.s, int16(t.rng.NormFloat64()*full(db)))
	}
	return t
}

// voice is talk at a level over a room's noise: pulses at 120 Hz through a
// mouth's two resonances, four syllables a second with a dip between them.
func (t *tape) voice(sec, db, room float64) *tape {
	n := int(sec * rate)
	v := make([]float64, n)
	var a1, a2, b1, b2 float64
	for i := range v {
		x := 0.0
		if i%(rate/120) == 0 {
			x = 1
		}
		y := x + 1.8*math.Cos(2*math.Pi*600/rate)*a1 - 0.81*a2
		a2, a1 = a1, y
		z := y + 1.8*math.Cos(2*math.Pi*1400/rate)*b1 - 0.81*b2
		b2, b1 = b1, z
		v[i] = z * math.Pow(math.Abs(math.Sin(2*math.Pi*2*float64(i)/rate)), 0.5)
	}
	sum := 0.0
	for _, x := range v {
		sum += x * x
	}
	g := full(db) / math.Sqrt(sum/float64(n))
	for _, x := range v {
		t.s = append(t.s, int16(x*g+t.rng.NormFloat64()*full(room)))
	}
	return t
}

func cutAll(t *tape) (pieces [][]int16) {
	var c cutter
	for s := t.s; len(s) >= frame; s = s[frame:] {
		if p := c.add(s[:frame], false); p != nil {
			pieces = append(pieces, p)
		}
	}
	return pieces
}

func secs(s []int16) float64 { return float64(len(s)) / rate }

func about(t *testing.T, what string, got, want, off float64) {
	t.Helper()
	if math.Abs(got-want) > off {
		t.Errorf("%s: %.2f, want %.2f (±%.2f)", what, got, want, off)
	}
}

func TestCutsWhereTheSpeakerPauses(t *testing.T) {
	const room = -62
	got := cutAll(newTape().noise(1, room).voice(1.25, -25, room).noise(0.3, room).voice(0.75, -25, room).
		noise(1.2, room).voice(0.3, -30, room).noise(1.2, room))
	if len(got) != 2 {
		t.Fatalf("%d pieces, want 2: a breath doesn't end one, a pause does", len(got))
	}
	// what was said, 0.3 s from before it and 0.2 s of the quiet after
	about(t, "the first piece", secs(got[0]), 0.3+1.25+0.3+0.75+0.2, 0.12)
	about(t, "a single word", secs(got[1]), 0.3+0.3+0.2, 0.12)
	for i, p := range got {
		var c cutter
		if db := c.level(p[:lead/2*frame]); db > -50 {
			t.Errorf("piece %d starts in the word, at %.0f dB", i, db)
		}
	}
}

func TestAFanIsNoVoice(t *testing.T) {
	for _, fan := range []float64{-70, -45, -35} {
		if got := cutAll(newTape().noise(12, fan)); len(got) != 0 {
			t.Errorf("a room at %.0f dB gave %d pieces", fan, len(got))
		}
		got := cutAll(newTape().noise(4.1, fan).voice(1.5, -18, fan).noise(1, fan))
		if len(got) != 1 {
			t.Errorf("a voice in a room at %.0f dB gave %d pieces, want 1", fan, len(got))
			continue
		}
		about(t, fmt.Sprintf("a voice in a room at %.0f dB", fan), secs(got[0]), 0.3+1.5+0.2, 0.12)
	}
	// one that starts later is taken for a voice until it is known
	got := cutAll(newTape().noise(4, -65).noise(12, -40))
	if len(got) > 1 {
		t.Errorf("a fan that starts gave %d pieces", len(got))
	}
}

func TestKnocksAreNoVoice(t *testing.T) {
	keys := newTape().noise(1, -60)
	for range 30 {
		keys.noise(0.05, -20).noise(0.13, -60)
	}
	if got := cutAll(keys.noise(1, -60)); len(got) != 0 {
		t.Errorf("typing gave %d pieces", len(got))
	}
	if got := cutAll(newTape().noise(1, -60).noise(0.4, -20).noise(1, -60)); len(got) != 0 {
		t.Errorf("a door gave %d pieces", len(got))
	}
}

func TestWhisperIsHeard(t *testing.T) {
	if got := cutAll(newTape().noise(1, -65).noise(1.5, -40).noise(1, -65)); len(got) != 1 {
		t.Errorf("%d pieces, want 1", len(got))
	}
}

func TestLongTalkIsCutAndKept(t *testing.T) {
	const room = -62
	x := newTape().noise(1, room)
	for range 25 { // a breath every 2.6 s
		x.voice(2.5, -25, room).noise(0.25, room)
	}
	got := cutAll(x.noise(1, room))
	sum := 0.0
	for _, p := range got {
		if s := secs(p); s > 30 {
			t.Errorf("a piece of %.1f s", s)
		}
		sum += secs(p)
	}
	if len(got) != 3 {
		t.Errorf("%d pieces, want 3", len(got))
	}
	about(t, "all that was said", sum, 25*2.75, 1.5)
	if got := cutAll(newTape().noise(1, room).voice(40, -25, room).noise(1, room)); len(got) != 2 || secs(got[0]) > 30 {
		t.Errorf("without a breath: %d pieces", len(got))
	}
}

func TestMadeUpSilenceIsNoRoom(t *testing.T) {
	var c cutter
	x := newTape().noise(16, -42)
	silence := make([]int16, frame)
	for i := 0; i+frame <= len(x.s); i += frame {
		if i%(4*rate) == 0 {
			for range 50 {
				if c.add(silence, true) != nil {
					t.Fatal("silence is a voice")
				}
			}
		}
		if c.add(x.s[i:i+frame], false) != nil {
			t.Fatal("the room is a voice once the microphone is on again")
		}
	}
	// what a microphone gives before it is on is none either
	c = cutter{}
	for range 25 {
		c.add(silence, false)
	}
	for i := 0; i+frame <= len(x.s); i += frame {
		if c.add(x.s[i:i+frame], false) != nil {
			t.Fatal("the room is a voice when the microphone comes on")
		}
	}
}
