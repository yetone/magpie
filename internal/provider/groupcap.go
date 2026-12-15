package provider

import (
	"fmt"
	"strings"
)

// MaxMemberCap is the most requests at once a member of a group can be
// held to (Group.Caps).
const MaxMemberCap = 1000

// MemberCap is how many of the group's requests its member id may have
// in flight at once (Group.Caps, sloceanxc on X): 0 for no cap of its
// own. A member full at it is passed over for the next in the group's
// order with room, as a key or account full at its MaxConcurrency is;
// with every member full, the request waits as it would there.
func (g Group) MemberCap(id string) int { return max(g.Caps[id], 0) }

// SetMemberCap sets how many of the group's requests its member id may
// have in flight at once; 0 or less takes the cap off.
func (g *Group) SetMemberCap(id string, n int) {
	g.Caps = renamedWeights(g.Caps, func(m string) string {
		if m == id {
			return ""
		}
		return m
	})
	if n > 0 {
		if g.Caps == nil {
			g.Caps = map[string]int{}
		}
		g.Caps[id] = n
	}
}

// cleanCaps keeps g.Caps to its members as Members spells them, each 1
// to MaxMemberCap: 0, no cap, is left out, and one outside the range is
// refused.
func cleanCaps(entries []Entry, g *Group) error {
	var err error
	g.Caps = renamedWeights(g.Caps, func(m string) string {
		id, _ := memberFastIn(entries, strings.TrimSpace(m))
		id = cleanMember(entries, id)
		n := g.Caps[m]
		if n < 0 || n > MaxMemberCap {
			err = fmt.Errorf("%s at %d requests at once: a member's cap is 1 to %d", id, n, MaxMemberCap)
		}
		for _, have := range g.Members {
			if have == id && n > 0 {
				return id
			}
		}
		return ""
	})
	return err
}
