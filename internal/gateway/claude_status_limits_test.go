package gateway

import (
	"context"
	"math"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/provider"
)

// DD on Discord (#5012): Claude Code 2.1.339 and later don't load the tap
// (#9445), so no rate_limit_event came from a reply's headers, and a
// setup-token account, whose /usage can't be read, kept the card of its
// last tapped reply for days. The helper tells what Claude Code's status
// line says of the allowance on a StatusSubtype line's rate_limit_info,
// and the bridge keeps it as the account's, as it kept a
// rate_limit_event's: without ending the message that streams on.
func TestClaudeStatusLineTellsAllowance(t *testing.T) {
	five := time.Now().Add(3 * time.Hour).Unix()
	week := time.Now().Add(4 * 24 * time.Hour).Unix()
	user := "dd-" + strconv.FormatInt(time.Now().UnixNano(), 36) + "@example.com"
	owner := "claude\x00" + user
	t.Cleanup(func() { provider.ForgetClaudeLimitsForTest(user) })
	status := func(rest string) string {
		return `{"type":"system","subtype":"` + claudetui.StatusSubtype + `",` + rest + `}`
	}
	limits := func(used5, used7 float64) string {
		return status(`"rate_limit_info":{"unifiedWindows":{"five_hour":{"utilization":` + strconv.FormatFloat(used5, 'f', -1, 64) + `,"resetsAt":` + strconv.FormatInt(five, 10) +
			`},"seven_day":{"utilization":` + strconv.FormatFloat(used7, 'f', -1, 64) + `,"resetsAt":` + strconv.FormatInt(week, 10) + `}}}`)
	}
	ask := func(t *testing.T, stream bool, lines []string) string {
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
		return rec.Body.String()
	}
	kept := func(t *testing.T, want5, want7 float64) {
		t.Helper()
		got := map[string]provider.ClaudeLimit{}
		for _, l := range provider.KeptClaudeLimits(user) {
			got[l.Kind] = l
		}
		if l := got["five_hour"]; math.Abs(l.Used-want5) > 1e-9 || l.ResetsAt != five {
			t.Errorf("five_hour kept %+v, want %v resetting at %d (all %v)", l, want5, five, got)
		}
		if l := got["seven_day"]; math.Abs(l.Used-want7) > 1e-9 || l.ResetsAt != week {
			t.Errorf("seven_day kept %+v, want %v resetting at %d (all %v)", l, want7, week, got)
		}
	}
	for _, stream := range []bool{true, false} {
		t.Run("stream="+strconv.FormatBool(stream), func(t *testing.T) {
			provider.ForgetClaudeLimitsForTest(user)
			// the status line as Claude Code starts, then the reply's
			// message with the allowance told in the middle of it
			body := ask(t, stream, []string{
				status(`"usage":{}`),
				`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-sonnet-5","usage":{"input_tokens":3,"output_tokens":1}}}}`,
				`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"O"}}}`,
				limits(0.422, 0.137),
				`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"K"}}}`,
				`{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}}`,
				`{"type":"stream_event","event":{"type":"message_stop"}}`,
			})
			kept(t, 0.422, 0.137)
			// the message went on past it: its text is whole
			if !strings.Contains(body, `"K"`) && !strings.Contains(body, `"OK"`) {
				t.Errorf("the message ended at the allowance: %s", body)
			}
			// a later reply's reading takes its place
			ask(t, stream, []string{
				limits(0.5, 0.14),
				`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m2","model":"claude-sonnet-5","usage":{"input_tokens":3,"output_tokens":1}}}}`,
				`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"OK"}}}`,
				`{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}}`,
				`{"type":"stream_event","event":{"type":"message_stop"}}`,
			})
			kept(t, 0.5, 0.14)
		})
	}
}
