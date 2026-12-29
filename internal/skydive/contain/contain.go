// Package contain has a Skydive session's goroutines end alone.
//
// A session goes on after the request that opened it is answered, so
// net/http recovers nothing of it: a panic in one of its goroutines would
// end the whole program, the gateway and every request in flight with it.
package contain

import (
	"errors"
	"log"
	"runtime/debug"
)

// ErrBroke is what someone waiting on what panicked is told.
var ErrBroke = errors.New("magpie broke on this (its log says where)")

// Try does do, and says whether it panicked. what says in the log what was
// being done.
func Try(what string, do func()) (broke bool) {
	defer func() {
		if e := recover(); e != nil {
			broke = true
			log.Printf("skydive: %s panicked: %v\n%s", what, e, debug.Stack())
		}
	}()
	do()
	return false
}
