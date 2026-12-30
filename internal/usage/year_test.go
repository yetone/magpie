package usage

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// An instant on New Year's Eve in UTC belongs to January in this reader's
// calendar. The failed attempt used tokens, the rejection did not and the
// MCP call has its own count. A clear applies even to a warm annual read.
func TestYearThrough(t *testing.T) {
	reportedHome(t)
	t.Cleanup(func() { clearedAs.Store(nil) })
	zone := time.FixedZone("UTC+12", 12*60*60)
	now := holdClock(t, time.Date(2026, 1, 2, 12, 0, 0, 0, zone))
	at := time.Date(2025, 12, 31, 12, 0, 0, 0, time.UTC)
	const model = "claude-opus-5-5"
	Append(Record{Time: at.Add(-time.Minute), Agent: "claude", Provider: "anthropic", Model: model, Input: 999, Status: 200})
	Append(Record{Time: at, Agent: "claude", Provider: "bad", Model: "retry", Input: 5, Status: 429, Error: "rate limited", HandedOn: true, RouteID: 4})
	Append(Record{Time: at.Add(time.Minute), Agent: "claude", Provider: "anthropic", Model: model, Input: 1000, Output: 60, CacheRead: 120, CacheWrite: 10, Status: 200, RouteID: 4, Tries: 2})
	Append(Record{Time: at.Add(2 * time.Minute), Agent: "claude", Provider: "anthropic", Model: model, Input: 900, Rejected: true, Status: 400})
	Append(Record{Time: at.Add(3 * time.Minute), Agent: "claude", Host: "hub", Requested: "tool", Kind: KindMCP, Source: SourceMCP})
	Append(Record{Time: now, Agent: "codex", Provider: "other", Model: "unpriced", Input: 7, Status: 200, Source: SourceReported})
	get := func() YearLedger {
		t.Helper()
		y, err := YearThrough(t.Context(), now, nil)
		if err != nil || len(y.Daily) != 2 {
			t.Fatalf("January 2: %d days, %v", len(y.Daily), err)
		}
		return y
	}
	y := get()
	first, second := y.Daily[0], y.Daily[1]
	if first.Calls != 1 || first.Input != 1005 || first.Output != 60 || first.Priced != 1 || first.Sources != [3]int{1, 0, 0} || second.Calls != 1 || second.Input != 7 || second.Sources != [3]int{0, 0, 1} {
		t.Fatalf("days in the reader's zone: %+v", y.Daily)
	}
	if first.MCP != 1 || y.Via.Calls != 1 || y.Via.Months[0] != y.Via.YearTools || y.Via.Months[1].Calls != 0 {
		t.Errorf("MCP counted outside January: %+v", y.Via)
	}
	if y.Models[model] == nil || y.Models[model][0] != (YearCount{Calls: 1, Tokens: 1060, Cache: 130}) || y.Agents["claude"] == nil || y.Agents["claude"][0].Tokens != 1065 || y.Providers["bad"] == nil || y.Providers["bad"][0].Calls != 0 {
		t.Error("a second charge must not count as a second request")
	}
	p, _ := RangeOf("2026-01-01", "2026-01-02")
	ledger := QueryPage(p, Filter{Zone: zone}, 0, 1).Sum
	if ledger.Calls != 2 || ledger.Input != 1012 || ledger.Unpriced != first.Unpriced+second.Unpriced || math.Abs(ledger.Cost-first.Cost-second.Cost) > 1e-9 {
		t.Errorf("does not match the Requests page: %+v, %+v", ledger, y.Daily)
	}
	if err := settings.ClearUsage("anthropic", model, at.Add(12*time.Hour)); err != nil {
		t.Fatal(err)
	}
	after := get()
	if after.Daily[0].Calls != 0 || after.Daily[0].Input != 5 || after.Models[model] != nil || after.Daily[1].Calls != 1 {
		t.Errorf("cleared calls in warm read: %+v", after.Daily)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := YearThrough(ctx, now, nil); err != context.Canceled {
		t.Errorf("canceled read: %v", err)
	}
}
