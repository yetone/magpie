package sessions

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"testing"
)

// oldMsgCalls is msgCalls as it was, one map of both: the new one must
// answer every sequence of calls as it did.
type oldMsgCalls map[string]struct {
	first string
	more  []string
}

func (s oldMsgCalls) has(c *Call) bool {
	reqs, ok := s[c.Msg]
	only := len(reqs.more) == 0
	holds := func(id string) bool { return reqs.first == id || slices.Contains(reqs.more, id) }
	switch {
	case !ok:
		return false
	case c.RequestID == "":
		return only || holds("")
	}
	return holds(c.RequestID) || only && reqs.first == ""
}

func (s oldMsgCalls) seen(c *Call) bool {
	if !s.has(c) {
		reqs, ok := s[c.Msg]
		if ok {
			reqs.more = append(reqs.more, c.RequestID)
		} else {
			reqs.first = c.RequestID
		}
		s[c.Msg] = reqs
		return false
	}
	if reqs := s[c.Msg]; c.RequestID != "" && len(reqs.more) == 0 && reqs.first == "" {
		reqs.first = c.RequestID
		s[c.Msg] = reqs
	}
	return true
}

func TestMsgCallsAnswersAsBefore(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for round := range 2000 {
		old, now := oldMsgCalls{}, newMsgCalls()
		for i := range 40 {
			c := Call{Msg: fmt.Sprint("m", r.IntN(4))}
			if id := r.IntN(4); id > 0 {
				c.RequestID = fmt.Sprint("r", id)
			}
			if r.IntN(3) == 0 {
				if o, n := old.has(&c), now.has(&c); o != n {
					t.Fatalf("round %d call %d %+v: has %v, was %v", round, i, c, n, o)
				}
				continue
			}
			if o, n := old.seen(&c), now.seen(&c); o != n {
				t.Fatalf("round %d call %d %+v: seen %v, was %v", round, i, c, n, o)
			}
		}
	}
}

// A Month page's first read keeps a message id for every call of the
// month; a slot holding both a first id and a slice was 56 bytes, ~76MB
// of the read's peak on a test Mac's history.
func TestMsgCallsSmallPerMessage(t *testing.T) {
	if raceOn {
		t.Skip("the race detector's allocations")
	}
	const n = 200_000
	calls := make([]Call, n)
	for i := range calls {
		calls[i] = Call{Msg: fmt.Sprintf("msg_%024d", i), RequestID: fmt.Sprintf("req_%024d", i)}
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	s := newMsgCalls()
	for i := range calls {
		s.seen(&calls[i])
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(s)
	runtime.KeepAlive(calls)
	per := (after.HeapAlloc - before.HeapAlloc) / n
	t.Logf("%d bytes kept a message", per)
	if per > 56 {
		t.Fatalf("seen kept %d bytes a message, want at most 56", per)
	}
}
