package gateway

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Goodwu on Discord: under Use before expiry, ZCode at three at once with
// 90% of its quota left and Codex with 10%; six sent together put three on
// Codex, whose quota was kept for other work. With the group waiting for a
// full member (WaitFull), a request over the member's limit waits in its
// queue: the next member, free all along, is never asked for want of a
// slot, nor once one of its own is given back (waitMate), and the waiting
// one goes to the full member when a slot of it is. (By pace, In turn and
// Least used still spread requests that come together over members they
// hold alike, burstSpread: that is routing's own pick, not a full one
// giving way.)
func TestWaitFullHoldsRequestForItsMember(t *testing.T) {
	for _, routing := range []string{"", provider.Ordered, provider.Drain} {
		t.Run("routing="+routing, func(t *testing.T) {
			fresh(t)
			v1, up1 := slowUp(t)
			v2, up2 := slowUp(t)
			one := 1
			if err := provider.Save(provider.Provider{ID: "first", Name: "First", Key: "k1", Models: []string{"m"}, Chat: up1 + "/v1", MaxConcurrency: &one}); err != nil {
				t.Fatal(err)
			}
			if err := provider.Save(provider.Provider{ID: "second", Name: "Second", Key: "k2", Models: []string{"m"}, Chat: up2 + "/v1", MaxConcurrency: &one}); err != nil {
				t.Fatal(err)
			}
			if err := provider.SaveGroup(provider.Group{ID: "pair", Name: "Pair", Members: []string{"first/m", "second/m"}, Routing: routing, WaitFull: true}); err != nil {
				t.Fatal(err)
			}
			g := newLaneRig(t)
			lane := func(id, k string) Lane { return g.s.Lanes()[id+"#"+provider.KeyID(k)] }

			g.send(context.Background(), "/v1/chat/completions", "group/pair", "a")
			within(t, "a at first", func() bool { return slices.Equal(v1.seen(), []string{"a"}) })
			// first is full, second free: b waits for first
			g.send(context.Background(), "/v1/chat/completions", "group/pair", "b")
			within(t, "b queued at first", func() bool { return lane("first", "k1").Waiting == 1 })
			if got := v2.seen(); len(got) != 0 {
				t.Fatalf("second saw %v while first was only full", got)
			}
			// a slot of second is given back while b waits: b stays
			g.send(context.Background(), "/v1/chat/completions", "second/m", "x")
			within(t, "x at second", func() bool { return slices.Equal(v2.seen(), []string{"x"}) })
			close(v2.gate("x"))
			if r := g.reply(); r.tag != "x" || !strings.Contains(r.body, "[DONE]") {
				t.Fatalf("x = %+v", r)
			}
			within(t, "second free", func() bool { return lane("second", "k2").Busy == 0 })
			if l := lane("first", "k1"); l.Waiting != 1 {
				t.Fatalf("first's lane = %+v, want b waiting", l)
			}
			// first's slot given back: b goes there
			close(v1.gate("a"))
			if r := g.reply(); r.tag != "a" || !strings.Contains(r.body, "[DONE]") {
				t.Fatalf("a = %+v", r)
			}
			within(t, "b at first", func() bool { return slices.Equal(v1.seen(), []string{"a", "b"}) })
			close(v1.gate("b"))
			if r := g.reply(); r.tag != "b" || !strings.Contains(r.body, "[DONE]") {
				t.Fatalf("b = %+v", r)
			}
			if got := v2.seen(); !slices.Equal(got, []string{"x"}) {
				t.Fatalf("second saw %v, want x alone", got)
			}
			within(t, "every slot given back", func() bool { return len(g.s.Lanes()) == 0 })
		})
	}
}

