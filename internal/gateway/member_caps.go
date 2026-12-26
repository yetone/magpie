package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A routing group's member can be held to some requests at once
// (provider.Group.Caps, sloceanxc on X): a cap of the group's on that
// member, whichever key or account serves it. Each is a lane of its own
// in the gateway's lanes, beside the keys' and accounts' (concurrency.go),
// keyed by the group and the member as the group spells it, so every
// request through the group to it counts, whichever group it was asked
// for through. A request takes a slot of each member lane it is under, the
// group asked for's first, then its key's or account's: one full is
// passed over (laneMate, ready) for the next candidate in the group's
// order with room, and, all full, it waits in the full one's queue,
// bounded by its provider's QueueLimit, QueueWait and NoQueue as a full
// account's is, moved the moment another has room (waitMate).

// memberCap is a group's cap on one of its members: its lane, and how
// many it lets be out at once.
type memberCap struct {
	key   string
	limit int
}

// memberLane is the lane of group gid's cap on member id: named under
// GroupPrefix, which no key or account is, so Lanes leaves it out.
func memberLane(gid, id string) string { return provider.GroupPrefix + gid + " " + id }

// memberCaps are the caps of the groups m is reached through on the
// members it is reached by: root's (the group asked for) on m.Path[0],
// then each group in it, m.Via[d], on m.Path[d+1].
func memberCaps(root provider.Group, m provider.Member) []memberCap {
	var out []memberCap
	add := func(g provider.Group, id string) {
		if n := g.MemberCap(id); n > 0 {
			out = append(out, memberCap{key: memberLane(g.ID, id), limit: n})
		}
	}
	for d, id := range m.Path {
		switch {
		case d == 0:
			add(root, id)
		case d-1 < len(m.Via):
			add(m.Via[d-1], id)
		}
	}
	return out
}

// laneSeat is c's lanes as one: its key's or account's, and its members'
// caps. Two candidates in one seat stand or fall together for a slot:
// those of one account in two members capped apart don't.
func (c *candidate) laneSeat() string {
	if len(c.caps) == 0 {
		return c.who()
	}
	var b strings.Builder
	b.WriteString(c.who())
	for _, mc := range c.caps {
		b.WriteString("\x00")
		b.WriteString(mc.key)
	}
	return b.String()
}

// capsFree says whether each of c's member lanes has a slot free now
// and nobody waiting for it.
func (s *Server) capsFree(c *candidate) bool {
	for _, mc := range c.caps {
		if !s.lanes.free(mc.key, mc.limit) {
			return false
		}
	}
	return true
}

// errMemberFull is a request turned away by a member's cap's queue: full,
// or waited out (errQueueFull, errQueueWait, which it wraps).
type errMemberFull struct {
	limit int
	err   error
}

func (e *errMemberFull) Error() string { return e.err.Error() }
func (e *errMemberFull) Unwrap() error { return e.err }

// takeCaps takes a slot of each of c's member lanes in turn, waiting as
// lanes.take does, all for at most wait between them: the release gives
// them all back. With an error none is held; a queue full or waited out
// is an errMemberFull.
func (s *Server) takeCaps(ctx context.Context, c candidate, queue int, wait time.Duration, move func() (bool, time.Time)) (release func(), waited time.Duration, err error) {
	var rels []func()
	release = func() {
		for i := len(rels) - 1; i >= 0; i-- {
			rels[i]()
		}
	}
	for _, mc := range c.caps {
		left := wait
		if wait > 0 {
			left = max(wait-waited, time.Millisecond)
		}
		rel, w, err := s.lanes.take(ctx, mc.key, mc.limit, queue, left, move)
		waited += w
		if err != nil {
			release()
			if errors.Is(err, errQueueFull) || errors.Is(err, errQueueWait) {
				err = &errMemberFull{limit: mc.limit, err: err}
			}
			return nil, waited, err
		}
		rels = append(rels, rel)
	}
	return release, waited, nil
}

// tryTakeSeat takes a slot of each of m's member lanes and of its key's
// or account's if each is free now and nobody waits for it; false takes
// none.
func (s *Server) tryTakeSeat(m candidate) (release func(), ok bool) {
	var rels []func()
	release = func() {
		for i := len(rels) - 1; i >= 0; i-- {
			rels[i]()
		}
	}
	for _, mc := range m.caps {
		rel, ok := s.lanes.tryTake(mc.key, mc.limit)
		if !ok {
			release()
			return nil, false
		}
		rels = append(rels, rel)
	}
	rel, ok := s.lanes.tryTake(m.who(), m.p.LaneLimit())
	if !ok {
		release()
		return nil, false
	}
	rels = append(rels, rel)
	return release, true
}

// memberFullMessage tells the agent why its request was turned away by
// a member's cap's queue: full, or waited out.
func memberFullMessage(c *candidate, e *errMemberFull, queued int64) string {
	if errors.Is(e.err, errQueueFull) && c.p.NoQueue {
		return fmt.Sprintf("%s: its routing group lets it have %d at once, all in use, and its provider is set to queue none; try again shortly", c.label(), e.limit)
	}
	if errors.Is(e.err, errQueueFull) {
		return fmt.Sprintf("%s: its routing group lets it have %d at once, all in use, and its queue is full (%d waiting); try again shortly", c.label(), e.limit, c.p.QueueLimit)
	}
	return fmt.Sprintf("%s: its routing group lets it have %d at once, and this one waited %.1fs for a free slot, as long as it may (%ds); try again shortly", c.label(), e.limit, float64(queued)/1000, c.p.QueueWait)
}

// capsWaiting is how many requests wait for a slot of a member's cap.
func (s *Server) capsWaiting() int {
	s.lanes.mu.Lock()
	defer s.lanes.mu.Unlock()
	n := 0
	for who, ln := range s.lanes.m {
		if strings.HasPrefix(who, provider.GroupPrefix) {
			n += len(ln.queue)
		}
	}
	return n
}
