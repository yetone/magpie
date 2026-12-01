package gateway

// How a group's turns moved between its members within the turn over the
// last week: how many moved up to the strong rule (stepUp), how many moved
// down (stepDown), and how many requests a turn that moved up spent on the
// strong member before it came back down or ended. The Routing page puts
// it on the group's card beside what routing saved and how often each
// member was corrected, so whether moving up hands back quickly (Shift-1
// reports about six requests) or holds the strong price for the rest of
// the turn is seen, not taken on trust.
//
// A turn is counted as the next turn of its conversation begins, once (a
// retry of that turn's first request is the same turn), from what its
// turnRule kept: its requests, and which of them moved it up first and
// down. A turn with no turn after it is not counted, as for corrections.
// Kept in the routing history's folder, movesFile, for the week
// (weekStore).

import (
	"math"
	"slices"
	"time"
)

const movesFile = "moves.json"

// moveSample is one turn: when the next began (unix seconds), its
// requests, and the request (1 is its first) that moved it up first and
// the one that moved it down; 0 for none.
type moveSample struct {
	At   int64 `json:"t"`
	Reqs int   `json:"n"`
	Up   int   `json:"u,omitempty"`
	Down int   `json:"d,omitempty"`
}

var moves = &weekStore[moveSample]{file: movesFile, at: func(s moveSample) int64 { return s.At }}

// noteMoves keeps how tr's turn of group moved, as the next turn began at
// now; a turn not counted from its start (reqs 0, kept before the count)
// is left out.
func noteMoves(group string, tr turnRule, now time.Time) {
	if tr.reqs < 1 {
		return
	}
	moves.add(group, moveSample{At: now.Unix(), Reqs: tr.reqs, Up: tr.upAt, Down: tr.downAt}, now)
}

// upFor is how many of a turn's requests the strong member answered after
// it moved up: from that request to the one that moved it down after, or
// to its end.
func (s moveSample) upFor() int {
	end := s.Reqs + 1
	if s.Down > s.Up {
		end = s.Down
	}
	return max(end-s.Up, 1)
}

// Moves is how a group's turns moved within them over the last 7 days:
// the turns counted, how many moved up and how many down, and how many
// requests a turn that moved up was on the strong member after, the
// median and the 95th percentile.
type Moves struct {
	Turns int `json:"turns"`
	Up    int `json:"up"`
	Down  int `json:"down"`
	UpFor int `json:"upFor,omitempty"`
	UpP95 int `json:"upP95,omitempty"`
	Back  int `json:"back,omitempty"` // of those that moved up, how many came back down
}

// GroupMoves is Moves for group as of now; ok is false for a group none of
// whose turns in the week moved.
func GroupMoves(group string, now time.Time) (Moves, bool) {
	var m Moves
	var up []int
	for _, s := range moves.week(group, now) {
		m.Turns++
		if s.Up > 0 {
			m.Up++
			up = append(up, s.upFor())
			if s.Down > s.Up {
				m.Back++
			}
		}
		if s.Down > 0 {
			m.Down++
		}
	}
	if m.Up == 0 && m.Down == 0 {
		return Moves{}, false
	}
	if len(up) > 0 {
		slices.Sort(up)
		// nearest rank, as GroupDeciding reads its waits
		at := func(p float64) int {
			i := int(math.Ceil(float64(len(up))*p)) - 1
			return up[min(max(i, 0), len(up)-1)]
		}
		m.UpFor, m.UpP95 = at(0.5), at(0.95)
	}
	return m, true
}
