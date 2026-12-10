//go:build darwin && !cgo

package proc

import (
	"context"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

// connOwner asks lsof for the sockets with client's address at either
// end, and takes the process whose socket goes from client to server:
// magpie's own end goes the other way. A build without cgo has no
// libproc.
func connOwner(client, server netip.AddrPort) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	lsof := "/usr/sbin/lsof"
	if _, err := os.Stat(lsof); err != nil {
		lsof = "lsof"
	}
	out, err := Ask(ctx, lsof, "-nP", "-Fpn", "-iTCP@"+client.String())
	if err != nil && len(out) == 0 {
		return 0, ErrNoOwner
	}
	if pid := lsofOwner(string(out), client, server, os.Getpid()); pid > 0 {
		return pid, nil
	}
	return 0, ErrNoOwner
}

// lsofOwner reads lsof's -Fpn lines ("p<pid>", then "n<from>-><to>" for
// each socket) for the process with a socket from client to server.
func lsofOwner(out string, client, server netip.AddrPort, self int) int {
	want := client.String() + "->" + server.String()
	pid := 0
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "p"):
			pid, _ = strconv.Atoi(l[1:])
		case strings.HasPrefix(l, "n") && l[1:] == want && pid > 0 && pid != self:
			return pid
		}
	}
	return 0
}

func parent(pid int) int {
	out, err := Ask(context.Background(), "ps", "-o", "ppid=", "-p", strconv.Itoa(pid))
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}
