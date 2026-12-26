package gateway

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// labels is what the lists say of who is in them, in order.
func labels(cs []candidate) string {
	s := ""
	for _, c := range cs {
		s += c.model + " "
	}
	return s
}

func rowsSaid(ws []Weighed) string {
	s := ""
	for _, w := range ws {
		s += fmt.Sprint(w.Provider, w.StandIn, w.Unlisted, " ")
	}
	return s
}

// someCands is n candidates named a0…, each set or not to stand in for no
// other, and their rows.
func someCands(n int, none func(int) bool) ([]candidate, []Weighed) {
	cs, ws := make([]candidate, 0, n+4), make([]Weighed, 0, n+4)
	for i := range n {
		m := fmt.Sprint("a", i)
		cs = append(cs, candidate{p: provider.Provider{ID: m, NoStandIn: none(i)}, model: m})
		ws = append(ws, Weighed{Provider: m})
	}
	return cs, ws
}

// A list nothing is left out of is the list it was, one something is left
// out of is as it was said one by one: standInsOut and candsWithout.
func TestPlanListsLeftAsTheyAre(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 400 {
		n, seen := rnd.IntN(6), rnd.IntN(2) == 0
		bits := rnd.IntN(64)
		on := func(i int) bool { return bits>>i&1 == 1 }
		cs, ws := someCands(n, on)

		// a key set to stand in for nobody goes once another was seen
		var keep []candidate
		var kept, left []Weighed
		other := seen
		for i, c := range cs {
			switch {
			case !c.p.NoStandIn:
				other = true
			case other:
				w := ws[i]
				w.StandIn, w.Unlisted = true, true
				left = append(left, w)
				continue
			}
			keep, kept = append(keep, c), append(kept, ws[i])
		}
		extra := Weighed{Provider: "more"}
		kept = append(kept, extra)
		gotC, gotO, gotL, gotOther := standInsOut(cs, append(slices.Clone(ws), extra), nil, seen)
		if labels(gotC) != labels(keep) || rowsSaid(gotO) != rowsSaid(kept) || rowsSaid(gotL) != rowsSaid(left) || gotOther != other {
			t.Fatalf("standInsOut of %06b, another seen %v: %s| %s| %s| %v, want %s| %s| %s| %v", bits, seen,
				labels(gotC), rowsSaid(gotO), rowsSaid(gotL), gotOther, labels(keep), rowsSaid(kept), rowsSaid(left), other)
		}

		// what is added to either list isn't written into the one it was
		if n > 0 && len(gotC) == n {
			rows := append(slices.Clone(ws), extra)[: n : n+1]
			gotC, gotO, _, _ := standInsOut(cs, rows, nil, seen)
			moreC, moreO := append(gotC, candidate{model: "new"}), append(gotO, extra)
			if &moreC[0] == &cs[0] || &moreO[0] == &rows[0] {
				t.Fatal("a list handed on as it is can grow into the plan's")
			}
		}

		keep, kept = nil, nil
		short := ws[:min(n, rnd.IntN(7))] // rows may be fewer
		for i, c := range cs {
			if !on(i) {
				keep = append(keep, c)
				if i < len(short) {
					kept = append(kept, short[i])
				}
			}
		}
		rows := short
		if n > 0 && len(short) == n {
			rows = append(slices.Clone(short), extra) // or more: none is a candidate's
		}
		out, pl := candsWithout(cs, planned{order: rows}, func(c *candidate) bool { return c.p.NoStandIn })
		if labels(out) != labels(keep) || rowsSaid(pl.order) != rowsSaid(kept) {
			t.Fatalf("candsWithout of %06b: %s| %s, want %s| %s", bits, labels(out), rowsSaid(pl.order), labels(keep), rowsSaid(kept))
		}
		// what is added to the list isn't written into the one it was
		grown := append(out, candidate{model: "new"})
		if n > 0 && len(out) == n && &grown[0] == &cs[0] {
			t.Fatal("a list handed on as it is can grow into the plan's")
		}
	}
}

