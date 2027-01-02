package gateway

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A member kept for its group's rules (provider.Group.RuleOnly) is out of
// the group for a request no rule sends it: not first, not a failover, not
// where the conversation was (Yink88564391 on X, #2101: with GPT's accounts
// out, everything went to the DeepSeek beside it, there for the mechanical
// work alone). A group's rules are looked at before it is planned, those of
// a group in it once a request goes there (nestedRules), so what a request
// may go to is settled in as many steps.

// ruleSends are the members the rules that matched a request name, by the
// way from the group asked for (g) down to each group whose rules were
// looked at: "" for g itself. nil where no group keeps a member.
type ruleSends struct {
	g    provider.Group
	uses map[string][]string
	// done: no more rules are looked at, so a group in g whose weren't
	// sends its kept members nothing
	done bool
}

// newRuleSends is what g's rules, matched as hit, send its members. read is
// false for a request that couldn't be read, no group's rules looked at.
func newRuleSends(g provider.Group, hit *RuleHit, read bool) *ruleSends {
	s := &ruleSends{g: g, uses: map[string][]string{}, done: !read}
	s.decided(nil, hit)
	return s
}

// decided keeps what the rules of the group at way, matched as hit, name:
// the first's members and those of the rules after it, which the request
// fails over to (#112).
func (s *ruleSends) decided(way []string, hit *RuleHit) {
	if s == nil {
		return
	}
	var uses []string
	if hit != nil {
		uses = append(hit.uses(), hit.Then...)
	}
	s.uses[strings.Join(way, ">")] = uses
}

// of is s as provider.RuleOnlyOut asks it.
func (s *ruleSends) of(way []string) ([]string, bool) {
	uses, ok := s.uses[strings.Join(way, ">")]
	return uses, ok || s.done
}

// left are ms without the models kept for rules that didn't send them the
// request, as far as s knows, those left out, and which candidates are
// theirs alone.
func (s *ruleSends) left(ms []provider.Member) ([]provider.Member, []provider.RuleOnly, func(*candidate) bool) {
	if s == nil {
		return ms, nil, func(*candidate) bool { return false }
	}
	stay, out := provider.RuleOnlyOut(s.g, ms, s.of)
	return stay, out, func(c *candidate) bool {
		is := func(m provider.Member) bool { return ofPinned(c, m) }
		return len(out) > 0 && slices.ContainsFunc(ms, is) && !slices.ContainsFunc(stay, is)
	}
}

// out is whether m is left out, as far as s knows; with last, once no more
// rules are looked at.
func (s *ruleSends) out(m provider.Member, last bool) bool {
	if s == nil {
		return false
	}
	_, out := provider.RuleOnlyOut(s.g, []provider.Member{m}, (&ruleSends{g: s.g, uses: s.uses, done: s.done || last}).of)
	return len(out) > 0
}

// ofPinned is ofMember, telling the members of one model apart that are
// each on an account of their own (Member.Account).
func ofPinned(c *candidate, m provider.Member) bool {
	return ofMember(c, m) && onAccountOf(m, c.p.AccountID())
}

// leftBehind is whether the conversation kept under key is on a model of
// whole that its rules leave out of ms: it moves on, its account not gone.
func leftBehind(key string, whole, ms []provider.Member) bool {
	if len(whole) == len(ms) {
		return false
	}
	sticks.Lock()
	st, had := stickOf(key)
	sticks.Unlock()
	on := func(m provider.Member) bool {
		id := m.Provider.ID
		if st.model != m.Model {
			return false
		}
		who := cmp.Or(st.who, st.rest)
		return who == id || slices.ContainsFunc(m.Provider.AccountIDs(), func(a provider.AccountRef) bool {
			at := id + "@" + strings.ToLower(a.User)
			if a.Key {
				at = id + "#" + a.ID
			}
			return who == at && onAccountOf(m, a.ID)
		})
	}
	return had && slices.ContainsFunc(whole, on) && !slices.ContainsFunc(ms, on)
}

// nestedLook is what the rules of the groups in a group say of a request,
// each looked at once.
type nestedLook struct {
	at     string   // the key the group's own rules are kept by
	req    *Request // nil where no group has any rules
	from   provider.Protocol
	agent  string
	ask    classifier
	picked string // the effort the group's own rules picked
	seen   bool   // the group saw the turn begin
	sends  *ruleSends
	hits   map[string]*RuleHit // by the way down
}

// key is what the rules of the group lead is reached through at depth are
// kept by for the turn.
func (l *nestedLook) key(lead provider.Member, depth int) string {
	at := l.at
	for _, sub := range lead.Via[:depth+1] {
		at += ">" + sub.ID
	}
	return at
}

