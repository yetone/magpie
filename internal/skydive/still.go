package skydive

import (
	"sync"
	"time"
)

// stillness is since when a screen has been still, told by its pictures
// themselves: what the system says of a frame's changes is of the whole
// desktop, the windows left out of the picture and what is under others
// too, and there is always something.
type stillness struct {
	mu       sync.Mutex
	was, now []byte    // how light the picture was at each point looked at
	at       time.Time // when more than a little changed; zero with no picture
}

const (
	// apart is how far the points looked at are from each other, in pixels
	apart = 4
	// shade is how much lighter or darker a point is, of 255, to have
	// changed
	shade = 8
	// little is what part of the picture may change and it be still all the
	// same: 48 by 48 of 1280 by 720. A text cursor that blinks and a small
	// spinner have no end, and say nothing of whether what was done shows.
	little = 400
)

// frame takes a picture w by h of 4 bytes a pixel, stride bytes a row. It is
// held against the one that last changed more than a little, so what
// changes slowly counts once it is enough.
func (s *stillness) frame(px []byte, stride, w, h int, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = s.now[:0]
	for y := apart / 2; y < h; y += apart {
		row := px[y*stride : y*stride+w*4]
		for x := apart / 2 * 4; x+2 < len(row); x += apart * 4 {
			s.now = append(s.now, byte((int(row[x])+2*int(row[x+1])+int(row[x+2]))/4))
		}
	}
	if !s.at.IsZero() && len(s.was) == len(s.now) {
		n := 0
		for i, b := range s.now {
			if d := int(b) - int(s.was[i]); d > shade || d < -shade {
				n++
			}
		}
		if n*little < len(s.now) {
			return
		}
	}
	s.was, s.now, s.at = s.now, s.was, at
}

// since is how long it has been still, less than 0 with no picture yet.
func (s *stillness) since() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at.IsZero() {
		return -1
	}
	return max(0, time.Since(s.at))
}

// forget begins again, for another display or size.
func (s *stillness) forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.was, s.now, s.at = nil, nil, time.Time{}
}