// Waiting for a full member is bounded by its queue: one over its Queue
// size goes to the next member at once, one that waited its Queue wait
// goes there then, and a member with no limit takes every request at
// once, nobody waiting for it.
func TestWaitFullMovesOnPastTheQueue(t *testing.T) {
	fresh(t)
	v1, up1 := slowUp(t)
	v2, up2 := slowUp(t)
	one := 1
	if err := provider.Save(provider.Provider{ID: "first", Name: "First", Key: "k1", Models: []string{"m"}, Chat: up1 + "/v1",
		MaxConcurrency: &one, QueueLimit: 1, QueueWait: 1}); err != nil {
		t.Fatal(err)
	}
	// second has no limit
	if err := provider.Save(provider.Provider{ID: "second", Name: "Second", Key: "k2", Models: []string{"m"}, Chat: up2 + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "pair", Name: "Pair", Members: []string{"first/m", "second/m"}, Routing: provider.Ordered, WaitFull: true}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "open", Name: "Open", Members: []string{"second/m", "first/m"}, Routing: provider.Ordered, WaitFull: true}); err != nil {
		t.Fatal(err)
	}
	g := newLaneRig(t)
	lane := func(id, k string) Lane { return g.s.Lanes()[id+"#"+provider.KeyID(k)] }

	g.send(context.Background(), "/v1/chat/completions", "group/pair", "a")
	within(t, "a at first", func() bool { return slices.Equal(v1.seen(), []string{"a"}) })
	g.send(context.Background(), "/v1/chat/completions", "group/pair", "b")
	within(t, "b queued at first", func() bool { return lane("first", "k1").Waiting == 1 })
	if got := v2.seen(); len(got) != 0 {
		t.Fatalf("second saw %v while b could still wait", got)
	}
	// first's queue full: c goes to second at once
	g.send(context.Background(), "/v1/chat/completions", "group/pair", "c")
	within(t, "c at second", func() bool { return slices.Contains(v2.seen(), "c") })
	// b waits its second, then goes to second
	within(t, "b at second", func() bool { return slices.Contains(v2.seen(), "b") })
	if l := lane("first", "k1"); l.Waiting != 0 || l.Busy != 1 {
		t.Fatalf("first's lane = %+v, want a alone", l)
	}

	// second first, with no limit: three together all go out there
	for _, tag := range []string{"d", "e", "f"} {
		g.send(context.Background(), "/v1/chat/completions", "group/open", tag)
	}
	within(t, "d, e and f at second", func() bool { return len(v2.seen()) == 5 })
	if got := v1.seen(); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("first saw %v, want a alone", got)
	}
	for _, x := range []struct {
		v   *slowVendor
		tag string
	}{{v1, "a"}, {v2, "b"}, {v2, "c"}, {v2, "d"}, {v2, "e"}, {v2, "f"}} {
		close(x.v.gate(x.tag))
	}
	for range 6 {
		if r := g.reply(); r.err != nil || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("reply %+v", r)
		}
	}
	within(t, "every slot given back", func() bool { return len(g.s.Lanes()) == 0 })
}

// A full member that rests while requests wait for it (it failed, or ran
// out of quota) is no longer only full: those waiting go on to the next
// member with room, as in any group.
func TestWaitFullMovesOnWhenTheMemberRests(t *testing.T) {
	fresh(t)
	v1, up1 := slowUp(t)
	v2, up2 := slowUp(t)
	one := 1
	if err := provider.Save(provider.Provider{ID: "first", Name: "First", Key: "k1", Models: []string{"m"}, Chat: up1 + "/v1", MaxConcurrency: &one}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "second", Name: "Second", Key: "k2", Models: []string{"m"}, Chat: up2 + "/v1", MaxConcurrency: &one}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "pair", Name: "Pair", Members: []string{"first/m", "second/m"}, Routing: provider.Ordered, WaitFull: true}); err != nil {
		t.Fatal(err)
	}
	g := newLaneRig(t)
	key := "first#" + provider.KeyID("k1")
	rest := "first" // a provider of one key rests as a whole

	g.send(context.Background(), "/v1/chat/completions", "group/pair", "a")
	within(t, "a at first", func() bool { return slices.Equal(v1.seen(), []string{"a"}) })
	g.send(context.Background(), "/v1/chat/completions", "group/pair", "b")
	within(t, "b queued at first", func() bool { return g.s.Lanes()[key].Waiting == 1 })

	restingUntil.Lock()
	restingUntil.m[rest] = time.Now().Add(time.Hour)
	restingUntil.note[rest] = Rest{Why: failOther, Status: 429, Key: rest}
	restingUntil.Unlock()
	t.Cleanup(func() { g.s.Unrest(rest) })
	g.s.lanes.signal()
	within(t, "b at second", func() bool { return slices.Equal(v2.seen(), []string{"b"}) })
	if l := g.s.Lanes()[key]; l.Waiting != 0 {
		t.Fatalf("first's lane = %+v, want nobody waiting", l)
	}
	close(v1.gate("a"))
	close(v2.gate("b"))
	for range 2 {
		if r := g.reply(); r.err != nil || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("reply %+v", r)
		}
	}
	within(t, "every slot given back", func() bool { return len(g.s.Lanes()) == 0 })
}
