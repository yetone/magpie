package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

const (
	anthropicSafeguardsAUPMsg = `API Error: Opus 5.5's safeguards flagged this message (https://www.anthropic.com/legal/aup). It looked like a request for Claude's internal reasoning.`
	anthropicSafeguards502    = `{"type":"error","error":{"type":"api_error","code":"invalid_request","message":"` + anthropicSafeguardsAUPMsg + `"}}`
	anthropicRefusedBy400     = `{"type":"error","error":{"type":"invalid_request_error","message":"This request was refused by Anthropic's safety policy."}}`
	anthropicContentFilter400 = `{"type":"error","error":{"type":"invalid_request_error","message":"Output blocked by content filtering policy"}}`
)

// Anthropic's safeguards/AUP refusals are recognized by policyRefusal (and
// flagged as safeguardsRefused), never treated as busy/passing for retries,
// and never rest any account even when wrapped in HTTP 502 (#10216).
func TestAnthropicSafeguardsPolicyRefusal(t *testing.T) {
	for _, tc := range []struct {
		name       string
		body       string
		wantOK     bool
		safeguards bool
	}{
		{"claude code safeguards with aup", anthropicSafeguards502, true, true},
		{"claude code safeguards without url", `{"error":{"type":"api_error","message":"API Error: Opus 4.8's safeguards flagged this message."}}`, true, true},
		{"refused by anthropic", anthropicRefusedBy400, true, true},
		{"content filtering policy", anthropicContentFilter400, true, false},
		{"prefixed content filtering policy", `{"error":{"message":"Claude: Output blocked by content filtering policy."}}`, true, false},
		{"nested magpie safeguards trailer", `{"error":{"type":"invalid_request_error","message":"` + anthropicSafeguardsAUPMsg + `\n\nmagpie: claude-opus-5-5 refused this request (safety filter: safeguards) via claude"}}`, true, true},
		{"nested magpie safeguards code only", `{"error":{"type":"invalid_request_error","message":"blocked\n\nmagpie: claude-opus-5-5 refused this request (safety filter: safeguards) via claude"}}`, true, true},
		{"connection refused by anthropic is not refusal", `{"error":{"type":"api_error","message":"dial tcp: connection refused by Anthropic"}}`, false, false},
		{"assistant reply quoting safeguards is not refusal", `{"id":"m1","type":"message","role":"assistant","content":[{"type":"text","text":"` + anthropicSafeguardsAUPMsg + `"}]}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			note, ok := policyRefusal([]byte(tc.body))
			if ok != tc.wantOK {
				t.Fatalf("policyRefusal = (%q, %v), want ok=%v", note, ok, tc.wantOK)
			}
			if got := safeguardsAUPRefusal(note); got != tc.safeguards {
				t.Fatalf("safeguardsAUPRefusal(%q) = %v, want %v", note, got, tc.safeguards)
			}
			if tc.name == "nested magpie safeguards trailer" && strings.Contains(note, "magpie:") {
				t.Fatalf("nested magpie trailer not stripped: %q", note)
			}
		})
	}

	// A 502 wrapping Anthropic's safeguards refusal must never look busy or
	// passing (no in-place retries, no replan) and never rest any account.
	raw := []byte(anthropicSafeguards502)
	if busy(502, raw) {
		t.Fatalf("busy(502, safeguards) = true, want false")
	}
	if _, ok := passing(502, http.Header{}, raw, 0); ok {
		t.Fatalf("passing(502, safeguards) = true, want false")
	}
	fresh(t)
	s := New()
	c := candidate{p: provider.Provider{ID: "remote", Name: "Remote"}, model: "claude-opus-5-5"}
	rest := s.restAfterMarked(c, 502, http.Header{}, raw, false)
	if rest.Why != failRefused || rest.By != "off" {
		t.Fatalf("restAfterMarked(502, safeguards) = %+v, want failRefused/off", rest)
	}
}

// A single-member provider (such as an inner nested Magpie) answering HTTP 502
// with Anthropic's safeguards/AUP error must be asked exactly once — never
// retried in place 7 times via passing() — and returned as 400 with the
// safeguards text intact and no rest (#10216).
func TestAnthropicSafeguards502NeverRetriesInPlace(t *testing.T) {
	fresh(t)
	was := retryPause
	retryPause = time.Millisecond
	t.Cleanup(func() { retryPause = was })

	up := &scripted{replies: []reply{
		{502, "application/json", anthropicSafeguards502},
		{200, "text/event-stream", anthropicAnswer},
	}}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{
		ID: "remote", Name: "Remote", Key: "k",
		Models: []string{"claude-opus-5-5"}, Anthropic: srv.URL,
	}); err != nil {
		t.Fatal(err)
	}

	s := New()
	code, body := sendTo(s, "/v1/messages", `{"model":"remote/claude-opus-5-5","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 400 || !strings.Contains(body, "safeguards flagged this message") {
		t.Fatalf("status %d: %s", code, body)
	}
	if up.n != 1 {
		t.Fatalf("upstream hit %d times, want 1 (no 502 in-place retries)", up.n)
	}
	r := lastRoute(s)
	if len(r.Tries) != 1 || r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v", r.Tries)
	}
	if _, rested := restOf("remote"); rested {
		t.Fatalf("remote account was rested after safeguards refusal")
	}
}

// A local Claude subscription where Claude Code emits only a <synthetic>
// refusal and a result with api_error_status 0 (pre-generation safeguards
// refusal, #10216) must return 400 (not 502), ask account 1 only once (no
// 7x retry storm), never move to the spare Claude subscription account, and
// keep the safeguards explanation.
func TestClaudeSubscriptionSafeguardsPreGenerationStopsAtOne(t *testing.T) {
	was := retryPause
	retryPause = time.Millisecond
	t.Cleanup(func() { retryPause = was })

	lines := strings.Join([]string{
		`{"error":"invalid_request","message":{"id":"syn_1","model":"<synthetic>","role":"assistant","stop_reason":"refusal","stop_sequence":"","type":"message","usage":{"input_tokens":0,"output_tokens":0},"content":[{"type":"text","text":"` + anthropicSafeguardsAUPMsg + `"}]},"type":"assistant"}`,
		`{"api_error_status":0,"is_error":true,"result":"` + anthropicSafeguardsAUPMsg + `","subtype":"error_during_execution","type":"result"}`,
	}, "\n") + "\n"
	said := filepath.Join(t.TempDir(), "safeguards-lines")
	if err := os.WriteFile(said, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	log := claudeSubscriptionFirstSays(t, "    cat '"+said+"'\n")
	s := New()

	for _, stream := range []bool{true, false} {
		_ = os.Remove(log)
		ask := `{"model":"claude/claude-opus-5-5","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"ping"}]}`
		if !stream {
			ask = `{"model":"claude/claude-opus-5-5","max_tokens":50,"messages":[{"role":"user","content":"ping"}]}`
		}
		code, body := sendTo(s, "/v1/messages", ask)
		if code != 400 || !strings.Contains(body, "safeguards flagged this message") {
			t.Fatalf("stream=%v: status %d: %s", stream, code, body)
		}
		b, _ := os.ReadFile(log)
		runs := strings.Fields(string(b))
		if len(runs) != 1 || runs[0] != "own" {
			t.Fatalf("stream=%v: runs %v, want [own] (no retry, no spare Claude account)", stream, runs)
		}
		r := lastRoute(s)
		if len(r.Tries) != 1 || r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil {
			t.Fatalf("stream=%v: tries: %+v", stream, r.Tries)
		}
	}
}

// On an Anthropic safeguards/AUP refusal, a pure Claude group spanning
// multiple providers (direct Anthropic, remote magpie, Devin) stops after the
// first try without touching any other Claude channel; a mixed group skips
// every remaining Claude channel and still allows non-Claude vendors under
// RefusalRetries (#10216).
func TestAnthropicSafeguardsSkipsAllClaudeChannelsAllowsOtherVendors(t *testing.T) {
	saveAnthropic := func(t *testing.T, id, model string, s *scripted) {
		t.Helper()
		up := httptest.NewServer(s)
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{
			ID: id, Name: strings.ToUpper(id), Key: "k",
			Models: []string{model}, Anthropic: up.URL,
		}); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("pure claude group stops at first safeguards 502", func(t *testing.T) {
		fresh(t)
		a := &scripted{replies: []reply{{502, "application/json", anthropicSafeguards502}}}
		b := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
		c := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
		saveAnthropic(t, "local-claude", "claude-opus-5-5", a)
		saveAnthropic(t, "remote-magpie", "claude-opus-5-5", b)
		saveAnthropic(t, "devin-relay", "claude-opus-5-5", c)
		refusalGroup(t, "local-claude/claude-opus-5-5", "remote-magpie/claude-opus-5-5", "devin-relay/claude-opus-5-5")

		s := New()
		code, body := sendTo(s, "/v1/messages", `{"model":"group/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
		if code != 400 || !strings.Contains(body, "safeguards flagged this message") {
			t.Fatalf("status %d: %s", code, body)
		}
		if a.n != 1 || b.n != 0 || c.n != 0 {
			t.Fatalf("hits = (a=%d, b=%d, c=%d), want (1, 0, 0)", a.n, b.n, c.n)
		}
	})

	t.Run("pure claude group stops when channel returns refused by Anthropic", func(t *testing.T) {
		fresh(t)
		devin := &scripted{replies: []reply{{400, "application/json", anthropicRefusedBy400}}}
		other := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
		saveAnthropic(t, "devin-relay", "claude-opus-5-5", devin)
		saveAnthropic(t, "remote-magpie", "claude-opus-5-5", other)
		refusalGroup(t, "devin-relay/claude-opus-5-5", "remote-magpie/claude-opus-5-5")

		s := New()
		code, body := sendTo(s, "/v1/messages", `{"model":"group/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
		if code != 400 || !strings.Contains(body, "refused by Anthropic") {
			t.Fatalf("status %d: %s", code, body)
		}
		if devin.n != 1 || other.n != 0 {
			t.Fatalf("hits = (devin=%d, other=%d), want (1, 0)", devin.n, other.n)
		}
	})

	t.Run("nested magpie safeguards trailer stops outer claude group", func(t *testing.T) {
		fresh(t)
		nested := &scripted{replies: []reply{{400, "application/json", `{"type":"error","error":{"type":"invalid_request_error","message":"` + anthropicSafeguardsAUPMsg + `\n\nmagpie: claude-opus-5-5 refused this request (safety filter: safeguards) via claude"}}`}}}
		other := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
		saveAnthropic(t, "remote-magpie", "claude-opus-5-5", nested)
		saveAnthropic(t, "local-claude", "claude-opus-5-5", other)
		refusalGroup(t, "remote-magpie/claude-opus-5-5", "local-claude/claude-opus-5-5")

		s := New()
		code, body := sendTo(s, "/v1/messages", `{"model":"group/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
		if code != 400 || !strings.Contains(body, "safeguards flagged this message") {
			t.Fatalf("status %d: %s", code, body)
		}
		if nested.n != 1 || other.n != 0 {
			t.Fatalf("hits = (nested=%d, other=%d), want (1, 0)", nested.n, other.n)
		}
	})

	t.Run("mixed group skips other claude channels and falls back to non-claude vendor", func(t *testing.T) {
		fresh(t)
		a := &scripted{replies: []reply{{502, "application/json", anthropicSafeguards502}}}
		devin := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
		gpt := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
		saveAnthropic(t, "local-claude", "claude-opus-5-5", a)
		saveAnthropic(t, "devin-relay", "claude-opus-5-5", devin)
		saveAnthropic(t, "openai", "gpt-5.5", gpt)
		refusalGroup(t, "local-claude/claude-opus-5-5", "devin-relay/claude-opus-5-5", "openai/gpt-5.5")

		s := New()
		code, body := sendTo(s, "/v1/messages", `{"model":"group/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 || !strings.Contains(body, "from b") {
			t.Fatalf("status %d: %s", code, body)
		}
		if a.n != 1 || devin.n != 0 || gpt.n != 1 {
			t.Fatalf("hits = (a=%d, devin=%d, gpt=%d), want (1, 0, 1)", a.n, devin.n, gpt.n)
		}
	})

	t.Run("mixed group with RefusalRetries 0 stops immediately without asking non-claude vendor", func(t *testing.T) {
		fresh(t)
		refusalRetries(t, 0)
		a := &scripted{replies: []reply{{502, "application/json", anthropicSafeguards502}}}
		gpt := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
		saveAnthropic(t, "local-claude", "claude-opus-5-5", a)
		saveAnthropic(t, "openai", "gpt-5.5", gpt)
		refusalGroup(t, "local-claude/claude-opus-5-5", "openai/gpt-5.5")

		s := New()
		code, body := sendTo(s, "/v1/messages", `{"model":"group/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
		if code != 400 || !strings.Contains(body, "safeguards flagged this message") {
			t.Fatalf("status %d: %s", code, body)
		}
		if a.n != 1 || gpt.n != 0 {
			t.Fatalf("hits = (a=%d, gpt=%d), want (1, 0)", a.n, gpt.n)
		}
	})
}
