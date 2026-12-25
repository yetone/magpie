package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// openRouterMessagesAt has h answer in openrouter.ai's place for s, in
// process, and saves a provider there with a Messages URL and models.
func openRouterMessagesAt(t *testing.T, h http.Handler, models ...string) *Server {
	t.Helper()
	if err := provider.Save(provider.Provider{ID: "openrouter", Name: "OpenRouter", Preset: "openrouter", Key: "kor",
		Models: models, Anthropic: "https://openrouter.ai/api"}); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.client = &http.Client{Transport: openRouterIs{h, http.DefaultTransport}}
	return s
}

type openRouterIs struct {
	h    http.Handler
	next http.RoundTripper
}

func (o openRouterIs) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() != "openrouter.ai" {
		return o.next.RoundTrip(r)
	}
	rec := httptest.NewRecorder()
	o.h.ServeHTTP(rec, r)
	res := rec.Result()
	res.Request = r
	return res, nil
}

// dshUnsignedTurns is a conversation as dsh keeps one with a model that
// signs no thinking: the field missing, or null, on a turn that calls a
// tool and on one that answers.
const dshUnsignedTurns = `{"model":"%s","max_tokens":32000,"stream":false,"thinking":{"type":"adaptive"},
	"tools":[{"name":"bash","input_schema":{"type":"object","properties":{"command":{"type":"string"}}}}],
	"messages":[
	{"role":"user","content":"fix the login bug"},
	{"role":"assistant","content":[{"type":"thinking","thinking":"List the files."},{"type":"tool_use","id":"toolu_1","name":"bash","input":{"command":"ls"}}]},
	{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"main.go"}]},
	{"role":"assistant","content":[{"type":"thinking","thinking":"Enough read.","signature":null},{"type":"text","text":"It is fixed."}]},
	{"role":"user","content":"and the test?"},
	{"role":"assistant","content":[{"type":"thinking","thinking":"Signed.","signature":"EqQBCkgIBxAB"},{"type":"text","text":"It passes."}]},
	{"role":"user","content":"thanks, now commit"}]}`

// cxzlw on Discord: every turn of a long dsh conversation answered 400,
// "Invalid Anthropic Messages API request", on OpenRouter: 209 of its 223
// thinking blocks, dsh's own history, had no signature. #2883's fix gave
// one to the blocks magpie writes, not to those the client sent. Each goes
// with an empty one now, for any model there; a signed one as it came.
func TestOpenRouterTakesUnsignedHistory(t *testing.T) {
	for _, model := range []string{"deepseek/deepseek-v4.1-flash-1017", "z-ai/glm-5.3"} {
		t.Run(model, func(t *testing.T) {
			f := &fake{t: t, ctype: "application/json", reply: anthropicWholeOK, refuse: openRouterRefuseAnthropic}
			setup(t, provider.Anthropic, f)
			s := openRouterMessagesAt(t, f, model)
			code, body := postTo(t, s, "/v1/messages", strings.Replace(dshUnsignedTurns, "%s", "openrouter/"+model, 1))
			if code != 200 || f.calls != 1 {
				t.Fatalf("%d after %d calls: %s", code, f.calls, body)
			}
			ms := sentAnthropicMessages(t, f.got)
			sameJSON(t, ms[1], `{"role":"assistant","content":[{"type":"thinking","thinking":"List the files.","signature":""},{"type":"tool_use","id":"toolu_1","name":"bash","input":{"command":"ls"}}]}`)
			sameJSON(t, ms[3], `{"role":"assistant","content":[{"type":"thinking","thinking":"Enough read.","signature":""},{"type":"text","text":"It is fixed."}]}`)
			sameJSON(t, ms[5], `{"role":"assistant","content":[{"type":"thinking","thinking":"Signed.","signature":"EqQBCkgIBxAB"},{"type":"text","text":"It passes."}]}`)
		})
	}
}

// Another vendor's request isn't touched: its model, asked the same, is
// sent the thinking without a signature, as the client wrote it. And a
// history OpenRouter takes goes byte for byte.
func TestUnsignedHistoryElsewhereAsItCame(t *testing.T) {
	f := &fake{t: t, ctype: "application/json", reply: anthropicWholeOK}
	setup(t, provider.Anthropic, f)
	if code, body := post(t, "/v1/messages", strings.Replace(dshUnsignedTurns, "%s", "fake/m1", 1)); code != 200 {
		t.Fatalf("%d: %s", code, body)
	}
	ms := sentAnthropicMessages(t, f.got)
	sameJSON(t, ms[1], `{"role":"assistant","content":[{"type":"thinking","thinking":"List the files."},{"type":"tool_use","id":"toolu_1","name":"bash","input":{"command":"ls"}}]}`)

	signed := []byte(`{"model":"z-ai/glm-5.3", "messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"a","signature":""}, {"type":"text","text":"b"}]}]}`)
	if got := thinkingAsRead(signed, false, true); string(got) != string(signed) {
		t.Errorf("a signed history was written anew: %s", got)
	}
}

// A request OpenRouter's schema still turns away is asked of the group's
// next member, another vendor, and OpenRouter doesn't rest for it.
func TestOpenRouterSchemaRefusalAsksTheNext(t *testing.T) {
	refused := `{"type":"error","error":{"type":"invalid_request_error","message":"Invalid Anthropic Messages API request","metadata":{"raw":[{"path":["messages",1,"content"],"message":"Invalid input"}]}}}`
	next := &fake{t: t, ctype: "application/json", reply: anthropicWholeOK}
	setup(t, provider.Anthropic, next)
	or := &fake{t: t, ctype: "application/json", refuse: func([]byte) (int, string) { return 400, refused }}
	s := openRouterMessagesAt(t, or, "z-ai/glm-5.3")
	refusalGroup(t, "openrouter/z-ai/glm-5.3", "fake/m1")
	for i := 1; i <= 2; i++ {
		code, body := postTo(t, s, "/v1/messages", `{"model":"group/g","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 || or.calls != i || next.calls != i {
			t.Fatalf("turn %d: %d, OpenRouter asked %d times, the next %d: %s", i, code, or.calls, next.calls, body)
		}
	}
}