// decide looks at the rules of the group lead is reached through at depth,
// among ms, all the group asked for has: those of the groups before it on
// the way were looked at.
func (l *nestedLook) decide(ms []provider.Member, lead provider.Member, depth int) *RuleHit {
	way := lead.Path[:depth+1]
	if h, ok := l.hits[strings.Join(way, ">")]; ok {
		return h
	}
	// the outermost pick stands (#4358): a group in the group asked
	// once one above it has picked only pays for an answer the turn
	// would throw away
	picked, seen := l.picked, l.seen
	for d, sub := range lead.Via[:depth] {
		if !sub.Ruled() {
			continue
		}
		h := l.hits[strings.Join(way[:d+1], ">")]
		seen = h != nil && !h.Waits // what moves the turn further down saw it begin
		if h != nil {
			picked = cmp.Or(picked, h.Pick)
		}
	}
	h := ruleIn(l.key(lead, depth), lead.Via[depth], below(ms, lead, depth), l.req, l.agent, l.ask, picked, seen)
	if l.hits == nil {
		l.hits = map[string]*RuleHit{}
	}
	l.hits[strings.Join(way, ">")] = h
	l.sends.decided(way, h)
	return h
}

// below are the models of the group lead is reached through at depth, as
// that group has them.
func below(ms []provider.Member, lead provider.Member, depth int) []provider.Member {
	var out []provider.Member
	for _, m := range ms {
		if len(m.Path) > depth+1 && m.Path[depth] == lead.Path[depth] {
			out = append(out, m.Below(depth+1))
		}
	}
	return out
}

// whereItIs looks at the rules of the groups in the group down to the model
// the conversation is on, before that one is put first (affineAt), when one
// of them keeps it for its rules: a turn they don't send it leaves it, and
// is routed as if it were not there. hit is what the group's own rules say.
func (l *nestedLook) whereItIs(scope, key, mode string, r *http.Request, written []byte, hit *RuleHit, ms []provider.Member, cands []candidate, pl planned) ([]candidate, planned) {
	if l.sends == nil || l.req == nil {
		return cands, pl
	}
	var st stick
	var had bool
	if mode == provider.AffinityStrict {
		st, had, _ = strictStick(scope, r.Header, key, written)
	} else {
		sticks.Lock()
		st, had = stickOf(key)
		sticks.Unlock()
	}
	if !had || time.Since(st.at) > stickKeep {
		return cands, pl
	}
	i := st.among(cands, func(*candidate) bool { return true })
	if i < 0 {
		return cands, pl
	}
	on := func(m provider.Member) bool { return ofPinned(&cands[i], m) }
	if hit != nil && hit.Use != "" {
		if mode != provider.AffinityStrict && !slices.ContainsFunc(ruleMembers(hit, ms), on) {
			return cands, pl // the rule moves it
		}
		if led := ruleLed(hit, ms, cands[i:i+1]); strings.HasPrefix(led, provider.GroupPrefix) {
			ms = homed(ms, []string{led})
		}
	}
	at := slices.IndexFunc(ms, on)
	if at < 0 || !l.sends.out(ms[at], true) {
		return cands, pl
	}
	lead := ms[at]
	for depth, sub := range lead.Via {
		if sub.Ruled() && !l.sends.out(lead, false) {
			l.decide(ms, lead, depth)
		}
	}
	_, _, out := l.sends.left(ms)
	return candsWithout(cands, pl, out)
}

// ruleOnlyRecord is the call's record of a request with nobody left to take
// it but models kept for rules that didn't send it to them.
func ruleOnlyRecord(kept []provider.RuleOnly) string {
	return "only by rule: " + strings.Join(ruleOnlyNames(kept), ", ")
}

// ruleOnlyError is the answer to such a request for asked. It is sent as a
// 400, which agents don't ask again by themselves: the same request would be
// turned away until the user changes the group, or a model of it is back.
func ruleOnlyError(asked string, kept []provider.RuleOnly) string {
	return "no model of " + asked + " can take this request" + ruleOnlyNote(kept)
}

// ruleOnlyNote is what an error for a request nobody could take adds about
// the models left out as they are kept for the group's rules, and what to
// change; "" for none.
func ruleOnlyNote(kept []provider.RuleOnly) string {
	names := ruleOnlyNames(kept)
	switch len(names) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf(". No rule sent it to %s, which takes only what a rule sends it: add a rule that matches, or let the model take any request (Magpie's Routing page)", names[0])
	}
	return fmt.Sprintf(". No rule sent it to %s, which take only what a rule sends them: add a rule that matches, or let a model take any request (Magpie's Routing page)", strings.Join(names, ", "))
}

// ruleOnlySkips are the words of the call's record (Call.Fallback) for the
// models left out so.
func ruleOnlySkips(kept []provider.RuleOnly) []string {
	var out []string
	for _, name := range ruleOnlyNames(kept) {
		out = append(out, name+": only by rule")
	}
	return out
}

// ruleOnlyNames are the models kept, each once, with the group in the group
// that keeps it.
func ruleOnlyNames(kept []provider.RuleOnly) []string {
	var out []string
	for _, k := range kept {
		name := k.Member
		if k.Group != "" {
			name += " (in " + k.Group + ")"
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}
