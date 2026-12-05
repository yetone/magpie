package gateway

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// rael_tao on X: Share on local network turned off where the gateway isn't
// served (the app while a service serves it, the `magpie web` page, or
// settings.json by hand) left it listening on every interface, [::], until
// a restart. The serving gateway follows the saved setting, and the port.
func TestGatewayFollowsSharingChangedElsewhere(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	// a port freeAddr freed can be refused for a moment: a child process
	// being started holds a copy of freeAddr's socket until it execs
	// (#8062). Another port is taken then, as a user would.
	var (
		s     *Server
		port  string
		stop  context.CancelFunc
		done  <-chan error
		st    settings.Settings
		tries int
	)
	for {
		tries++
		_, port, _ = net.SplitHostPort(freeAddr(t))
		p, _ := strconv.Atoi(port)
		st = settings.Load()
		st.Port, st.LAN = p, true
		if err := settings.Save(st); err != nil {
			t.Fatal(err)
		}
		s = New()
		var err error
		if stop, done, err = listeningOrRefused(t, s); err == nil {
			break
		} else if !addrInUse(err) || tries == 5 {
			t.Fatalf("the gateway didn't listen on a freed port, try %d: %v", tries, err)
		}
	}
	defer func() { stop(); <-done }()
	logs := seeLog(t)
	at := func() net.Addr {
		s.lnMu.Lock()
		defer s.lnMu.Unlock()
		return s.ln.Addr()
	}
	// the state it waits for, not a duration: 20s leaves room for a
	// machine where changes can't be watched (a look every 5s)
	waitAt := func(what, want string) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); !listensAt(at(), want); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: still listening on %s, want %s", what, at(), want)
			}
		}
	}
	waitAt("shared", "0.0.0.0:"+port)

	// another process turns sharing off: settings.json written whole, as
	// the user's editor or another magpie does, not through this one
	b, err := os.ReadFile(settings.Path())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "lan")
	b, _ = json.Marshal(m)
	if err := os.WriteFile(settings.Path(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	waitAt("sharing turned off by hand", "127.0.0.1:"+port)
	if l, ok := ReadListening(); !ok || l.Addr != "127.0.0.1:"+port {
		t.Errorf("gateway.json says %+v %v, want 127.0.0.1:%s", l, ok, port)
	}

	// and on again, from a save of this process that didn't move it
	st = settings.Load()
	st.LAN = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	waitAt("sharing turned on", "0.0.0.0:"+port)

	// a port changed elsewhere moves it too, sharing off. A freed port
	// refused for a moment, as above, leaves it where it was and says so,
	// and the loop tries it again only on its next look: another port is
	// saved then, and the move is still the loop's.
	for tries = 1; ; tries++ {
		_, port2, _ := net.SplitHostPort(freeAddr(t))
		st = settings.Load()
		st.LAN = false
		st.Port, _ = strconv.Atoi(port2)
		if err := settings.Save(st); err != nil {
			t.Fatal(err)
		}
		want, refused := "127.0.0.1:"+port2, "gateway: can't move to 127.0.0.1:"+port2+" "
		for deadline := time.Now().Add(20 * time.Second); !listensAt(at(), want) && !logs.has(refused); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("port changed: still listening on %s, want %s", at(), want)
			}
		}
		if listensAt(at(), want) {
			break
		}
		if tries == 5 {
			t.Fatalf("port changed: refused 5 freed ports, last %s", want)
		}
	}
}

// listeningOrRefused is listening, with ListenAndServe's error when it
// ends before it listens (its address refused) rather than a fatal. A
// refused start looks up who holds the port first (NoteHeld), which can
// take its 10s and more on a loaded machine: a minute leaves room.
func listeningOrRefused(t *testing.T, s *Server) (context.CancelFunc, <-chan error, error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan error, 1)
	go func() { ch <- s.ListenAndServe(ctx) }()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(5 * time.Millisecond) {
		s.lnMu.Lock()
		ln := s.ln
		s.lnMu.Unlock()
		if ln != nil {
			return cancel, ch, nil
		}
		select {
		case err := <-ch:
			cancel()
			return nil, nil, err
		default:
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("the gateway never listened")
		}
	}
}

