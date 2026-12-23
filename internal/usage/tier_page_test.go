package usage

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// tierCatalog is models.dev's bytes for gpt-6.1-sol, gpt-6.2-sol and
// claude-opus-5-5.
const tierCatalog = `{"openai":{"id":"openai","models":{` +
	`"gpt-6.1-sol":{"id":"gpt-6.1-sol","cost":{"input":2,"output":10,"cache_read":0.1,"cache_write":2.5,"tiers":[{"input":4,"output":15,"cache_read":0.2,"cache_write":5,"tier":{"type":"context","size":272000}}]},"experimental":{"modes":{"fast":{"cost":{"input":4,"output":20,"cache_read":0.2,"cache_write":5},"provider":{"body":{"service_tier":"priority"}}},"flex":{"cost":{"input":1,"output":5,"cache_read":0.05},"provider":{"body":{"service_tier":"flex"}}},"ultrafast":{"cost":{"input":12,"output":60,"cache_read":0.6,"cache_write":15},"provider":{"body":{"service_tier":"ultrafast"}}}}}},` +
	`"gpt-6.2-sol":{"id":"gpt-6.2-sol","cost":{"input":2,"output":10,"cache_read":0.1,"cache_write":2.5,"tiers":[{"input":4,"output":15,"cache_read":0.2,"cache_write":5,"tier":{"type":"context","size":272000}}]},"experimental":{"modes":{"fast":{"cost":{"input":4,"output":20,"cache_read":0.2,"cache_write":5},"provider":{"body":{"service_tier":"priority"}}},"ultrafast":{"provider":{"body":{"service_tier":"ultrafast"}}}}}}}},` +
	`"anthropic":{"id":"anthropic","models":{` +
	`"claude-opus-5-5":{"id":"claude-opus-5-5","cost":{"input":4,"output":20,"cache_read":0.2,"cache_write":5},"experimental":{"modes":{"fast":{"cost":{"input":8,"output":40,"cache_read":0.4,"cache_write":10},"provider":{"body":{"speed":"fast"},"headers":{"anthropic-beta":"fast-mode-2026-02-01"}}}}}}}}}`

// FunnyPartMent on X: the ChatGPT subscription's cost has to carry the
// long-context rate and Fast's and Ultrafast's multiples. The ledger did
// (6c31af7ad); the Requests page, its sum and the heatmap price the
// gateway's raw blocks instead (blockPricer), which asked for the price
// without the call's tier, so a Fast call there cost what a standard one
// did. Each call here is priced on the page, in the page's sum and in the
// heatmap as the ledger prices it.
func TestRequestsPagePricesTheTier(t *testing.T) {
	pageHome(t)
	if err := os.WriteFile(catalog.CachePath(), []byte(tierCatalog), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	pt, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	change := time.Date(2027, 3, 1, 0, 0, 0, 0, pt)
	now := holdClock(t, change.Add(2*time.Hour))
	before, after := change.Add(-time.Hour), change.Add(time.Hour)

	std := func(in, out int) float64 { return (float64(in)*2 + float64(out)*10) / 1e6 }
	long := func(in, out int) float64 { return (float64(in)*4 + float64(out)*15) / 1e6 }
	opus := func(in, out int) float64 { return (float64(in)*4 + float64(out)*20) / 1e6 }
	// each call has its own input count, which names it on the page
	calls := []struct {
		name                   string
		prov, model, sent, srv string
		at                     time.Time
		in, out                int
		want                   float64
	}{
		{"Codex Fast", "codex", "gpt-6.1-sol", "priority", "", now.Add(-time.Minute), 1000, 100, 2 * std(1000, 100)},
		{"Codex standard", "codex", "gpt-6.1-sol", "", "", now.Add(-time.Minute), 1001, 100, std(1001, 100)},
		{"Codex sent default", "codex", "gpt-6.1-sol", "default", "", now.Add(-time.Minute), 1002, 100, std(1002, 100)},
		{"Codex Ultrafast", "codex", "gpt-6.1-sol", "ultrafast", "", now.Add(-time.Minute), 1003, 100, 6 * std(1003, 100)},
		{"Codex long context", "codex", "gpt-6.1-sol", "", "", now.Add(-time.Minute), 300_000, 100, long(300_000, 100)},
		{"Codex long context, Fast", "codex", "gpt-6.1-sol", "priority", "", now.Add(-time.Minute), 300_001, 100, 2 * long(300_001, 100)},
		{"API Fast run at the default tier", "openai", "gpt-6.1-sol", "priority", "default", now.Add(-time.Minute), 1004, 100, std(1004, 100)},
		{"API Fast served", "openai", "gpt-6.1-sol", "priority", "priority", now.Add(-time.Minute), 1005, 100, 2 * std(1005, 100)},
		{"API flex", "openai", "gpt-6.1-sol", "flex", "flex", now.Add(-time.Minute), 1006, 100, std(1006, 100) / 2},
		// one model and tier on two days of its dated rate: a memo of the
		// price that leaves the day out prices both alike
		{"Codex Ultrafast in the promotion", "codex", "gpt-6.2-sol", "ultrafast", "", before, 1007, 100, 3 * std(1007, 100)},
		{"Codex Ultrafast from March 1st", "codex", "gpt-6.2-sol", "ultrafast", "", after, 1008, 100, 6 * std(1008, 100)},
		{"Claude fast", "anthropic", "claude-opus-5-5", "fast", "", now.Add(-time.Minute), 1009, 100, 2 * opus(1009, 100)},
		{"Claude standard", "anthropic", "claude-opus-5-5", "", "", now.Add(-time.Minute), 1010, 100, opus(1010, 100)},
	}
	var total float64
	want := map[int]float64{}
	names := map[int]string{}
	for _, c := range calls {
		Append(Record{Time: c.at, Agent: "codex", Provider: c.prov, Model: c.model, TierSent: c.sent, TierServed: c.srv, Input: c.in, Output: c.out, Status: 200})
		want[c.in], names[c.in] = c.want, c.name
		total += c.want
	}

	ledger, _, _ := Ledger(All, Filter{})
	for _, r := range ledger {
		if math.Abs(r.Cost-want[r.Input]) > 1e-9 {
			t.Errorf("%s: the ledger prices it %v, want %v", names[r.Input], r.Cost, want[r.Input])
		}
	}
	page := QueryPage(All, Filter{}, 0, 50)
	if len(page.Rows) != len(calls) {
		t.Fatalf("the page has %d rows, want %d", len(page.Rows), len(calls))
	}
	for _, r := range page.Rows {
		if !r.Priced || math.Abs(r.Cost-want[r.Input]) > 1e-9 {
			t.Errorf("%s: the Requests page prices it %v (priced %v), want %v", names[r.Input], r.Cost, r.Priced, want[r.Input])
		}
	}
	if math.Abs(page.Sum.Cost-total) > 1e-9 {
		t.Errorf("the Requests page's sum is %v, want %v", page.Sum.Cost, total)
	}
	var heat float64
	for _, d := range HeatmapOf(Filter{}).Days {
		heat += d.Cost
	}
	if math.Abs(heat-total) > 1e-9 {
		t.Errorf("the heatmap's days cost %v, want %v", heat, total)
	}
	if got := LedgerOf(All, Filter{}).Sum.Cost; math.Abs(got-total) > 1e-9 {
		t.Errorf("LedgerOf's sum is %v, want %v", got, total)
	}
}
