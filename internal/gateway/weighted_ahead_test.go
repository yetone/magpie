package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
)

// weightedAhead judges a group routed by weight by its members, as a
// provider by its keys: a member a kept conversation ran more than
// weightSlack requests further over its share than the round's pick
// gives the conversation's next turn up, one within it doesn't, and two
// keys of one member are not judged by the group's round.
func TestWeightedAheadGroupSeats(t *testing.T) {
	pool := provider.GroupPrefix + "ahead-g"
	t.Cleanup(func() { routes.Forget(pool) })
	members, weights, rests := []string{"x/m", "y/m", "z/m"}, []int{1, 1, 1}, []bool{false, false, false}
	keep := func(n int) {
		for range n {
			routes.MoveRound(pool, members[routes.Round(pool, members, weights, rests)], "x/m")
		}
	}
	seat := func(id, member string) candidate {
		return candidate{p: provider.Provider{ID: id}, seats: []wrrSeat{{round: pool, member: member}}}
	}
	kept, picked := seat("x", "x/m"), seat("y", "y/m")
	keep(15) // x 10 over its share, y and z 5 under: 15 apart
	if weightedAhead(&picked, &kept) {
		t.Fatalf("15 requests apart gave the turn up, want past %d", weightSlack)
	}
	keep(9) // 24 apart
	if !weightedAhead(&picked, &kept) {
		t.Fatalf("24 requests apart kept the turn, want past %d given up", weightSlack)
	}
	if weightedAhead(ptrTo(seat("x", "x/m")), &kept) {
		t.Fatalf("one member's own keys judged by the group's round")
	}
	if weightedAhead(&candidate{p: provider.Provider{ID: "y"}}, &kept) {
		t.Fatalf("one in no round of the kept one's judged by it")
	}
}
