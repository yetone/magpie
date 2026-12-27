package usage

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// A plugin's word for what a call cost is taken when a call could have
// cost it: two of 1e308 sum to no number, and a page with one of those in
// it can't be written.
func TestOutsideCallCostThatIsNone(t *testing.T) {
	sum := 0.0
	for _, c := range []struct {
		cost float64
		want bool
	}{{0, true}, {0.00415, true}, {900, true}, {1e308, false}, {1e308, false}, {-1, false}, {math.NaN(), false}} {
		r := outsideRecord("cursor", "u1", "me", plugin.OutsideCall{RID: "ev", T: time.Now().UnixMilli(), Model: "m", In: 1, Cost: &c.cost})
		if (r.OwnCost != nil) != c.want {
			t.Errorf("a cost of %v: %v, want taken: %v", c.cost, r.OwnCost, c.want)
		}
		if r.OwnCost != nil {
			sum += *r.OwnCost
		}
	}
	if _, err := json.Marshal(sum); err != nil {
		t.Error(err)
	}
}
