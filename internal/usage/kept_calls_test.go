package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// naibo303 on Discord: a session deleted on the Sessions page took what its
// calls spent out of Usage. The Requests page, the ledger and the direct
// summary count the same after Delete, after Delete forever, and once after
// Restore.
func TestDeletedSessionStaysInUsage(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 11, 26, 12, 0, 0, 0, time.Local))
	const sid = "3c9a1f0e-5b2d-4e7a-8c6f-1d0e9b8a7c65"
	var lines []string
	for i := range 3 {
		at := now.Add(time.Duration(i-10) * time.Minute).UTC()
		lines = append(lines,
			fmt.Sprintf(`{"type":"user","message":{"role":"user","content":"go on"},"uuid":"u%d","timestamp":%q,"parentUuid":null,"isSidechain":false,"cwd":"/Users/me/proj","sessionId":%q,"userType":"external","entrypoint":"cli","version":"2.1.0"}`,
				i, at.Add(-15*time.Second).Format(time.RFC3339Nano), sid),
			fmt.Sprintf(`{"type":"assistant","uuid":"a%d","timestamp":%q,"message":{"id":"msg_kept%d","type":"message","role":"assistant","model":"claude-opus-5-5","stop_reason":"end_turn","stop_sequence":null,"content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":0}},"parentUuid":"u%d","isSidechain":false,"cwd":"/Users/me/proj","sessionId":%q,"userType":"external","entrypoint":"cli","version":"2.1.0"}`,
				i, at.Format(time.RFC3339Nano), i, 100+i, 20+i, 1000*(i+1), i, sid))
	}
	dir := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "-Users-me-proj")
	os.MkdirAll(dir, 0o700)
	file := filepath.Join(dir, sid+".jsonl")
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	last := now.Add(-8 * time.Minute)
	os.Chtimes(file, last, last)
	os.Chtimes(dir, last, last)
	sessions.Reset()

	type seen struct{ page, pageTokens, ledger, direct int }
	look := func() seen {
		p := QueryPage(All, Filter{}, 0, 100)
		return seen{p.Sum.Calls, p.Sum.Input + p.Sum.Output + p.Sum.CacheRead, len(LedgerOf(All, Filter{}).Rows), Direct(All).Totals.Calls}
	}
	before := look()
	if before.page != 3 || before.ledger != 3 || before.direct != 3 {
		t.Fatalf("before: %+v, want 3 calls each", before)
	}
	tr, err := sessions.Delete("claude", sid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("the file wasn't moved")
	}
	if got := look(); got != before {
		t.Fatalf("after Delete: %+v, want %+v", got, before)
	}
	if _, err := sessions.Restore(tr.Key); err != nil {
		t.Fatal(err)
	}
	if got := look(); got != before {
		t.Fatalf("after Restore: %+v, want %+v", got, before)
	}
	if tr, err = sessions.Delete("claude", sid); err != nil {
		t.Fatal(err)
	}
	if err := sessions.Purge(tr.Key); err != nil {
		t.Fatal(err)
	}
	sessions.Reset()
	if got := look(); got != before {
		t.Fatalf("after Delete forever: %+v, want %+v", got, before)
	}
}
