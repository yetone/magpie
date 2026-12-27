package gateway

import (
	"errors"
	"log"
	"net/http"
	"runtime/debug"
)

// net/http recovers a handler's panic, which ends that request and no
// other. It can't for a goroutine the handler starts: a panic there ends
// the whole program, the gateway and every request in flight with it. So a
// goroutine that works on what a request or a vendor says recovers its own.

// contained, deferred, ends a panic with the goroutine it is in. what says
// in the log what the goroutine was doing.
func contained(what string) { panicked(what, recover()) }

// panicked reports whether e, what recover gave, is a panic, and logs it.
// It is for a goroutine that has to tell someone it broke.
func panicked(what string, e any) bool {
	if e == nil {
		return false
	}
	if e != any(http.ErrAbortHandler) {
		log.Printf("gateway: %s panicked: %v\n%s", what, e, debug.Stack())
	}
	return true
}

// errBroke is what someone waiting on a goroutine that panicked is told.
var errBroke = errors.New("magpie broke on this (its log says where)")

// brokeAs, deferred, gives a panic to whoever reads err once the goroutine
// is done.
func brokeAs(what string, err *error) {
	if panicked(what, recover()) {
		*err = errBroke
	}
}

// brokeOn, deferred, ends a reply whose goroutine panicked with an error,
// unless done says nobody reads out any more. Defer it after out's close,
// so it runs before it.
func brokeOn(done <-chan struct{}, what string, out chan<- Event) {
	if !panicked(what, recover()) {
		return
	}
	select {
	case out <- Event{Kind: KError, Text: errBroke.Error(), Status: http.StatusInternalServerError}:
	case <-done:
	}
}

// unbroken is what do says, or errBroke when it panicked.
func unbroken(what string, do func() error) (err error) {
	defer brokeAs(what, &err)
	return do()
}
