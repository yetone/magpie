package usage

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/sessions"
)

// Calls on Tencent Hy's free models are counted at $0 on the Usage page's
// ledger and request log, and calls on hy4-preview at hy4's price, as
// Tencent sold it; before, hy4-free, hy4-flash-free and hy4-preview calls
// had tokens and no cost (lingran7031 on X). Another vendor's -free or
// -preview id no catalog prices stays unpriced.
func TestHyFreeAndPreviewCallsPriced(t *testing.T) {
	pageHome(t)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "tencent-tokenhub":{"id":"tencent-tokenhub","models":{
	    "hy4":{"id":"hy4","canonical_model_id":"tencent/hy4","cost":{"input":0.834,"output":2.501,"cache_read":0.042}}}}}`), 0o600)
	catalog.Reset()
	now := holdClock(t, time.Date(2026, 12, 21, 12, 0, 0, 0, time.Local))
	tok := sessions.Tokens{Input: 400000, CacheRead: 500000, Output: 100000}
	old := LogCalls
	LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{
			{Time: now.Add(-time.Hour), Agent: "workbuddy", Session: "w1", Model: "hy4-free", Tokens: tok},
			{Time: now.Add(-time.Hour), Agent: "workbuddy", Session: "w1", Model: "hy4flash-free", Tokens: tok},
			{Time: now.Add(-2 * time.Hour), Agent: "opencode", Session: "o1", Model: "hy4-flash-free", Tokens: tok},
			{Time: now.Add(-2 * time.Hour), Agent: "workbuddy", Session: "w1", Model: "hy4-preview", Tokens: tok},
			{Time: now.Add(-3 * time.Hour), Agent: "workbuddy", Session: "w1", Model: "glm-5-free", Tokens: tok},
			{Time: now.Add(-3 * time.Hour), Agent: "workbuddy", Session: "w1", Model: "glm-5-preview", Tokens: tok},
		}
	}
	t.Cleanup(func() { LogCalls = old })
	at := Today.Since(now).Add(time.Second)
	Append(Record{Time: at, Agent: "claude-code", Provider: "aihubmix", Model: "hy4-preview", Requested: "aihubmix/hy4-preview",
		Served: "hy4-preview", Input: 400000, CacheRead: 500000, Output: 100000, Status: 200})

	// 0.4M x $0.834 + 0.5M x $0.042 + 0.1M x $2.501
	const preview = 0.3336 + 0.021 + 0.2501
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	rows, total, _ := Ledger(Month, Filter{})
	seen := map[string]int{}
	for _, r := range rows {
		seen[r.Model]++
		switch r.Model {
		case "hy4-free", "hy4flash-free", "hy4-flash-free":
			if !r.Priced || r.Cost != 0 {
				t.Errorf("ledger %s (%s): priced %v cost %v; want free, $0", r.Model, r.Provider, r.Priced, r.Cost)
			}
		case "hy4-preview":
			if !r.Priced || !near(r.Cost, preview) {
				t.Errorf("ledger %s (%s): priced %v cost %v; want hy4's $%v", r.Model, r.Provider, r.Priced, r.Cost, preview)
			}
		case "glm-5-free", "glm-5-preview":
			if r.Priced {
				t.Errorf("ledger %s: priced at %v; want unpriced", r.Model, r.Cost)
			}
		}
	}
	if seen["hy4-free"] != 1 || seen["hy4flash-free"] != 1 || seen["hy4-flash-free"] != 1 || seen["hy4-preview"] != 2 ||
		seen["glm-5-free"] != 1 || seen["glm-5-preview"] != 1 {
		t.Fatalf("ledger rows %+v", rows)
	}
	if total.Unpriced != 2 || !near(total.Cost, 2*preview) {
		t.Errorf("ledger total: cost %v unpriced %d; want %v and 2", total.Cost, total.Unpriced, 2*preview)
	}
	p := QueryPage(Today, Filter{}, 0, 20)
	var logged int
	for _, r := range p.Rows {
		switch r.Model {
		case "hy4-free", "hy4flash-free", "hy4-flash-free":
			logged++
			if !r.Priced || r.Cost != 0 {
				t.Errorf("request log %s (%s): priced %v cost %v; want free, $0", r.Model, r.Provider, r.Priced, r.Cost)
			}
		case "hy4-preview":
			logged++
			if !r.Priced || !near(r.Cost, preview) {
				t.Errorf("request log %s (%s): priced %v cost %v; want $%v", r.Model, r.Provider, r.Priced, r.Cost, preview)
			}
		}
	}
	if logged != 5 {
		t.Fatalf("request log rows %+v", p.Rows)
	}
}
