package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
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

// A held key's requests name the computers it was used on alone, not the
// others whose usage sync brings here.
func TestHeldKeyIsToldOfNoOtherComputer(t *testing.T) {
	fresh(t)
	keys, secrets := newCaller(t, "Held")
	if _, err := access.Update("limit-key", access.Change{Key: keys[0].ID, Limit: &access.Limit{Period: "day", Tokens: 1_000_000}}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	usage.Append(usage.Record{Time: now.Add(-time.Minute), Agent: "claude", Provider: "relay", Model: "m", Input: 1, Status: 200, CallerKeyID: keys[0].ID})
	day := func(id, name, key string) {
		t.Helper()
		at := now.Add(-2 * time.Minute)
		if err := usage.KeepShared(usage.SharedDay{Computer: id, Name: name, Day: at.Local().Format(time.DateOnly), Calls: []usage.SharedCall{{Record: usage.Record{
			Time: at, Agent: "alma", Provider: "office", Model: "m", Input: 1, Status: 200, CallerKeyID: key,
		}}}}); err != nil {
			t.Fatal(err)
		}
	}
	day("aaaaaaaaaaaaaaaa", "Work Mac", keys[0].ID)
	day("bbbbbbbbbbbbbbbb", "Home Mac", "")
	handler := lanGuard(New().Handler())
	for who, want := range map[string][]string{secrets[0]: {"", "Work Mac"}, "": {"", "Home Mac", "Work Mac"}} {
		r := httptest.NewRequest(http.MethodGet, "/v1/magpie/usage/requests?period=all", nil)
		r.RemoteAddr = "127.0.0.1:5000"
		if who != "" {
			r.Header.Set("x-api-key", who)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		var page usageapi.Ledger
		if err := json.Unmarshal(w.Body.Bytes(), &page); w.Code != 200 || err != nil {
			t.Fatal(w.Code, err, w.Body)
		}
		var got []string
		for _, c := range page.Computers {
			got = append(got, c.Name)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("held %v: told of %q, want %q", who != "", got, want)
		}
		if who != "" && strings.Contains(w.Body.String(), "Home Mac") {
			t.Errorf("held key told of a computer it wasn't used on: %s", w.Body)
		}
	}
}
