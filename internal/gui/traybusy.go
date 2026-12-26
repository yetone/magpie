package gui

import (
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// The Mac's menu bar bird shows whether the gateway has requests in flight
// (normalcoder_ on X: without opening Routing to see). While anything is
// in flight it beats its wing in a loop, trayloop's frames, and the beat
// follows the load: slow, medium or fast as the replies' tokens a second
// go, or as the requests in flight go before any reply has said its rate.
// A single flap and then a held pose, as it was first, went unnoticed
// (normalcoder_ again). The fast beat is the most it ever goes, so many
// agents at once never make it strobe. With Reduce Motion (the system's
// or Settings') it is the held pose alone, at the top of the click's flap
// (wing up, tail cocked). Settings › Tray icon shows requests in progress
// (settings.TrayNoActivity) turns it off, and then nothing of it runs.
//
// It costs nothing idle: a frame is set on a timer only while the bird
// beats, and the gateway tells the two edges, the first request in flight
// and the last ended, so no clock runs between them. Beating, it is
// AppKit that costs: it draws the menu bar's item again, for each screen,
// at every image set, 3 to 5ms of CPU however the image is made (huipeng
// on Discord, 15 to 20% of a core with several screens). So the bird is
// still while nobody can see it, and with a second screen it shows every
// other frame.
const (
	// busyShowAfter: a request ended sooner never shows
	busyShowAfter = 300 * time.Millisecond
	// busySettle: the bird beats on this long after the last request
	// ends, so an agent's step between two requests (a quick tool) doesn't
	// stop it; then it finishes the beat and is still
	busySettle = 2 * time.Second
	// busyRateEvery: the tokens a second are measured over this long at
	// least, read as a beat starts: a beat is shorter, and a rate over a
	// fraction of a second is the network's bursts
	busyRateEvery = time.Second
	// busyAwayEvery: while requests are in flight, whether anybody can see
	// the bird (busyEnv.away) is asked this often at most, so it is still
	// this long after the screen is locked and beats again as soon after
	busyAwayEvery = 3 * time.Second
)

// busyPace is how fast the bird beats.
type busyPace int

const (
	paceSlow busyPace = iota
	paceMedium
	paceFast // the most: anything over it is it (busyPaceFrame)
)

// busyPaceFrame is how long a frame of the beat shows at each pace: of
// trayloop's 12, a beat a 1.2s, 0.84s or 0.6s. Fast is the clamp; nothing
// beats quicker, at any load.
var busyPaceFrame = [...]time.Duration{
	paceSlow:   100 * time.Millisecond,
	paceMedium: 70 * time.Millisecond,
	paceFast:   50 * time.Millisecond,
}

// The pace by the replies' tokens a second (all in flight together): one
// reply of a model writing at a usual 50-100 a second is medium, a fast
// model or several agents at once fast, a reply that has stopped writing
// (its model thinking) slow. Before a reply says its rate, by the requests
// in flight: one slow, two or three medium, more fast.
const (
	paceMediumRate  = 30  // tokens a second
	paceFastRate    = 120 // tokens a second
	paceMediumCount = 2
	paceFastCount   = 4
)

func paceForRate(perSec float64) busyPace {
	switch {
	case perSec >= paceFastRate:
		return paceFast
	case perSec >= paceMediumRate:
		return paceMedium
	}
	return paceSlow
}

func paceForCount(n int) busyPace {
	switch {
	case n >= paceFastCount:
		return paceFast
	case n >= paceMediumCount:
		return paceMedium
	}
	return paceSlow
}

// busyAct is what the bird is told to do.
type busyAct int

const (
	busyNone  busyAct = iota
	busyStill         // the still bird
	busyHeld          // the held pose: Reduce Motion
	busyFrame         // a frame of the beat (busyDo.frame)
)

// busyDo is an act, with the frame for busyFrame.
type busyDo struct {
	act   busyAct
	frame int
}

// busyOutput is the gateway's reply tokens written so far (a count that
// only grows, the replies ended included), and whether a reply in flight
// has written tokens at a rate the gateway knows (gateway.Server.Output).
type busyOutput func() (tokens int64, rated bool)

// trayBusyState is what the bird shows of requests in flight, stepped on
// each edge the gateway tells (gateway.OnBusyEdge) and each wake it asks
// for; it reads no clock of its own.
type trayBusyState struct {
	frames  int        // the beat's frames, trayloop's
	screens func() int // the screens the menu bar is drawn on; nil is one

	active bool      // the bird shows requests in flight: beating, or held
	held   bool      // held, under Reduce Motion
	since  time.Time // when requests were first seen in flight, while not active
	idleAt time.Time // when none were first seen in flight, while active
	frame  int       // the beat's next frame; 0, the still bird's pose, starts one
	due    time.Time // when it is shown
	pace   busyPace  // the beat's
	skip   int       // how many frames on the beat's next one is
	// the output read as the pace was last measured, and when
	readAt  time.Time
	readTok int64
}

// step is what the bird does at now with n requests in flight, and when to
// look again, zero for not until the next edge. out, reduce and screens are
// read as a beat starts, not on each frame.
func (s *trayBusyState) step(now time.Time, n int, out busyOutput, reduce func() bool) (busyDo, time.Time) {
	busy := n > 0
	if busy {
		s.idleAt = time.Time{}
	} else {
		s.since = time.Time{}
	}
	if !s.active {
		if !busy {
			return busyDo{}, time.Time{}
		}
		if s.since.IsZero() {
			s.since = now
		}
		if at := s.since.Add(busyShowAfter); now.Before(at) {
			return busyDo{}, at
		}
		s.active, s.held, s.since = true, false, time.Time{}
		s.frame, s.due, s.readAt = 0, now, time.Time{}
	}
	if !busy && s.idleAt.IsZero() {
		s.idleAt = now
	}
	settled := !busy && !now.Before(s.idleAt.Add(busySettle))
	// Reduce Motion is read while held and as a beat starts, not on every
	// frame: turned on mid-beat, the beat ends first
	if s.held || (s.frame == 0 && !now.Before(s.due)) {
		if reduce() {
			if settled {
				s.active, s.held = false, false
				return busyDo{act: busyStill}, time.Time{}
			}
			var wake time.Time
			if !busy {
				wake = s.idleAt.Add(busySettle)
			}
			if s.held {
				return busyDo{}, wake
			}
			s.held = true
			return busyDo{act: busyHeld}, wake
		}
		if s.held { // Reduce Motion turned off: beat from here
			s.held, s.frame, s.due = false, 0, now
		}
	}
	if now.Before(s.due) {
		return busyDo{}, s.due // an edge between two frames
	}
	if s.frame == 0 {
		if settled { // the beat finished, on the still bird's pose
			s.active = false
			return busyDo{act: busyStill}, time.Time{}
		}
		s.measure(now, n, out)
		s.skip = 1
		if s.screens != nil && s.screens() > 1 {
			s.skip = 2
		}
	}
	// a frame shows for those skipped after it too, so a beat of fewer
	// frames is as long
	f := s.frame
	on := min(s.skip, max(s.frames, 1)-f)
	s.frame = (f + on) % max(s.frames, 1)
	s.due = now.Add(time.Duration(on) * busyPaceFrame[s.pace])
	return busyDo{act: busyFrame, frame: f}, s.due
}

// measure sets the pace as a beat starts: by the tokens a second since the
// last read, once a reply in flight has a known rate and busyRateEvery has
// passed; by the requests in flight before that.
func (s *trayBusyState) measure(now time.Time, n int, out busyOutput) {
	if !s.readAt.IsZero() && now.Sub(s.readAt) < busyRateEvery {
		return // too soon to tell: the pace stays
	}
	tok, rated := out()
	prevAt, prevTok := s.readAt, s.readTok
	s.readAt, s.readTok = now, tok
	if rated && !prevAt.IsZero() {
		// a learned rate can move a reply's estimate down a little
		s.pace = paceForRate(float64(max(tok-prevTok, 0)) / now.Sub(prevAt).Seconds())
		return
	}
	s.pace = paceForCount(n)
}

// busyEnv is what runTrayBusy reads and does: a clock and its timers, the
// gateway's requests in flight and output, Reduce Motion, whether nobody
// can see the menu bar and the screens it is on, and the bird.
type busyEnv struct {
	frames  int
	now     func() time.Time
	timer   func(time.Duration) (<-chan time.Time, func())
	n       func() int
	out     busyOutput
	reduce  func() bool
	away    func() bool // nil is never
	screens func() int  // nil is one
	act     func(busyDo)
}

// runTrayBusy steps the bird on each poke (an edge) and each wake it asked
// for, until stop, when a bird showing requests goes back to still.
// Between them it waits: idle, nothing runs, and with requests in flight
// only the beat's frame timer, or, with nobody to see the bird, one every
// busyAwayEvery.
func runTrayBusy(e busyEnv, poke, stop <-chan struct{}) {
	st := trayBusyState{frames: max(e.frames, 1), screens: e.screens}
	var wake <-chan time.Time
	cancel := func() {}
	var away bool
	var awayAt time.Time // when away was asked
	look := func() {
		now, n := e.now(), e.n()
		if n > 0 && e.away != nil && (awayAt.IsZero() || now.Sub(awayAt) >= busyAwayEvery) {
			away, awayAt = e.away(), now
		}
		unseen := n > 0 && away
		if unseen {
			n = 0 // as if the last request had ended
		}
		do, next := st.step(now, n, e.out, e.reduce)
		if unseen && next.IsZero() {
			next = awayAt.Add(busyAwayEvery)
		}
		if do.act != busyNone {
			e.act(do)
		}
		cancel()
		wake, cancel = nil, func() {}
		if !next.IsZero() {
			wake, cancel = e.timer(next.Sub(e.now()))
		}
	}
	look() // something may be in flight as it starts
	for {
		select {
		case <-stop:
			cancel()
			if st.active {
				e.act(busyDo{act: busyStill})
			}
			return
		case <-poke:
			look()
		case <-wake:
			look()
		}
	}
}

// trayBusyOn is whether the bird shows requests in flight: on the Mac, the
// one tray that beats, unless Settings turned it off. Windows' icon is the
// app's tile or a card's figure, and Linux's a set of tinted sizes, which
// have no beat drawn yet (#10936).
func trayBusyOn(goos string, s settings.Settings) bool {
	return goos == "darwin" && !s.TrayNoActivity
}

// onTrayBusy follows Settings' choice at once (traybusy_tray.go).
var onTrayBusy func()
