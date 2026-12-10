package proc

import (
	"errors"
	"net/netip"
)

// ErrNoOwner: no process this user can see holds the connection.
var ErrNoOwner = errors.New("no process holds the connection")

// ConnOwner is the process that holds the TCP connection from client to
// server on this computer: the process whose socket has client's port as
// its own and server's port as its peer's. It is how the gateway names a
// caller that says nothing of itself (TJHHHH on Discord: a local app's
// calls were "other"). libproc on a Mac (lsof without cgo), /proc on
// Linux, GetExtendedTcpTable on Windows. magpie's own process is never
// the answer (its end of the connection has the ports the other way
// round). ErrNoOwner when none is found: another user's process, or one
// that closed the connection already.
func ConnOwner(client, server netip.AddrPort) (int, error) {
	if !client.IsValid() || !server.IsValid() || client.Port() == 0 || server.Port() == 0 {
		return 0, ErrNoOwner
	}
	return connOwner(client, server)
}

// Parent is the id of the process that started pid, 0 when it can't be
// told.
func Parent(pid int) int {
	if pid <= 0 {
		return 0
	}
	return parent(pid)
}