// seenLog is what the log said while a test ran, written on to where it
// went before as well.
type seenLog struct {
	mu   sync.Mutex
	b    strings.Builder
	next io.Writer
}

func (l *seenLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.b.Write(p)
	l.mu.Unlock()
	return l.next.Write(p)
}

func (l *seenLog) has(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.b.String(), s)
}

// seeLog has the log kept for the test to read, until it ends.
func seeLog(t *testing.T) *seenLog {
	l := &seenLog{next: log.Writer()}
	log.SetOutput(l)
	t.Cleanup(func() { log.SetOutput(l.next) })
	return l
}

// 0.0.0.0 and [::] are one listener, and port 0 is any port: a gateway
// shared, or on a port the system picked, is where it should be and isn't
// closed and opened again on every look.
func TestListensAt(t *testing.T) {
	for _, c := range []struct {
		addr *net.TCPAddr
		to   string
		want bool
	}{
		{&net.TCPAddr{IP: net.IPv6unspecified, Port: 3425}, "0.0.0.0:3425", true},
		{&net.TCPAddr{IP: net.IPv4zero, Port: 3425}, "0.0.0.0:3425", true},
		{&net.TCPAddr{IP: net.IPv6unspecified, Port: 3425}, "127.0.0.1:3425", false},
		{&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3425}, "0.0.0.0:3425", false},
		{&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3425}, "127.0.0.1:3425", true},
		{&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3425}, "127.0.0.1:3426", false},
		{&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 51234}, "127.0.0.1:0", true},
		{&net.TCPAddr{IP: net.IPv6unspecified, Port: 51234}, "127.0.0.1:0", false},
	} {
		if got := listensAt(c.addr, c.to); got != c.want {
			t.Errorf("listensAt(%s, %s) = %v, want %v", c.addr, c.to, got, c.want)
		}
	}
}

