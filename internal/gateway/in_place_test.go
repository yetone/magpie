package gateway

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func candsOf(ids ...string) []candidate {
	cs := make([]candidate, 0, len(ids)+4) // room after them, for a shared append to show
	for _, id := range ids {
		cs = append(cs, candidate{p: provider.Provider{ID: id}, model: "m-" + id, rest: id})
	}
	return cs
}

func placedIDs(cs []candidate) []string {
	var ids []string
	for i := range cs {
		ids = append(ids, cs[i].p.ID)
	}
	return ids
}

func wantPlaced(t *testing.T, what string, cs []candidate, want ...string) {
	t.Helper()
	if got := placedIDs(cs); !slices.Equal(got, want) {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

// The candidate moved is the copy given, which may have its provider's new
// address, and the list it is moved in, which the trace may hold, stays as
// it is.
func TestMovedToLeavesTheListAlone(t *testing.T) {
	cands := candsOf("a", "b", "c", "d")
	c := cands[2]
	c.p.Chat = "http://new"
	ahead := movedTo(cands, 2, 0, &c)
	wantPlaced(t, "ahead", ahead, "c", "a", "b", "d")
	if ahead[0].p.Chat != "http://new" {
		t.Errorf("moved the list's copy, not the one given: %q", ahead[0].p.Chat)
	}
	wantPlaced(t, "last", movedTo(cands, 0, 3, &cands[0]), "b", "c", "d", "a")
	wantPlaced(t, "the list", cands, "a", "b", "c", "d")
	if cands[2].p.Chat != "" {
		t.Error("the list's own candidate was given the new address")
	}
}

// Two lists made longer from one don't share the place after it.
func TestWithLastIsACopy(t *testing.T) {
	cands, more := candsOf("a", "b"), candsOf("x", "y")
	x, y := withLast(cands, &more[0]), withLast(cands, &more[1])
	wantPlaced(t, "the first", x, "a", "b", "x")
	wantPlaced(t, "the second", y, "a", "b", "y")
	wantPlaced(t, "the list", cands, "a", "b")
	wantPlaced(t, "alone", more[1].alone(), "y")
}

func TestProviderLastKeepsTheOrder(t *testing.T) {
	cands := candsOf("a", "b", "a", "c", "a", "d")
	for i := range cands {
		cands[i].rest = string(rune('0' + i))
	}
	providerLast(cands, "a")
	wantPlaced(t, "a's last", cands, "b", "c", "d", "a", "a", "a")
	var at string
	for i := range cands {
		at += cands[i].rest
	}
	if at != "135024" {
		t.Errorf("order %s, want 135024", at)
	}
}

// Those left out as too small are asked after all, but for one that rests,
// and how the request's trace says they were left out stays as it is.
func TestSmallAfterAllLeavesOutTheResting(t *testing.T) {
	small := candsOf("sa1", "sa2", "sa3")
	smallW := []Weighed{{ID: "sa1", Window: 8}, {ID: "sa2", Window: 9}, {ID: "sa3", Window: 10}}
	key := small[1].restKey()
	restingUntil.Lock()
	restingUntil.m[key] = time.Now().Add(time.Hour)
	restingUntil.note[key] = Rest{Why: failOther, Status: 500, Key: key}
	restingUntil.Unlock()
	defer func() {
		restingUntil.Lock()
		delete(restingUntil.m, key)
		delete(restingUntil.note, key)
		restingUntil.Unlock()
	}()
	next, nextW := smallAfterAll(small, smallW)
	wantPlaced(t, "asked after all", next, "sa1", "sa3")
	if len(nextW) != 2 || nextW[0].ID != "sa1" || nextW[1].ID != "sa3" || nextW[0].Window != 0 || nextW[1].Window != 0 {
		t.Errorf("weighed %+v", nextW)
	}
	if smallW[0].Window != 8 || smallW[2].Window != 10 {
		t.Errorf("the trace's own were changed: %+v", smallW)
	}
	if next, nextW := smallAfterAll(small, smallW[:2]); len(next) != 2 || nextW != nil {
		t.Errorf("not weighed each: %d, %d", len(next), len(nextW))
	}
}

func TestSomeOfAndAnyOpen(t *testing.T) {
	if someOf(nil, func(*int) bool { return true }) || !someOf([]int{1, 2}, func(n *int) bool { return *n == 2 }) || someOf([]int{1}, func(n *int) bool { return *n == 2 }) {
		t.Error("someOf")
	}
	shut := []Weighed{{Barred: true}, {Held: true}, {Capped: 1}, {StandIn: true}}
	if anyOpen(shut) {
		t.Error("each was left out for good, one is said open")
	}
	if !anyOpen(append(shut, Weighed{ID: "w"})) {
		t.Error("the one left out as too small isn't said open")
	}
}

func idsOf(cs []candidate) string {
	var b strings.Builder
	for i := range cs {
		b.WriteString(cs[i].rest)
	}
	return b.String()
}

// indexOf, lessThose, firstTo and movedOne give what the slices functions
// they stand in for gave, and leave the list they are given as it was, the
// room after it included.
func TestListsInPlaceLeaveTheListAlone(t *testing.T) {
	is := func(id string) func(*candidate) bool {
		return func(c *candidate) bool { return strings.Contains(id, c.rest) }
	}
	cs := candsOf("a", "b", "c", "d")
	room := cs[:cap(cs)]
	same := func(what string) {
		t.Helper()
		if idsOf(room) != "abcd" {
			t.Fatalf("%s wrote into the list: %q", what, idsOf(room))
		}
	}
	if at := indexOf(cs, is("c")); at != 2 {
		t.Errorf("indexOf c = %d", at)
	}
	if at := indexOf(cs, is("x")); at != -1 {
		t.Errorf("indexOf x = %d", at)
	}
	for gone, want := range map[string]string{"x": "abcd", "a": "bcd", "bc": "ad", "d": "abc", "abcd": ""} {
		left := lessThose(cs, is(gone))
		if idsOf(left) != want {
			t.Errorf("without %s: %q, want %q", gone, idsOf(left), want)
		}
		if gone == "x" && &left[0] != &cs[0] {
			t.Error("a list nothing goes from was copied")
		}
		if gone == "abcd" && left != nil {
			t.Error("a list with nothing left isn't nil")
		}
		left = append(left, candidate{rest: "z"}) // must not land in cs's room
		if gone != "x" {
			left[0].rest = "y"
		}
		same("lessThose " + gone)
	}
	for from := range cs {
		for to := range cs {
			got := movedOne(cs, from, to)
			want := []byte("abcd")
			one := want[from]
			want = slices.Insert(slices.Delete(want, from, from+1), to, one)
			if idsOf(got) != string(want) {
				t.Errorf("movedOne %d to %d: %q, want %q", from, to, idsOf(got), want)
			}
			got[0].rest = "y"
			same("movedOne")
		}
		if got, want := idsOf(firstTo(cs, from)), idsOf(movedOne(cs, from, 0)); got != want {
			t.Errorf("firstTo %d: %q, want %q", from, got, want)
		}
	}
}

// withKeyOn's candidate is made in the list: every field is this key's, with
// nothing left of what the room after the list held.
func TestWithKeyOnLeavesNothingOver(t *testing.T) {
	p := provider.Provider{ID: "box", Name: "Box", Key: "k0", Models: []string{"m"}}
	k := provider.KeyOn{KeyAccount: provider.KeyAccount{Key: "k1", Name: "one"}, Of: 2, Rank: 3}
	held := &capHold{}
	fresh := withKeyOn(nil, &p, &k, "m", held, true)
	dirty := candsOf("a", "b")
	dirty[:3][2] = candidate{
		p:     provider.Provider{ID: "old", Name: "Old", Chat: "old", Models: []string{"old"}, Off: true},
		model: "old", rest: "old", rank: 9, size: 7, effort: "old", levels: []string{"old"},
		media: true, decides: true, fast: true, ultra: true,
	}
	over := withKeyOn(dirty, &p, &k, "m", held, true)
	if len(over) != 3 || !reflect.DeepEqual(over[2], fresh[0]) {
		t.Errorf("over an older entry: %+v, want %+v", over[len(over)-1], fresh[0])
	}
	c := &fresh[0]
	if c.p.ID != "box" || c.p.Key != "k1" || c.model != "m" || c.rest != "box#"+provider.KeyID("k1") || c.rank != 3 || c.capped != held || !c.pastCap {
		t.Errorf("candidate = %+v", *c)
	}
	if p.Key != "k0" {
		t.Error("the provider was written to")
	}
}

// A list restLast finds in order is given back as it is, not copied. One it
// reorders is its own, stable within each place, and the caller's stays.
func TestRestLastInPlace(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mine := func(cs []candidate) planned {
		pl := planned{order: make([]Weighed, len(cs))}
		for i := range cs {
			pl.order[i].Provider = cs[i].rest
		}
		return pl
	}
	cs := candsOf("rl-a", "rl-b", "rl-c", "rl-d")
	pl := mine(cs)
	out, got := restLast(cs, pl)
	if &out[0] != &cs[0] || &got.order[0] != &pl.order[0] {
		t.Error("a list already in order was copied")
	}
	for _, i := range []int{0, 2} {
		key := cs[i].restKey()
		restingUntil.Lock()
		restingUntil.m[key] = time.Now().Add(time.Minute)
		restingUntil.Unlock()
		t.Cleanup(func() { restingUntil.Lock(); delete(restingUntil.m, key); restingUntil.Unlock() })
	}
	pl = mine(cs)
	out, got = restLast(cs, pl)
	if idsOf(out) != "rl-brl-drl-arl-c" {
		t.Errorf("order %q", idsOf(out))
	}
	for i := range out {
		if got.order[i].Provider != out[i].rest || (got.order[i].Rest != nil) != (i > 1) {
			t.Errorf("row %d is %s's (rest %v), candidate %s", i, got.order[i].Provider, got.order[i].Rest, out[i].rest)
		}
	}
	if idsOf(cs) != "rl-arl-brl-crl-d" {
		t.Errorf("the caller's list became %q", idsOf(cs))
	}
}

// Of those that lack the model the resting go last, so that each is asked
// in turn when all of them do (#1235).
func TestRestLastPutsTheRestingLackersLast(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	cs := candsOf("rk-a", "rk-b", "rk-c")
	for i := range cs {
		noteLacks(&cs[i], time.Now())
		t.Cleanup(func() { forgetLacks(cs[i].restID(), false) })
	}
	key := cs[0].restKey()
	restingUntil.Lock()
	restingUntil.m[key] = time.Now().Add(time.Minute)
	restingUntil.Unlock()
	t.Cleanup(func() { restingUntil.Lock(); delete(restingUntil.m, key); restingUntil.Unlock() })
	out, got := restLast(cs, planned{order: make([]Weighed, len(cs))})
	wantPlaced(t, "all lack it, the first rests", out, "rk-b", "rk-c", "rk-a")
	if got.order[2].Rest == nil {
		t.Error("the last row isn't the resting one's")
	}
}

// A provider the usage caps don't hold hands its request to a fallback that
// they don't hold either.
func TestAFallbackPassesTheCapsToo(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "fb", Name: "Fb", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	for _, passed := range []bool{true, false} {
		asked := 0
		planFallback(&provider.Provider{ID: "up", CapsPassed: passed}, "fb/m", provider.Chat, nil, &planned{}, map[string]bool{},
			func(p *provider.Provider, model string, _ bool) []candidate {
				asked++
				if p.ID != "fb" || model != "m" || p.CapsPassed != passed {
					t.Errorf("added %s/%s, past the caps %v, want %v", p.ID, model, p.CapsPassed, passed)
				}
				return nil
			})
		if asked != 1 {
			t.Errorf("added %d times", asked)
		}
	}
}
