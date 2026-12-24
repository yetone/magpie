//go:build darwin || linux

package handoff

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// filer is a socket of net's with a copy of it to give.
type filer interface{ File() (*os.File, error) }

// Any program of the user's can write the file an offer is found by. A
// socket that isn't a gateway's isn't kept, and is never marked
// close-on-exec, by which Skydive's engine knows a socket magpie opened
// itself (#11191).
func TestTakeKeepsOnlyAGatewaysSocket(t *testing.T) {
	asAnother(t)
	file := func(s any, err error) *os.File {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		f, err := s.(filer).File()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	loop := net.IPv4(127, 0, 0, 1)
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	unix.CloseOnExec(pair[0])
	unix.CloseOnExec(pair[1])
	end, other := os.NewFile(uintptr(pair[0]), "end"), os.NewFile(uintptr(pair[1]), "other")
	defer end.Close()
	defer other.Close()
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: loop})
	gateway := file(ln, err)
	defer ln.Close()
	c, err := net.DialTimeout("tcp", ln.Addr().String(), 5*time.Second)
	joined := file(c, err)
	defer c.Close()
	udp, err := net.ListenUDP("udp", &net.UDPAddr{IP: loop})
	datagrams := file(udp, err)
	defer udp.Close()
	short, err := os.MkdirTemp("", "hr")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(short)
	ul, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(short, "u"), Net: "unix"})
	local := file(ul, err)
	defer ul.Close()
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()

	marked := 0
	gatewaySocket = func(fd int) bool {
		if f, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err != nil || f&unix.FD_CLOEXEC != 0 {
			marked++
		}
		return listensOnTCP(fd)
	}
	defer func() { gatewaySocket = listensOnTCP }()

	const exe = "/apps/magpie"
	for name, one := range map[string]struct {
		f    *os.File
		kept bool
	}{
		"one end of a pair":       {end, false},
		"a TCP connection":        {joined, false},
		"a UDP socket":            {datagrams, false},
		"a listening Unix socket": {local, false},
		"no socket at all":        {null, false},
		"a gateway's":             {gateway, true},
	} {
		dir := t.TempDir()
		o, err := Open(dir, exe)
		if err != nil {
			t.Fatal(err)
		}
		gave := make(chan error, 1)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			c, err := o.Accept(ctx)
			if err == nil {
				err = c.Give(one.f, Meta{Addr: "a", PID: 1})
				defer c.Close()
			}
			gave <- err
		}()
		marked = 0
		got, err := Take(dir, exe, Hello{PID: 1}, 10*time.Second)
		if gerr := <-gave; gerr != nil {
			t.Fatalf("%s wasn't given: %v", name, gerr)
		}
		if (got != nil) != one.kept || (err == nil) != one.kept {
			t.Errorf("%s: taken %v, %v; want it taken: %v", name, got != nil, err, one.kept)
		}
		if marked != 0 {
			t.Errorf("%s was marked close-on-exec before it was known to be a gateway's", name)
		}
		if got != nil {
			rc, err := got.Listener.(*net.TCPListener).SyscallConn()
			if err != nil {
				t.Fatal(err)
			}
			rc.Control(func(fd uintptr) {
				if f, err := unix.FcntlInt(fd, unix.F_GETFD, 0); err != nil || f&unix.FD_CLOEXEC == 0 {
					t.Errorf("the gateway's socket would go to what this process starts: %x, %v", f, err)
				}
			})
			got.Listener.Close()
			got.Close()
		}
		o.Close()
	}
}
