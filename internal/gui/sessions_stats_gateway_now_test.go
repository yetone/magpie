package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// Usage › Sessions lists only the sessions the range's stats name
// (renderSessions' st.keys). A gateway session's first call is in
// /api/sessions at once, so the stats asked beside it name it too: not
// the kept stats from before the call, which left the new session off the
// page until a later poll's read behind, and a Reload asked again within
// seconds found nothing new (gakiclin1 on X: Requests kept updating,
// Sessions didn't).
func TestStatsNameANewGatewaySessionAtOnce(t *testing.T) {
	sandboxHome(t)
	sessions.Reset()
	forgetStats()
	t.Cleanup(func() { settleStats(t); sessions.Reset(); forgetStats() })
	mux := http.NewServeMux()
	sessionRoutes(mux, folderOnly{})
	ask := func(path, had string) (*httptest.ResponseRecorder, []string) {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if had != "" {
			r.Header.Set("X-Magpie-Had", had)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		if w.Header().Get("X-Magpie-Same") == "1" {
			return w, nil
		}
		var v struct {
			Keys     []string `json:"keys"`
			Sessions []struct{ Agent, ID string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatalf("%s: %v %s", path, err, w.Body)
		}
		keys := v.Keys
		for _, s := range v.Sessions {
			keys = append(keys, s.Agent+":"+s.ID)
		}
		return w, keys
	}
	call := func(session string) {
		usage.Append(usage.Record{Time: time.Now(), Agent: "opencode", Session: session, Provider: "fake", Model: "m", Input: 50, Output: 5, Status: 200})
	}

	call("first")
	for _, days := range []string{"0", "7"} {
		if _, keys := ask("/api/sessions/stats?days="+days, ""); !slices.Contains(keys, "opencode:first") {
			t.Fatalf("days=%s: the first session isn't named: %v", days, keys)
		}
	}
	w, _ := ask("/api/sessions/stats?days=0", "")
	tag := w.Header().Get("X-Magpie-Tag")

	// a new conversation, the page polling again within seconds: the
	// list has it, and so do the stats, asked with the tag of the last
	call("second")
	if _, keys := ask("/api/sessions", ""); !slices.Contains(keys, "opencode:second") {
		t.Fatalf("the list doesn't have the new session: %v", keys)
	}
	w, keys := ask("/api/sessions/stats?days=0", tag)
	if w.Header().Get("X-Magpie-Same") == "1" || !slices.Contains(keys, "opencode:second") || !slices.Contains(keys, "opencode:first") {
		t.Fatalf("asked after the new session's call: same %q, keys %v", w.Header().Get("X-Magpie-Same"), keys)
	}
	if _, keys := ask("/api/sessions/stats?days=7", ""); !slices.Contains(keys, "opencode:second") {
		t.Fatalf("days=7 asked after the new session's call: %v", keys)
	}

	// kept stats older than the read-behind's bar: answered with the new
	// call too, not the old answer while the files are read again
	settleStats(t)
	statsMemo.Lock()
	for _, k := range statsMemo.m {
		k.at = time.Now().Add(-time.Minute)
	}
	statsMemo.Unlock()
	call("third")
	if _, keys := ask("/api/sessions/stats?days=0", ""); !slices.Contains(keys, "opencode:third") {
		t.Fatalf("asked while the kept stats were read again behind: %v", keys)
	}

	// nothing written since: the same stats, the same gen, the tag answered
	// the same
	settleStats(t)
	_, gen := statsForGen(0)
	w, _ = ask("/api/sessions/stats?days=0", "")
	tag = w.Header().Get("X-Magpie-Tag")
	if _, again := statsForGen(0); again != gen {
		t.Errorf("with no call written, gen %d went to %d", gen, again)
	}
	if w, _ := ask("/api/sessions/stats?days=0", tag); w.Header().Get("X-Magpie-Same") != "1" {
		t.Errorf("with no call written, asked with its own tag: same %q", w.Header().Get("X-Magpie-Same"))
	}
}

// settleStats waits for every read behind of the kept stats to end.
func settleStats(t *testing.T) {
	t.Helper()
	for range 1000 {
		busy := false
		statsMemo.Lock()
		for _, k := range statsMemo.m {
			busy = busy || k.busy
		}
		statsMemo.Unlock()
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("a read behind of the stats never ended")
}
