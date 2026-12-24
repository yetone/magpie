package gateway

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"time"
)

// What magpie remembers of each conversation is bounded here: who answered
// it last (sticks.m), the history a fork finds it by (sticks.forks), what
// it was refused for (refusedSeals, overflowLearned), what a group's rules
// decided for its turn (turnRules.m) and that its agent compacted it
// (turnRules.compacted). Each map has one function that puts an entry in
// it, and that function trims it (trimMap), so none of the ways to it is
// past the bound; TestConversationMapsHaveOneWriter holds the source to
// it. Without one, a gateway many short conversations go through kept each
// of them for 30 days, and past 4,096 looked through all of them on every
// request (DokiDoki1103, #10395).

// mapBound is when one of these maps is trimmed next. It is kept beside
// the map, under the map's lock.
type mapBound struct {
	// mark is the size past which the map is trimmed; 0 is sticksMost. A
	// trim that leaves more than sticksKept, all of them turns under way,
	// puts it at twice what it left: at sticksMost still, each request
	// after it would look through the whole map again and find nothing
	// to let go
	mark int
	// looked is how many entries the trims looked at, for the tests: a
	// request's share of it is the same however many conversations there
	// are
	looked int
}

// trimMap drops from m, once it is past b's mark, what nothing used within
// stickKeep, and then what was used longest ago (lastUsed) until
// sticksKept are left. An entry held says is of a turn under way stays,
// whenever it was used last: without it the turn's next request would go
// to another account or member, and write the conversation's cache again
// there. An entry with no time is of nothing any more (keepFork's). Called
// with the map's lock held.
func trimMap[V any](b *mapBound, m map[string]V, now time.Time, lastUsed func(V) time.Time, held func(string, V) bool) {
	if len(m) <= sticksMost {
		b.mark = 0
		return
	}
	if len(m) <= b.mark {
		return
	}
	b.looked += len(m)
	ks := make([]keptStick, 0, len(m))
	for k, v := range m {
		t := lastUsed(v)
		if (t.IsZero() || now.Sub(t) > stickKeep) && !held(k, v) {
			delete(m, k)
			continue
		}
		ks = append(ks, keptStick{k, stickOrder(t)})
	}
	if len(m) > sticksKept {
		slices.SortFunc(ks, func(a, b keptStick) int {
			return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(b.key, a.key))
		})
		for _, k := range ks {
			if len(m) <= sticksKept {
				break
			}
			if !held(k.key, m[k.key]) {
				delete(m, k.key)
			}
		}
	}
	b.mark = 2 * len(m)
}

// turnsHeld is the conversations with a turn under way, by the keys the
// maps know them by (stickKey, and ruleKey for a group's rules), so a trim
// leaves them (turnHeld). A turn is many requests, one a tool round, and
// between two of them nothing of it is being answered.
var turnsHeld = struct {
	sync.Mutex
	m    map[string]askingTurn
	mark int // the size past which the turns over are dropped, as mapBound's
}{m: map[string]askingTurn{}}

// askingTurn is a conversation's turn under way.
type askingTurn struct {
	asking int       // its requests being answered now
	until  time.Time // when it counts as over, unless asked again
}

// turnHold is the conversations one request holds in turnsHeld while it is
// answered.
type turnHold struct {
	keys []string
	// ended: the reply said the turn is over (turnEnded). Without it, a
	// request that failed or whose reply asked for tools, the turn is
	// under way for heldFor more: the agent runs its tools, or tries again
	ended bool
	// lead is the conversation among keys that a subagent's request holds
	// for its lead: the lead waits for its subagents and goes on once they
	// have answered, so their end isn't its own
	lead string
}

// hold holds the conversation key names. It is called before what the maps
// have of it is read, so a trim by another request can't come between that
// and its answer.
func (h *turnHold) hold(key string) {
	if key == "" || slices.Contains(h.keys, key) {
		return
	}
	h.keys = append(h.keys, key)
	turnsHeld.Lock()
	defer turnsHeld.Unlock()
	t := turnsHeld.m[key]
	t.asking++
	turnsHeld.m[key] = t
}

// letGo ends the request's hold. What another request, or an earlier one
// of the turn, holds is left: Claude Code's title and its side questions
// go under the session's key too, and end while its turn goes on.
func (h *turnHold) letGo() {
	if len(h.keys) == 0 {
		return
	}
	now := time.Now()
	turnsHeld.Lock()
	defer turnsHeld.Unlock()
	for _, key := range h.keys {
		t := turnsHeld.m[key]
		t.asking--
		if !h.ended || key == h.lead {
			t.until = now.Add(heldFor)
		}
		if t.asking <= 0 && !now.Before(t.until) {
			delete(turnsHeld.m, key)
			continue
		}
		turnsHeld.m[key] = t
	}
	h.keys = nil
	if len(turnsHeld.m) <= max(sticksMost, turnsHeld.mark) {
		return
	}
	for k, t := range turnsHeld.m {
		if t.asking <= 0 && !now.Before(t.until) {
			delete(turnsHeld.m, k)
		}
	}
	turnsHeld.mark = 2 * len(turnsHeld.m)
}

