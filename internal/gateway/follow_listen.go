package gateway

import (
	"context"
	"log"
	"net"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/beat"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/settings"
)

// listensAt is whether a listener at a is where to says: the same host and
// port, 0.0.0.0 and [::] alike (a dual-stack socket on every interface
// reads back as [::]), and any port when to asks for port 0.
func listensAt(a net.Addr, to string) bool {
	if ta, ok := a.(*net.TCPAddr); ok {
		if h, p, err := net.SplitHostPort(to); err == nil && p == "0" {
			to = net.JoinHostPort(h, strconv.Itoa(ta.Port))
		}
	}
	return sameAddr(a, to)
}

// followSavedAddr moves the gateway to where settings say it listens when
// they change outside this process, until ctx ends: Share on local network
// turned off in another magpie (the app while a service serves, the
// `magpie web` page, the tray's window) or in settings.json by hand left
// it on every interface until it was restarted (rael_tao on X). The
// process that changes the setting moves it at once when it serves
// (gui's settings/lan); this one follows on the change, or on the next
// look (every) when changes can't be watched or one was missed.
//
// It looks before it waits: ListenAndServe opens the socket before it
// starts this loop, and a change made in between woke nobody, so the
// gateway stayed where it was until the next look, a minute away while
// changes are watched (#8062).
func (s *Server) followSavedAddr(ctx context.Context, every func() time.Duration) {
	failed := ""
	for {
		// subscribed before the look, so a write during it wakes it again
		written := filememo.Written()
		failed = s.moveToSavedAddr(failed)
		wait := every()
		// listening nowhere after a move off the network it couldn't
		// make: the port is likely freed in a moment, and agents wait
		if s.isOffline() {
			wait = offlineLook
		}
		select {
		case <-ctx.Done():
			return
		case <-beat.Next(wait):
		case <-written:
		}
	}
}

// moveToSavedAddr is one look of followSavedAddr: the gateway moved when
// its socket isn't where settings say. failed is the place a move last
// failed for, which it returns as it is now, so a place that stays taken
// is logged once, not on every look.
func (s *Server) moveToSavedAddr(failed string) string {
	// handing over (handover.go): the socket is the next magpie's
	if s.notAccepting.Load() {
		return failed
	}
	// settings.json caught mid-write by another program (an editor, or
	// os.WriteFile, truncates it first) is empty or cut short, and settings
	// reads its last good generation or the defaults in its place: no say
	// on where to listen (#9094). The write's end wakes the loop again.
	to, whole := savedListenAddr()
	if !whole {
		return failed
	}
	s.lnMu.Lock()
	ln := s.ln
	s.lnMu.Unlock()
	if ln == nil || listensAt(ln.Addr(), to) {
		return ""
	}
	if err := s.Relisten(); err != nil {
		if failed != to {
			log.Printf("gateway: can't move to %s as settings say: %v", to, err)
		}
		return to
	}
	log.Printf("gateway: listening on %s, as settings say now", to)
	return ""
}

// savedListenAddr is listenAddr by one read of settings.json, and false
// while the file is there but isn't one whole JSON value now (caught
// mid-write) or can't be read. No file is the defaults' place: removed on
// purpose, they are its settings.
func savedListenAddr() (string, bool) {
	b, err := os.ReadFile(settings.Path())
	if os.IsNotExist(err) {
		return listenAddrOf(settings.Defaults()), true
	}
	if err != nil || !lastgood.JSON(b) {
		return "", false
	}
	st, err := settings.Parse(b)
	if err != nil {
		return "", false
	}
	return listenAddrOf(st), true
}

// offlineLook is how often followSavedAddr tries again to listen where
// settings say while the gateway listens nowhere.
const offlineLook = time.Second

// offlineListener stands in for the gateway's socket while it listens
// nowhere: a move off the network (sharing turned off) whose bind was
// refused closed the wider socket all the same (#9050), and the next look
// of followSavedAddr listens where settings say. The server waits on it,
// taking nothing, until Relisten puts a socket in its place or the
// gateway ends; its address is none (sameAddr matches nothing to it).
type offlineListener struct {
	once sync.Once
	done chan struct{}
}

func (o *offlineListener) Accept() (net.Conn, error) {
	<-o.done
	return nil, net.ErrClosed
}

func (o *offlineListener) Close() error {
	o.once.Do(func() { close(o.done) })
	return nil
}

func (o *offlineListener) Addr() net.Addr { return noAddr{} }

// noAddr is an offlineListener's address.
type noAddr struct{}

func (noAddr) Network() string { return "tcp" }
func (noAddr) String() string  { return "" }

// goOffline closes the gateway's socket, if a move hasn't already, and has
// it listen nowhere; under lnMu.
func (s *Server) goOffline() {
	s.ln.Close()
	s.ln = &offlineListener{done: make(chan struct{})}
}

// offline is whether the gateway listens nowhere now; under lnMu.
func (s *Server) offline() bool {
	_, ok := s.ln.(*offlineListener)
	return ok
}

// isOffline is offline, taking lnMu.
func (s *Server) isOffline() bool {
	s.lnMu.Lock()
	defer s.lnMu.Unlock()
	return s.offline()
}
