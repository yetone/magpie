//go:build darwin && cgo && !nogui

package skydive

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/yetone/magpie/internal/farend"
	"github.com/yetone/magpie/internal/proc"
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
//
// It does what its stdin says, with the grants of the process that answers
// for it. The app's own engine answers to the app. One that macOS opened, or
// that was started to answer for itself, would have magpie's grants and take
// orders from whoever holds its pipes: any program could look at the screen
// and press keys in magpie's name. That one does nothing.
//
// A signed app has the engine as a program of its own instead: Own.
func Main() int {
	if proc.AnswersForItself() {
		fmt.Fprintln(os.Stderr, "magpie: Skydive's engine is started by the magpie app alone")
		return 1
	}
	return run()
}

// Own is Main for "magpie Skydive", the app inside magpie.app that the
// engine is there (OwnApp). It answers for itself, so macOS gives the screen
// and the keys to it and not to magpie, nor to the agents magpie starts.
// Anybody can start it, so it takes orders from the app alone: its stdin has
// to be one of a pair of sockets that magpie itself made, magpie as signed
// by the team that signed this program, with no code of anybody else's in it.
func Own() int {
	if err := magpieOrders(0, farend.Team(), farend.Check); err != nil {
		fmt.Fprintln(os.Stderr, "magpie: Skydive's engine is started by the magpie app alone:", err)
		return 1
	}
	return run()
}

// magpieOrders is nil when the socket fd is the app's, signed by team.
func magpieOrders(fd int, team string, check func(int, string) (farend.Far, error)) error {
	if team == "" {
		return errors.New("this copy isn't signed")
	}
	for _, r := range team {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return errors.New("the signature's team can't be read")
		}
	}
	far, err := check(fd, `anchor apple generic and identifier "`+AppID+`" and certificate leaf[subject.OU] = "`+team+`"`)
	if err == nil && !far.Hardened {
		err = errors.New("others can put code into the magpie at the other end")
	}
	return err
}

// run is the engine, whose orders are the app's.
func run() int {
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
