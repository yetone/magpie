package gateway

import (
	"context"
	"net/http/httptest"
	"net/textproto"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// gakiclin1 on X: a Claude subscription's reply said
// anthropic-ratelimit-unified-5h-reset and -utilization, never the
// window's -status, which Anthropic sends beside them. Each window's
// status is said as Claude Code told it: the window's own, or the info's
// status on the window it is about (rateLimitType, the representative
// claim). A status not told is left off, never made up.
func TestClaudeSubscriptionReplySaysEachWindowsStatus(t *testing.T) {
	five := strconv.FormatInt(time.Now().Add(3*time.Hour).Unix(), 10)
	week := strconv.FormatInt(time.Now().Add(4*24*time.Hour).Unix(), 10)
	user := "status-" + strconv.FormatInt(time.Now().UnixNano(), 36) + "@example.com"
	owner := "claude\x00" + user
	answer := []string{
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-sonnet-5","usage":{"input_tokens":3,"output_tokens":1}}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"OK"}}}`,
		`{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}}`,
		`{"type":"stream_event","event":{"type":"message_stop"}}`,
	}
	ask := func(t *testing.T, stream bool, lines []string) *httptest.ResponseRecorder {
		t.Helper()
		s := New()
		start := func(_ context.Context, req *Request) (*subscriptionRun, <-chan Event, error) {
			run := &subscriptionRun{bridge: s.subscription, token: "st", pending: map[string]chan mcpToolResult{}}
			run.owner.Store(&owner)
			events := run.attach()
			go run.readOutput(strings.NewReader(strings.Join(lines, "\n") + "\n"))
			return run, events, nil
		}
		body := `{"model":"claude-sonnet-5","max_tokens":100,"stream":` + strconv.FormatBool(stream) + `,"messages":[{"role":"user","content":"hi"}]}`
		rec := httptest.NewRecorder()
		var u Usage
		if code, msg := s.serveSubscription(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, "Claude Code", "claude-sonnet-5", owner, []byte(body), &u, start); code != 200 {
			t.Fatalf("%d %s", code, msg)
		}
		return rec
	}
	event := func(info string) string { return `{"type":"rate_limit_event","rate_limit_info":` + info + `}` }
	says := func(t *testing.T, rec *httptest.ResponseRecorder, want map[string]string) {
		t.Helper()
		for k, v := range want {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s: %q, want %q (headers %v)", k, got, v, rec.Header())
			}
			if _, set := rec.Header()[textproto.CanonicalMIMEHeaderKey(k)]; v == "" && set {
				t.Errorf("%s is said where it should be left off", k)
			}
		}
	}
	const h5, h7 = "anthropic-ratelimit-unified-5h-", "anthropic-ratelimit-unified-7d-"
	for _, stream := range []bool{true, false} {
		t.Run("stream="+strconv.FormatBool(stream), func(t *testing.T) {
			// each window tells its own, as Claude Code does from the
			// reply's -5h-status and -7d-status
			says(t, ask(t, stream, append([]string{event(`{"status":"allowed_warning","rateLimitType":"five_hour","utilization":0.86,"resetsAt":` + five +
				`,"unifiedWindows":{"five_hour":{"utilization":0.86,"resetsAt":` + five + `,"status":"allowed_warning","surpassedThreshold":0.75},"seven_day":{"utilization":0.2,"resetsAt":` + week + `,"status":"allowed"}}}`)}, answer...)),
				map[string]string{h5 + "status": "allowed_warning", h5 + "utilization": "0.86", h5 + "reset": five, h7 + "status": "allowed", h7 + "reset": week})
			// a turn that tells nothing says what is kept
			says(t, ask(t, stream, answer), map[string]string{h5 + "status": "allowed_warning", h7 + "status": "allowed"})
			// the info's status is the window's it is about; the week,
			// told without one, has none
			says(t, ask(t, stream, append([]string{event(`{"status":"allowed","rateLimitType":"five_hour","resetsAt":` + five +
				`,"unifiedWindows":{"five_hour":{"utilization":0.3,"resetsAt":` + five + `},"seven_day":{"utilization":0.21,"resetsAt":` + week + `}}}`)}, answer...)),
				map[string]string{h5 + "status": "allowed", h5 + "utilization": "0.3", h7 + "status": "", h7 + "utilization": "0.21"})
			// told with no status at all, and one Claude Code takes none
			// of, the kept one isn't said either
			says(t, ask(t, stream, append([]string{event(`{"status":"bogus","isUsingOverage":false,"unifiedWindows":{"five_hour":{"utilization":0.31,"resetsAt":` + five + `,"status":"bogus"},"seven_day":{"utilization":0.21,"resetsAt":` + week + `}}}`)}, answer...)),
				map[string]string{h5 + "status": "", h5 + "utilization": "0.31", h7 + "status": ""})
		})
	}
}
