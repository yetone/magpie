package gui

import (
	"math"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/usage"
)

func TestSavedProofIncludes1hCacheWriteCountAndRate(t *testing.T) {
	cheap := catalog.Price{Input: 1.0, Output: 5.0, CacheRead: 0.1, CacheWrite: 1.25, CacheWrite1h: 2.0}
	dearPrice := catalog.Price{Input: 2.0, Output: 10.0, CacheRead: 0.2, CacheWrite: 2.5, CacheWrite1h: 4.0}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	rec := usage.Record{
		Time:         now,
		Provider:     "anthropic",
		Model:        "claude-sonnet-4-5",
		Input:        100_000,
		Output:       5_000,
		CacheRead:    30_000,
		CacheWrite:   100_000, // 20k 5m + 80k 1h
		CacheWrite1h: 80_000,
	}
	cost := rec.CostAt(cheap)
	alone := rec.CostAt(dearPrice)

	var pr *savedProof
	pr = pr.add(rec, &cheap, cost, alone)
	pr.done("g1", usage.Period("7d"), dear{name: "Group 1", price: dearPrice}, groupSaving{
		Calls: 1, Cost: cost, Alone: alone, Member: "anthropic/claude-opus-4-5",
	})

	if pr.Price.CacheWrite1h != 4.0 {
		t.Fatalf("baseline price.cache_write_1h = %v, want 4.0", pr.Price.CacheWrite1h)
	}
	if len(pr.Members) != 1 || pr.Members[0].CacheWrite1h != 80_000 || pr.Members[0].Price == nil || pr.Members[0].Price.CacheWrite1h != 2.0 {
		t.Fatalf("member proof missing 1h data: %+v", pr.Members)
	}
	if len(pr.Recent) != 1 || pr.Recent[0].CacheWrite1h != 80_000 {
		t.Fatalf("recent proof missing 1h count: %+v", pr.Recent)
	}

	// Recompute member cost and baseline cost solely from exported proof fields.
	m := pr.Members[0]
	cw5m := float64(m.CacheWrite - m.CacheWrite1h)
	cw1h := float64(m.CacheWrite1h)
	recomputedCost := (float64(m.Input)*m.Price.Input + float64(m.Output)*m.Price.Output +
		float64(m.CacheRead)*m.Price.CacheRead + cw5m*m.Price.CacheWrite + cw1h*m.Price.CacheWrite1h) / 1e6
	recomputedAlone := (float64(m.Input)*pr.Price.Input + float64(m.Output)*pr.Price.Output +
		float64(m.CacheRead)*pr.Price.CacheRead + cw5m*pr.Price.CacheWrite + cw1h*pr.Price.CacheWrite1h) / 1e6
	if math.Abs(recomputedCost-m.Cost) > 1e-9 || math.Abs(recomputedAlone-m.Alone) > 1e-9 {
		t.Fatalf("proof does not reconcile: recomputed=(%.6f, %.6f) reported=(%.6f, %.6f)", recomputedCost, recomputedAlone, m.Cost, m.Alone)
	}
}
