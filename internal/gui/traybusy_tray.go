//go:build !nogui

package gui

import (
	"runtime"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// trayActiveBird is the bird held while requests are in flight: the flap's
// frame furthest from the still bird, wing up and tail cocked, so the
// template icon reads as another pose at the menu bar's size.
var trayActiveBird = func() []byte {
	b, _ := trayFlap.ReadFile("trayflap/flap-04.png")
	return b
}()

// restFrame is the bird to show when it isn't flapping.
func (h *host) restFrame() []byte {
	if h.birdActive.Load() {
		return trayActiveBird
	}
	return trayIcon
}

// restBird shows restFrame, unless a flap is playing, which ends on it.
// Under birdMu, read inside it, so of two set at once the newest pose is
// the one left.
func (h *host) restBird() {
	if h.flapping.Load() {
		return
	}
	h.birdMu.Lock()
	defer h.birdMu.Unlock()
	h.setBird(h.restFrame())
}

// followTrayBusy starts the bird following the gateway's requests, or
// stops it, as Settings has it. Off a goroutine of its own: stopping waits
// for the bird to be set still, which waits on the main thread.
func (h *host) followTrayBusy() {
	h.busyMu.Lock()
	defer h.busyMu.Unlock()
	on := trayBusyOn(runtime.GOOS, settings.Shared())
	if on == (h.busyStop != nil) {
		return
	}
	if !on {
		gateway.OnBusyEdge(nil)
		close(h.busyStop)
		<-h.busyDone
		h.busyStop, h.busyDone = nil, nil
		return
	}
	poke := make(chan struct{}, 1)
	stop, done := make(chan struct{}), make(chan struct{})
	h.busyStop, h.busyDone = stop, done
	// on a request's goroutine: a send that never waits
	gateway.OnBusyEdge(func() {
		select {
		case poke <- struct{}{}:
		default:
		}
	})
	go func() {
		defer close(done)
		runTrayBusy(h.busyEnv(), poke, stop)
	}()
}

// busyEnv is the real clock, the gateway this process serves, Reduce
// Motion and the menu bar's bird.
func (h *host) busyEnv() busyEnv {
	return busyEnv{
		now: time.Now,
		timer: func(d time.Duration) (<-chan time.Time, func()) {
			t := time.NewTimer(d)
			return t.C, func() { t.Stop() }
		},
		busy: func() bool {
			gw := served.Load()
			return gw != nil && gw.InFlight() > 0
		},
		reduce: func() bool { return settings.Shared().ReduceMotion || systemReduceMotion() },
		act: func(a busyAct) {
			h.birdActive.Store(a != busyStill)
			if a == busyFlap {
				go h.flap()
				return
			}
			h.restBird()
		},
	}
}
