package artifact

// A page kept on several computers by Sync (carry.go) has one line of
// versions, each named by its print, which is worked out from all the
// version holds and from the version it was made of. So two computers
// publishing the same page without seeing each other make two versions of
// one parent, and from there on two lines, each its own page: both are
// kept, one at the address the page had and one at another.
//
// Which is which has to come out the same on every computer, whatever
// their clocks say and in whatever order they sync:
//
//   - A computer about to list a version reads the lists first. One of them
//     naming another version of the same parent, its own is marked, and a
//     line's address is worked out from its last marked version.
//   - Two versions of one parent both listed, by computers that didn't see
//     each other, the smaller print keeps the address and the other is
//     marked, by whoever sees both.
//   - A mark is never taken off, and goes with every list that has the line.
//
// Of the versions of one parent that were ever offered unmarked, the
// smallest is never marked: the first rule is for one never offered, the
// second needs a smaller one. Every other is, so one line keeps the address
// and no two computers differ on which (lines_test.go tries the orders).
// "Offered" is therefore noted before the server is asked to take the list,
// and kept when Sync is turned off: a version a computer may have seen is
// never marked by the first rule.

import (
	"crypto/sha256"
	"encoding/base32"
	"maps"
	"slices"
	"strings"
)

// Line is a page's versions, first to last, by their prints.
type Line struct {
	// Of is the id the page was made with
	Of     string   `json:"of"`
	Prints []string `json:"line"`
}

// Marks are the versions, by print, whose line has an address of its own.
type Marks map[string]bool

// ID is the address the line's page is kept and served under.
func (l Line) ID(m Marks) string {
	for _, p := range slices.Backward(l.Prints) {
		if m[p] {
			sum := sha256.Sum256([]byte("magpie page\n" + l.Of + "\n" + p))
			return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:16]))
		}
	}
	return l.Of
}

// within is whether l is b, or b as it was before its last versions.
func (l Line) within(b Line) bool {
	return l.Of == b.Of && len(l.Prints) <= len(b.Prints) && slices.Equal(l.Prints, b.Prints[:len(l.Prints)])
}

// LineHere is a page of this computer: where it is kept, and how many of
// its versions, from the first, the server may have been given.
type LineHere struct {
	Line
	ID      string
	Offered int
}

// Plan is what is to be done with the pages here for them to be as the
// lists say.
type Plan struct {
	// Marks are all known now, for this computer's own list
	Marks Marks
	// Moves are the pages here whose address is another one now, by the old
	Moves map[string]string
	// Away are the pages here removed on another computer, by the address
	// they have after Moves
	Away []string
	// Take are the lines to be had here, by their address: new pages, and
	// ones here that have newer versions
	Take map[string]Line
}

// PlanLines works out the plan of the pages here, the lines the computers
// list and the ones removed, each as it was when it was. All lists must have
// been read: what one not read names can't be told.
func PlanLines(here []LineHere, listed, gone []Line, marks Marks) Plan {
	m := maps.Clone(marks)
	if m == nil {
		m = Marks{}
	}
	// the versions of each parent that were offered: the ones removed too,
	// as a computer that hasn't heard yet has them at the address
	offered := map[string]map[string]bool{}
	name := func(l Line, n int) {
		parent := l.Of
		for _, p := range l.Prints[:min(n, len(l.Prints))] {
			if offered[parent] == nil {
				offered[parent] = map[string]bool{}
			}
			offered[parent][p] = true
			parent = p
		}
	}
	for _, l := range slices.Concat(listed, gone) {
		name(l, len(l.Prints))
	}
	for _, h := range here {
		name(h.Line, h.Offered)
	}
	keeps := map[string]string{} // by parent
	for parent, of := range offered {
		for _, p := range slices.Sorted(maps.Keys(of)) {
			if m[p] {
				continue
			}
			if keeps[parent] == "" {
				keeps[parent] = p
				continue
			}
			m[p] = true
		}
	}
	for _, h := range here {
		if h.Offered >= len(h.Prints) {
			continue
		}
		parent, next := h.Of, h.Prints[h.Offered]
		if h.Offered > 0 {
			parent = h.Prints[h.Offered-1]
		}
		if k := keeps[parent]; k != "" && k != next {
			m[next] = true
		}
	}

	p := Plan{Marks: m, Moves: map[string]string{}, Take: map[string]Line{}}
	removed := map[string][]Line{}
	for _, g := range gone {
		removed[g.ID(m)] = append(removed[g.ID(m)], g)
	}
	isGone := func(id string, l Line) bool {
		return slices.ContainsFunc(removed[id], l.within)
	}
	for _, l := range listed {
		id := l.ID(m)
		if !isGone(id, l) && len(l.Prints) > len(p.Take[id].Prints) {
			p.Take[id] = l
		}
	}
	for _, h := range here {
		id := h.Line.ID(m)
		if id != h.ID {
			p.Moves[h.ID] = id
		}
		if t, ok := p.Take[id]; ok && len(t.Prints) <= len(h.Prints) {
			delete(p.Take, id)
		} else if !ok && isGone(id, h.Line) {
			p.Away = append(p.Away, id)
		}
	}
	slices.Sort(p.Away)
	return p
}
