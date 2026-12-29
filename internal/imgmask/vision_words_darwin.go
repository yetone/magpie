package imgmask

import (
	"image"
	"math"
)

// visionWord is a word as Vision tells it: its text, a space before it, and
// its box in pixels from the top left; and how far its line's last
// character is from its first, to the right and down.
type visionWord struct {
	T string  `json:"t"`
	S bool    `json:"s"`
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
	L float64 `json:"l"`
	M float64 `json:"m"`
}

// turn is the way w's line runs. Vision reads one that lies on its side or
// upside down as well as any, so where its characters are in its box is
// worked out along that way: taken to run left to right, the end of a key
// upside down was left uncovered.
func (w visionWord) turn() Turn {
	switch {
	case math.Abs(w.M) > math.Abs(w.L) && w.M > 0:
		return 1
	case math.Abs(w.M) > math.Abs(w.L):
		return 3
	case w.L < 0:
		return 2
	}
	return 0
}

// visionLines is got as lines.
func visionLines(got [][]visionWord) []Line {
	lines := make([]Line, 0, len(got))
	for _, l := range got {
		var line Line
		for _, w := range l {
			if w.T == "" {
				continue
			}
			line = append(line, Word{Text: w.T, Space: w.S, Turn: w.turn(), Box: image.Rect(int(math.Floor(w.X)), int(math.Floor(w.Y)), int(math.Ceil(w.X+w.W)), int(math.Ceil(w.Y+w.H)))})
		}
		if len(line) > 0 {
			lines = append(lines, line)
		}
	}
	return lines
}
