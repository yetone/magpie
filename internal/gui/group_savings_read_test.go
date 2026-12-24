package gui

import (
	"fmt"
	"math/rand/v2"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// savingsCalls logs n calls of the week before now, the last of them its
// newest: most through a group of savingsFixtureAt, priced, of no known
// price, failed over, refused or cancelled, a few stamped tomorrow.
func savingsCalls(rng *rand.Rand, n int, now time.Time) {
	refs := []string{"group/mix", "group/mix:high", "group/solo", "group/gone", "cheap/m-cheap"}
	members := [][2]string{{"cheap", "m-cheap"}, {"dear", "m-dear"}, {"free", "m-free"}, {"odd", "m-odd"}}
	for i := range n {
		m := members[rng.IntN(len(members))]
		r := usage.Record{Requested: refs[rng.IntN(len(refs))], Provider: m[0], Model: m[1], Agent: "claude",
			Input: rng.IntN(300_000), Output: rng.IntN(9_000), CacheRead: rng.IntN(300_000), CacheWrite: rng.IntN(9_000),
			Status: 200, Time: now.Add(-time.Duration(rng.IntN(40*24*60)) * time.Minute)}
		switch rng.IntN(20) {
		case 0:
			r.HandedOn = true
		case 1:
			r.Status, r.Input, r.Output, r.CacheRead, r.CacheWrite = 499, 0, 0, 0, 0
		case 2:
			r.Time = now.AddDate(0, 0, 1)
		}
		if i == n-1 {
			r.Time = now
		}
		usage.Append(r)
	}
}

// A reading that goes on from the last one gives what one of every call
// gives, to the last digit: whatever was logged between them, at a new
// price, on the next day, and after the log was cleared.
func TestSavingsContinuedAreWhole(t *testing.T) {
	y, m, d := time.Now().Date()
	now := time.Date(y, m, d, 12, 0, 0, 0, time.Local)
	savingsFixtureAt(t, now)
	rng := rand.New(rand.NewPCG(7, 12))
	periods := []usage.Period{usage.Today, usage.Week, usage.Month, usage.All}
	continued := 0
	check := func(step string) {
		t.Helper()
		for _, p := range periods {
			routingSaved.Lock()
			last := routingSaved.out[p]
			got := savedLocked(now, p)
			if last != nil && got != last && got.own == last.own {
				continued++
			}
			routingSaved.Unlock()
			out, proofs, groups := savingsWhole(now, p)
			for what, pair := range map[string][2]any{"saving": {got.out, out}, "groups": {got.groups, groups}, "proofs": {derefProofs(got.proofs), derefProofs(proofs)}} {
				if !reflect.DeepEqual(pair[0], pair[1]) {
					t.Fatalf("%s, %s: %s\n got %.900s\nwant %.900s", step, p, what, fmt.Sprintf("%+v", pair[0]), fmt.Sprintf("%+v", pair[1]))
				}
			}
		}
	}
	check("first")
	for i := range 40 {
		step := fmt.Sprintf("step %d", i)
		now = now.Add(time.Duration(61+rng.IntN(60)) * time.Second)
		switch {
		case i == 14: // the priciest member's price, and a cheaper one's
			set := settings.Load()
			for ref, out := range map[string]float64{"dear/m-dear": 50, "cheap/m-cheap": 3} {
				mp := set.ModelPrices[ref]
				mp.Output = new(out)
				set.ModelPrices[ref] = mp
			}
			if err := settings.Save(set); err != nil {
				t.Fatal(err)
			}
			step += ", a new price"
		case i == 22:
			now = now.AddDate(0, 0, 1)
			step += ", the next day"
		case i == 30:
			if err := os.Remove(usage.Path()); err != nil {
				t.Fatal(err)
			}
			step += ", the log cleared"
		}
		// a call or two, or more than the log's block of 512 rows
		n := 1 + rng.IntN(3)
		if i%4 == 1 {
			n = 200 + rng.IntN(700)
		}
		savingsCalls(rng, n, now)
		check(step)
	}
	if continued < 80 {
		t.Fatalf("%d of the readings went on from the last one", continued)
	}
}

func derefProofs(in map[string]*savedProof) map[string]savedProof {
	out := map[string]savedProof{}
	for id, pr := range in {
		out[id] = *pr
	}
	return out
}

// A new call has the calls of its block weighed, not the period's again:
// a month of 50,000 was read, priced and weighed once a minute while
// magpie was in use. What was answered before it stays as it was.
func TestSavingsWeighOnlyNewCalls(t *testing.T) {
	y, m, d := time.Now().Date()
	now := time.Date(y, m, d, 12, 0, 0, 0, time.Local)
	savingsFixtureAt(t, now)
	rng := rand.New(rand.NewPCG(3, 4))
	savingsCalls(rng, 5000, now)
	weighed := func(at time.Time) (int64, *savedReading) {
		before := savedWeighed.Load()
		routingSaved.Lock()
		defer routingSaved.Unlock()
		r := savedLocked(at, usage.Month)
		return savedWeighed.Load() - before, r
	}
	n, first := weighed(now)
	if n < 3000 {
		t.Fatalf("%d calls weighed at first", n)
	}
	was, whole := fmt.Sprintf("%+v %+v", first.out, first.groups), derefProofs(first.proofs)
	mix := *first.proofs["mix"].clone()
	for i := range 5 {
		at := now.Add(time.Duration(i+1) * 61 * time.Second)
		usage.Append(usage.Record{Requested: "group/mix", Provider: "cheap", Model: "m-cheap", Input: 1_000_000, Status: 200, Time: at})
		n, r := weighed(at)
		if n > 600 {
			t.Fatalf("%d calls weighed for a new one", n)
		}
		if got, want := r.groups["mix"].Calls, first.groups["mix"].Calls+i+1; got != want {
			t.Fatalf("%d calls of mix, want %d", got, want)
		}
	}
	// a call each minute doesn't put off what no Stamp shows: every call is
	// weighed again savedRebuild after they were
	at := now.Add(savedRebuild + time.Second)
	usage.Append(usage.Record{Requested: "group/mix", Provider: "cheap", Model: "m-cheap", Input: 1_000_000, Status: 200, Time: at})
	if n, _ := weighed(at); n < 3000 {
		t.Fatalf("savedRebuild on: %d calls weighed", n)
	}
	if is := fmt.Sprintf("%+v %+v", first.out, first.groups); is != was || !reflect.DeepEqual(whole["mix"], mix) {
		t.Fatal("the first answer changed with the later calls")
	}
}

// A price set within the minute the groups' priciest members are kept is
// what a period first read after it is priced by.
func TestSavingsReadAtThePriceSet(t *testing.T) {
	y, m, d := time.Now().Date()
	now := time.Date(y, m, d, 12, 0, 0, 0, time.Local)
	savingsFixtureAt(t, now)
	was := routingSavings(now, usage.Month).Cost
	set := settings.Load()
	mp := set.ModelPrices["cheap/m-cheap"]
	mp.Input = new(*mp.Input * 2)
	set.ModelPrices["cheap/m-cheap"] = mp
	if err := settings.Save(set); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Second)
	got := routingSavings(now, usage.All)
	want, _, _ := savingsWhole(now, usage.All)
	if got.Cost != want.Cost || got.Cost <= was {
		t.Fatalf("cost %v, want %v (the month was %v at the old price)", got.Cost, want.Cost, was)
	}
}

// What is answered of a group is apart from what goes on being counted.
func TestSavedProofCloneIsApart(t *testing.T) {
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	r := usage.Record{Time: at, Provider: "a", Model: "m", Input: 10}
	pr := (*savedProof)(nil).add(r, &catalog.Price{Input: 1}, 1, 2)
	c := pr.clone()
	want := fmt.Sprintf("%+v %v", c.Recent, *c.Members[0].Price)
	r.Time = at.Add(time.Minute)
	pr.add(r, &catalog.Price{Input: 5}, 1, 2).latest()
	if got := fmt.Sprintf("%+v %v", c.Recent, *c.Members[0].Price); got != want || c.Members[0].Calls != 1 {
		t.Fatalf("%s, %d calls\nwant %s", got, c.Members[0].Calls, want)
	}
	if len(pr.Recent) != 2 || pr.Members[0].Calls != 2 || pr.Members[0].Price.Input != 5 {
		t.Fatalf("the counted one: %+v", pr)
	}
}
