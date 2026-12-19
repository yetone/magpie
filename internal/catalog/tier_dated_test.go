package catalog

import (
	"testing"
	"time"
)

// TierTimes' fast path for a tier no rate is dated in answers as the
// lookup did, for every model tierTimes names and every spelling.
func TestTierDatedAsTierTimes(t *testing.T) {
	tiers := []string{"", "default", "priority", "flex", "auto", "ultrafast", " UltraFast ", "Priority"}
	models := []string{"gpt-6.2-astra", "openai/GPT-6.2-Sol", "gpt-6-luna", "claude-opus-5-5", ""}
	for k := range tierTimes {
		tiers = append(tiers, k[1])
		models = append(models, k[0])
	}
	times := []time.Time{{}, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)}
	for _, tier := range tiers {
		for _, m := range models {
			for _, at := range times {
				x, n := TierTimes(m, tier, at)
				if !TierDated(tier) && (x != 0 || n != -1) {
					t.Fatalf("TierDated(%q) = false, but TierTimes(%q) = %v, %d", tier, m, x, n)
				}
			}
		}
	}
	if !TierDated(" Ultrafast") || TierDated("priority") || TierDated("") {
		t.Fatal("TierDated doesn't follow tierTimes")
	}
}
