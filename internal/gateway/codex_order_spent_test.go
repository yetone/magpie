package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// spentFirst stands in for the ChatGPT backend of two Plus accounts,
// acct-1's five hours used up till a reset hours away: it refuses acct-1's
// turns and answers acct-2's. Its usage reads the five hours at 100%, the
// reset at the time the refusal named moved by shift (a reading's reset
// can stand a second off the one before, the window the same).
type spentFirst struct {
	mu    sync.Mutex
	reset time.Time
	shift time.Duration
	tried []string
}

func newSpentFirst(t *testing.T) *spentFirst {
	t.Helper()
	b := &spentFirst{reset: time.Now().Add(3 * time.Hour).Truncate(time.Second)}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		acct := r.Header.Get("chatgpt-account-id")
		b.mu.Lock()
		defer b.mu.Unlock()
		switch r.URL.Path {
		case "/backend-api/codex/responses":
			io.ReadAll(r.Body)
			b.tried = append(b.tried, acct)
			if acct == "acct-1" {
				w.WriteHeader(429)
				json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"type": "usage_limit_reached",
					"message": "The usage limit has been reached", "plan_type": "plus",
					"resets_at": b.reset.Unix(), "resets_in_seconds": int(time.Until(b.reset).Seconds())}})
				return
			}
			io.WriteString(w, sse(
				`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
				`data: {"type":"response.output_text.delta","delta":"pong"}`,
				`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
		case "/backend-api/wham/usage":
			five, at := 10.0, time.Now().Add(4*time.Hour)
			if acct == "acct-1" {
				five, at = 100, b.reset.Add(b.shift)
			}
			json.NewEncoder(w).Encode(map[string]any{"plan_type": "plus",
				"rate_limit": map[string]any{
					"primary_window":   map[string]any{"used_percent": five, "limit_window_seconds": 18000, "reset_at": at.Unix(), "reset_after_seconds": int(time.Until(at).Seconds())},
					"secondary_window": map[string]any{"used_percent": 30, "limit_window_seconds": 604800, "reset_at": time.Now().Add(3 * 24 * time.Hour).Unix()}},
				"credits": map[string]any{"has_credits": false, "unlimited": false, "balance": "0"}})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	return b
}

func (b *spentFirst) took() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := strings.Join(b.tried, ",")
	b.tried = nil
	return s
}

// UHk175F94117434 on X: Codex routed In order, its first Plus account's
// five hours used up, went on to the second, and the first showed Spent;
// a while later, within the five hours, turns went to the first again.
// ChatGPT says a reset in seconds from now too, so one reading's can stand
// a second or two off the one before, the window the same: a reading of
// the five hours still used up with its reset a little later is no new
// cycle (startedAgain), nor one a little sooner the window renewed
// (renewedFrom). The first stays out till the reset its refusal named, in
// every routing that goes by the rest: In order, In turn, Until used up.
func TestCodexSpentFirstStaysOutInOrder(t *testing.T) {
	for _, routing := range []string{provider.Ordered, provider.Rotate, provider.Drain} {
		for _, shift := range []time.Duration{0, time.Second, 2 * time.Second, -time.Second} {
			t.Run(routing+"/"+shift.String(), func(t *testing.T) {
				codexSignedIn(t, "spare@example.com")
				if err := provider.SetRouting("codex", routing); err != nil {
					t.Fatal(err)
				}
				b := newSpentFirst(t)
				srv := New()
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				provider.ReadUsageNow(ctx, "codex", "me@example.com", "spare@example.com")
				// till acct-1 is turned away once (In turn may start on acct-2)
				for i := 0; ; i++ {
					if code, body := resetPost(t, srv); code != 200 {
						t.Fatalf("status %d: %s", code, body)
					}
					got := b.took()
					if got == "acct-1,acct-2" {
						break
					}
					if routing == provider.Ordered || got != "acct-2" || i == 3 {
						t.Fatalf("turn %d asked %s", i+1, got)
					}
				}
				for i := range 3 {
					b.mu.Lock()
					b.shift += shift
					b.mu.Unlock()
					provider.ReadUsageNow(ctx, "codex", "me@example.com", "spare@example.com")
					if code, body := resetPost(t, srv); code != 200 {
						t.Fatalf("status %d: %s", code, body)
					}
					if got := b.took(); got != "acct-2" {
						t.Fatalf("turn %d after a reading asked %s, want acct-2 alone", i+1, got)
					}
				}
			})
		}
	}
}
