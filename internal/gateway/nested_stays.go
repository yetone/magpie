package gateway

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// piCompacted opens the user message Pi (1.11) puts in place of the
// conversation it compacted, the messages it kept behind it.
const piCompacted = "The conversation history before this point was compacted into the following summary:"

// carryStick is the first words a group with rules keeps the request's
// conversation by: words, the request's own, unless it is the agent's ask
// for a summary in words of its own (Pi's), which is of the conversation
// it sums up. Such a group keeps who answered by the session and its first
// words (firstWords), so that a subagent of the same session has its own;
// a compaction that puts a summary in place of the first message left the
// conversation unknown, and its Stays lost (netfishx on X, #11530). At a
// summary magpie knows, what is kept under the old words goes on under the
// new ones, that of the groups in the group too (nestedStays). scope is the
// group's, id the session its agent names.
func carryStick(scope, words, id string, req *Request, facts bodyFacts, now time.Time) string {
	if convAnswered(scope + "|" + words + "|" + id) {
		return words
	}
	summed := facts.summary || slices.ContainsFunc(req.Messages, func(m Message) bool {
		return m.Role == "user" && slices.ContainsFunc(m.Parts, func(p Part) bool {
			return p.Kind == Text && strings.HasPrefix(strings.TrimSpace(p.Text), piCompacted)
		})
	})
	if !summed && !facts.compact {
		return words
	}
	sticks.Lock()
	was := sessionWords(scope, id, now)
	if was == "" || facts.compact {
		sticks.Unlock()
		return cmp.Or(was, words)
	}
	moved := map[string]stick{}
	for k, st := range sticks.m {
		if at, ok := strings.CutSuffix(k, "|"+was+"|"+id); ok && (at == scope || strings.HasPrefix(at, scope+">")) {
			moved[at] = st
			delete(sticks.m, k)
		}
	}
	for at, st := range moved {
		keepStick(at+"|"+words+"|"+id, st, now)
	}
	sticks.Unlock()
	noteSticks()
	return words
}

// sessionWords are the first words the main conversation of the session id
// is kept by in scope: the latest answered of those at least half as long
// as its longest, as its side questions and subagents are shorter. ""
// for none. Called with sticks held.
func sessionWords(scope, id string, now time.Time) string {
	of := func(k string, st stick) (string, bool) {
		k, ok := strings.CutPrefix(k, scope+"|")
		if ok {
			k, ok = strings.CutSuffix(k, "|"+id)
		}
		return k, ok && !strings.Contains(k, "|") && now.Sub(st.at) <= stickKeep
	}
	longest := 0
	for k, st := range sticks.m {
		if _, ok := of(k, st); ok {
			longest = max(longest, st.cacheRead+st.cacheWrite)
		}
	}
	words, at := "", time.Time{}
	for k, st := range sticks.m {
		if w, ok := of(k, st); ok && 2*(st.cacheRead+st.cacheWrite) >= longest && (words == "" || st.at.After(at)) {
			words, at = w, st.at
		}
	}
	return words
}

// nestedStays keeps a conversation where the groups in the group asked for
// have it: one set to Stays: Session or Strict keeps it with one of its
// own keys, accounts or members, whatever the group asked for says of its
// own. That one decides which member a turn goes to, and a turn that comes
// to such a group goes on where the group had it. Read by the group asked
// for alone, a session its inner group was to keep was routed afresh at
// every turn (netfishx on X, #11530). nil where no group in the group
// keeps any.
type nestedStays struct {
	scope   string // the group asked for's
	words   string // the conversation's first words, "" where no rule is
	outer   string // the stick the group asked for keeps of it
	id      string // its affinityID
	in      http.Header
	from    provider.Protocol
	written []byte // the request as its agent wrote it
	hold    func(key string)

	left   []candidate           // the others of a Strict one's, asked as strictLeft
	strict func(*candidate) bool // whether one is of the Strict group that keeps it, nil for none
}

