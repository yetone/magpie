package gui

import (
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// The Mac's menu bar bird shows whether the gateway has requests in flight
// (normalcoder_ on X: without opening Routing to see). Agents keep
// requests in flight for hours, so it stays calm: one flap as activity
// starts after the bird has been still a while, then the bird held as at
// the top of its flap (wing up, tail cocked) for as long as anything is in
// flight, and the still bird again once nothing is. A held pose answers
// "is anything running?" at any glance, where a flap repeated every few
// seconds is missed between flaps and is motion that never ends. With
// Reduce Motion (the system's or Settings') it is the held pose alone.
// Settings › Tray icon shows requests in progress
// (settings.TrayNoActivity) turns it off, and then nothing of it runs.
const (
	// busyShowAfter: a request ended sooner never shows
	busyShowAfter = 300 * time.Millisecond
	// busySettle: the held pose stays this long after the last request
	// ends, so an agent's step between two requests (a quick tool) doesn't
	// blink it
	busySettle = 2 * time.Second
	// busyFlapRest: activity flaps the bird only when it has been still
	// this long
	busyFlapRest = 30 * time.Second
)

// busyAct is what the bird is told to do.
type busyAct int

const (
	busyNone   busyAct = iota
	busyStill          // the still bird
	busyActive         // the held pose
	busyFlap           // a flap, ending on the held pose
)

// trayBusyState is what the bird shows of requests in flight, stepped on
// each edge the gateway tells (gateway.OnBusyEdge) and each wake it asks
// for; it reads no clock of its own.
type trayBusyState struct {
	active  bool      // the held pose is shown
	since   time.Time // when requests were first seen in flight, while it isn't
	idleAt  time.Time // when none were first seen in flight, while it is
	stillAt time.Time // when the bird last went still; zero before it was ever held
}

// step is what the bird does at now with requests in flight (busy) or not,
// and when to look again, zero for not until the next edge.
func (s *trayBusyState) step(now time.Time, busy, reduce bool) (busyAct, time.Time) {
	if busy {
		s.idleAt = time.Time{}
		if s.active {
			return busyNone, time.Time{}
		}
		if s.since.IsZero() {
			s.since = now
		}
		if at := s.since.Add(busyShowAfter); now.Before(at) {
			return busyNone, at
		}
		s.active, s.since = true, time.Time{}
		if reduce || (!s.stillAt.IsZero() && now.Sub(s.stillAt) < busyFlapRest) {
			return busyActive, time.Time{}
		}
		return busyFlap, time.Time{}
	}
	s.since = time.Time{}
	if !s.active {
		return busyNone, time.Time{}
	}
	if s.idleAt.IsZero() {
		s.idleAt = now
	}
	if at := s.idleAt.Add(busySettle); now.Before(at) {
		return busyNone, at
	}
	s.active, s.idleAt, s.stillAt = false, time.Time{}, now
	return busyStill, time.Time{}
}

// busyEnv is what runTrayBusy reads and does: a clock and its timers, the
// gateway's requests in flight, Reduce Motion, and the bird.
type busyEnv struct {
	now    func() time.Time
	timer  func(time.Duration) (<-chan time.Time, func())
	busy   func() bool
	reduce func() bool
	act    func(busyAct)
}

// runTrayBusy steps the bird on each poke (an edge) and each wake it asked
// for, until stop, when a held pose goes back to the still bird. Between
// them it waits: with requests in flight for hours, it does nothing.
func runTrayBusy(e busyEnv, poke, stop <-chan struct{}) {
	var st trayBusyState
	var wake <-chan time.Time
	cancel := func() {}
	look := func() {
		act, next := st.step(e.now(), e.busy(), e.reduce())
		if act != busyNone {
			e.act(act)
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
				e.act(busyStill)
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
// one tray that flaps, unless Settings turned it off. Windows' icon is the
// app's tile or a card's figure, and Linux's a set of tinted sizes, which
// have no held pose drawn yet (#10936).
func trayBusyOn(goos string, s settings.Settings) bool {
	return goos == "darwin" && !s.TrayNoActivity
}

// onTrayBusy follows Settings' choice at once (traybusy_tray.go).
var onTrayBusy func()
