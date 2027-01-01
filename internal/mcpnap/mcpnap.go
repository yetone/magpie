// Package mcpnap lets an MCP server on stdio hold next to nothing while no
// one asks it anything. An agent starts one for every session it has open
// and may not call it for hours, or ever; as magpie each held the memory
// of the whole app all that time.
//
// A server with nothing under way turns, in the same process, into
// magpie's helper program (internal/helperexe), which only waits for the
// agent's next message, reads none of it, and turns back into magpie. The
// agent sees neither: the pid, command line, folder and pipes stay. What
// the server knows by then goes along in the environment.
package mcpnap

import (
	"strconv"
	"strings"
	"time"
)

// Server is what naps.
type Server interface {
	// Keep is what the server needs to go on from here, as text without a
	// zero byte, and whether it may nap: false while it still does
	// anything. It is called between two messages.
	Keep() (string, bool)
	// Restore takes what Keep said, before the first message is read.
	Restore(string)
}

// Exec is proc.Exec, handed in: the helper program has this package too, and
// does without proc.
type Exec func(path string, argv, env []string) error

const (
	envOf   = "MAGPIE_NAP_OF"   // the program the helper turns back into
	envKept = "MAGPIE_NAP_KEPT" // see note
)

// A server naps after quiet without a message. Waking costs a start of
// magpie, so one woken before restful has passed (a client that pings)
// waits twice as long the next time, up to restful.
const (
	quiet   = 15 * time.Second
	restful = 5 * time.Minute
)

// note is what goes along: how long the server waited, when it fell
// asleep, and what it keeps.
type note struct {
	waited time.Duration
	at     time.Time
	kept   string
}

func (n note) String() string {
	return strconv.FormatInt(n.waited.Milliseconds(), 10) + " " + strconv.FormatInt(n.at.UnixMilli(), 10) + " " + n.kept
}

func readNote(s string) (note, bool) {
	waited, rest, _ := strings.Cut(s, " ")
	at, kept, ok := strings.Cut(rest, " ")
	w, err := strconv.ParseInt(waited, 10, 64)
	a, err2 := strconv.ParseInt(at, 10, 64)
	if !ok || err != nil || err2 != nil {
		return note{}, false
	}
	return note{time.Duration(w) * time.Millisecond, time.UnixMilli(a), kept}, true
}

// next is how long the server woken now waits before it naps again.
func (n note) next(now time.Time) time.Duration {
	if slept := now.Sub(n.at); slept < 0 || slept >= restful {
		return quiet
	}
	return min(max(2*n.waited, quiet), restful)
}
