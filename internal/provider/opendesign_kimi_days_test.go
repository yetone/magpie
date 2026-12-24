package provider_test

import (
	"math"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// Days of Open Design's Kimi K3.2 Flash recorded while magpie had no price
// for it are shown at Kimi's published price after the update, and count
// toward a key's money limit (gaubeebangeel on X asked whether it is priced).
func TestOpenDesignKimiFlashDaysRepriced(t *testing.T) {
	const kimi, eco, cost = "kimi-k3.2-flash", "kimi-k3.2-flash-eco", 0.3 + 1.2
	m := newMachine(t, 0)
	for d := range ledgerDays {
		for i, model := range []string{kimi, eco} {
			usage.Append(usage.Record{RouteID: int64(10000*(i+1) + d), Time: callsAt(d).Add(time.Duration(10+i) * time.Minute), Agent: "pi", Provider: "opendesign", Model: model, Requested: "opendesign/" + model, Input: 1e6, Output: 1e6, Status: 200, ProviderKeyID: "kid"})
		}
	}
	none := counted{Calls: ledgerDays, Tokens: 2e6 * ledgerDays, Unpriced: ledgerDays}
	priced := counted{Calls: ledgerDays, Tokens: 2e6 * ledgerDays, Cost: ledgerDays * cost}
	was := m.start("v0.1.1", "before Kimi", false).Then
	is := m.start("v0.1.2", "now", false)
	if was.Models[kimi] != none {
		t.Errorf("before: %+v, want %+v", was.Models[kimi], none)
	}
	if is.Then.Models[kimi] != priced {
		t.Errorf("updated: %+v, want %+v", is.Then.Models[kimi], priced)
	}
	// no page of the vendor's names an ECO of it, so nobody has said its price
	if got := is.Then.Models[eco]; got != none {
		t.Errorf("%s: %+v, want %+v", eco, got, none)
	}
	for i, s := range is.Then.places() {
		b := was.places()[i].got
		if s.got.Unpriced != b.Unpriced-ledgerDays || math.Abs(s.got.Cost-b.Cost-ledgerDays*cost) > 1e-6 {
			t.Errorf("%s: %+v, was %+v", s.at, s.got, b)
		}
	}
	// the key's last 30 days
	if got := is.First.Capped - was.Capped; math.Abs(got-30*cost) > 1e-6 {
		t.Errorf("a money limit counts $%v more, want $%v", got, 30*cost)
	}
}
