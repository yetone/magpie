package gateway

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// maoye_eth on X: Claude Code's main model elsewhere, its auto mode check
// on a Claude account capped at 70% so the room above the cap is left for
// the check. The account is at 75%: a main request moves on to the spare,
// as the cap holds it, but the check is served on the capped account, and
// the routing trace says it went past its cap. Before, the cap held the
// check too and it went to the spare.
func TestAccountCapLeavesTheAutoModeCheck(t *testing.T) {
	answer := `    echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
    echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}}'
    echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}}'
    echo '{"type":"stream_event","event":{"type":"message_stop"}}'
    echo '{"type":"result","subtype":"success","is_error":false,"result":"pong"}'
`
	log := claudeSubscriptionFirstSays(t, answer)
	// package agent lists the agents (usage.Agents), and isn't linked here
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "claude", Names: []string{"claude"}, UA: []string{"claude-cli"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = was })
	capUsage(t, map[string]float64{"me@example.com": 75, "spare@example.com": 20})
	if err := provider.SetRouting("claude", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAccountCap("claude", "me@example.com", 70); err != nil {
		t.Fatal(err)
	}
	ask := func(body string) (Route, string) {
		t.Helper()
		os.Remove(log)
		s := New()
		t.Cleanup(s.subscription.abortAll)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		req.Header.Set("User-Agent", "claude-cli/2.1.316 (external, cli)")
		req.Header.Set("anthropic-version", "2023-06-01")
		s.Handler().ServeHTTP(rec, req)
		b, _ := os.ReadFile(log)
		runs := strings.Join(strings.Fields(string(b)), ",")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
			t.Fatalf("status %d: %.400s (runs %q)", rec.Code, rec.Body.String(), runs)
		}
		return lastRoute(s), runs
	}

	r, runs := ask(`{"model":"claude/claude-sonnet-5","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"ping"}]}`)
	if runs != "tok-spare" {
		t.Fatalf("main request ran on %q, want the spare: the cap holds it", runs)
	}
	capped := false
	for _, w := range r.Left {
		capped = capped || w.Who == "me@example.com" && w.Capped == 70
	}
	if !capped {
		t.Fatalf("main request: the capped account not left out at its cap: %+v", r.Left)
	}

	r, runs = ask(autoModeAsk("claude/claude-sonnet-5"))
	if runs != "own" {
		t.Fatalf("auto mode check ran on %q, want the capped account (own): a cap doesn't hold it", runs)
	}
	if len(r.Order) == 0 || r.Order[0].Who != "me@example.com" || !r.Order[0].PastCap {
		t.Fatalf("auto mode check: the capped account not first and told past its cap: %+v", r.Order)
	}
	for _, w := range r.Order[1:] {
		if w.PastCap {
			t.Errorf("%s told past a cap it has none of", w.Who)
		}
	}
}

// Only Claude Code's own check, on no gateway key, passes the caps: the
// same request on a key shared with others is held as any other, as is a
// main request or another agent's, and another API's.
func TestCapsPassOnlyTheCheck(t *testing.T) {
	check := []byte(autoModeAsk("claude/claude-sonnet-5"))
	r := httptest.NewRequest("POST", "/v1/messages", nil)
	if !capsPass(r, "claude", provider.Anthropic, check) {
		t.Fatal("Claude Code's check on no key held by the caps")
	}
	keyed := r.WithContext(access.WithIdentity(r.Context(), access.Identity{KeyID: "k1", KeyName: "Friend"}))
	if capsPass(keyed, "claude", provider.Anthropic, check) {
		t.Error("the check on a gateway key passes the caps")
	}
	if capsPass(r, "opencode", provider.Anthropic, check) {
		t.Error("another agent's request passes the caps")
	}
	if capsPass(r, "claude", provider.Chat, check) {
		t.Error("a Chat Completions request passes the caps")
	}
	if capsPass(r, "claude", provider.Anthropic, []byte(`{"model":"claude/claude-sonnet-5","max_tokens":50,"messages":[{"role":"user","content":"<transcript> <block>"}]}`)) {
		t.Error("a main request naming the tags passes the caps")
	}
}
