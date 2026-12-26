package gateway

import (
	"net/http"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// xiaoyumuxi on Discord: an account clicked on the Routing page is put
// first in its group (Group.First), ahead of the order the group's routing
// chose, under every routing; the trace says the same order. Once it is
// resting it goes behind as any other, and rate limited with Sink on it
// sinks to the back; an account no candidate is on, or none put first,
// leaves the routing's order as it was.
func TestJumpFirstLeadsTheGroup(t *testing.T) {
	forgetSinks(t)
	s := &Server{}
	mem := func(id string) provider.Member {
		return provider.Member{ID: id + "/m", Path: []string{id + "/m"}, Provider: provider.Provider{ID: id, Chat: "http://127.0.0.1:1/v1", Key: "k-" + id}, Model: "m"}
	}
	ms := []provider.Member{mem("a"), mem("b"), mem("c")}
	ids := func(cs []candidate) []string {
		var out []string
		for _, c := range cs {
			out = append(out, c.p.ID)
		}
		return out
	}
	traced := func(ws []Weighed) []string {
		var out []string
		for _, w := range ws {
			out = append(out, w.Provider)
		}
		return out
	}
	c := "C/" + provider.KeyID("k-c") // as the page sends it back, in any case
	for _, routing := range []string{provider.Ordered, ""} {
		g := provider.Group{ID: "g", Routing: routing}
		was, _ := s.planGroup(g, ms, provider.Chat)
		if ids(was)[0] == "c" {
			t.Fatalf("%q: c is first already: %v", routing, ids(was))
		}
		g.First = c
		out, pl := s.planGroup(g, ms, provider.Chat)
		if got := ids(out); len(got) != 3 || got[0] != "c" {
			t.Fatalf("%q: c put first, order %v", routing, got)
		}
		if got, want := traced(pl.order[:len(out)]), ids(out); !slices.Equal(got, want) {
			t.Fatalf("%q: trace %v, candidates %v", routing, got, want)
		}
		// the others keep the routing's order
		var rest []string
		for _, id := range ids(was) {
			if id != "c" {
				rest = append(rest, id)
			}
		}
		if got := ids(out)[1:]; !slices.Equal(got, rest) {
			t.Fatalf("%q: behind c %v, want %v", routing, got, rest)
		}
		for _, gone := range []string{"", "c/k-gone", "zz/" + provider.KeyID("k-c")} {
			g.First = gone
			if out, _ := s.planGroup(g, ms, provider.Chat); !slices.Equal(ids(out), ids(was)) {
				t.Fatalf("%q: first %q, order %v, want %v", routing, gone, ids(out), ids(was))
			}
		}
	}

	// rate limited: resting, it goes behind the others; its rest over,
	// with Sink on it sinks to the back, and with Sink off it is first
	// again
	g := provider.Group{ID: "g", Routing: provider.Ordered, First: c}
	out, _ := s.planGroup(g, ms, provider.Chat)
	limited := s.restAfter(&out[0], 429, http.Header{}, []byte(`{"error":{"message":"Too many requests"}}`))
	if out, _ := s.planGroup(g, ms, provider.Chat); !slices.Equal(ids(out), []string{"a", "b", "c"}) {
		t.Fatalf("c put first and resting: %v", ids(out))
	}
	rested(limited.Key)
	g.Sink = true
	if out, _ := s.planGroup(g, ms, provider.Chat); !slices.Equal(ids(out), []string{"a", "b", "c"}) {
		t.Fatalf("c put first and rate limited, Sink on: %v", ids(out))
	}
	g.Sink = false
	if out, _ := s.planGroup(g, ms, provider.Chat); ids(out)[0] != "c" {
		t.Fatalf("c put first, its rest over: %v", ids(out))
	}
}

// chen on Discord: pinning a folded parent member group on the Routing page
// ("member:<provider>/<model>[:<effort>]") moves every account/key of that
// member ahead of the other members in their planned order, keeping effort
// variants separate, rotating/failing over inside the pinned member before
// touching other providers, and staying mutually exclusive with a single
// account pin.
func TestJumpFirstMemberGroup(t *testing.T) {
	forgetSinks(t)
	s := &Server{}
	pA := provider.Provider{ID: "a", Name: "A", Chat: "http://127.0.0.1:1/v1", Key: "k-a1", Routing: provider.Ordered}
	pB := provider.Provider{
		ID: "b", Name: "B", Chat: "http://127.0.0.1:1/v1", Key: "k-b1", Routing: provider.Ordered,
		Keys: []provider.KeyAccount{{Key: "k-b2"}, {Key: "k-b3"}},
	}
	pC := provider.Provider{
		ID: "c", Name: "C", Chat: "http://127.0.0.1:1/v1", Key: "k-c1", Routing: provider.Ordered,
		Keys: []provider.KeyAccount{{Key: "k-c2"}},
	}
	ms := []provider.Member{
		{ID: "a/m", Path: []string{"a/m"}, Provider: pA, Model: "m"},
		{ID: "b/m", Path: []string{"b/m"}, Provider: pB, Model: "m"},
		{ID: "b/m:high", Path: []string{"b/m:high"}, Provider: pB, Model: "m", Effort: "high"},
		{ID: "c/m", Path: []string{"c/m"}, Provider: pC, Model: "m"},
	}
	keys := func(cs []candidate) []string {
		var out []string
		for _, c := range cs {
			s := c.p.ID + "/" + c.p.Key
			if c.effort != "" {
				s += ":" + c.effort
			}
			out = append(out, s)
		}
		return out
	}

	g := provider.Group{ID: "g", Routing: provider.Ordered, First: provider.FirstMemberPrefix + "b/m"}
	out, pl := s.planGroup(g, ms, provider.Chat)
	want := []string{"b/k-b1", "b/k-b2", "b/k-b3", "a/k-a1", "b/k-b1:high", "b/k-b2:high", "b/k-b3:high", "c/k-c1", "c/k-c2"}
	if got := keys(out); !slices.Equal(got, want) {
		t.Fatalf("member:b/m order = %v, want %v", got, want)
	}
	if len(pl.order) < len(out) || pl.order[0].Provider != "b" || pl.order[0].Fixed != "" || pl.order[2].Provider != "b" || pl.order[3].Provider != "a" {
		t.Fatalf("trace order mismatch: %+v", pl.order[:4])
	}

	// pinning b/m:high moves only the :high fold, leaving bare b/m after a
	g.First = provider.FirstMemberPrefix + "b/m:high"
	out, _ = s.planGroup(g, ms, provider.Chat)
	if got := keys(out)[:4]; !slices.Equal(got, []string{"b/k-b1:high", "b/k-b2:high", "b/k-b3:high", "a/k-a1"}) {
		t.Fatalf("member:b/m:high head = %v", got)
	}

	// resting b's first key stays inside b's other ready keys before a or c
	g.First = provider.FirstMemberPrefix + "b/m"
	out, _ = s.planGroup(g, ms, provider.Chat)
	s.restAfter(&out[0], 429, http.Header{}, []byte(`{"error":{"message":"Too many requests"}}`))
	t.Cleanup(func() { rested(out[0].restKey()) })
	afterOne, _ := s.planGroup(g, ms, provider.Chat)
	if got := keys(afterOne)[:3]; !slices.Equal(got, []string{"b/k-b2", "b/k-b3", "a/k-a1"}) {
		t.Fatalf("with b1 resting, head = %v, want [b/k-b2 b/k-b3 a/k-a1]", got)
	}

	// resting all three keys of b falls back to a/m
	s.restAfter(&out[1], 429, http.Header{}, []byte(`{"error":{"message":"Too many requests"}}`))
	s.restAfter(&out[2], 429, http.Header{}, []byte(`{"error":{"message":"Too many requests"}}`))
	t.Cleanup(func() { rested(out[1].restKey()); rested(out[2].restKey()) })
	afterAll, _ := s.planGroup(g, ms, provider.Chat)
	if got := keys(afterAll)[0]; got != "a/k-a1" {
		t.Fatalf("with all of b resting, first = %q, want a/k-a1", got)
	}

	// switching g.First to a single key replaces the member group pin
	rested(out[0].restKey())
	rested(out[1].restKey())
	rested(out[2].restKey())
	g.First = "c/" + provider.KeyID("k-c2")
	bySingle, _ := s.planGroup(g, ms, provider.Chat)
	if got := keys(bySingle)[:2]; !slices.Equal(got, []string{"c/k-c2", "a/k-a1"}) {
		t.Fatalf("switched to single c2, head = %v, want [c/k-c2 a/k-a1]", got)
	}

	// unknown member pin leaves original order untouched
	g.First = provider.FirstMemberPrefix + "z/m"
	byUnknown, _ := s.planGroup(g, ms, provider.Chat)
	if got := keys(byUnknown)[0]; got != "a/k-a1" {
		t.Fatalf("unknown member pin, first = %q, want a/k-a1", got)
	}
}
