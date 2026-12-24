// Package farend tells which program is at the other end of a Unix socket,
// for a process that does what it is told there.
//
// A pid says who started a process, and pipes say nothing. macOS keeps, for
// each end of a socket, the process that last used it, by an audit token
// that no later process shares, and the signature of what that process runs
// can be checked from there. That still leaves two ways to put words in a
// program's mouth: make the socket oneself and start the real program with
// the other end as one of its files, or have the real program dial (or
// answer at) an address, as it does in the course of its work, and pass
// that connection on. So Check wants a pair made with socketpair, whose ends
// have no address, by the program itself: whatever a process is started with
// has no close-on-exec flag, or it would have been closed then, and Go sets
// that flag on all it opens.
package farend

import "errors"

var (
	// ErrNobody is a socket with no other process at its other end.
	ErrNobody = errors.New("nobody is at the other end")
	// ErrNotIt is another program than the one asked for.
	ErrNotIt = errors.New("the program at the other end isn't the one that may be there")
	// ErrHandedOver is the right program, holding a socket that somebody
	// else made.
	ErrHandedOver = errors.New("the program at the other end was given this socket by another one")
	// ErrByAddress is the right program, at the end of a connection made to
	// an address: it needn't know who has the other end.
	ErrByAddress = errors.New("this connection was made to an address, not for this process")
)

// Far is the process at the other end.
type Far struct {
	PID  int
	Path string // the program it runs
	// Hardened: it runs under the hardened runtime and lets no debugger in,
	// so nobody put code of their own into it.
	Hardened bool
}
