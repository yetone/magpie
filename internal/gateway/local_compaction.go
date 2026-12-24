package gateway

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// chatGPT is whether c is one of the user's own ChatGPT accounts.
func (c candidate) chatGPT() bool { return c.p.Account != nil && c.p.Account.Agent == "codex" }

// stayCompacted keeps a conversation that goes on from a plain summary (a
// compaction its agent made itself, or magpie made for Codex:
// compactedLeads) on the ChatGPT account it is on, where affineAt would
// let routing take it to another of them. Such a turn has next to nothing
// cached, so Stays: Auto let it go as "no-cache" or "cold" more than any
// other. The operator of a pool of some hundreds of accounts reported that
// an account whose conversation was compacted this way and then went on,
// within the hour, on another had both answer worse some hours later: 199
// of 245 times, against 8 of 3,679 for a conversation only moved and none
// of 914 for one only compacted. Those are their figures, not magpie's;
// what staying costs is a turn that routing would have put elsewhere.
//
// Only which of the ChatGPT accounts goes first changes: another vendor's
// member ahead of them stays ahead. It holds under Stays: Auto, whatever
// the routing, and Session; Strict keeps a conversation by itself, and Off
// and Within a turn are the user's own. An account that can't take the
// turn (resting, signed out, at its cap or a turn short of it, in reserve,
// on credits set to be spent last) doesn't hold it, and one that refuses
// it fails over as any does: the conversation then stays on the one that
// took it.
//
// A conversation nobody has answered under this model yet may carry the
// summary of one that was: the same session under another model, or a
// subagent or fork of it (kin, their thread ids). It goes where that one
// is.
func stayCompacted(scope, key string, kin []string, a *Affinity, cs []candidate, pl planned) ([]candidate, planned) {
	if len(cs) < 2 || len(pl.order) < len(cs) {
		return cs, pl
	}
	switch a.Mode {
	case provider.AffinityOff, provider.AffinityTurn:
		return cs, pl
	}
	switch a.Why {
	case "strict", "gone", "resting", "reserve", "credits":
		return cs, pl
	}
	lead := slices.IndexFunc(cs, candidate.chatGPT)
	if lead < 0 {
		return cs, pl
	}
	st, own := compactedOn(scope, key, kin, a, cs)
	if st.who == "" {
		return cs, pl
	}
	at := -1
	for _, same := range []func(candidate) bool{
		func(c candidate) bool { return c.model == cs[lead].model && c.effort == cs[lead].effort },
		func(c candidate) bool { return c.model == st.model },
		func(candidate) bool { return true },
	} {
		if at < 0 {
			at = slices.IndexFunc(cs, func(c candidate) bool { return c.chatGPT() && c.who() == st.who && same(c) })
		}
	}
	if at < 0 || pl.order[at].Rest != nil || pl.order[at].Reserve > 0 || lastBehind(pl.order, at) {
		return cs, pl
	}
	if at != lead {
		weightedKept(cs[lead], cs[at])
		c, w := cs[at], pl.order[at]
		cs = slices.Insert(slices.Delete(slices.Clone(cs), at, at+1), lead, c)
		pl.order = slices.Insert(slices.Delete(slices.Clone(pl.order), at, at+1), lead, w)
	}
	if lead > 0 {
		return cs, pl // another vendor's goes first, as routed
	}
	a.compacted = true
	if a.Kept {
		return cs, pl // kept there already, for its cache or the session
	}
	if a.Why != "lead" { // one the session's kept was taken back then
		speedKept(cs)
	}
	pl.order = slices.Clone(pl.order)
	for i := range pl.order {
		pl.order[i].Turn = false
	}
	sticks.Lock()
	if o, opening := sticks.opening[key]; opening {
		o.rest, o.who, o.model, o.effort, o.pin = cs[0].rest, cs[0].who(), cs[0].model, cs[0].effort, pinOf(cs[0].p)
		sticks.opening[key] = o
	}
	sticks.Unlock()
	a.Kept, a.Why, a.LeadModel, a.Spread = true, "compacted", "", 0
	a.Last, a.Forked = cs[0].rest, !own
	return cs, pl
}

// compactedOn is the ChatGPT account of cs that answered the conversation
// key names last, for stayCompacted, and whether it was this conversation
// itself. One the user has since reordered the accounts under, or rerouted
// the group of, is on none: their order counts (affineAt).
func compactedOn(scope, key string, kin []string, a *Affinity, cs []candidate) (stick, bool) {
	on := func(st stick) bool {
		return time.Since(st.at) <= stickKeep && slices.ContainsFunc(cs, func(c candidate) bool { return c.chatGPT() && c.who() == st.who })
	}
	sticks.Lock()
	defer sticks.Unlock()
	if st, ok := stickOf(key); ok && a.Why != "first" {
		if on(st) {
			return st, true
		}
		return stick{}, false
	}
	for i, id := range kin {
		if id = strings.TrimSpace(id); id == "" {
			continue
		}
		var last stick
		for k, st := range sticks.m {
			if strings.HasSuffix(k, "|"+id) && st.at.After(last.at) && on(st) {
				last = st
			}
		}
		if last.who == "" {
			continue
		}
		if a.Mode == "" && (reorderedSince(last, cs) || reroutedSince(scope, last, cs)) {
			return stick{}, false
		}
		return last, i == 0
	}
	return stick{}, false
}

// compactedKin are the ids stayCompacted looks a conversation up by: its
// session's own, when it names one, then the threads it came from.
func compactedKin(in http.Header, id string, m sessionMetadata) []string {
	if !sessionNamed(in) {
		id = ""
	}
	return []string{id, m.Parent, in.Get("x-codex-parent-thread-id"), m.Forked}
}