// A Relisten with nothing to move keeps the socket: shared, the old string
// check ([::]:P against 0.0.0.0:P) closed and opened it on every call.
func TestRelistenKeepsASharedSocket(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	// the port is the socket's own, not one freeAddr freed, which a child
	// being started can hold a copy of for a moment (#8062)
	s := New()
	ln, err := s.listen("0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	s.ln = ln
	st := settings.Load()
	st.Port, st.LAN = ln.Addr().(*net.TCPAddr).Port, true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if !listensAt(ln.Addr(), listenAddr()) {
		t.Fatalf("shared: listening on %s, settings say %s", ln.Addr(), listenAddr())
	}
	defer func() { s.ln.Close() }()
	if err := s.Relisten(); err != nil {
		t.Fatal(err)
	}
	if s.ln != ln {
		t.Fatal("Relisten closed and opened again a socket already where settings say")
	}
}

// #8062: ListenAndServe opens the socket before it starts the loop that
// follows the saved address, and sharing turned off by hand in between
// woke nobody: the loop waited for its next look, a minute away while
// changes are watched, and the gateway stayed on [::] past the 20s
// TestGatewayFollowsSharingChangedElsewhere gives it. The loop looks
// before it waits.
func TestFollowSavedAddrLooksBeforeItWaits(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	// the port is the shared socket's own, not one freed for it that
	// another test's listener can take first in a package run
	s := New()
	ln, err := s.listen("0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	s.ln = ln
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	st := settings.Load()
	st.Port, st.LAN = ln.Addr().(*net.TCPAddr).Port, true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if !listensAt(ln.Addr(), listenAddr()) {
		t.Fatalf("shared: listening on %s, settings say %s", ln.Addr(), listenAddr())
	}
	// sharing turned off by hand after the listen, before the loop runs
	b, err := os.ReadFile(settings.Path())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "lan")
	b, _ = json.Marshal(m)
	if err := os.WriteFile(settings.Path(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	// no look of its own for a day, and no write of this process's to
	// wake it: only the look it takes before waiting can move it
	go func() { defer close(done); s.followSavedAddr(ctx, func() time.Duration { return 24 * time.Hour }) }()
	defer func() {
		cancel()
		<-done
		s.lnMu.Lock()
		s.ln.Close()
		s.lnMu.Unlock()
	}()
	at := func() net.Addr {
		s.lnMu.Lock()
		defer s.lnMu.Unlock()
		return s.ln.Addr()
	}
	for deadline := time.Now().Add(20 * time.Second); !listensAt(at(), "127.0.0.1:"+port); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("sharing turned off before the loop started: still listening on %s, want 127.0.0.1:%s", at(), port)
		}
	}
}

// settings.json caught mid-write by another program, empty or cut short,
// is no say on where the gateway listens (#9094): settings read the last
// good generation in its place, another port here, and a look woken by
// the write's first step moved the gateway there. On ubuntu CI that was
// the defaults' 127.0.0.1:3425, where it then stayed.
func TestFollowLeavesAMidWriteSettingsAlone(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	var (
		s     *Server
		port  string
		stop  context.CancelFunc
		done  <-chan error
		tries int
	)
	for {
		tries++
		// the last good generation names another free port: where a read
		// of the half-written file would send the gateway
		_, other, _ := net.SplitHostPort(freeAddr(t))
		_, port, _ = net.SplitHostPort(freeAddr(t))
		st := settings.Load()
		st.LAN = false
		st.Port, _ = strconv.Atoi(other)
		if err := settings.Save(st); err != nil {
			t.Fatal(err)
		}
		st.Port, _ = strconv.Atoi(port)
		if err := settings.Save(st); err != nil {
			t.Fatal(err)
		}
		s = New()
		var err error
		if stop, done, err = listeningOrRefused(t, s); err == nil {
			break
		} else if !addrInUse(err) || tries == 5 {
			t.Fatalf("the gateway didn't listen on a freed port, try %d: %v", tries, err)
		}
	}
	defer func() { stop(); <-done }()
	at := func() net.Addr {
		s.lnMu.Lock()
		defer s.lnMu.Unlock()
		return s.ln.Addr()
	}
	want := "127.0.0.1:" + port
	for deadline := time.Now().Add(20 * time.Second); !listensAt(at(), want); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("listening on %s, want %s", at(), want)
		}
	}
	whole, err := os.ReadFile(settings.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		b    []byte
	}{
		{"empty", nil},
		{"cut short", whole[:len(whole)/2]},
	} {
		if err := os.WriteFile(settings.Path(), c.b, 0o600); err != nil {
			t.Fatal(err)
		}
		// the look itself, as the loop makes it on the write's wake
		s.moveToSavedAddr("")
		if !listensAt(at(), want) {
			t.Fatalf("settings.json %s: moved to %s, want %s", c.name, at(), want)
		}
		// the move's own read: a look that found the file whole, then
		// Relisten reading it mid-write (#9094 again, ubuntu CI at
		// 4700f8a21a: moved to 127.0.0.1:3425)
		if err := s.Relisten(); err != nil {
			t.Fatalf("settings.json %s: Relisten: %v", c.name, err)
		}
		if !listensAt(at(), want) {
			t.Fatalf("settings.json %s, read by Relisten: moved to %s, want %s", c.name, at(), want)
		}
	}
	if err := os.WriteFile(settings.Path(), whole, 0o600); err != nil {
		t.Fatal(err)
	}
	s.moveToSavedAddr("")
	if !listensAt(at(), want) {
		t.Fatalf("settings.json whole again: listening on %s, want %s", at(), want)
	}
}
