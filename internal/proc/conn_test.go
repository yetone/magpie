package proc

import (
	"bufio"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The process on the other end of a connection to this one is the one
// that dialed it, read with the system's own tables: a child of the test
// dials a listener here, and ConnOwner names the child, never this
// process, whose end of the connection has the same two ports.
func TestConnOwnerIsTheDialer(t *testing.T) {
	for _, network := range []string{"127.0.0.1:0", "[::1]:0"} {
		ln, err := net.Listen("tcp", network)
		if err != nil {
			t.Logf("%s: %v", network, err) // a machine with no IPv6 loopback
			continue
		}
		defer ln.Close()
		cmd := exec.Command(os.Args[0], "-test.run=^$")
		cmd.Env = append(os.Environ(), "MAGPIE_PROC_DIAL="+ln.Addr().String())
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { stdin.Close(); cmd.Process.Kill(); cmd.Wait() })
		line, _ := bufio.NewReader(out).ReadString('\n')
		c, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		client := netip.MustParseAddrPort(c.RemoteAddr().String())
		if strings.TrimSpace(line) != client.String() {
			t.Fatalf("the child dialed from %q, the listener saw %s", line, client)
		}
		server := netip.MustParseAddrPort(c.LocalAddr().String())
		start := time.Now()
		pid, err := ConnOwner(client, server)
		took := time.Since(start)
		if err != nil || pid != cmd.Process.Pid {
			t.Fatalf("%s: owner %d (%v), want the child %d", network, pid, err, cmd.Process.Pid)
		}
		t.Logf("%s: owner %d found in %v", network, pid, took)
		// the ports the other way round are this process's own end, which
		// is never the answer
		if pid, err := ConnOwner(server, client); err == nil {
			t.Fatalf("magpie's own end named %d", pid)
		}
	}
}

// A connection nobody holds is ErrNoOwner, not a process that happens to
// have one of the two ports.
func TestConnOwnerOfNoConnection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	server := netip.MustParseAddrPort(ln.Addr().String())
	start := time.Now()
	if pid, err := ConnOwner(netip.AddrPortFrom(server.Addr(), 1), server); err == nil {
		t.Fatalf("named %d for a connection nobody has", pid)
	}
	t.Logf("a lookup that finds nobody (every process looked at) took %v", time.Since(start))
	if pid, err := ConnOwner(netip.AddrPort{}, server); err != ErrNoOwner {
		t.Fatalf("no client: %d, %v", pid, err)
	}
}

// A child's parent is the process that started it.
func TestParentOfAChild(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "MAGPIE_PROC_SLEEP=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stdin.Close(); cmd.Process.Kill(); cmd.Wait() })
	if got := Parent(cmd.Process.Pid); got != os.Getpid() {
		t.Fatalf("parent of %d: %d, want %d", cmd.Process.Pid, got, os.Getpid())
	}
}