// A provider's keys of one protocol are planned together, in their order,
// and those of another are set aside, wherever the first of them stands.
func TestKeysOfAnotherProtocolAside(t *testing.T) {
	names := func(cs []candidate) string {
		s := ""
		for _, c := range cs {
			s += c.p.KeyName + " "
		}
		return s
	}
	for _, tc := range []struct {
		protos      []provider.Protocol
		pool, aside string
	}{
		{[]provider.Protocol{provider.Chat, provider.Chat, provider.Chat}, "k0 k1 k2 ", ""},
		{[]provider.Protocol{provider.Chat, provider.Responses, provider.Chat, provider.Responses}, "k0 k2 ", "k1 k3 "},
		{[]provider.Protocol{provider.Chat, provider.Chat, provider.Anthropic}, "k0 k1 ", "k2 "},
	} {
		p := provider.Provider{ID: "two", Name: "Two", Chat: "https://two.invalid/v1", Responses: "https://two.invalid/v1", Anthropic: "https://two.invalid",
			Models: []string{"m"}, Key: "sk-0", KeyName: "k0", KeyProtocol: tc.protos[0]}
		for i, proto := range tc.protos[1:] {
			p.Keys = append(p.Keys, provider.KeyAccount{Name: fmt.Sprint("k", i+1), Key: fmt.Sprint("sk-", i+1), Protocol: proto})
		}
		pool, aside, _, _ := perKeyEvery(&p, "m", provider.Chat)
		if names(pool) != tc.pool || names(aside) != tc.aside {
			t.Errorf("keys of %v: %s| %s, want %s| %s", tc.protos, names(pool), names(aside), tc.pool, tc.aside)
		}
	}
}

// Nothing left out, nothing copied: a candidate is some 3 KB.
func TestPlanListsNotCopied(t *testing.T) {
	if raceOn {
		t.Skip("allocations under -race aren't the program's")
	}
	cs, ws := someCands(4, func(int) bool { return false })
	pl := planned{order: ws}
	no := func(*candidate) bool { return false }
	r := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			out, p := candsWithout(cs, pl, no)
			out, _, _, _ = standInsOut(out, p.order, nil, true)
			if len(out) != 4 {
				b.Fatal("lost one")
			}
		}
	})
	t.Logf("%d B, %d allocs", r.AllocedBytesPerOp(), r.AllocsPerOp())
	if r.AllocedBytesPerOp() > 512 {
		t.Fatalf("%d bytes copied for a plan nothing is left out of", r.AllocedBytesPerOp())
	}
}

// The guard of a reply of a few lines holds a few lines' units, and one of
// many the last loopWindow.
func TestLoopGuardGrowsWithItsReply(t *testing.T) {
	g := &loopGuard{}
	for i := range 6 {
		if _, ok := g.text.add(fmt.Sprintf("Line %d says something else.\n", i)); ok {
			t.Fatal("a loop in six lines")
		}
	}
	if n := cap(g.text.ring) + cap(g.text.cycle.ring); n == 0 || n > 32 {
		t.Fatalf("%d units' room for six lines", n)
	}
	if g.think.ring != nil {
		t.Fatal("room for reasoning, of which there was none")
	}
	for i := range 3 * loopWindow {
		g.text.add(fmt.Sprintf("Word%s says something else.\n", string(rune('a'+i%26))+string(rune('a'+i/26))))
	}
	if n := len(g.text.ring); n != loopWindow {
		t.Fatalf("%d units kept, want the last %d", n, loopWindow)
	}
	if n := len(g.text.cycle.words); n != loopWindow || len(g.text.cycle.data) != n || len(g.text.cycle.ring) != n {
		t.Fatalf("%d units kept for the cycle, want the last %d", n, loopWindow)
	}
}
