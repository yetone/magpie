package gateway

import (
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
