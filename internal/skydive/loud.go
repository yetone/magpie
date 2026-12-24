package skydive

import (
	"math"
	"time"
)

// What the microphone hears is shown as it is heard, by the window's own
// microphone: a user who speaks sees that they are listened to, whichever
// model it is and before it answers anything.

const (
	// hush is as loud as a quiet room is to a Mac's microphone, and full a
	// voice raised close to it, in decibels under the loudest there can be.
	hush, full = -50, -20
	// loudEvery is how often the window is told, at most.
	loudEvery = 80 * time.Millisecond
)

// loudness is a sound's root mean square, 0 to 1, as the ear has it: 0 for a
// quiet room, 1 for a raised voice, in twentieths so that a steady sound is
// told once.
func loudness(rms float64) float64 {
	if !(rms > 0) {
		return 0
	}
	l := (20*math.Log10(rms) - hush) / (full - hush)
	return math.Round(20*min(max(l, 0), 1)) / 20
}

// Loud is a moment of the microphone, by its root mean square.
func (e *Engine) Loud(rms float64) {
	l := loudness(rms)
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.mic { // closed meanwhile
		return
	}
	now := e.awake()
	if e.aloud.hears(now, rms) {
		go e.stopReading()
	}
	if e.aloud.deaf() {
		l = 0 // it is what is read, not the user
	}
	e.peak = max(e.peak, l)
	if e.loudAt != 0 && now-e.loudAt < loudEvery {
		return
	}
	l, e.peak = e.peak, 0
	if l != e.loud {
		e.loud, e.loudAt = l, now
		e.Tell(Note{Note: "loud", Level: l})
	}
}

// silent has the window show a microphone that hears nothing, with mu held.
func (e *Engine) silent() {
	e.peak, e.loudAt = 0, 0
	if e.loud != 0 {
		e.loud = 0
		e.Tell(Note{Note: "loud"})
	}
}
