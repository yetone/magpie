package usage

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// SourcesStamp stays while nothing a summary reads is written, and moves
// with a call logged, a session file written and a clear; a range or a
// rolling window has none.
func TestSourcesStampMovesWithEverySource(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC))
	Append(Record{Time: now, Agent: "codex", Provider: "openai", Model: "m", Input: 10, Status: 200})
	stamp := func() uint64 {
		t.Helper()
		s, ok := SourcesStamp(Today, time.UTC)
		if !ok {
			t.Fatal("no stamp for Today")
		}
		return s
	}
	first := stamp()
	SummarizeAllTopIn(Today, 10, time.UTC)
	if stamp() != first {
		t.Fatal("the stamp moved with nothing written")
	}
	last := first
	moved := func(what string) {
		t.Helper()
		if s := stamp(); s == last {
			t.Fatalf("%s left the stamp as it was", what)
		} else {
			last = s
		}
	}
	Append(Record{Time: now, Agent: "codex", Provider: "openai", Model: "m", Input: 20, Status: 200})
	moved("a call logged")
	p := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-p", "s.jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(`{"type":"assistant","timestamp":"2026-09-30T11:00:00Z","sessionId":"s","requestId":"r","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1}}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	moved("a session file written")
	if err := settings.ClearUsage("", "", now); err != nil {
		t.Fatal(err)
	}
	moved("a clear")
	for _, p := range []Period{Period("2026-09-01..2026-09-30"), Period(lastSep + "24h0m0s")} {
		if _, ok := SourcesStamp(p, time.UTC); ok {
			t.Fatalf("%s has a stamp", p)
		}
	}
}
