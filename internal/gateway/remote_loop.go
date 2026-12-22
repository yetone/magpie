package gateway

import (
	"net/http"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Two magpies each the other's Remote magpie, each with a model of one
// name, each found the other's into its own auto/ group of it: a request
// one passed on to the other's group could be passed back to it, the
// way it came (@eachg0 on X), and on through any ring of three or more.
// magpie_via keeps a model that comes back out of a list (catalog's
// magpie_via.go), but a group's own way names only the remote groups in
// it (viaOf, #8889), so the group was taken, and its members were each
// asked as they came.
//
// So a request passed on to a remote magpie names every magpie it came
// through (provider.SelvesHeader, this one last), and the one it reaches
// leaves out each member whose way, as its remote's list said, goes
// through one of them; one with none left, or that finds itself in the
// names before the last, answers 508 Loop Detected. The magpie that
// asked takes a remote's 508 as the way being closed, not as a fault:
// it rests nobody and asks its next. A model list another magpie asks
// for leaves out a routing group whose every member goes back to that
// magpie; a group with one of its own left is listed, and served by
// that one.

// selvesOf is the magpies a SelvesHeader names, at most catalog.MaxVia+1:
// more is a loop however they are named.
func selvesOf(v string) []string {
	var out []string
	for p := range strings.SplitSeq(v, ",") {
		if p = label(p); p == "" {
			continue
		}
		if out = append(out, p); len(out) > catalog.MaxVia {
			break
		}
	}
	return out
}

// cameBack reports whether a request that came through selves was here
// before: this magpie named before the last (the last, the one that
// passed it here, is this one itself only when a Remote magpie points
// back at its own computer, which is asked once), a magpie twice (one
// of them this one before a restart), or more of them than MaxVia.
func cameBack(selves []string) bool {
	if len(selves) > catalog.MaxVia {
		return true
	}
	self := catalog.Self()
	for i, v := range selves {
		if v == self && i < len(selves)-1 || slices.Contains(selves[:i], v) {
			return true
		}
	}
	return false
}

// goesBack reports whether a remote magpie's model, by the way its list
// said it goes (provider.RemoteVia), goes through one of the magpies
// named.
func goesBack(p provider.Provider, model string, named []string) bool {
	if len(named) == 0 || !p.IsRemoteMagpie() {
		return false
	}
	return slices.ContainsFunc(p.RemoteVia(model), func(v string) bool { return slices.Contains(named, v) })
}

// loopedBack reports whether c's failure, status, is a remote magpie
// saying the request came back to it (cameBack there, or the hop count
// of a magpie from before): the way is closed for this request, which
// says nothing of c.
func loopedBack(c candidate, status int) bool {
	return status == http.StatusLoopDetected && c.p.IsRemoteMagpie()
}

// notBack is cands and pl without the candidates that would take a
// request that came through selves back to one of them, and whether any
// was left out.
func notBack(cands []candidate, pl planned, selves []string) ([]candidate, planned, bool) {
	back := func(c candidate) bool { return goesBack(c.p, c.model, selves) }
	if !slices.ContainsFunc(cands, back) && !slices.ContainsFunc(pl.held, back) && !slices.ContainsFunc(pl.capped, back) && !slices.ContainsFunc(pl.unlisted, back) {
		return cands, pl, false
	}
	cands, pl = candsWithout(cands, pl, back)
	return cands, pl, true
}

// cameBackError is what a request that came back is answered.
const cameBackError = "this request came back to a magpie it was passed on through: two or more magpies are each other's Remote magpie, and every way left goes back. On one of them, take the model that comes back out of its routing group, or turn off the Remote magpie provider that points back"

// listedBack reports whether e, a row of a model list for the magpie
// named (its asker), goes back to it: a remote's model that came from
// it, or a routing group whose every member goes back to it. Such a row
// is not listed to it; a group with a member of its own left is.
// membersOf looks up a group's members, provider.FindGroup when nil.
func listedBack(e provider.Entry, membersOf func(string) []provider.Member, named []string) bool {
	if len(named) == 0 {
		return false
	}
	if e.Group == "" {
		return e.Provider != nil && goesBack(*e.Provider, e.Model, named)
	}
	var ms []provider.Member
	if membersOf != nil {
		ms = membersOf(e.ID)
	} else {
		_, ms, _ = provider.FindGroup(e.ID)
	}
	return len(ms) > 0 && !slices.ContainsFunc(ms, func(m provider.Member) bool { return !goesBack(m.Provider, m.Model, named) })
}
