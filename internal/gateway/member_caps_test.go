package gateway

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A routing group's cap on one of its members (Group.Caps, sloceanxc on
// X) holds that member to so many requests at once: one more goes to the
// next member in the group's order at once, and with every member full
// it waits for the first that frees, moved to any other the moment it
// has room. Neither provider has a limit of its own.
func TestMemberCapGivesWayInOrder(t *testing.T) {
	fresh(t)
	v1, up1 := slowUp(t)
	v2, up2 := slowUp(t)
	for _, id := range []string{"first", "second"} {
		up := up1
		if id == "second" {
			up = up2
		}
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k-" + id, Models: []string{"m"}, Chat: up + "/v1"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "pair", Name: "Pair", Members: []string{"first/m", "second/m"}, Routing: provider.Ordered,
		Caps: map[string]int{"first/m": 1, "second/m": 1}}); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := provider.FindGroup(provider.GroupPrefix + "pair"); g.MemberCap("first/m") != 1 {
		t.Fatalf("saved caps = %v", g.Caps)
	}
	g := newLaneRig(t)

	g.send(context.Background(), "/v1/chat/completions", "group/pair", "a")
	within(t, "a at first", func() bool { return slices.Contains(v1.seen(), "a") })
	// first holds its one: b goes to second at once, not into first's queue
	g.send(context.Background(), "/v1/chat/completions", "group/pair", "b")
	within(t, "b at second", func() bool { return slices.Contains(v2.seen(), "b") })
	if n := g.s.capsWaiting(); n != 0 {
		t.Fatalf("%d waiting, want none", n)
	}
	// a member's lane is no key's or account's
	for who := range g.s.Lanes() {
		if strings.HasPrefix(who, provider.GroupPrefix) {
			t.Fatalf("Lanes lists %q", who)
		}
	}
	// both full: c waits; second frees first, and c goes there
	g.send(context.Background(), "/v1/chat/completions", "group/pair", "c")
	within(t, "c waiting", func() bool { return g.s.capsWaiting() == 1 })
	close(v2.gate("b"))
	if r := g.reply(); r.tag != "b" || !strings.Contains(r.body, "[DONE]") {
		t.Fatalf("b = %+v", r)
	}
	within(t, "c at second", func() bool { return slices.Contains(v2.seen(), "c") })
	if got := v1.seen(); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("first saw %v, want a alone", got)
	}
	if n := g.s.capsWaiting(); n != 0 {
		t.Fatalf("%d waiting after c moved, want none", n)
	}
	for _, x := range []struct {
		v   *slowVendor
		tag string
	}{{v1, "a"}, {v2, "c"}} {
		close(x.v.gate(x.tag))
		if r := g.reply(); r.tag != x.tag || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("%s = %+v", x.tag, r)
		}
	}
	if v1.most != 1 || v2.most != 1 {
		t.Fatalf("most at once = %d and %d, want 1 each", v1.most, v2.most)
	}
	within(t, "every slot given back", func() bool {
		g.s.lanes.mu.Lock()
		defer g.s.lanes.mu.Unlock()
		return len(g.s.lanes.m) == 0
	})
	// asked for itself, outside the group, first/m has no such cap
	g.send(context.Background(), "/v1/chat/completions", "first/m", "d")
	g.send(context.Background(), "/v1/chat/completions", "first/m", "e")
	within(t, "d and e at first", func() bool {
		return slices.Contains(v1.seen(), "d") && slices.Contains(v1.seen(), "e")
	})
	for _, tag := range []string{"d", "e"} {
		close(v1.gate(tag))
	}
	g.reply()
	g.reply()
}

