package artifact

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// fakePrint is a print for a version said by s, as random as a real one.
func fakePrint(s string) string { return printOf([]byte(s)) }

func lineOf(of string, s ...string) Line {
	l := Line{Of: of}
	for _, v := range s {
		l.Prints = append(l.Prints, fakePrint(v))
	}
	return l
}

// smaller and larger are two versions, by which print is the smaller.
func bySize(a, b string) (smaller, larger string) {
	if fakePrint(a) < fakePrint(b) {
		return a, b
	}
	return b, a
}

const madeAs = "abcdefghijklmnopqrstuvwxyz"

// Whoever is on the server already keeps the address, whatever its print:
// the version published here meanwhile moves.
func TestPlanLinesFirstOnTheServerKeeps(t *testing.T) {
	small, large := bySize("theirs", "mine")
	for _, c := range [][2]string{{small, large}, {large, small}} {
		theirs, mine := lineOf(madeAs, "v1", c[0]), lineOf(madeAs, "v1", c[1])
		p := PlanLines([]LineHere{{Line: mine, ID: madeAs, Offered: 1}}, []Line{theirs}, nil, nil)
		if !p.Marks[fakePrint(c[1])] || p.Marks[fakePrint(c[0])] {
			t.Errorf("mine %s: marks %v", c[1], p.Marks)
		}
		if to := p.Moves[madeAs]; to == "" || to != mine.ID(p.Marks) || to == madeAs || !ValidID(to) {
			t.Errorf("mine %s moves to %q", c[1], to)
		}
		if got := p.Take[madeAs]; !slices.Equal(got.Prints, theirs.Prints) {
			t.Errorf("mine %s: at the old address %v, want theirs", c[1], got)
		}
	}
}

// Both listed by computers that didn't see each other: the smaller print
// keeps the address, whoever looks, and the marks stay as they are.
func TestPlanLinesBothListed(t *testing.T) {
	small, large := bySize("a", "b")
	keeps, moves := lineOf(madeAs, "v1", small), lineOf(madeAs, "v1", large)
	third := PlanLines(nil, []Line{moves, keeps}, nil, nil)
	if !slices.Equal(third.Take[madeAs].Prints, keeps.Prints) || !slices.Equal(third.Take[moves.ID(third.Marks)].Prints, moves.Prints) || len(third.Take) != 2 {
		t.Fatalf("the third computer takes %v", third.Take)
	}
	for _, h := range []Line{keeps, moves} {
		p := PlanLines([]LineHere{{Line: h, ID: madeAs, Offered: 2}}, []Line{keeps, moves}, nil, nil)
		if !maps.Equal(p.Marks, third.Marks) {
			t.Errorf("marks %v, the third computer has %v", p.Marks, third.Marks)
		}
	}
	// a line that moved stays moved, once the other's list is gone too
	p := PlanLines([]LineHere{{Line: moves, ID: moves.ID(third.Marks), Offered: 2}}, []Line{moves}, nil, third.Marks)
	if len(p.Moves) != 0 {
		t.Errorf("it moves again: %v", p.Moves)
	}
}

// A page removed on another computer goes, and one published to since the
// one that removed it last saw it stays.
func TestPlanLinesGone(t *testing.T) {
	was := lineOf(madeAs, "v1", "v2")
	for _, c := range []struct {
		here Line
		away bool
	}{{lineOf(madeAs, "v1"), true}, {was, true}, {lineOf(madeAs, "v1", "v2", "v3"), false}} {
		p := PlanLines([]LineHere{{Line: c.here, ID: madeAs, Offered: 1}}, nil, []Line{was}, nil)
		if got := slices.Contains(p.Away, madeAs); got != c.away {
			t.Errorf("with %d versions: away %v, want %v", len(c.here.Prints), got, c.away)
		}
	}
	if p := PlanLines(nil, []Line{lineOf(madeAs, "v1")}, []Line{was}, nil); len(p.Take) != 0 {
		t.Errorf("one removed is taken from a list that hasn't heard: %v", p.Take)
	}
	if p := PlanLines(nil, []Line{lineOf(madeAs, "v1", "v2", "v3")}, []Line{was}, nil); len(p.Take) != 1 {
		t.Errorf("a version newer than the removal isn't taken: %v", p.Take)
	}
}

// simPage is a page of a simulated computer.
type simPage struct {
	line    Line
	offered int
}

// simComputer is a computer of TestPlanLinesAnyOrder: its pages by the
// address they are at, the marks and removals it knows, and a sync cut in
// two (what it read, before it writes).
type simComputer struct {
	name  string
	pages map[string]simPage
	marks Marks
	gone  []Line
	on    bool
	read  *simList // what it read of the server and hasn't acted on
}

type simList struct {
	lines, gone []Line
	marks       Marks
}

type simServer map[string]simList // by computer

func (s simServer) all(but string) simList {
	out := simList{marks: Marks{}}
	for name, l := range s {
		if name == but {
			continue
		}
		out.lines = append(out.lines, l.lines...)
		out.gone = append(out.gone, l.gone...)
		maps.Copy(out.marks, l.marks)
	}
	return out
}

func (c *simComputer) here() []LineHere {
	var out []LineHere
	for _, id := range slices.Sorted(maps.Keys(c.pages)) {
		p := c.pages[id]
		out = append(out, LineHere{Line: p.line, ID: id, Offered: p.offered})
	}
	return out
}

