package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// The summary is the gateway's calls alone. The request ledger is the
// complete view, and its totals and agent split include the agents' own
// calls read from their session files even when limit=1 limits the rows
// returned (zane668, #8311).
func TestUsageSummaryIsGatewayOnlyAndRequestsIncludeSessions(t *testing.T) {
	fresh(t)
	now := time.Now()
	usage.Append(usage.Record{
		Time: now.Add(-time.Minute), Agent: "local", Provider: "relay", Model: "gateway-model",
		Input: 10, Output: 2, Status: 200, Session: "mixed-session",
	})
	var sessionReads atomic.Int32
	oldCalls := usage.LogCalls
	usage.LogCalls = func(time.Time) []sessions.Call {
		sessionReads.Add(1)
		return []sessions.Call{{
			Time: now.Add(-2 * time.Minute), Agent: "claude", Session: "mixed-session",
			Model: "claude-opus-5-5", Tokens: sessions.Tokens{Input: 100, Output: 20},
		}}
	}
	t.Cleanup(func() { usage.LogCalls = oldCalls })

	handler := lanGuard(New().Handler())
	get := func(path string, into any) {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.RemoteAddr = "127.0.0.1:5000"
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, response.Code, response.Body.String())
		}
		if err := json.Unmarshal(response.Body.Bytes(), into); err != nil {
			t.Fatalf("%s: %v\n%s", path, err, response.Body.String())
		}
	}

	var summary usageapi.Usage
	get("/v1/magpie/usage?period=all", &summary)
	if summary.Calls != 1 || len(summary.Agents) != 1 || summary.Agents[0].ID != "local" {
		t.Fatalf("summary included session-file calls: %+v", summary)
	}
	if len(summary.Sessions) != 1 || summary.Sessions[0].Agent != "local" {
		t.Fatalf("summary sessions included session-file calls: %+v", summary.Sessions)
	}
	if sessionReads.Load() != 0 {
		t.Fatal("the gateway summary read the agents' session files")
	}

	var ledger usageapi.Ledger
	get("/v1/magpie/usage/requests?period=all&q=mixed-session&limit=1", &ledger)
	if ledger.Total != 2 || ledger.Calls != 2 || ledger.Through.Calls != 1 || ledger.Direct.Calls != 1 {
		t.Fatalf("complete totals: total=%d calls=%d through=%+v direct=%+v", ledger.Total, ledger.Calls, ledger.Through, ledger.Direct)
	}
	if sessionReads.Load() == 0 {
		t.Fatal("the complete request ledger did not read the agents' session files")
	}
	if len(ledger.Rows) != 1 {
		t.Fatalf("limit=1 returned %d rows", len(ledger.Rows))
	}
	agents := map[string]int{}
	for _, share := range ledger.By["agent"] {
		agents[share.ID] = share.Calls
	}
	if agents["local"] != 1 || agents["claude"] != 1 {
		t.Fatalf("agent split: %+v", ledger.By["agent"])
	}
}
