package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestStaleMtimeCallsAndStats verifies on every OS that once a file is cached
// (or grows while its ModTime stays pinned in the past), Calls(since) and
// StatsAt(1, now) do not drop its calls from today.
func TestStaleMtimeCallsAndStats(t *testing.T) {
	d := setupCalls(t)
	now := time.Now().Truncate(time.Second)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	yesterday := todayStart.Add(-5 * time.Hour)
	callAt1 := todayStart.Add(30 * time.Minute)
	callAt2 := todayStart.Add(90 * time.Minute)

	rollout := filepath.Join(d.codex, "sessions",
		yesterday.Format("2006"), yesterday.Format("01"), yesterday.Format("02"),
		"rollout-"+yesterday.Format("2006-01-02T15-04-05")+"-0190bbbb-1111-7222-8333-444455556666.jsonl")

	meta := fmt.Sprintf(`{"timestamp":"%s","type":"session_meta","payload":{"id":"0190bbbb-1111-7222-8333-444455556666","cwd":"/work/stale"}}`, yesterday.UTC().Format(time.RFC3339Nano))
	turn1 := fmt.Sprintf(`{"timestamp":"%s","type":"turn_context","payload":{"turn_id":"t1","cwd":"/work/stale","model":"gpt-6.3-astra","effort":"high"}}`, callAt1.Add(-time.Second).UTC().Format(time.RFC3339Nano))
	use1 := fmt.Sprintf(`{"timestamp":"%s","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":%s,"last_token_usage":%s},"rate_limits":{}}}`,
		callAt1.UTC().Format(time.RFC3339Nano), cxUse(500, 100, 0, 50, 0), cxUse(500, 100, 0, 50, 0))
	writeLines(t, rollout, meta, turn1, use1)
	if err := os.Chtimes(rollout, yesterday, yesterday); err != nil {
		t.Fatal(err)
	}

	// Full read populates callMeta and sessions.cache with Latest = callAt1.
	if got := Calls(time.Time{}); len(got) != 1 {
		t.Fatalf("Calls(all): got %d calls, want 1", len(got))
	}
	// Calls(todayStart) must keep the file because its cached latest call is today.
	if got := Calls(todayStart); len(got) != 1 || got[0].Model != "gpt-6.3-astra" {
		t.Fatalf("Calls(today) with stale ModTime: got %d calls (%+v), want 1", len(got), got)
	}
	// StatsAt(1, now) must count today's day from st.Last even though ModTime is yesterday.
	st := StatsAt(1, now)
	if len(st.Days) != 1 || st.Days[0].Date != now.Format(time.DateOnly) {
		t.Fatalf("StatsAt(1) with stale ModTime: got days %+v, want %s", st.Days, now.Format(time.DateOnly))
	}

	// Grow the file while pinning ModTime back to yesterday: Calls(today) must
	// detect the size change and re-read instead of pruning by old ModTime.
	turn2 := fmt.Sprintf(`{"timestamp":"%s","type":"turn_context","payload":{"turn_id":"t2","cwd":"/work/stale","model":"gpt-6.3-astra","effort":"high"}}`, callAt2.Add(-time.Second).UTC().Format(time.RFC3339Nano))
	use2 := fmt.Sprintf(`{"timestamp":"%s","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":%s,"last_token_usage":%s},"rate_limits":{}}}`,
		callAt2.UTC().Format(time.RFC3339Nano), cxUse(1200, 200, 0, 130, 0), cxUse(700, 100, 0, 80, 0))
	writeLines(t, rollout, meta, turn1, use1, turn2, use2)
	if err := os.Chtimes(rollout, yesterday, yesterday); err != nil {
		t.Fatal(err)
	}

	if got := Calls(todayStart); len(got) != 2 {
		t.Fatalf("Calls(today) after stale-mtime growth: got %d calls, want 2", len(got))
	}
	// CallSourcesAndCodexIdentities must expose Latest from the refreshed parse.
	sources, _ := CallSourcesAndCodexIdentities()
	found := false
	for _, s := range sources {
		if s.Path == rollout {
			found = true
			if s.Latest.Before(todayStart) {
				t.Fatalf("CallSource.Latest=%v, want >= %v", s.Latest, todayStart)
			}
		}
	}
	if !found {
		t.Fatalf("rollout %s not returned by CallSourcesAndCodexIdentities", rollout)
	}
}
