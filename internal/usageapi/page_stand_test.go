package usageapi

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// An All-time summary of a long history takes ~20s, and an open page polls
// every 5s: with a 2s TTL each poll after one finished worked out the next,
// so the page held a core for as long as it was open. A summary stands
// three times what it took, a cheap one still two seconds, and a change
// of state still shows on the next read.
func TestPageSummaryStandsForItsCost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		state := "same"
		stubPageSummary(t, func() string { return state })
		clearPageSummaries()
		t.Cleanup(clearPageSummaries)
		var calls atomic.Int32
		const took = 10 * time.Second
		summarizePage = func(usage.Period, int, *time.Location) usage.Summary {
			calls.Add(1)
			time.Sleep(took)
			return usage.Summary{Totals: usage.Totals{Calls: 1}}
		}
		pageSummary(usage.All, time.UTC)
		// polls every 5s until just before 3x its cost: the same summary
		for range 5 {
			time.Sleep(5 * time.Second)
			pageSummary(usage.All, time.UTC)
		}
		time.Sleep(pageStandRatio*took - 25*time.Second - time.Nanosecond)
		pageSummary(usage.All, time.UTC)
		if got := calls.Load(); got != 1 {
			t.Fatalf("polls within 3x a 10s summary's cost worked out %d summaries, want 1", got)
		}
		time.Sleep(time.Nanosecond)
		pageSummary(usage.All, time.UTC)
		if got := calls.Load(); got != 2 {
			t.Fatalf("a read past 3x its cost kept the old summary: %d calls", got)
		}
		// a state change still shows at once
		state = "moved"
		pageSummary(usage.All, time.UTC)
		if got := calls.Load(); got != 3 {
			t.Fatalf("a state change waited for the stand: %d calls", got)
		}
	})
}

func TestHeatmapStandsForItsCost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stubHeatmap(t, func() string { return "same" })
		clearHeatmaps()
		t.Cleanup(clearHeatmaps)
		var calls atomic.Int32
		const took = 4 * time.Second
		heatmapOf = func(context.Context, usage.Filter) (usage.Heatmap, error) {
			calls.Add(1)
			time.Sleep(took)
			return usage.Heatmap{}, nil
		}
		read := func() {
			if _, err := HeatmapContext(context.Background(), usage.Filter{Zone: time.UTC}); err != nil {
				t.Fatal(err)
			}
		}
		read()
		time.Sleep(pageStandRatio*took - time.Nanosecond)
		read()
		if got := calls.Load(); got != 1 {
			t.Fatalf("a read within 3x its cost built %d heatmaps, want 1", got)
		}
		time.Sleep(time.Nanosecond)
		read()
		if got := calls.Load(); got != 2 {
			t.Fatalf("a read past 3x its cost kept the old heatmap: %d builds", got)
		}
	})
}

func TestStandFor(t *testing.T) {
	for _, c := range []struct{ took, want time.Duration }{
		{0, usagePageSummaryTTL},
		{300 * time.Millisecond, usagePageSummaryTTL},
		{time.Second, 3 * time.Second},
		{20 * time.Second, time.Minute},
	} {
		if got := standFor(c.took); got != c.want {
			t.Errorf("standFor(%v) = %v, want %v", c.took, got, c.want)
		}
	}
}