// The cap is on the member, not the account: two models of one account
// capped apart each have their own, and a member reached through a group
// in the group is held by the cap on that group too.
func TestMemberCapPerMemberAndNested(t *testing.T) {
	fresh(t)
	v, up := slowUp(t)
	v3, up3 := slowUp(t)
	if err := provider.Save(provider.Provider{ID: "one", Name: "One", Key: "k1", Models: []string{"m", "m2"}, Chat: up + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "third", Name: "Third", Key: "k3", Models: []string{"m"}, Chat: up3 + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "inner", Name: "Inner", Members: []string{"one/m", "one/m2"}, Routing: provider.Ordered,
		Caps: map[string]int{"one/m": 1}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "outer", Name: "Outer", Members: []string{"group/inner", "third/m"}, Routing: provider.Ordered,
		Caps: map[string]int{"group/inner": 2}}); err != nil {
		t.Fatal(err)
	}
	g := newLaneRig(t)
	model := v.modelOf

	// through inner itself: one/m holds its one, and the same account's
	// m2, a member with no cap, has room of its own
	g.send(context.Background(), "/v1/chat/completions", "group/inner", "a")
	within(t, "a at one/m", func() bool { return model("a") == "m" })
	g.send(context.Background(), "/v1/chat/completions", "group/inner", "b")
	within(t, "b at one/m2", func() bool { return model("b") == "m2" })
	for _, tag := range []string{"a", "b"} {
		close(v.gate(tag))
		if r := g.reply(); !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("%s = %+v", r.tag, r)
		}
	}

	// through outer: inner holds the two outer lets it have, so the third
	// goes to third/m
	g.send(context.Background(), "/v1/chat/completions", "group/outer", "c")
	within(t, "c at one/m", func() bool { return model("c") == "m" })
	g.send(context.Background(), "/v1/chat/completions", "group/outer", "d")
	within(t, "d at one/m2", func() bool { return model("d") == "m2" })
	g.send(context.Background(), "/v1/chat/completions", "group/outer", "e")
	within(t, "e at third", func() bool { return slices.Contains(v3.seen(), "e") })
	if got := v.seen(); len(got) != 4 {
		t.Fatalf("one saw %v, want a to d alone", got)
	}
	for _, x := range []struct {
		v   *slowVendor
		tag string
	}{{v, "c"}, {v, "d"}, {v3, "e"}} {
		close(x.v.gate(x.tag))
		if r := g.reply(); r.tag != x.tag || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("%s = %+v", x.tag, r)
		}
	}
}

// A member full at its cap, with nowhere else to go and its provider
// set to queue none, is turned away at once with a 429 that says it is
// the group's cap.
func TestMemberCapNoQueueRefuses(t *testing.T) {
	fresh(t)
	v, up := slowUp(t)
	if err := provider.Save(provider.Provider{ID: "solo", Name: "Solo", Key: "k", Models: []string{"m"}, Chat: up + "/v1", NoQueue: true}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "just", Name: "Just", Members: []string{"solo/m"}, Routing: provider.Ordered,
		Caps: map[string]int{"solo/m": 1}}); err != nil {
		t.Fatal(err)
	}
	g := newLaneRig(t)
	g.send(context.Background(), "/v1/chat/completions", "group/just", "a")
	within(t, "a at solo", func() bool { return slices.Contains(v.seen(), "a") })
	g.send(context.Background(), "/v1/chat/completions", "group/just", "b")
	r := g.reply()
	if r.tag != "b" || r.status != 429 || !strings.Contains(r.body, "routing group lets it have 1 at once") {
		t.Fatalf("b = %d %s, want a 429 naming the group's cap", r.status, r.body)
	}
	close(v.gate("a"))
	if r := g.reply(); r.tag != "a" || !strings.Contains(r.body, "[DONE]") {
		t.Fatalf("a = %+v", r)
	}
}

// In a group that waits for a full member (Group.WaitFull), a member at
// its cap is full too: the next request waits for it, though the next
// member has room, and goes to it once it frees.
func TestMemberCapWaitFullHolds(t *testing.T) {
	fresh(t)
	v1, up1 := slowUp(t)
	v2, up2 := slowUp(t)
	for id, up := range map[string]string{"first": up1, "second": up2} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k-" + id, Models: []string{"m"}, Chat: up + "/v1"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "pair", Name: "Pair", Members: []string{"first/m", "second/m"}, Routing: provider.Ordered,
		WaitFull: true, Caps: map[string]int{"first/m": 1}}); err != nil {
		t.Fatal(err)
	}
	g := newLaneRig(t)

	g.send(context.Background(), "/v1/chat/completions", "group/pair", "a")
	within(t, "a at first", func() bool { return slices.Contains(v1.seen(), "a") })
	g.send(context.Background(), "/v1/chat/completions", "group/pair", "b")
	within(t, "b waiting for first", func() bool { return g.s.capsWaiting() == 1 })
	close(v1.gate("a"))
	if r := g.reply(); r.tag != "a" || !strings.Contains(r.body, "[DONE]") {
		t.Fatalf("a = %+v", r)
	}
	within(t, "b at first", func() bool { return slices.Contains(v1.seen(), "b") })
	close(v1.gate("b"))
	if r := g.reply(); r.tag != "b" || !strings.Contains(r.body, "[DONE]") {
		t.Fatalf("b = %+v", r)
	}
	if got := v2.seen(); len(got) != 0 {
		t.Fatalf("second saw %v, want none", got)
	}
	if v1.most != 1 {
		t.Fatalf("most at once at first = %d, want 1", v1.most)
	}
}
