package usage

import (
	"math"
	"strconv"
)

// SpeedPart is one speed a sum tells, as the app's Usage page says it
// (ledGroupSpeed in app.js): the median of its timed replies' own speeds
// (Totals.Speed), or the least its replies read from session files wrote
// at (Totals.Floor), which is said with "≥". N is how many replies it is
// of, which a speed is always shown with (Fallmonkey).
type SpeedPart struct {
	TokS  float64
	N     int
	Floor bool
}

// SpeedParts is what a sum's speed says, by the app's rule: its measured
// speed and its floor, each when it has one, the one of more replies
// first, a tie keeping the measured one first; nil when it tells no
// speed. The TUI and magpie usage say a speed from it, so they agree with
// the app's ledGroupSpeed, which reads the same Totals.
func (t Totals) SpeedParts() []SpeedPart {
	var out []SpeedPart
	if v := t.Speed(); v > 0 {
		out = append(out, SpeedPart{TokS: v, N: t.DecodeN})
	}
	if f := t.Floor(); f > 0 {
		out = append(out, SpeedPart{TokS: f, N: t.FloorN, Floor: true})
	}
	if len(out) == 2 && t.FloorN > t.DecodeN {
		out[0], out[1] = out[1], out[0]
	}
	return out
}

// Rounded is p's tokens a second as a whole number with its thousands
// grouped, as the app writes it ("1,367").
func (p SpeedPart) Rounded() string { return Grouped(int64(math.Round(p.TokS))) }

// Grouped is n with its thousands grouped by commas, as the app's numbers
// are in English and Chinese (ledNum).
func Grouped(n int64) string {
	s := strconv.FormatInt(n, 10)
	end := 0
	if n < 0 {
		end = 1
	}
	for i := len(s) - 3; i > end; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
