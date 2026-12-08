package gateway

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// #9148: a reply may arrive before start returns, but only a usage event
// for the run's account can confirm the turns included in its reading
func TestClaudeReadingClaim(t *testing.T) {
	reset := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
	for _, tc := range []struct {
		name, info string
		want       int
	}{
		{"usage", `{"status":"allowed","rateLimitType":"five_hour","utilization":0.4,"resetsAt":` + reset + `}`, 3},
		{"rejected", `{"status":"rejected","rateLimitType":"five_hour","resetsAt":` + reset + `}`, 3},
		{"unknown window", `{"rateLimitType":"unknown","utilization":0.4}`, 0},
		{"overage only", `{"isUsingOverage":false}`, 0},
		{"no usage", `{}`, 0},
		{"no event", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			const who = "claude-reading"
			s.lanes.turns = map[string]int{who: 3}
			ctx := withReadClaim(context.Background(), s.lanes.began(who))
			// A turn ending after the request began is outside its reading
			s.lanes.turns[who] = 4
			owner := "claude\x00claim-" + strings.ReplaceAll(tc.name, " ", "-") + "@example.com"
			start := func(_ context.Context, req *Request) (*subscriptionRun, <-chan Event, error) {
				run := &subscriptionRun{bridge: s.subscription, token: "reading", pending: map[string]chan mcpToolResult{}}
				run.owner.Store(&owner)
				events := run.attach()
				req.runTold(run)
				if got := s.lanes.inReading(who); got != 0 {
					t.Fatalf("before the usage event: %d turns counted as read", got)
				}
				lines := ""
				if tc.info != "" {
					lines = `{"type":"rate_limit_event","rate_limit_info":` + tc.info + "}\n"
				}
				lines += strings.Join([]string{
					`{"type":"stream_event","event":{"type":"message_start","message":{"id":"reading","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}`,
					`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}}`,
					`{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}}`,
					`{"type":"stream_event","event":{"type":"message_stop"}}`,
				}, "\n") + "\n"
				run.readOutput(strings.NewReader(lines))
				return run, events, nil
			}
			body := `{"model":"claude-sonnet-5","max_tokens":50,"messages":[{"role":"user","content":"ping"}]}`
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)).WithContext(ctx)
			code, msg := s.serveSubscription(rec, req, provider.Anthropic, "Claude Code", "claude-sonnet-5", owner, []byte(body), &Usage{}, start)
			if code != 200 || !strings.Contains(rec.Body.String(), "pong") {
				t.Fatalf("reply: %d %s %s", code, msg, rec.Body.String())
			}
			if got := s.lanes.inReading(who); got != tc.want {
				t.Fatalf("usage event confirmed %d completed turns, want %d", got, tc.want)
			}
		})
	}
}

// A conversation's next request waits for its own usage event before
// earlier completed turns count as part of the account's reading
func TestClaudeReadingClaimWaitsForUsage(t *testing.T) {
	dir := t.TempDir()
	hold, entered, usage := filepath.Join(dir, "hold"), filepath.Join(dir, "entered"), filepath.Join(dir, "usage")
	reset := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
	claudeSubscriptionFirstSays(t, `
    touch `+entered+`
    while [ -f `+hold+` ]; do sleep 0.02; done
    if [ -f `+usage+` ]; then
      echo '{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"five_hour","utilization":0.4,"resetsAt":`+reset+`}}'
    fi
    echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
    echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}}'
    echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}}'
    echo '{"type":"stream_event","event":{"type":"message_stop"}}'
    echo '{"type":"result","subtype":"success","is_error":false,"result":"pong"}'
`)
	if err := provider.SetRouting("claude", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	s := New()
	t.Cleanup(s.subscription.abortAll)
	code, body := sendTo(s, "/v1/messages", `{"model":"claude/claude-sonnet-5","max_tokens":50,"messages":[{"role":"user","content":"ping"}]}`)
	if code != 200 || !strings.Contains(body, "pong") {
		t.Fatalf("first reply: %d %s", code, body)
	}
	if len(s.lanes.turns) != 1 {
		t.Fatalf("first turn's accounts: %v", s.lanes.turns)
	}
	var who string
	for k := range s.lanes.turns {
		who = k
	}
	s.lanes.turns[who] = 3
	s.lanes.read = nil
	if err := os.Remove(entered); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{hold, usage} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		code, body = sendTo(s, "/v1/messages", `{"model":"claude/claude-sonnet-5","max_tokens":50,"messages":[{"role":"user","content":"ping"},{"role":"assistant","content":"pong"},{"role":"user","content":"next"}]}`)
	}()
	t.Cleanup(func() { os.Remove(hold); <-finished })
	waitFor(t, "the continued turn waiting before its usage event", func() bool {
		_, err := os.Stat(entered)
		return err == nil
	})
	if got := s.lanes.inReading(who); got != 0 {
		t.Errorf("before the continued turn's usage event: %d completed turns counted as read, want 0", got)
	}
	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	<-finished
	if code != 200 || !strings.Contains(body, "pong") {
		t.Fatalf("continued reply: %d %s", code, body)
	}
	if got := s.lanes.inReading(who); got != 3 {
		t.Errorf("continued turn's usage event confirmed %d completed turns, want 3", got)
	}
}