// strictly reports whether c is asked as one the conversation stays
// strictly on: Stays: Strict keeps it there, that of the group asked for or
// that of the group in it c is of. The members after such a group are
// asked as any others.
func (n *nestedStays) strictly(aff *Affinity, c candidate) bool {
	return aff.Why == "strict" && (n == nil || n.strict == nil || n.strict(&c))
}

// staysPut reports whether g keeps a conversation where it is past its
// turns.
func staysPut(g provider.Group) bool {
	return g.Affinity == provider.AffinitySession || g.Affinity == provider.AffinityStrict
}

// anyStaysPut reports whether a group in the group is one of staysPut's.
func anyStaysPut(ms []provider.Member) bool {
	return slices.ContainsFunc(ms, func(m provider.Member) bool {
		return slices.ContainsFunc(m.Via, staysPut) || anyStaysPut(m.Also)
	})
}

// forget is n as before any group kept the conversation.
func (n *nestedStays) forget() {
	if n != nil {
		n.left, n.strict = nil, nil
	}
}

// key is what sub's own stick is kept by, and its scope: the group asked
// for's, sub's id after it, however far down and by whichever way it is
// reached.
func (n *nestedStays) key(sub provider.Group) (scope, key string) {
	scope = n.scope + ">" + sub.ID
	if n.words != "" {
		scope += "|" + n.words
	}
	return scope, stickKeyOf(scope, n.in, n.id)
}

// isNestedStick reports whether a stick's key is a group in a group's
// (nestedStays.key), its conversation's own beside it.
func isNestedStick(key string) bool {
	scope, _, _ := strings.Cut(key, "|")
	return strings.HasPrefix(scope, provider.GroupPrefix) && strings.Contains(scope, ">")
}

// reached is whether a candidate is a model of the group path leads to
// among ms.
func reached(ms []provider.Member, path []string) func(*candidate) bool {
	return func(c *candidate) bool {
		return slices.ContainsFunc(ms, func(m provider.Member) bool {
			o, ok := m.Homed(path)
			return ok && ofMember(c, o)
		})
	}
}

// keep puts first the one sub has the conversation with, of its own among
// cs, whose first is one of them: with the ones it doesn't have behind it
// for Session, without the others of sub for Strict. One the group asked
// for keeps itself stays where that has it. aff says who keeps it, and
// why, once sub does.
func (n *nestedStays) keep(sub provider.Group, of func(*candidate) bool, cs []candidate, pl planned, aff *Affinity) ([]candidate, planned) {
	if n == nil || !staysPut(sub) || len(pl.order) < len(cs) || aff.Why == "lead" {
		return cs, pl
	}
	scope, key := n.key(sub)
	n.hold(key)
	strict := sub.Affinity == provider.AffinityStrict
	if aff.Kept && !strict {
		return cs, pl
	}
	var in []candidate
	inPl := pl
	inPl.order, inPl.capped = nil, nil
	for i, c := range cs {
		if of(&c) {
			in, inPl.order = append(in, c), append(inPl.order, pl.order[i])
		}
	}
	for _, c := range pl.capped {
		if of(&c) {
			inPl.capped = append(inPl.capped, c)
		}
	}
	if len(in) == 0 {
		return cs, pl
	}
	now := time.Now()
	sticks.Lock()
	st, had := stickOf(key)
	had = had && now.Sub(st.at) <= stickKeep
	if out, ok := stickOf(n.outer); ok && now.Sub(out.at) <= stickKeep && (!had || out.at.After(st.at)) &&
		(someOf(in, out.on) || someOf(inPl.capped, out.on)) {
		// answered before sub was set to keep it
		keepStick(key, out, now)
		had = true
	}
	sticks.Unlock()
	left, capped := pl.left, pl.capped
	if strict {
		if !had {
			_, had, _ = strictStick(scope, n.in, key, n.written) // a fork's
		}
		back, backPl, held := strictKeepAt(scope, key, n.in, n.written, in, inPl)
		if len(held) > 0 {
			return cs, pl
		}
		if len(back) > len(in) {
			// past the usage cap set on it, as strictKeep has it
			left, capped = backPl.left, notAmong(pl.capped, back[:len(back)-len(in)])
			in, inPl = back, backPl
		}
	}
	if !had {
		return cs, pl
	}
	// in turn or not, a session it keeps isn't put with another's
	got, gotPl, a, _ := affineAt(key, scope, sub.Affinity, true, false, false, false, n.in, n.from, n.written, in, inPl)
	if !a.Kept {
		return cs, pl
	}
	if strict {
		n.strict = of
		n.left = append(n.left, notAmong(in, got)...)
	}
	out, order, next := []candidate{got[0]}, []Weighed{gotPl.order[0]}, 1
	for i, c := range cs {
		switch {
		case !of(&c):
			out, order = append(out, c), append(order, pl.order[i])
		case next < len(got):
			out, order = append(out, got[next]), append(order, gotPl.order[next])
			next++
		}
	}
	for i := range order {
		order[i].Turn = false // kept, whoever's turn it was
	}
	pl.order, pl.left, pl.capped = order, left, capped
	a.Turn, a.Within, a.summed, a.compacted = aff.Turn, aff.Within, aff.summed, aff.compacted
	*aff = *a
	return out, pl
}

