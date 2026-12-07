package sessions

import (
	"testing"
	"time"
)

func TestScanClaudeOuter(t *testing.T) {
	const u1 = "123e4567-e89b-42d3-a456-426614174000"
	line := []byte(`{"uuid":"` + u1 + `","type":"assistant","timestamp":"2026-09-20T12:00:00Z","message":{"model":"m","id":"1","role":"assistant","content":[{"type":"text","text":"nested \"requestId\":\"fake\" and \"cwd\":\"/bad\""}]},"requestId":"req-real","cwd":"/tmp/a\/b","entrypoint":"cli","sessionId":"sess-1","timestamp":"2026-09-20T12:05:00Z"}`)
	o, ok := scanClaudeOuter(line, true, true, true, true)
	if !ok {
		t.Fatal("scanClaudeOuter returned ok=false")
	}
	wantTS := time.Date(2026, 9, 20, 12, 5, 0, 0, time.UTC)
	if !o.hasTS || !o.ts.Equal(wantTS) {
		t.Fatalf("ts = (%v, %v), want %v", o.ts, o.hasTS, wantTS)
	}
	if o.uuid != u1 || o.reqID != "req-real" || o.cwd != "/tmp/a/b" || o.entry != "cli" || o.sessionID != "sess-1" {
		t.Fatalf("unexpected outer: %+v", o)
	}

	// Non-string first uuid must suppress later string uuid (matches gjson.GetBytes).
	nonStr := []byte(`{"uuid":123,"uuid":"` + u1 + `","requestId":null,"requestId":"late"}`)
	o2, ok := scanClaudeOuter(nonStr, false, false, true, true)
	if !ok || o2.uuid != "" || o2.reqID != "" {
		t.Fatalf("non-string first uuid/requestId mismatch: ok=%v %+v", ok, o2)
	}

	// Trailing garbage or escaped key returns ok=false so caller falls back.
	if _, ok := scanClaudeOuter([]byte(`{"uuid":"`+u1+`"} trailing`), false, false, true, false); ok {
		t.Fatal("expected ok=false on trailing garbage")
	}
	if _, ok := scanClaudeOuter([]byte(`{"u\u0075id":"`+u1+`"}`), false, false, true, false); ok {
		t.Fatal("expected ok=false on escaped key")
	}
}
