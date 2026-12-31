package plugin

import (
	"errors"
	"fmt"
	"io"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// One Bun process runs every plugin on one thread, so a plugin that never
// gives that thread back stops them all: no plugin's request is answered,
// none can be cancelled, and nothing ends it, for the host is alive. A
// pattern that backtracks over a few thousand blanks a model wrote held it
// for hours. So while calls are waiting and the host says nothing, magpie
// asks it to answer (ping), and one that doesn't, having worked the
// processor all the while, is ended: its calls fail, saying so, and the
// next call starts a new host.
//
// It is the processor time that tells such a host from one that isn't at
// fault: a computer that slept, one too busy to run the host, or a plugin
// waiting for a program it runs all leave a ping unanswered and use none.
var (
	// stuckEvery is how often a host with calls waiting is looked at
	stuckEvery = 15 * time.Second
	// stuckAfter is how long a ping goes unanswered, and stuckWork how much
	// processor time the host uses meanwhile, before it is ended
	stuckAfter = time.Minute
	stuckWork  = 30 * time.Second
	// stuckRenewing is stuckAfter while a sign-in is being renewed: its new
	// token, which the vendor may have put in the old one's place already,
	// is lost with the host
	stuckRenewing = 5 * time.Minute
)

// ErrHostStuck is what the calls of a host ended as stuck fail with. Which
// of them held it isn't known, so it is no account's fault.
var ErrHostStuck = errors.New("a plugin kept the plugin host busy without letting it answer, so magpie started it again")

var pingLine = []byte(`{"method":"ping"}` + "\n")

// watchLocked starts looking after h when a call is let in and nothing
// does yet. The caller holds h.mu. A host still starting isn't watched:
// its start has a deadline of its own.
func (h *host) watchLocked() {
	if !h.watched || h.watching {
		return
	}
	h.watching = true
	go h.watchStuck(stuckEvery, stuckAfter, stuckWork, stuckRenewing)
}

// watchStuck looks at h every so often for as long as it has calls, or a
// ping it hasn't answered.
func (h *host) watchStuck(every, after, most, renewing time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	var (
		heard = h.heard.Load()
		asked time.Time     // when the ping not answered yet was sent
		work  time.Duration // h's processor time then
	)
	for {
		select {
		case <-h.dead:
			return
		case <-t.C:
		}
		if n := h.heard.Load(); n != heard {
			heard, asked = n, time.Time{}
		}
		h.mu.Lock()
		if h.stopping || len(h.calls) == 0 && asked.IsZero() {
			h.watching = false
			h.mu.Unlock()
			return
		}
		h.mu.Unlock()
		used, err := proc.Work(h.cmd.Process.Pid)
		if err != nil {
			// it is ending, or this system doesn't tell
			asked = time.Time{}
			continue
		}
		if asked.IsZero() {
			asked, work = time.Now(), used
			h.ping()
			continue
		}
		wait := after
		if h.renewing.Load() > 0 {
			wait = max(after, renewing)
		}
		if time.Since(asked) < wait || used-work < most || h.heard.Load() != heard {
			continue
		}
		log.Printf("plugin: the host has answered nothing for %s and used %s of processor time meanwhile: a plugin holds it. It is ended, and the next call starts a new one. Waiting: %s",
			time.Since(asked).Round(time.Second), (used - work).Round(time.Second), h.waitingOn())
		h.fail(ErrHostStuck)
		h.kill()
		return
	}
}

// ping asks the host to say something, which it does as soon as its thread
// is free. One whose input is full isn't reading it, and needs no more.
func (h *host) ping() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopping {
		return
	}
	select {
	case h.out <- writeReq{b: pingLine}:
	default:
	}
}

// called says what c is for, for waitingOn.
func (h *host) called(c *call, what string) {
	h.mu.Lock()
	c.what = what
	h.mu.Unlock()
}

// waitingOn names what h's calls were for, the newest first, for the log:
// one of them is what holds the host.
func (h *host) waitingOn() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := make([]int64, 0, len(h.calls))
	for id := range h.calls {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	const most = 8
	var b strings.Builder
	for i, id := range ids {
		if i == most {
			fmt.Fprintf(&b, " and %d more", len(ids)-most)
			break
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(cutTo(h.calls[id].what, 80, len(h.calls[id].what)))
	}
	if b.Len() == 0 {
		return "nothing any more"
	}
	return b.String()
}

// fedWriter is the child's stdin, counting as a word from the host that it
// takes in a long line: a body of hundreds of megabytes is read on the same
// thread, before the ping behind it.
type fedWriter struct {
	h *host
	n int // of the line being written
}

// fedMost is more of a line than a pipe holds on any system, so once that
// much was written the child is reading it.
const fedMost = 4 * piece

func (f *fedWriter) Write(b []byte) (int, error) {
	n, err := f.h.in.Write(b)
	if f.n += n; f.n > fedMost {
		f.h.heard.Add(1)
	}
	return n, err
}

var _ io.Writer = (*fedWriter)(nil)

// StuckSoonForTest has a host that answers nothing taken as stuck once
// that long has gone by, and puts things back when called.
func StuckSoonForTest(after time.Duration) func() {
	every, was, work, renewing := stuckEvery, stuckAfter, stuckWork, stuckRenewing
	stuckEvery, stuckAfter, stuckWork, stuckRenewing = after/20, after, after*7/10, 0
	return func() { stuckEvery, stuckAfter, stuckWork, stuckRenewing = every, was, work, renewing }
}
