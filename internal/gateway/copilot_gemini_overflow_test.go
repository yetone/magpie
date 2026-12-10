package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// copilotBare is Copilot's answer to a Gemini conversation past the
// model's input limit, as it came on a pi session on gemini-4-neon at an
// estimate of 842,667 tokens (window 983,040): a 400 with nothing else.
const copilotBare = `{"error":{"message":"invalid request body","code":"invalid_request_body"}}`

// TestCopilotGeminiBareIsTooLongPastWindow: Copilot's bare 400 "invalid
// request body" for a Gemini conversation past the model's window is told
// as too long, so the agent compacts (pi resent the same turn every
// time). Under the window it is the vendor's: the same words answer a
// tool schema Copilot's Gemini can't take, or a picture cut short, at any
// size, and a Claude Code conversation told it was too long at ~94K
// compacted for nothing, its compaction refused the same way
// (yuushabu_buyinn on X). Another model of Copilot's, another provider,
// or other words are the vendor's at any size.
func TestCopilotGeminiBareIsTooLongPastWindow(t *testing.T) {
	copilot := provider.Provider{ID: "copilot", Name: "Copilot", Account: &provider.Account{Agent: "copilot"},
		Contexts: map[string]int{"gemini-4-neon": 983040, "gpt-6": 983040}}
	small := provider.Provider{ID: "copilot", Name: "Copilot", Account: &provider.Account{Agent: "copilot"},
		Contexts: map[string]int{"gemini-4-neon": 108608}}
	relay := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Contexts: map[string]int{"gemini-4-neon": 983040}}
	cases := []struct {
		name   string
		p      provider.Provider
		model  string
		tokens int
		status int
		body   string
		want   bool
	}{
		{"past the window", copilot, "gemini-4-neon", 1000000, 400, copilotBare, true},
		{"at the window", copilot, "gemini-4-neon", 983040, 400, copilotBare, true},
		{"as the gateway hands it on", copilot, "gemini-4-neon", 1000000, 400, `{"error":{"code":null,"message":"Copilot: invalid request body","type":"invalid_request_error"}}`, true},
		{"the message alone", copilot, "gemini-4-neon", 1000000, 400, `{"error":{"message":"invalid request body"}}`, true},
		{"0.86 of the window", copilot, "gemini-4-neon", 842667, 400, copilotBare, false},
		{"0.87 of a small window", small, "gemini-4-neon", 94000, 400, copilotBare, false},
		{"a tool schema it can't take", copilot, "gemini-4-neon", 2000, 400, copilotBare, false},
		{"half the window", copilot, "gemini-4-neon", 491520, 400, copilotBare, false},
		{"another model", copilot, "gpt-6", 1000000, 400, copilotBare, false},
		{"another provider", relay, "gemini-4-neon", 1000000, 400, copilotBare, false},
		{"other words", copilot, "gemini-4-neon", 1000000, 400, `{"error":{"message":"invalid tool schema"}}`, false},
		{"more words", copilot, "gemini-4-neon", 1000000, 400, `{"error":{"message":"Copilot: tools[3]: invalid request body"}}`, false},
		{"another status", copilot, "gemini-4-neon", 1000000, 422, copilotBare, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			msg, ok := tooLongUnsaid(c.p, c.model, c.tokens, 0, c.status, []byte(c.body))
			if ok != c.want {
				t.Fatalf("told too long %v, want %v: %q", ok, c.want, msg)
			}
			if ok && !strings.Contains(msg, "prompt is too long") {
				t.Fatalf("%q", msg)
			}
		})
	}
}

// TestCopilotGeminiBareReachesAgentAsTooLong: through the gateway, a turn
// Copilot's Gemini turns away with the bare 400 past its window reaches a
// chat client as too long, asked of Copilot once; a turn under the window
// it turns away the same way keeps the vendor's words.
func TestCopilotGeminiBareReachesAgentAsTooLong(t *testing.T) {
	for _, c := range []struct {
		name  string
		words int
		long  bool
	}{
		{"past the window", 2000, true},  // about 2500 tokens of a 2000 window
		{"near the window", 1400, false}, // about 1750 tokens, 0.875 of it
		{"small", 10, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var sent []string
			var calls atomic.Int32
			copilotTurnFake(t, map[string]string{"gemini-3.8-flash": `["/chat/completions"]`}, nil,
				func(m string, b []byte) bool { calls.Add(1); return true }, "invalid request body", http.StatusBadRequest, &sent)
			// the window, as the user sets one on the Providers page (the
			// fake's model list gives none)
			var p *provider.Provider
			for _, e := range provider.Served() {
				if e.ID == "copilot/gemini-3.8-flash" {
					p = e.Provider
				}
			}
			if p == nil {
				t.Fatal("Copilot serves no gemini-3.8-flash")
			}
			if err := provider.SetContext(*p, "gemini-3.8-flash", 2000); err != nil {
				t.Fatal(err)
			}
			text := strings.Repeat("word ", c.words)
			req := `{"model":"copilot/gemini-3.8-flash","stream":true,"messages":[{"role":"user","content":"` + text + `"}]}`
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(req)))
			body := rec.Body.String()
			if overflowTold(body) != c.long {
				t.Fatalf("told too long %v, want %v: %d %s", overflowTold(body), c.long, rec.Code, body)
			}
			if !c.long && !strings.Contains(body, "invalid request body") {
				t.Fatalf("the vendor's words are gone: %s", body)
			}
			if c.long && calls.Load() != 1 {
				t.Fatalf("Copilot was asked %d times", calls.Load())
			}
		})
	}
}