// unanswered forgets that c answered the conversation, as the group asked
// for does, where a group in the group doesn't keep it strictly.
func (n *nestedStays) unanswered(c *candidate, ms []provider.Member) {
	if n == nil {
		return
	}
	for _, key := range n.keys(c, ms, provider.AffinitySession) {
		unanswered(key, c)
	}
}

// nextOver is cs, routed In turn, with the turn past the group in it that
// keeps the conversation: such a group is one place in the round, as the
// next of its own would only be put back where the conversation is
// (keep). cs and pl are as planned, st who answered the conversation last.
// false leaves the turn where it went.
func nextOver(ms []provider.Member, st stick, cs []candidate, pl planned) ([]candidate, planned, bool) {
	pl.order = slices.Clone(pl.order) // after marks whose turn it is
	at := st.among(cs, func(*candidate) bool { return true })
	if at < 0 || len(pl.order) < len(cs) {
		return nil, planned{}, false
	}
	i := slices.IndexFunc(ms, func(m provider.Member) bool { return ofMember(&cs[at], m) && slices.ContainsFunc(m.Via, staysPut) })
	if i < 0 {
		return nil, planned{}, false
	}
	of := reached(ms, ms[i].Path[:slices.IndexFunc(ms[i].Via, staysPut)+1])
	for d := 1; d < len(cs); d++ {
		j := (at + d) % len(cs)
		if of(&cs[j]) {
			continue
		}
		if next, nextPl := after(cs, pl, (j+len(cs)-1)%len(cs)); next[0].who() == cs[j].who() && next[0].model == cs[j].model {
			return next, nextPl, true
		}
	}
	return nil, planned{}, false
}

// keys are the sticks of the groups in the group, of those whose Stays is
// one of stays, that c is a model of by way of ms.
func (n *nestedStays) keys(c *candidate, ms []provider.Member, stays ...string) []string {
	if n == nil {
		return nil
	}
	var out []string
	var add func(ms []provider.Member)
	add = func(ms []provider.Member) {
		for _, m := range ms {
			for _, g := range m.Via {
				if !slices.Contains(stays, g.Affinity) {
					continue
				}
				if _, key := n.key(g); !slices.Contains(out, key) {
					out = append(out, key)
				}
			}
			add(m.Also)
		}
	}
	for _, m := range ms {
		if ofMember(c, m) {
			add([]provider.Member{m})
		}
	}
	return out
}