// turnHeld is whether the conversation key names has a turn under way.
func turnHeld(key string) bool {
	if key == "" {
		return false
	}
	turnsHeld.Lock()
	defer turnsHeld.Unlock()
	t, ok := turnsHeld.m[key]
	return ok && (t.asking > 0 || time.Now().Before(t.until))
}

// turnEnded is whether a reply that stopped for stop (upstreamStop) ended
// its turn: the agent has nothing to do for the model before the user
// speaks again. Only Anthropic's and Chat's words say so. A Responses
// reply is "completed" whether it asked for tools or not, and Gemini's
// says STOP for both: such a turn counts as under way for heldFor.
func turnEnded(stop string) bool {
	switch stop {
	case "end_turn", "stop_sequence", "stop":
		return true
	}
	return false
}

// keepStick remembers st as who answered the conversation key names last.
// Called with sticks held, as is trimSticks.
func keepStick(key string, st stick, now time.Time) {
	sticks.m[key] = st
	trimSticks(now)
}

func trimSticks(now time.Time) {
	trimMap(&sticks.bound, sticks.m, now, func(st stick) time.Time { return st.at }, func(k string, _ stick) bool {
		// the accounts' turns at Skydive are one an account, not a
		// conversation each, and are what puts them in line (skydiveTook)
		return strings.HasPrefix(k, skydiveTurnScope) || turnHeld(k)
	})
}

// keepFork remembers key as the conversation the history at names was sent
// under last (sticks.forks). It is as old as that conversation, and gone
// with it. Called with sticks held.
func keepFork(at, key string, now time.Time) {
	sticks.forks[at] = key
	trimMap(&sticks.forksBound, sticks.forks, now, func(k string) time.Time { return sticks.m[k].at }, func(_, k string) bool { return turnHeld(k) })
}

// keepRefused remembers r, what key|who refused, used now. Called with
// refusedSeals held.
func keepRefused(k string, r sealsRefused, now time.Time) {
	r.used = now
	refusedSeals.m[k] = r
	trimMap(&refusedSeals.bound, refusedSeals.m, now, sealsRefused.lastUsed, func(_ string, r sealsRefused) bool { return turnHeld(r.conv) })
}

// lastUsed is when a request of the conversation last went by it: it is
// known since at, and read again on each request there.
func (r sealsRefused) lastUsed() time.Time {
	if r.used.After(r.at) {
		return r.used
	}
	return r.at
}

// keepOverflow remembers what the models of a conversation refused as too
// long, used now. Called with overflowLearned held.
func keepOverflow(key string, m map[string]refusedLong, now time.Time) {
	for model, r := range m {
		r.used = now
		m[model] = r
	}
	overflowLearned.m[key] = m
	trimMap(&overflowLearned.bound, overflowLearned.m, now, func(m map[string]refusedLong) time.Time {
		var last time.Time
		for _, r := range m {
			for _, t := range []time.Time{r.at, r.used} {
				if t.After(last) {
					last = t
				}
			}
		}
		return last
	}, func(k string, _ map[string]refusedLong) bool { return turnHeld(k) })
}

// keepRule remembers tr as what a group's rules decided for the
// conversation key names. Called with turnRules held, as is trimRules.
func keepRule(key string, tr turnRule, now time.Time) {
	turnRules.m[key] = tr
	trimRules(now)
}

func trimRules(now time.Time) {
	trimMap(&turnRules.bound, turnRules.m, now, turnRule.lastUsed, func(k string, _ turnRule) bool { return turnHeld(ruleTurn(k)) })
}

// lastUsed is when the conversation last asked or was answered.
func (tr turnRule) lastUsed() time.Time {
	if tr.answered.After(tr.at) {
		return tr.answered
	}
	return tr.at
}

// ruleTurn is the rule key a request holds (turnHold) of the conversation
// key is of: a group in the group keeps what it decided under that key
// with its own way down after it (nestedRules' ">id").
func ruleTurn(key string) string {
	i := strings.LastIndexByte(key, '|') + 1
	if j := strings.IndexByte(key[i:], '>'); j >= 0 {
		return key[:i+j]
	}
	return key
}

// keepCompaction remembers that conv's agent compacted it in the turn
// decided under c.from, which goes on after it. Called with turnRules
// held.
func keepCompaction(conv string, c compaction, now time.Time) {
	turnRules.compacted[conv] = c
	trimMap(&turnRules.compactedBound, turnRules.compacted, now, func(c compaction) time.Time { return c.at }, func(_ string, c compaction) bool { return turnHeld(ruleTurn(c.from)) })
}
