package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// GET /api/usage?via=all folds local agents' own session-file calls (not
// through magpie) into the Overview summary, while bare /api/usage stays
// gateway-only (ming_li52905 on X).
func TestUsageRouteViaAllIncludesDirectSessionCalls(t *testing.T) {
	sandboxHome(t)
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	oldClock := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = oldClock })

	usage.Append(usage.Record{
		Time: now.Add(-15 * time.Minute), Agent: "claude", Provider: "relay",
		Model: "claude-opus-4-6", Input: 500, Output: 50, Status: 200, Session: "gw-1",
	})
	oldLogs := usage.LogCalls
	usage.LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{
			{Time: now.Add(-time.Hour), Agent: "codex", Session: "dir-1", Model: "gpt-5.4", Tokens: sessions.Tokens{Input: 1000, Output: 100}},
		}
	}
	t.Cleanup(func() { usage.LogCalls = oldLogs })

	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	get := func(path string) usageJSON {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", path, rec.Code, rec.Body.String())
		}
		var out usageJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: decode: %v", path, err)
		}
		return out
	}

	// The Overview needs the count, not the per-session rows. Its read
	// must leave every other figure and the next ordinary read alone.
	overview := func(path string) usageJSON {
		t.Helper()
		full := get(path)
		if len(full.Sessions) == 0 || full.SessionCount == 0 {
			t.Fatalf("%s: no sessions in the ordinary summary", path)
		}
		brief := get(path + "&sessions=0")
		if n := len(brief.Sessions); n != 0 {
			t.Errorf("%s: Overview received %d session rows, want none", path, n)
		}
		if !reflect.DeepEqual(get(path), full) {
			t.Errorf("%s: the ordinary summary changed", path)
		}
		full.Sessions = nil
		if !reflect.DeepEqual(brief, full) {
			t.Errorf("%s: Overview differs from the summary without session rows", path)
		}
		return brief
	}
	gw := overview("/api/usage?period=today&tz=UTC")
	if gw.Calls != 1 || gw.Input != 500 {
		t.Fatalf("gateway /api/usage: calls=%d input=%d, want 1 and 500", gw.Calls, gw.Input)
	}
	all := overview("/api/usage?period=today&tz=UTC&via=all")
	if all.Calls != 2 || all.Input != 1500 || all.Output != 150 {
		t.Fatalf("unified /api/usage?via=all: calls=%d input=%d output=%d, want 2, 1500, 150", all.Calls, all.Input, all.Output)
	}
	var foundLocal bool
	for _, m := range all.Models {
		if m.Provider == usage.UnknownProvider && m.Model == "gpt-5.4" && m.Sub == "Local session" {
			foundLocal = true
		}
	}
	if !foundLocal {
		t.Fatalf("unified /api/usage?via=all missing local session model row: %+v", all.Models)
	}
	for _, p := range all.Providers {
		if p.ID == usage.UnknownProvider {
			t.Fatalf("session-unknown must not appear in spend-card Providers: %+v", all.Providers)
		}
	}
}
