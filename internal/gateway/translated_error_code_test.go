package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// TestTranslatedErrorKeepsItsCode: an upstream's error event, translated
// for a client of another protocol, fails as the same event relayed to a
// client of its own protocol does: the same status booked on the try and
// in usage, the same failure and rest, and an error the client's own API
// would say for it. A decoder kept only the error's message, so a
// Responses response.failed whose code was server_is_overloaded and whose
// message said nothing of an overload failed as a 502 with every other
// failure, and its client was told api_error or server_error (#9421,
// BoYanZh on Discord). Each structured code magpie classifies is here,
// and an Anthropic type said in words of another language.
func TestTranslatedErrorKeepsItsCode(t *testing.T) {
	const respStart = "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"fixture\",\"status\":\"in_progress\"}}\n\n"
	failed := func(code, msg string) string {
		return respStart + "event: response.failed\ndata: {\"type\":\"response.failed\",\"response\":{\"id\":\"fixture\",\"status\":\"failed\",\"error\":{\"code\":\"" + code + "\",\"message\":\"" + msg + "\"}}}\n\n"
	}
	const anthStart = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"m\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n"
	anthError := func(typ string) string {
		return anthStart + "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"" + typ + "\",\"message\":\"稍后再来\"}}\n\n"
	}
	// what each client is told, by the status the error stands for
	told := map[int]map[provider.Protocol]string{
		529: {provider.Responses: `"code":"server_is_overloaded"`, provider.Anthropic: `"type":"overloaded_error"`, provider.Chat: `"type":"overloaded_error"`, provider.Gemini: `"code":529`},
		429: {provider.Responses: `"code":"rate_limit_exceeded"`, provider.Anthropic: `"type":"rate_limit_error"`, provider.Chat: `"type":"rate_limit_error"`, provider.Gemini: `"code":429`},
		400: {provider.Responses: `"code":"context_length_exceeded"`, provider.Anthropic: `"type":"invalid_request_error"`, provider.Chat: `"type":"invalid_request_error"`, provider.Gemini: `"code":400`},
		502: {provider.Responses: `"code":"server_error"`, provider.Anthropic: `"type":"api_error"`, provider.Chat: `"type":"api_error"`, provider.Gemini: `"code":502`},
	}
	cases := []struct {
		name  string
		up    provider.Protocol
		frame string
		want  int
		fail  string // the try's failure: its kind decides the rest
		says  string // what every client is told besides, "" for nothing
	}{
		// the issue's own fixture: no "overloaded" in the message
		{"responses failed overloaded", provider.Responses, failed("server_is_overloaded", "Waiting for an available slot; try another candidate."), 529, failOther, ""},
		// Responses' own error event, its code beside its message: read
		// with the message alone, relayed it failed as a 502 too
		{"responses error overloaded", provider.Responses, respStart + "event: error\ndata: {\"type\":\"error\",\"code\":\"server_is_overloaded\",\"message\":\"Waiting for an available slot; try another candidate.\"}\n\n", 529, failOther, ""},
		{"responses rate limit", provider.Responses, failed("rate_limit_exceeded", "Slow down."), 429, failRate, ""},
		{"responses out of credit", provider.Responses, failed("insufficient_quota", "Nope."), 429, failCredit, "insufficient_quota"},
		{"responses context", provider.Responses, failed("context_length_exceeded", "Nope."), 400, failOther, ""},
		{"responses server error", provider.Responses, failed("server_error", "Something broke."), 502, failOther, ""},
		{"anthropic overloaded", provider.Anthropic, anthError("overloaded_error"), 529, failOther, ""},
		{"anthropic rate limit", provider.Anthropic, anthError("rate_limit_error"), 429, failRate, ""},
		{"chat overloaded", provider.Chat, "data: {\"error\":{\"code\":\"server_is_overloaded\",\"message\":\"Waiting for an available slot.\"}}\n\n", 529, failOther, ""},
	}
	clients := []struct {
		proto provider.Protocol
		path  string
		ask   string
	}{
		{provider.Responses, "/v1/responses", `{"model":"a/m","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"hi"}]}]}`},
		{provider.Anthropic, "/v1/messages", `{"model":"a/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		{provider.Chat, "/v1/chat/completions", `{"model":"a/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		{provider.Gemini, "/v1beta/models/a/m:streamGenerateContent?alt=sse", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`},
	}
	for _, c := range cases {
		for _, cl := range clients {
			t.Run(c.name+"/"+string(cl.proto), func(t *testing.T) {
				fresh(t)
				scriptedOn(t, "a", c.up, &scripted{replies: []reply{{200, "text/event-stream", c.frame}}})
				s := New()
				_, body := sendRefusalError(t, s, cl.path, cl.ask)
				tries := lastRoute(s).Tries
				if len(tries) == 0 {
					t.Fatalf("no try booked; body %q", body)
				}
				first := tries[0]
				if first.Status != c.want || first.Fail != c.fail {
					t.Errorf("first try booked %d %q, want %d %q (as relayed); body %q", first.Status, first.Fail, c.want, c.fail, body)
				}
				// the last try, after a rate limit's rests, passes as it
				// came: relayed, it was booked 200 (#9464)
				if last := tries[len(tries)-1]; last.Status != c.want || last.Fail != c.fail {
					t.Errorf("last of %d tries booked %d %q, want %d %q; body %q", len(tries), last.Status, last.Fail, c.want, c.fail, body)
				}
				if u := lastUsage(t); u.Status != c.want {
					t.Errorf("usage booked %d, want %d", u.Status, c.want)
				}
				if cl.proto == c.up {
					return // relayed: the vendor's own words
				}
				if w := told[c.want][cl.proto]; c.says == "" && !strings.Contains(body, w) {
					t.Errorf("client not told %s: %q", w, body)
				}
				if c.says != "" && !strings.Contains(body, c.says) {
					t.Errorf("client not told the vendor's %s: %q", c.says, body)
				}
			})
		}
	}
}
