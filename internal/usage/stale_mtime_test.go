package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// TestStaleMtimeQueryPageToday verifies on every OS that QueryPage(Today)
// includes today's calls from a session file whose ModTime remained on
// yesterday once cached, after live growth with unchanged ModTime, after
// partial trim eviction, and after reloading from requests-v1.bin.
func TestStaleMtimeQueryPageToday(t *testing.T) {
	pageHome(t)
	least := requestDiskLeast
	requestDiskLeast = 1
	t.Cleanup(func() { requestDiskLeast = least })

	now := holdClock(t, time.Date(2026, 12, 13, 9, 0, 0, 0, time.Local))
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	yesterday := todayStart.Add(-5 * time.Hour)

	dir := filepath.Join(sessions.CodexDir(), "sessions", "2026", "12", "12")
	rollout := filepath.Join(dir, "rollout-2026-12-12T19-00-00-stale1.jsonl")

	writeLines := func(calls []struct {
		id  string
		at  time.Time
		in  int
		out int
	}) {
		t.Helper()
		lines := []any{
			map[string]any{"timestamp": yesterday.UTC().Format(time.RFC3339Nano), "type": "session_meta",
				"payload": map[string]any{"id": "stale1", "session_id": "native-stale1", "source": "cli"}},
		}
		for _, c := range calls {
			lines = append(lines,
				map[string]any{"timestamp": c.at.Add(-time.Second).UTC().Format(time.RFC3339Nano), "type": "turn_context",
					"payload": map[string]any{"turn_id": "turn-" + c.id, "model": "gpt-6.3-astra", "effort": "high"}},
				map[string]any{"timestamp": c.at.UTC().Format(time.RFC3339Nano), "type": "token_usage_record", "payload": map[string]any{
					"response_id": c.id, "session_id": "native-stale1", "thread_id": "stale1", "turn_id": "turn-" + c.id,
					"usage": map[string]int{
						"input_tokens": c.in, "cached_input_tokens": 0, "cache_write_input_tokens": 0,
						"output_tokens": c.out, "reasoning_output_tokens": 0, "total_tokens": c.in + c.out,
					},
				}},
			)
		}
		var data []byte
		for _, line := range lines {
			b, err := json.Marshal(line)
			if err != nil {
				t.Fatal(err)
			}
			data = append(data, b...)
			data = append(data, '\n')
		}
		if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(rollout, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(rollout, yesterday, yesterday); err != nil {
			t.Fatal(err)
		}
	}

	writeLines([]struct {
		id  string
		at  time.Time
		in  int
		out int
	}{
		{"r-y", yesterday.Add(time.Hour), 100, 10},
		{"r-t1", todayStart.Add(90 * time.Minute), 200, 20},
	})

	// 1. Cold QueryPage(Today): Codex summary refresh exposes Latest >= todayStart.
	p1 := QueryPage(Today, Filter{}, 0, 50)
	if p1.Total != 1 || p1.Sum.Input != 200 || p1.Sum.Output != 20 {
		t.Fatalf("cold QueryPage(Today): total=%d input=%d output=%d; want total=1 input=200 output=20",
			p1.Total, p1.Sum.Input, p1.Sum.Output)
	}

	// 2. Grow rollout while ModTime stays pinned to yesterday.
	writeLines([]struct {
		id  string
		at  time.Time
		in  int
		out int
	}{
		{"r-y", yesterday.Add(time.Hour), 100, 10},
		{"r-t1", todayStart.Add(90 * time.Minute), 200, 20},
		{"r-t2", todayStart.Add(150 * time.Minute), 300, 30},
	})
	p2 := QueryPage(Today, Filter{}, 0, 50)
	if p2.Total != 2 || p2.Sum.Input != 500 || p2.Sum.Output != 50 {
		t.Fatalf("warm QueryPage(Today) after stale-mtime growth: total=%d input=%d output=%d; want total=2 input=500 output=50",
			p2.Total, p2.Sum.Input, p2.Sum.Output)
	}

	// 3. Partial trim eviction (bound > 0) keeps evicted metadata so Today still sees it.
	requestCache.Lock()
	requestCache.trim(1)
	requestCache.pages = map[pageKey]RequestPage{}
	requestCache.Unlock()
	p3 := QueryPage(Today, Filter{}, 0, 50)
	if p3.Total != 2 || p3.Sum.Input != 500 {
		t.Fatalf("post-trim QueryPage(Today): total=%d input=%d; want total=2 input=500", p3.Total, p3.Sum.Input)
	}

	// 4. Full restart from requests-v1.bin (drop all in-memory state, keep disk cache).
	// Also test a Claude file (not refreshed by codexIdentitiesOf) that depends purely
	// on requests-v1.bin diskKnown after ForgetPages + sessions.Reset.
	claudePath := filepath.Join(sessions.ClaudeDir(), "projects", "-p", "stale-claude.jsonl")
	if err := os.MkdirAll(filepath.Dir(claudePath), 0o700); err != nil {
		t.Fatal(err)
	}
	ccLine := `{"type":"assistant","timestamp":"` + todayStart.Add(2*time.Hour).UTC().Format(time.RFC3339Nano) + `","sessionId":"stale-claude","requestId":"req-1","message":{"id":"msg-1","model":"claude-sonnet-5","usage":{"input_tokens":77,"output_tokens":7}}}` + "\n"
	if err := os.WriteFile(claudePath, []byte(ccLine), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(claudePath, yesterday, yesterday); err != nil {
		t.Fatal(err)
	}
	// Populate requests-v1.bin via All (which reads the stale-mtime Claude file).
	allPage := QueryPage(All, Filter{}, 0, 50)
	if allPage.Total != 4 {
		t.Fatalf("QueryPage(All): total=%d, want 4", allPage.Total)
	}
	requestDiskSaves.Wait()

	// Drop all in-memory caches and reset sessions; requests-v1.bin must tell
	// QueryPage(Today) that BOTH the Codex rollout and Claude transcript have
	// today's calls even though both have ModTime == yesterday.
	ForgetPages()
	sessions.Reset()
	reloaded := QueryPage(Today, Filter{}, 0, 50)
	if reloaded.Total != 3 || reloaded.Sum.Input != 577 || reloaded.Sum.Output != 57 {
		t.Fatalf("reloaded QueryPage(Today) from requests-v1.bin: total=%d input=%d output=%d; want total=3 input=577 output=57",
			reloaded.Total, reloaded.Sum.Input, reloaded.Sum.Output)
	}
}
