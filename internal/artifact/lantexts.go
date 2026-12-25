package artifact

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"sync"
	"time"
)

// What a guest is answered with is mostly a text made ready in memory: a
// page with its libraries' addresses changed, a script compiled, the
// comments as a guest reads them. lanTexts makes one for everyone who asks
// for it meanwhile and lets go of it as the last of them has it, and has
// the next wait while too much is made or held, of everyone's or of one
// computer's.

const (
	// lanMaking is how many are made at once
	lanMaking = 2
	// lanHeld is what is held at once for answers under way, and
	// lanHeldEach what one computer asked for of it
	lanHeld     = 4 * MaxPage
	lanHeldEach = 2 * MaxPage
	// lanLibsMost is how many libraries a version is looked up to use
	lanLibsMost = 1024
)

// lanTurn is how long a request waits for a text, and how long a script may
// take to compile.
var lanTurn = 20 * time.Second

var (
	// errLANBusy is a request that got no turn
	errLANBusy = errors.New("too much is asked for at once")
	// errLANTooLarge is a text that would be over MaxPage as a guest gets
	// it
	errLANTooLarge = errors.New("this file is too large to be shared")
	errLANScript   = errors.New("this script can't be compiled")
	errLANNone     = errors.New("there is no such file")
)

// lanMade is a text as it was made: ct is its type when that isn't its
// name's, and libs, of a version, the libraries it uses.
type lanMade struct {
	b    []byte
	ct   string
	libs map[string]bool
}

type lanText struct {
	lanMade
	err  error
	made chan struct{} // closed once the above are set
	// under lanTexts.mu: who is to be answered with it, what is counted
	// for it, and the computer that asked first
	readers int
	size    int64
	from    netip.Addr
}

type lanTexts struct {
	mu     sync.Mutex
	at     map[string]*lanText
	making int
	held   int64
	each   map[netip.Addr]int64
	room   chan struct{} // closed when another may be made
}

var lanAnswers lanTexts

// get is the text at, made by mk unless it is there already. done lets go
// of it, and is called once the answer is written.
func (s *lanTexts) get(ctx context.Context, at string, from netip.Addr, mk func(context.Context) (lanMade, error)) (m lanMade, done func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, lanTurn)
	defer cancel()
	t, first := s.turn(ctx, at, from)
	if t == nil {
		return m, nil, errLANBusy
	}
	leave := sync.OnceFunc(func() { s.leave(at, t) })
	defer func() {
		if done == nil {
			leave()
		}
	}()
	if first {
		s.make(ctx, t, mk)
	}
	select {
	case <-t.made:
	case <-ctx.Done():
		select {
		case <-t.made: // as the time ran out
		default:
			return m, nil, errLANBusy
		}
	}
	if t.err != nil {
		return m, nil, t.err
	}
	return t.lanMade, leave, nil
}

// turn is the text at with one reader more; first is whether the caller is
// to make it. It is nil when there was no room for another until ctx ended.
func (s *lanTexts) turn(ctx context.Context, at string, from netip.Addr) (t *lanText, first bool) {
	for {
		s.mu.Lock()
		if t = s.at[at]; t == nil && s.making < lanMaking && s.held+MaxPage <= lanHeld && s.each[from]+MaxPage <= lanHeldEach {
			if s.at == nil {
				s.at, s.each = map[string]*lanText{}, map[netip.Addr]int64{}
			}
			t, first = &lanText{made: make(chan struct{}), from: from}, true
			s.at[at] = t
			s.making++
			s.hold(t, MaxPage) // the most it can be, until it is made
		}
		if t != nil {
			t.readers++
			s.mu.Unlock()
			return t, first
		}
		if s.room == nil {
			s.room = make(chan struct{})
		}
		room := s.room
		s.mu.Unlock()
		select {
		case <-room:
		case <-ctx.Done():
			return nil, false
		}
	}
}

// make makes t, for the others that wait for it too: it goes on when the
// one who asked first is gone.
func (s *lanTexts) make(ctx context.Context, t *lanText, mk func(context.Context) (lanMade, error)) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lanTurn)
	defer cancel()
	var m lanMade
	err := errLANBusy // stays when mk panics
	defer func() {
		s.mu.Lock()
		t.lanMade, t.err = m, err
		s.making--
		s.hold(t, int64(len(m.b)))
		s.mu.Unlock()
		close(t.made)
	}()
	m, err = mk(ctx)
}

func (s *lanTexts) leave(at string, t *lanText) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.readers--; t.readers == 0 {
		delete(s.at, at)
		s.hold(t, 0)
	}
}

// hold counts n bytes for t; mu is held.
func (s *lanTexts) hold(t *lanText, n int64) {
	s.held += n - t.size
	s.each[t.from] += n - t.size
	t.size = n
	maps.DeleteFunc(s.each, func(_ netip.Addr, n int64) bool { return n == 0 })
	if s.room != nil {
		close(s.room)
		s.room = nil
	}
}
