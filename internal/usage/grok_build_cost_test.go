package usage

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/sessions"
)

// Grok Build's own calls, which its usage.json names by xAI's serving name
// of the model (grok-4.7-build), are counted at the model's price on the
// Usage page's ledger and request log, and so is a gateway call recorded
// under that name; before, they had tokens and no cost (lingran7031 on X).
// The price is taken as the rows are read, so calls read before are
// priced too. Another vendor's -build id stays unpriced.
func TestGrokBuildCallsPriced(t *testing.T) {
	pageHome(t)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "xai":{"id":"xai","models":{
	    "grok-4.7":{"id":"grok-4.7","cost":{"input":2,"output":6,"cache_read":0.5}}}},
	  "openai":{"id":"openai","models":{
	    "gpt-5.5":{"id":"gpt-5.5","cost":{"input":5,"output":30,"cache_read":0.5}}}}}`), 0o600)
	catalog.Reset()
	now := holdClock(t, time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local))
	// the reporter's shape: Grok Build's usage.json, 97708 input of which
	// 82304 read from the cache, 435 output; Grok Build's own cost for it
	// is 745700000 ticks, $0.07457
	tok := sessions.Tokens{Input: 97708 - 82304, CacheRead: 82304, Output: 435}
	old := LogCalls
	LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{
			{Time: now.Add(-time.Hour), Agent: "grok", Session: "g1", Model: "grok-4.7-build", Tokens: tok},
			{Time: now.Add(-2 * time.Hour), Agent: "grok", Session: "g1", Model: "gpt-5.5-build", Tokens: tok},
		}
	}
	t.Cleanup(func() { LogCalls = old })
	at := Today.Since(now).Add(time.Second)
	Append(Record{Time: at, Agent: "claude-code", Provider: "grok", Model: "grok-4.7-build", Requested: "grok/grok-4.7-build",
		Served: "grok-4.7-build", Input: 15404, CacheRead: 82304, Output: 435, Status: 200})

	const want = 0.07457
	near := func(a float64) bool { return math.Abs(a-want) < 1e-9 }
	rows, total, _ := Ledger(Month, Filter{})
	var build, other int
	for _, r := range rows {
		switch r.Model {
		case "grok-4.7-build":
			build++
			if !r.Priced || !near(r.Cost) {
				t.Errorf("ledger %s (%s): priced %v cost %v; want $%v", r.Model, r.Provider, r.Priced, r.Cost, want)
			}
		case "gpt-5.5-build":
			other++
			if r.Priced {
				t.Errorf("ledger gpt-5.5-build: priced at %v; want unpriced", r.Cost)
			}
		}
	}
	if build != 2 || other != 1 {
		t.Fatalf("ledger rows %+v", rows)
	}
	if total.Unpriced != 1 || math.Abs(total.Cost-2*want) > 1e-9 {
		t.Errorf("ledger total: cost %v unpriced %d; want %v and 1", total.Cost, total.Unpriced, 2*want)
	}
	p := QueryPage(Today, Filter{}, 0, 10)
	var seen int
	for _, r := range p.Rows {
		if r.Model != "grok-4.7-build" {
			continue
		}
		seen++
		if !r.Priced || !near(r.Cost) {
			t.Errorf("request log %s (%s): priced %v cost %v; want $%v", r.Model, r.Provider, r.Priced, r.Cost, want)
		}
	}
	if seen == 0 {
		t.Fatalf("request log rows %+v", p.Rows)
	}
}

// Grok Build's fast mode, grok-4.7-build-fast, is counted at twice the
// model's price on the Usage page's ledger and request log, as Grok Build's
// own model list sells it ("Fast variant. 2x the price."), from its
// usage.json and from a gateway call alike; before, a fast call had tokens
// and no cost (lingran7031 on X). A -build suffix xAI gives no price for
// (grok-4.7-build-mini) stays unpriced.
func TestGrokBuildFastCallsPriced(t *testing.T) {
	pageHome(t)
	os.WriteFile(catalog.CachePath(), []byte(`{
	  "xai":{"id":"xai","models":{
	    "grok-4.7":{"id":"grok-4.7","cost":{"input":2,"output":6,"cache_read":0.5}}}}}`), 0o600)
	catalog.Reset()
	now := holdClock(t, time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local))
	// the reporter's shape on the fast model: grok-4.7 bills it $0.07457
	tok := sessions.Tokens{Input: 97708 - 82304, CacheRead: 82304, Output: 435}
	old := LogCalls
	LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{
			{Time: now.Add(-time.Hour), Agent: "grok", Session: "g1", Model: "grok-4.7-build-fast", Tokens: tok},
			{Time: now.Add(-2 * time.Hour), Agent: "grok", Session: "g1", Model: "grok-4.7-build-mini", Tokens: tok},
		}
	}
	t.Cleanup(func() { LogCalls = old })
	at := Today.Since(now).Add(time.Second)
	Append(Record{Time: at, Agent: "claude-code", Provider: "grok", Model: "grok-4.7-build-fast", Requested: "grok/grok-4.7-build-fast",
		Served: "grok-4.7-build-fast", Input: 15404, CacheRead: 82304, Output: 435, Status: 200})

	const want = 2 * 0.07457
	near := func(a float64) bool { return math.Abs(a-want) < 1e-9 }
	rows, total, _ := Ledger(Month, Filter{})
	var fast, mini int
	for _, r := range rows {
		switch r.Model {
		case "grok-4.7-build-fast":
			fast++
			if !r.Priced || !near(r.Cost) {
				t.Errorf("ledger %s (%s): priced %v cost %v; want $%v", r.Model, r.Provider, r.Priced, r.Cost, want)
			}
		case "grok-4.7-build-mini":
			mini++
			if r.Priced {
				t.Errorf("ledger grok-4.7-build-mini: priced at %v; want unpriced", r.Cost)
			}
		}
	}
	if fast != 2 || mini != 1 {
		t.Fatalf("ledger rows %+v", rows)
	}
	if total.Unpriced != 1 || math.Abs(total.Cost-2*want) > 1e-9 {
		t.Errorf("ledger total: cost %v unpriced %d; want %v and 1", total.Cost, total.Unpriced, 2*want)
	}
	p := QueryPage(Today, Filter{}, 0, 10)
	var seen int
	for _, r := range p.Rows {
		if r.Model != "grok-4.7-build-fast" {
			continue
		}
		seen++
		if !r.Priced || !near(r.Cost) {
			t.Errorf("request log %s (%s): priced %v cost %v; want $%v", r.Model, r.Provider, r.Priced, r.Cost, want)
		}
	}
	if seen == 0 {
		t.Fatalf("request log rows %+v", p.Rows)
	}
}
