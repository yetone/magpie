//go:build darwin && cgo && !nogui

package skydive

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// Available says this build has the engine.
const Available = true

// childEnd is the longest the engine's process goes on once it is to end.
const childEnd = 3 * time.Second

// Main is the engine's process: orders in on stdin, notes out on stdout, a
// JSON object a line each. It ends when stdin does, so it never outlives
// magpie, and gives back what it held on its way out. What macOS doesn't
// answer holds it up for childEnd at most. It must be called on the main
// thread.
func Main() int {
	// a parent gone is seen by stdin ending, not by dying on a write with a
	// key held down
	signal.Ignore(syscall.SIGPIPE)
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)

	out := newNotes(os.Stdout)
	e := &Engine{Host: &mac{}, Tell: out.put,
		NewLink: func(on LinkEvents) (Link, error) { return newPeer(on) }}
	native.Store(&hooks{video: e.Picture, watch: e.Watched, audio: e.Sound, loud: e.Loud, played: e.Played, spoken: e.Spoken, user: e.Input, failed: e.Failed, clear: e.Cleared,
		moved: func() { go e.Arranged() }, away: e.Away})
	limit := sync.OnceFunc(func() {
		time.AfterFunc(childEnd, func() {
			time.AfterFunc(300*time.Millisecond, func() { os.Exit(1) })
			e.letGo()
			os.Exit(1)
		})
	})
	go func() {
		done := make(chan struct{})
		go func() { e.Orders(os.Stdin, limit); close(done) }()
		select {
		case <-done:
		case <-quit:
			limit()
		}
		e.end("", nil)
		out.flush(time.Second)
		stopApp()
	}()
	watch()
	runApp()
	return 0
}
