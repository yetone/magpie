package ear

import (
	"math"
	"math/bits"
)

// In frames of 20 ms.
const (
	lead   = 15   // kept from before the voice was noticed: a word starts softly
	near   = 5    // this many loud ones of the last eight are a voice
	pause  = 35   // this much quiet ends what is said
	breath = 10   // this much of it is kept; it also ends one that runs long
	short  = 8    // less voice than this is a knock
	long   = 1250 // past 25 s a breath is enough
	most   = 1500 // 30 s, a piece's end whatever is said
	aloud  = 50   // a second of it goes without a tone: whispering has none

	slot  = 13 // the room's level is the lowest of
	slots = 12 // the last three seconds, kept in quarters
)

// In decibels under full scale.
const (
	faint   = -50.0 // the least a voice has, in a silent room
	nothing = -90.0 // no microphone is this quiet: it isn't on yet
	above   = 9.0   // over the room, a voice begins
	within  = 6.0   // and goes on
)

// cutter takes sound frame by frame and gives back what is said, one piece
// for each stretch between pauses.
type cutter struct {
	room   [slots]float64
	at     int // frames counted into room
	prev   float64
	high   float64
	before []int16 // the last of what came while nobody spoke
	last8  uint8
	said   []int16 // nil while nobody speaks
	loud   int
	quiet  int
}

// add takes a frame. made says it is silence put in for sound that never
// came, which tells nothing of the room.
func (c *cutter) add(f []int16, made bool) []int16 {
	db := c.level(f)
	if !made && db > nothing {
		c.hearRoom(db)
	}
	start, stay := c.bars()
	if c.said == nil {
		c.before = append(c.before, f...)
		if n := (lead + 8) * frame; len(c.before) > n {
			c.before = append(c.before[:0], c.before[len(c.before)-n:]...)
		}
		c.last8 <<= 1
		if db > start {
			c.last8 |= 1
		}
		if n := bits.OnesCount8(c.last8); n >= near {
			c.said, c.loud, c.quiet = append(make([]int16, 0, 4*rate), c.before...), n, 0
			c.before, c.last8 = c.before[:0], 0
		}
		return nil
	}
	c.said = append(c.said, f...)
	if db > stay {
		c.loud++
		c.quiet = 0
	} else {
		c.quiet++
	}
	n := len(c.said) / frame
	if c.quiet >= pause || n >= long && c.quiet >= breath || n >= most {
		return c.end()
	}
	return nil
}

// end closes what is being said and gives it back, or nil if nobody spoke.
func (c *cutter) end() []int16 {
	s := c.said
	c.said, c.before, c.last8 = nil, c.before[:0], 0
	if s == nil || c.loud < short || c.loud < aloud && !toned(s) {
		return nil
	}
	return s[:len(s)-max(c.quiet-breath, 0)*frame]
}

// level is a frame's loudness without what is under a voice: a desk's
// rumble, the mains, a microphone that isn't centred.
func (c *cutter) level(f []int16) float64 {
	const keep = 0.96 // 100 Hz
	sum := 0.0
	for _, v := range f {
		x := float64(v) / 32768
		c.high = keep * (c.high + x - c.prev)
		c.prev = x
		sum += c.high * c.high
	}
	return 10 * math.Log10(sum/float64(len(f))+1e-12)
}

// hearRoom keeps the lowest level of each quarter second. Talk has gaps
// between words, so the lowest of three seconds is the room even while
// someone speaks.
func (c *cutter) hearRoom(db float64) {
	i := c.at / slot % slots
	if c.at%slot == 0 || db < c.room[i] {
		c.room[i] = db
	}
	c.at++
}

func (c *cutter) bars() (start, stay float64) {
	n := min((c.at+slot-1)/slot, slots)
	if n == 0 {
		return faint, faint
	}
	low := c.room[0]
	for _, v := range c.room[1:n] {
		low = min(low, v)
	}
	return max(low+above, faint), max(low+within, faint-(above-within))
}

// toned says whether s has a voice's tone in it: 60 ms that repeat 70 to
// 400 times a second, as every vowel does and a knock or a keyboard doesn't.
func toned(s []int16) bool {
	const window, highest, lowest = 2 * frame, rate / 400, rate / 70
	n := 0
	for ; len(s) >= window; s = s[frame:] {
		w := s[:window]
		best, dipped := 0.0, false
		for lag := highest / 2; lag <= lowest; lag++ {
			r := alike(w[:window-lowest], w[lag:])
			if r < 0.3 {
				dipped = true // it has turned: what follows is a repeat
			} else if dipped && lag >= highest {
				best = max(best, r)
			}
		}
		if best > 0.6 {
			if n++; n == 3 {
				return true
			}
		}
	}
	return false
}

// alike is how far b's beginning is a, from -1 to 1.
func alike(a, b []int16) float64 {
	var ab, aa, bb float64
	for i, x := range a {
		x, y := float64(x), float64(b[i])
		ab, aa, bb = ab+x*y, aa+x*x, bb+y*y
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return ab / math.Sqrt(aa*bb)
}
