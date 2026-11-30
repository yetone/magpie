package gateway

import (
	"net"
	"os"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// #8062 (ubuntu CI at 0c9492f75): "gateway: can't move to
// 127.0.0.1:44363 as settings say: listen tcp 127.0.0.1:44363: bind:
// address already in use", and the gateway stayed shared. Relisten closes
// the old socket before it binds the same port on the new address, but a
// child process being started (os/exec, between fork and exec) holds a
// copy of every descriptor, the listener's too, so the socket listens on
// after Close until that child execs. The copy here is ListenerFile's,
// let go once the move's first bind has been refused, as a child's exec
// does: a state, not a duration, so a loaded machine doesn't move it.
func TestRelistenMovesPastACopyOfItsSocket(t *testing.T) {
	for _, c := range []struct {
		name     string
		from, to bool // shared before and after
	}{
		{"sharing turned off", true, false},
		{"sharing turned on", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			t.Setenv("MAGPIE_ADDR", "")
			s := New()
			host := "127.0.0.1"
			if c.from {
				host = "0.0.0.0"
			}
			ln, err := s.listen(host + ":0")
			if err != nil {
				t.Fatal(err)
			}
			s.ln = ln
			defer func() {
				s.lnMu.Lock()
				s.ln.Close()
				s.lnMu.Unlock()
			}()
			p := ln.Addr().(*net.TCPAddr).Port
			st := settings.Load()
			st.Port, st.LAN = p, c.from
			if err := settings.Save(st); err != nil {
				t.Fatal(err)
			}
			if !listensAt(ln.Addr(), listenAddr()) {
				t.Fatalf("listening on %s, settings say %s", ln.Addr(), listenAddr())
			}
			f, err := s.ListenerFile()
			if err != nil {
				t.Fatal(err)
			}
			var once sync.Once
			defer once.Do(func() { f.Close() })
			st.LAN = c.to
			if err := settings.Save(st); err != nil {
				t.Fatal(err)
			}
			want := listenAddr()
			real := ListenTCP
			defer func() { ListenTCP = real }()
			ListenTCP = func(network, addr string) (net.Listener, error) {
				ln, err := real(network, addr)
				if err != nil && addr == want {
					// the child execs once the first bind was refused
					once.Do(func() { f.Close() })
				}
				return ln, err
			}
			err = s.Relisten()
			s.lnMu.Lock()
			now := s.ln
			s.lnMu.Unlock()
			if err != nil || !listensAt(now.Addr(), want) {
				t.Fatalf("moved with a copy of the socket held until the first bind: %v; listening on %s, want %s", err, now.Addr(), want)
			}
			// and it takes connections there, not a socket it closed
			conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)), 5*time.Second)
			if err != nil {
				t.Fatalf("nothing answers at 127.0.0.1:%d after the move: %v", p, err)
			}
			conn.Close()
		})
	}
}

// A move the new address refuses for good (another program has it) puts
// the gateway back where it was, though the copy of the socket a child
// being started holds refuses that bind too at first: the old Relisten
// tried it once, left s.ln a socket it had closed, and the gateway ended,
// answering nowhere.
func TestRelistenThatCantMoveStaysWhereItWas(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	s := New()
	ln, err := s.listen("0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	s.ln = ln
	defer func() {
		s.lnMu.Lock()
		s.ln.Close()
		s.lnMu.Unlock()
	}()
	p := ln.Addr().(*net.TCPAddr).Port
	was := ln.Addr().String()
	st := settings.Load()
	st.Port, st.LAN = p, true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	f, err := s.ListenerFile()
	if err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	defer once.Do(func() { f.Close() })
	st.LAN = false
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	to := listenAddr()
	real := ListenTCP
	defer func() { ListenTCP = real }()
	ListenTCP = func(network, addr string) (net.Listener, error) {
		if addr == to {
			// another program has it, whatever is waited for
			return nil, &net.OpError{Op: "listen", Net: network, Err: os.NewSyscallError("bind", syscall.EADDRINUSE)}
		}
		ln, err := real(network, addr)
		if err != nil && addr == was {
			// the first try back meets the copy, which goes after it, as
			// the child's exec takes it
			once.Do(func() { f.Close() })
		}
		return ln, err
	}
	if err := s.Relisten(); err == nil {
		t.Fatal("moved to an address another program has")
	}
	s.lnMu.Lock()
	now := s.ln.Addr()
	s.lnMu.Unlock()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)), 5*time.Second)
	if err != nil {
		t.Fatalf("a move that couldn't be made left nothing answering at port %d (s.ln at %s): %v", p, now, err)
	}
	conn.Close()
	if !listensAt(now, "0.0.0.0:"+strconv.Itoa(p)) {
		t.Fatalf("a move that couldn't be made left it on %s, want %s", now, was)
	}
}
