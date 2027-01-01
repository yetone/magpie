package sessions

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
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

func TestDateOfCacheMatchesFormat(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		ny = time.FixedZone("EST", -5*3600)
	}
	orig := testZone.Load()
	defer func() {
		testZone.Store(orig)
		local.Store(nil)
		lastDate.Store(nil)
	}()
	if got := dateOf(time.Time{}); got != "" {
		t.Fatalf("dateOf(zero) = %q, want empty", got)
	}
	for _, loc := range []*time.Location{time.UTC, ny, time.FixedZone("UTC+8", 8*3600)} {
		testZone.Store(loc)
		local.Store(nil)
		samples := []time.Time{
			time.Date(2026, 3, 8, 1, 30, 0, 0, loc), // US DST spring-forward
			time.Date(2026, 3, 8, 6, 45, 0, 0, loc),
			time.Date(2026, 3, 8, 23, 59, 59, 999_999_999, loc),
			time.Date(2026, 3, 9, 0, 0, 0, 0, loc),
			time.Date(2026, 11, 1, 0, 30, 0, 0, loc), // US DST fall-back
			time.Date(2026, 11, 1, 1, 30, 0, 0, loc),
			time.Date(2026, 11, 1, 23, 59, 59, 0, loc),
			time.Date(2026, 11, 2, 0, 0, 0, 0, loc),
		}
		for _, ts := range samples {
			want := ts.In(loc).Format(time.DateOnly)
			if got := dateOf(ts); got != want {
				t.Errorf("loc=%v ts=%v: got %q, want %q", loc, ts, got, want)
			}
		}
	}
	// Warm hit allocates nothing.
	ts := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	testZone.Store(time.UTC)
	local.Store(nil)
	_ = dateOf(ts)
	if allocs := testenv.AllocsPerRun(50, func() {
		if dateOf(ts) != "2026-12-07" {
			t.Fatal("mismatch")
		}
	}); allocs != 0 {
		t.Errorf("cached dateOf allocated %.1f times, want 0", allocs)
	}
}

func TestCCUsageInPlaceAndScanClaudeCall(t *testing.T) {
	usageCases := [][]byte{
		[]byte(`{}`),
		[]byte(`{"input_tokens":12,"output_tokens":34,"cache_read_input_tokens":56,"cache_creation_input_tokens":78,"cache_creation":{"ephemeral_5m_input_tokens":5,"ephemeral_1h_input_tokens":6},"service_tier":"standard"}`),
		[]byte(`{"input_tokens":null,"cache_creation":null,"extra":[1,true,false,null,{"a":"b\n"}]}`),
		[]byte(`{"input_tokens":0,"output_tokens":-1}`),
		[]byte(`{"Input_Tokens":9}`),
		[]byte(`{"input_tokens":1.5}`),
		[]byte(`{"input_tokens":01}`),
		[]byte(`{"cache_creation":{},"cache_creation":{"ephemeral_5m_input_tokens":1}}`),
		[]byte(`{"input_tokens":1} trailing`),
		[]byte(`{"input_tokens":`),
	}
	for _, raw := range usageCases {
		var got, want ccUsageFields
		gerr := ccDecodeUsage(raw, &got)
		werr := json.Unmarshal(raw, &want)
		if (gerr == nil) != (werr == nil) {
			t.Errorf("ccDecodeUsage(%s): err=%v, stdlib err=%v", raw, gerr, werr)
			continue
		}
		if gerr == nil && !reflect.DeepEqual(got, want) {
			t.Errorf("ccDecodeUsage(%s) = %+v, want %+v", raw, got, want)
		}
	}

	callCases := [][]byte{
		[]byte(`{"uuid":"u1","type":"assistant","timestamp":"2026-12-07T10:00:00Z","sessionId":"s1","requestId":"r1","cwd":"/tmp/x","entrypoint":"cli","isApiErrorMessage":false,"effort":"high","perTurnEffort":null,"message":{"id":"m1","model":"claude-sonnet-4-5","content":[{"type":"text","text":"big \"quoted\" payload"}],"usage":{"input_tokens":10,"output_tokens":20,"cache_creation":{"ephemeral_5m_input_tokens":3,"ephemeral_1h_input_tokens":4},"credits":1.25}}}`),
		[]byte(`{"uuid":"u2","type":"assistant","cwd":"C:\\Users\\dev","error":{"type":"rate_limit"},"message":{"id":"m2","model":"m","usage":null}}`),
		[]byte(`{"uuid":"u3","type":"assistant","effort":"high","effort":null,"message":{"id":"m3","model":"m"}}`),
		[]byte(`{"Type":"assistant","message":{"ID":"m4"}}`),
		[]byte(`{"uuid":"u4","type":"assistant","bad":`),
	}
	for _, raw := range callCases {
		var got, want ccCall
		gerr := ccDecode(raw, &got)
		_, werr := ccDecodeLess(raw, &want)
		if (gerr == nil) != (werr == nil) {
			t.Errorf("ccDecode(%s): err=%v, ccDecodeLess err=%v", raw, gerr, werr)
			continue
		}
		if gerr == nil && !reflect.DeepEqual(got, want) {
			t.Errorf("ccDecode(%s) = %+v, want %+v", raw, got, want)
		}
	}
}

func TestCodexTitleFastParser(t *testing.T) {
	lines := [][]byte{
		[]byte(`{"id":"t1","thread_name":"Fix login timeout","updated_at":"2026-12-07T10:20:30Z"}`),
		[]byte(`{"id":"t2","thread_name":"  multi   space\ttitle  ","updated_at":"2026-12-07T10:20:30.123456Z"}`),
		[]byte(`{"id":"t3","thread_name":"中文 标题","updated_at":"2026-12-07T10:20:30+08:00"}`),
		[]byte(`{"id":"t4","thread_name":"no date","updated_at":null}`),
		[]byte(`{"id":"t5","thread_name":"bad date","updated_at":"2026-02-30T00:00:00Z"}`),
	}
	for _, line := range lines {
		var want struct {
			ID      string    `json:"id"`
			Name    string    `json:"thread_name"`
			Updated time.Time `json:"updated_at"`
		}
		werr := json.Unmarshal(line, &want)
		id, name, upd, ok := parseCodexTitleRow(line)
		if werr != nil {
			if ok {
				t.Errorf("expected ok=false for %s", line)
			}
			continue
		}
		if ok && (id != want.ID || name != want.Name || !upd.Equal(want.Updated)) {
			t.Errorf("parseCodexTitleRow(%s) = (%q,%q,%v), want (%q,%q,%v)", line, id, name, upd, want.ID, want.Name, want.Updated)
		}
	}
}
