package gateway

import (
	"context"
	"log"
	"net"
	"strconv"
	"time"

	"github.com/yetone/magpie/internal/beat"
	"github.com/yetone/magpie/internal/filememo"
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
		select {
		case <-ctx.Done():
			return
		case <-beat.Next(every()):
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
	s.lnMu.Lock()
	ln := s.ln
	s.lnMu.Unlock()
	to := listenAddr()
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
