package gateway

import (
	"context"
	"net/http"
	"time"
)

// backAskWait is the longest one request's ask, whether what a refusal had
// rested is back, holds the others back from asking it too: a slow answer,
// or none, never keeps them longer. A var for tests.
var backAskWait = 10 * time.Second

// backAskedSaid is why a request went on past a candidate another request
// asks whether it is back.
const backAskedSaid = "refused lately, and another request is asking whether it is back"

// backAsk is one request asking something whose rest after a refusal is
// over and that hasn't answered since (backNote), kept in
// restingUntil.backAsks by the rest's key.
type backAsk struct {
	at       time.Time     // since when, for backAskWait
	answered bool          // it began to answer: nobody is held back for it, nor by a later ask, till it rests again
	done     chan struct{} // closed once it answered or ended
}

// backAsker is one request's part in it: the ask it holds, and until when
// it waits for another's.
type backAsker struct {
	id  string
	ask *backAsk
	// till is until when it waits for others' asks when it has nothing else
	// left to ask, set as it first waits: backAskWait in all
	till time.Time
	// behind are those it put behind the rest once, by rest key
	behind map[string]bool
	// wake is called as an ask answers or ends, for the requests waiting in
	// a lane to look again (lanes.signal); nil for none
	wake func()
}

// refusal says r followed a refusal that asking again soon isn't known to
// change: out of credit, out of an allowance with no word of when it is
// back, the account restricted or to be verified, the key refused, or the
// model not served. Not a rate limit, an outage or a slow start, nor what
// is back at a time its vendor or its window named: those are taken to be
// back when they say, for everyone.
func (r Rest) refusal() bool {
	if r.there {
		return false
	}
	switch r.By {
	case "resets", "retry-after", "window", "off", "rate-off", "once":
		return false
	}
	switch r.Why {
	case failCredit, failQuota, failRestricted, failVerify:
		return true
	case failOther:
		return r.unserved || r.Status == http.StatusUnauthorized || r.Status == http.StatusForbidden
	}
	return false
}

// backNote is the key of c's rest after a refusal that is over with
// nothing answered since, "" for none: what one request asks at a time. A
// rest's note stays until an answer, or the user, takes it away. The caller
// holds restingUntil.
func backNote(c *candidate, now time.Time) string {
	for _, id := range []string{c.restKey(), c.restID()} {
		if r, ok := restingUntil.note[id]; ok && r.refusal() && !now.Before(restingUntil.m[id]) {
			return id
		}
	}
	return ""
}

// refusalRests says c rests after a refusal (Rest.refusal) now.
func refusalRests(c *candidate) bool {
	r, ok := c.resting()
	return ok && r.refusal()
}

// askLocked is the last ask of id, one ended without an answer aside; not
// one from before its last rest, though it answered. The caller holds
// restingUntil.
func askLocked(id string) *backAsk {
	cur := restingUntil.backAsks[id]
	if cur != nil && cur.answered && cur.at.Before(restingUntil.m[id]) {
		delete(restingUntil.backAsks, id)
		return nil
	}
	return cur
}

// othersLocked is the ask of id that another request has under way, which
// this one leaves it to: not once it began to answer, nor past backAskWait,
// nor when this one has waited as long as it may. The caller holds
// restingUntil.
func (a *backAsker) othersLocked(id string, now time.Time) *backAsk {
	cur := askLocked(id)
	if cur == nil || cur == a.ask || cur.answered || now.Sub(cur.at) >= backAskWait || !a.till.IsZero() && !now.Before(a.till) {
		return nil
	}
	return cur
}

// asked says another request is asking whether c is back.
func (a *backAsker) asked(c *candidate) bool {
	now := time.Now()
	restingUntil.Lock()
	defer restingUntil.Unlock()
	id := backNote(c, now)
	return id != "" && a.othersLocked(id, now) != nil
}

// take holds, for the request about to ask c, the one ask of c after its
// rest for a refusal is over: FarSignalX on X had every request that waited
// go to such a model the second its rest ended, 11 refusals in a second.
// other is the ask of another request it leaves c to, nil when it is free
// to ask c: c has no such rest, the ask is its own now, or it goes along
// with one that began to answer or took too long. An ask it held of
// something else is given back.
func (a *backAsker) take(c *candidate) (other *backAsk) {
	now := time.Now()
	restingUntil.Lock()
	id := backNote(c, now)
	let := a.ask != nil && a.id != id && a.letLocked()
	if id != "" {
		cur := askLocked(id)
		switch other = a.othersLocked(id, now); {
		case other != nil:
			let = a.letLocked() || let
		case cur != nil && cur == a.ask:
			cur.at = now
		case cur != nil && (cur.answered || now.Sub(cur.at) < backAskWait):
			// it goes along with the ask under way
			let = a.letLocked() || let
		default:
			let = a.letLocked() || let
			if restingUntil.backAsks == nil {
				restingUntil.backAsks = map[string]*backAsk{}
			}
			a.id, a.ask = id, &backAsk{at: now, done: make(chan struct{})}
			restingUntil.backAsks[id] = a.ask
		}
	}
	restingUntil.Unlock()
	if let && a.wake != nil {
		a.wake()
	}
	return other
}

// answered notes that what it asks began to answer: the others go to it.
func (a *backAsker) answered() {
	restingUntil.Lock()
	first := a.ask != nil && !a.ask.answered
	if first {
		a.ask.answered = true
		close(a.ask.done)
	}
	restingUntil.Unlock()
	if first && a.wake != nil {
		a.wake()
	}
}

// let gives back the ask it holds, however it went: refused, c rests again;
// failed otherwise, or its agent gone, the next request asks.
func (a *backAsker) let() {
	restingUntil.Lock()
	let := a.letLocked()
	restingUntil.Unlock()
	if let && a.wake != nil {
		a.wake()
	}
}

func (a *backAsker) letLocked() bool {
	if a.ask == nil {
		return false
	}
	if !a.ask.answered {
		close(a.ask.done)
	}
	// one that was answered stays while its rest's note does: a side
	// request's answer leaves a chat's note
	if _, noted := restingUntil.note[a.id]; (!a.ask.answered || !noted) && restingUntil.backAsks[a.id] == a.ask {
		delete(restingUntil.backAsks, a.id)
	}
	a.id, a.ask = "", nil
	return true
}

// goOn is cands with the one at i behind those after it, once a request
// for each, when another request is asking whether it is back.
func (a *backAsker) goOn(cands []candidate, i int) ([]candidate, bool) {
	c := cands[i]
	if i >= len(cands)-1 || a.behind[c.restID()] {
		return cands, false
	}
	if a.behind == nil {
		a.behind = map[string]bool{}
	}
	a.behind[c.restID()] = true
	cs := append([]candidate{}, cands[:i]...)
	return append(append(cs, cands[i+1:]...), c), true
}

// wait waits for another's ask, with nothing else left to ask: until it
// answered or ended, or backAskWait since the request first waited. err is
// ctx's when its agent went away.
func (a *backAsker) wait(ctx context.Context, other *backAsk) error {
	now := time.Now()
	if a.till.IsZero() {
		a.till = now.Add(backAskWait)
	}
	restingUntil.Lock()
	until := other.at.Add(backAskWait)
	restingUntil.Unlock()
	if a.till.Before(until) {
		until = a.till
	}
	t := time.NewTimer(max(until.Sub(now), time.Millisecond))
	defer t.Stop()
	select {
	case <-other.done:
	case <-t.C:
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}
