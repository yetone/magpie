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
	s.restAfter(out[0], 429, http.Header{}, []byte(`{"error":{"message":"Too many requests"}}`))
	if out, _ := s.planGroup(g, ms, provider.Chat); !slices.Equal(ids(out), []string{"a", "b", "c"}) {
		t.Fatalf("c put first and resting: %v", ids(out))
	}
	rested(out[0].restKey())
	g.Sink = true
	if out, _ := s.planGroup(g, ms, provider.Chat); !slices.Equal(ids(out), []string{"a", "b", "c"}) {
		t.Fatalf("c put first and rate limited, Sink on: %v", ids(out))
	}
	g.Sink = false
	if out, _ := s.planGroup(g, ms, provider.Chat); ids(out)[0] != "c" {
		t.Fatalf("c put first, its rest over: %v", ids(out))
	}
}