// act is what davsync does with a plan (pages.go), with the server as c read
// it; what c published since it read is in it.
func (c *simComputer) act(t *testing.T, s simServer) {
	t.Helper()
	l := *c.read
	c.read = nil
	maps.Copy(l.marks, c.marks)
	c.gone = append(c.gone, l.gone...)
	p := PlanLines(c.here(), l.lines, c.gone, l.marks)
	c.marks = p.Marks
	moved := map[string]simPage{}
	for old := range p.Moves {
		moved[old] = c.pages[old]
		delete(c.pages, old)
	}
	for old, to := range p.Moves {
		if had, ok := c.pages[to]; ok {
			t.Fatalf("%s: %s moves to %s, where %v is", c.name, old, to, had)
		}
		c.pages[to] = moved[old]
	}
	for _, id := range p.Away {
		delete(c.pages, id)
	}
	for id, line := range p.Take {
		had := c.pages[id]
		if len(had.line.Prints) > 0 && !had.line.within(line) {
			t.Fatalf("%s: at %s it has %v and is to take %v", c.name, id, had.line.Prints, line.Prints)
		}
		c.pages[id] = simPage{line, len(line.Prints)}
	}
	out := simList{marks: maps.Clone(c.marks), gone: slices.Clone(c.gone)}
	for id, p := range c.pages {
		p.offered = len(p.line.Prints)
		c.pages[id] = p
		out.lines = append(out.lines, p.line)
	}
	s[c.name] = out
}

// Three computers publish the same page, sync, delete it, turn Sync off and
// on again, in any order, and any of them may write its list after another
// did that it hasn't read. Once each has synced with nothing new they have
// the same versions at the same addresses, no version is lost, and one line
// has the address the page had.
func TestPlanLinesAnyOrder(t *testing.T) {
	rounds := 20000
	if testing.Short() {
		rounds = 2000
	}
	for seed := range uint64(rounds) {
		r := rand.New(rand.NewPCG(seed, 7))
		var did []string
		s := simServer{}
		cs := []*simComputer{}
		for _, name := range []string{"A", "B", "C"} {
			cs = append(cs, &simComputer{name: name, pages: map[string]simPage{}, marks: Marks{}, on: true})
		}
		n := 0
		publish := func(c *simComputer, id string) {
			n++
			p := c.pages[id]
			if p.line.Of == "" {
				p.line.Of = madeAs
			}
			p.line.Prints = append(slices.Clone(p.line.Prints), fakePrint(fmt.Sprint(seed, c.name, n)))
			c.pages[id] = p
		}
		publish(cs[0], madeAs)
		all := map[string]bool{} // every version ever published and not deleted
		deletes := r.IntN(3) == 0
		for range 3 + r.IntN(25) {
			c := cs[r.IntN(3)]
			ids := slices.Sorted(maps.Keys(c.pages))
			switch k := r.IntN(10); {
			case k < 4 && len(ids) > 0:
				id := ids[r.IntN(len(ids))]
				publish(c, id)
				did = append(did, c.name+" publishes "+id[:4])
			case k < 6 && c.on && c.read == nil: // reads, and may write later
				l := s.all(c.name)
				c.read = &l
				did = append(did, c.name+" reads")
			case k < 9 && c.on:
				if c.read == nil {
					l := s.all(c.name)
					c.read = &l
				}
				c.act(t, s)
				did = append(did, c.name+" writes")
			case k == 9 && deletes && len(ids) > 0 && c.read == nil:
				id := ids[r.IntN(len(ids))]
				p := c.pages[id]
				delete(c.pages, id)
				if c.on && p.offered > 0 {
					c.gone = append(c.gone, Line{Of: p.line.Of, Prints: p.line.Prints[:p.offered]})
				}
				did = append(did, c.name+" deletes "+id[:4])
			case k == 9 && !deletes && c.read == nil:
				if c.on = !c.on; !c.on {
					delete(s, c.name)
				}
				did = append(did, fmt.Sprintf("%s on: %v", c.name, c.on))
			}
		}
		for _, c := range cs {
			c.on = true
			for _, p := range c.pages {
				for _, v := range p.line.Prints {
					all[v] = true
				}
			}
		}
		for range 4 {
			for _, i := range r.Perm(3) {
				c := cs[i]
				if c.read == nil {
					l := s.all(c.name)
					c.read = &l
				}
				c.act(t, s)
			}
		}
		fail := func(f string, a ...any) {
			t.Helper()
			for _, c := range cs {
				t.Logf("%s: %v", c.name, c.here())
			}
			t.Fatalf("seed %d: %s\n%s", seed, fmt.Sprintf(f, a...), strings.Join(did, "\n"))
		}
		for _, c := range cs[1:] {
			if len(c.pages) != len(cs[0].pages) {
				fail("%s has %d pages, A %d", c.name, len(c.pages), len(cs[0].pages))
			}
			for id, p := range cs[0].pages {
				if !slices.Equal(c.pages[id].line.Prints, p.line.Prints) {
					fail("%s has another page at %s than A", c.name, id)
				}
			}
			if !maps.Equal(c.marks, cs[0].marks) {
				fail("%s's marks aren't A's", c.name)
			}
		}
		if deletes {
			continue
		}
		have := map[string]bool{}
		for _, p := range cs[0].pages {
			for _, v := range p.line.Prints {
				have[v] = true
			}
		}
		for v := range all {
			if !have[v] {
				fail("version %s is lost", v)
			}
		}
		if _, ok := cs[0].pages[madeAs]; !ok {
			fail("no page has the address it had")
		}
	}
}
