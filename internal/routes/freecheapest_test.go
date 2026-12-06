package routes

import (
	"slices"
	"testing"
	"time"
)

// aaron0x10 on X: free quota first, of the free the one lost soonest; no
// free one left, the cheapest paid one, and of paid ones that cost the
// same the one whose quota is lost soonest. Neither Free quota by expiry
// (the paid as Smart orders them) nor Cheapest first (free plans priced
// as any other) did it alone.
func TestFreeCheapestSpendsFreeThenCheapest(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
	seats := []Seat{
		// renews soonest of all and dearest: Smart's first, here the
		// last paid one
		{Key: "dear", Known: true, Used: 10, Soon: []time.Time{at(1)}, Priced: true, Cost: 15},
		{Key: "same-late", Known: true, Used: 10, Soon: []time.Time{at(90)}, Priced: true, Cost: 3},
		{Key: "free-late", Known: true, FreePlan: true, Used: 40, Soon: []time.Time{at(72)}, Priced: true, Cost: 3},
		{Key: "unpriced", Known: true, Used: 10, Soon: []time.Time{at(2)}},
		{Key: "same-soon", Known: true, Used: 50, Lapse: at(20), Priced: true, Cost: 3 + 1e-9},
		{Key: "free-soon", Known: true, Free: true, Used: 70, Lapse: at(20), Priced: true},
		{Key: "same-untold", Priced: true, Cost: 3},
		{Key: "cheapest", Priced: true, Cost: 0.6},
		{Key: "free-spent", FreePlan: true, Spent: true, Soon: []time.Time{at(3)}},
		{Key: "paid-spent", Known: true, Used: 100, Soon: []time.Time{at(4)}, Priced: true, Cost: 0.1},
	}
	var got []string
	for _, i := range Apply(FreeCheapest, "group/x", seats) {
		got = append(got, seats[i].Key)
	}
	want := []string{"free-soon", "free-late", "cheapest", "same-soon", "same-late", "same-untold", "dear", "unpriced", "free-spent", "paid-spent"}
	if !slices.Equal(got, want) {
		t.Fatalf("Free, then cheapest ordered %v, want %v", got, want)
	}
	if s := Builtin["free-cheap"]; s.Order == nil || !s.ByFree || !s.ByPlan || !s.ByPrice {
		t.Fatalf("free-cheap isn't registered weighing free, plan and price: %+v", s)
	}
}

// Free quota by expiry, which shares its parts with Free, then cheapest,
// still orders its paid seats as Smart does, not by price.
func TestFreeExpiringPaidStillSmart(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	seats := []Seat{
		{Key: "cheap-late", Known: true, Used: 10, Soon: []time.Time{now.Add(90 * time.Hour)}, Priced: true, Cost: 1},
		{Key: "dear-soon", Known: true, Used: 10, Soon: []time.Time{now.Add(time.Hour)}, Priced: true, Cost: 9},
		{Key: "free", Known: true, FreePlan: true, Used: 10},
	}
	if got := Apply(FreeExpiring, "group/x", seats); !slices.Equal(got, []int{2, 1, 0}) {
		t.Fatalf("Free quota by expiry: %v, want the free one, then Smart's", got)
	}
	if got := Apply(FreeCheapest, "group/x", seats); !slices.Equal(got, []int{2, 0, 1}) {
		t.Fatalf("Free, then cheapest: %v, want the free one, then the cheaper", got)
	}
}
