package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #8954: a relay that tells the official Claude Code by its headers
// turned a real Claude Code away (403 "Third-party apps are not
// allowed") through magpie, which wrote its own Accept over Claude Code's
// application/json. A body relayed in the API it came in goes with the
// agent's own Accept; a translated one, a stream asked whole and an agent
// that sent none keep magpie's. Accept-Encoding is never the agent's: the
// reply is read decoded.
func TestAgentAcceptOnARelayedBody(t *testing.T) {
	const magpies = "application/json, text/event-stream"
	const cc = "gzip, deflate, br, zstd" // Claude Code's Accept-Encoding
	msgs := `{"model":"fake/sol","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`
	msgsStream := `{"model":"fake/sol","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`
	for _, c := range []struct {
		name, path, body, accept string
		vendor                   provider.Protocol
		streamOff                bool
		want                     string
	}{
		{"messages relayed", "/v1/messages", msgs, "application/json", provider.Anthropic, false, "application/json"},
		{"messages relayed streamed", "/v1/messages", msgsStream, "application/json", provider.Anthropic, false, "application/json"},
		{"count_tokens", "/v1/messages/count_tokens", `{"model":"fake/sol","messages":[{"role":"user","content":"hi"}]}`, "application/json", provider.Anthropic, false, "application/json"},
		{"chat relayed", "/v1/chat/completions", `{"model":"fake/sol","stream":true,"messages":[{"role":"user","content":"hi"}]}`, "text/event-stream", provider.Chat, false, "text/event-stream"},
		// streamed: a translated body asked whole goes application/json
		// anyway (wholeAsAsked), which would hide the agent's
		{"messages to chat", "/v1/messages", msgsStream, "application/json", provider.Chat, false, magpies},
		{"responses to chat", "/v1/responses", `{"model":"fake/sol","stream":true,"input":"hi"}`, "application/json", provider.Chat, false, magpies},
		{"agent sent none", "/v1/messages", msgs, "", provider.Anthropic, false, magpies},
		{"agent sent wildcard", "/v1/messages", msgs, "*/*", provider.Anthropic, false, magpies},
		{"agent sent wildcard with quality", "/v1/messages", msgsStream, " */*;q=0.8 , */* ", provider.Anthropic, false, magpies},
		{"agent sent concrete with wildcard fallback", "/v1/messages", msgs, "application/json, */*", provider.Anthropic, false, "application/json, */*"},
		{"stream asked whole", "/v1/messages", msgsStream, "text/event-stream", provider.Anthropic, true, "application/json"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			up := &sentTo{}
			answer := up.answer(c.vendor, 200)
			reply := vendorReply(c.vendor, 200, "x")
			p := provider.Provider{ID: "fake", Name: "Fake", Key: "sk-upstream-0123456789", Models: []string{"sol"}, StreamOff: c.streamOff}
			rhVendor(t, p, c.vendor, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					// a listing of the models magpie may ask besides
					reply(w, r)
					return
				}
				answer(w, r)
			}))
			s := New()
			r := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
			// Claude Code 2.1.336's own headers (#8954)
			r.Header.Set("User-Agent", "claude-cli/2.1.336 (external, cli)")
			r.Header.Set("X-App", "cli")
			r.Header.Set("Anthropic-Version", "2023-06-01")
			r.Header.Set("Accept-Encoding", cc)
			if c.accept != "" {
				r.Header.Set("Accept", c.accept)
			}
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, r)
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			h := up.last()
			if h == nil {
				t.Fatal("the vendor was sent nothing")
			}
			if got := h.Values("Accept"); len(got) != 1 || got[0] != c.want {
				t.Errorf("Accept = %q, want %q", got, c.want)
			}
			if got := h.Get("Accept-Encoding"); got == cc {
				t.Errorf("Accept-Encoding = the agent's %q, which magpie doesn't decode", got)
			}
		})
	}
}
