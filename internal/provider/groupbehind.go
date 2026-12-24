package provider

import (
	"slices"
	"strings"
	"time"
)

// savedOver keeps in g, about to be saved over was, when the user last
// changed who answers through it: the way it routes (RoutedAt), and what
// it lists ahead of each member (BehindAt).
func (g *Group) savedOver(entries []Entry, was Group) {
	now := time.Now().UTC()
	if g.RoutedAt = was.RoutedAt; g.Routing != was.Routing {
		g.RoutedAt = now
	}
	g.BehindAt = behindAt(entries, was, *g, now)
}

// behindAt is BehindAt for g saved over was at now. A member lost ground
// when one is ahead of it that was behind it or wasn't in the group (or
// was off), or when one behind others was made the first of all. One
// added or moved after it, taken out from ahead of it, or fixed at
// another effort where it stands changes nothing for the conversation it
// answers, whose cache would be paid for again: its time stays.
func behindAt(entries []Entry, was, g Group, now time.Time) map[string]time.Time {
	before, after := listedOn(entries, was), listedOn(entries, g)
	old := placedBefore(entries, before, after)
	first := putFirst(old)
	var out map[string]time.Time
	for i, m := range after {
		if old[i] < 0 {
			continue // new here: it has answered nothing
		}
		at := was.BehindAt[before[old[i]]]
		if i > 0 && first || slices.ContainsFunc(old[:i], func(o int) bool { return o < 0 || o > old[i] }) {
			at = now
		}
		if at.IsZero() {
			continue
		}
		if out == nil {
			out = map[string]time.Time{}
		}
		out[m] = at
	}
	return out
}

// placedBefore is where each of after was in before, -1 for one that
// wasn't there. A member at another effort is the one it was.
func placedBefore(entries []Entry, before, after []string) []int {
	bare := func(m string) string {
		_, account := MemberAccount(m)
		m, _ = memberEffortIn(entries, m)
		return m + AccountMark + account
	}
	old := make([]int, len(after))
	for i, m := range after {
		if old[i] = slices.Index(before, m); old[i] < 0 {
			old[i] = slices.IndexFunc(before, func(b string) bool { return !slices.Contains(after, b) && bare(b) == bare(m) })
		}
	}
	return old
}

// putFirst is whether an edit made the first member the first: it is new,
// or was behind one that is behind it now (placedBefore). One that is
// first because those ahead of it are gone was not put there.
func putFirst(old []int) bool {
	return len(old) > 0 && (old[0] < 0 || slices.ContainsFunc(old, func(o int) bool { return o >= 0 && o < old[0] }))
}

// pinKept is what g, about to be saved over was, keeps of was's First, the
// account or member the user put first on the Routing page. The newest
// thing they did wins: once the group's list puts another member first,
// the pin is let go, else the page would list an order requests don't
// take, and nothing the user moved in it would count until the pinned one
// was deleted (missdeerme on X). An edit that leaves the first member the
// first keeps the pin, and so does one that puts the pinned one's own
// member first. A pin whose member was taken out goes with it: added
// again, that member goes where the list has it. newer is a pin made after
// g's list was put in its order, in the group's open editor. all are the
// groups g is saved among.
func pinKept(entries []Entry, all []Group, was, g Group, newer bool) string {
	if was.First == "" {
		return ""
	}
	// one switched off, or not a manual group's pick, is in it all the same
	pinned := func(g Group) []Member {
		g = withMatches(entries, g.stored())
		g.Off, g.Routing = nil, ""
		return slices.DeleteFunc(membersIn(entries, all, g), func(m Member) bool { return !m.pinnedBy(was.First) })
	}
	on := pinned(g)
	if len(on) == 0 && len(pinned(was)) > 0 {
		return ""
	}
	after := listedOn(entries, g)
	if newer || !putFirst(placedBefore(entries, withMatches(entries, was.stored()).Members, after)) ||
		slices.ContainsFunc(on, func(m Member) bool { return len(m.Path) > 0 && m.Path[0] == after[0] }) {
		return was.First
	}
	return ""
}

// FirstSaved is the First g would have once saved over group id as it is
// now (pinKept): what a preview of an edit not saved yet goes by. One that
// isn't saved has g's own.
func FirstSaved(id string, g Group, newer bool) string {
	f, err := read()
	if err != nil {
		return g.First
	}
	for _, was := range f.Groups {
		if was.ID == id && !was.Hidden {
			return pinKept(providerEntries(), f.Groups, was, g, newer)
		}
	}
	return g.First
}

// pinnedBy is whether first, a Group.First, puts m's accounts first, or one
// of them, as the gateway takes it (jumpFirst).
func (m *Member) pinnedBy(first string) bool {
	if p, model, effort, ok := FirstMember(first); ok {
		return strings.EqualFold(m.Provider.ID, p) && strings.EqualFold(m.Model, model) && strings.EqualFold(m.Effort, effort)
	}
	p, _, ok := strings.Cut(first, "/")
	return ok && strings.EqualFold(m.Provider.ID, p)
}

// listedOn are g's members in its order, what its patterns match now
// among them, but for those switched off.
func listedOn(entries []Entry, g Group) []string {
	ms := withMatches(entries, g.stored()).Members
	return slices.DeleteFunc(slices.Clone(ms), func(m string) bool { return slices.Contains(g.Off, m) })
}

// ReroutedAt is when the user last changed, in the group root, what
// answers a conversation m is on: the routing of root or of a group in it
// that m is reached through, or what one of them lists ahead of m
// (BehindAt); the zero time when never.
func (m *Member) ReroutedAt(root *Group) time.Time {
	at, g := time.Time{}, root
	for i, member := range m.Path {
		if i > len(m.Via) {
			break
		}
		if i > 0 {
			g = &m.Via[i-1]
		}
		if g.RoutedAt.After(at) {
			at = g.RoutedAt
		}
		if t := g.BehindAt[member]; t.After(at) {
			at = t
		}
	}
	return at
}
