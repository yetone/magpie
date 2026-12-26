//go:build !nogui

package gui

import (
	"io/fs"
	"runtime"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// trayActiveBird is the bird held while requests are in flight under
// Reduce Motion: the click flap's frame furthest from the still bird, wing
// up and tail cocked, so the template icon reads as another pose at the
// menu bar's size.
var trayActiveBird = func() []byte {
	b, _ := trayFlap.ReadFile("trayflap/flap-04.png")
	return b
}()

// trayLoopBirds are the beat looped while requests are in flight
// (build/icon/gen.go tray-loop), loop-00 (the still bird's pose) first.
// Template images, as every frame of the bird: the menu bar colours them.
var trayLoopBirds = func() [][]byte {
	names, _ := fs.Glob(trayLoop, "trayloop/*.png")
	out := make([][]byte, 0, len(names))
	for _, n := range names {
		if b, err := trayLoop.ReadFile(n); err == nil {
			out = append(out, b)
		}
	}
	return out
}()

// restFrame is the bird to show when the click's flap isn't playing: the
// beat's frame now, the held pose, or the still bird.
func (h *host) restFrame() []byte {
	if b := h.birdBeat.Load(); b != nil {
		return *b
	}
	if h.birdActive.Load() {
		return trayActiveBird
	}
	return trayIcon
}

// restBird shows restFrame, unless the click's flap is playing, which ends
// on it. Under birdMu, read inside it, so of two set at once the newest
// pose is the one left.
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
// Motion, the screens and the menu bar's bird, which a frame is set on at
// most every busyPaceFrame[paceFast] while it beats.
func (h *host) busyEnv() busyEnv {
	return busyEnv{
		frames: len(trayLoopBirds),
		now:    time.Now,
		timer: func(d time.Duration) (<-chan time.Time, func()) {
			t := time.NewTimer(d)
			return t.C, func() { t.Stop() }
		},
		n: func() int {
			gw := served.Load()
			if gw == nil {
				return 0
			}
			return gw.InFlight()
		},
		out: func() (int64, bool) {
			gw := served.Load()
			if gw == nil {
				return 0, false
			}
			return gw.Output()
		},
		reduce:  func() bool { return settings.Shared().ReduceMotion || systemReduceMotion() },
		away:    screenAway,
		screens: screensOn,
		act: func(d busyDo) {
			h.birdActive.Store(d.act == busyHeld)
			if d.act == busyFrame && d.frame < len(trayLoopBirds) {
				h.birdBeat.Store(&trayLoopBirds[d.frame])
			} else {
				h.birdBeat.Store(nil)
			}
			h.restBird()
		},
	}
}
