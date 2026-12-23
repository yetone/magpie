package videoread

import (
	"slices"
	"testing"
)

// The sound given starts where the range does, whether what macOS decoded
// starts later than it or before it, and is no longer than it.
func TestSoundStartsWithItsRange(t *testing.T) {
	const sample = 1.0 / soundRate
	pcm := []byte{1, 1, 2, 2, 3, 3}
	for _, x := range []struct {
		late, length float64
		want         []byte
	}{
		{0, 1, pcm},
		{2 * sample, 1, []byte{0, 0, 0, 0, 1, 1, 2, 2, 3, 3}},
		{-sample, 1, []byte{2, 2, 3, 3}},
		{-9 * sample, 1, []byte{}},
		{sample, 3 * sample, []byte{0, 0, 1, 1, 2, 2}},
	} {
		if got := inRange(pcm, x.late, x.length); !slices.Equal(got, x.want) {
			t.Errorf("%v late in %v: %v, want %v", x.late, x.length, got, x.want)
		}
	}
}
