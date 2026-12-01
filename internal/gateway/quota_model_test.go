package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A reply's usage.quota names the model WorkBuddy counted the request
// against, which can be another than its chunks name (suspen on Discord:
// every chunk deepseek-v4.1-flash, the last usage's quota.model
// deepseek-v4.1-flash-economy). Only quota.model is from the report; the
// rest of the usage is WorkBuddy's credit chunk (wbCreditUsage). The
// quota's model is kept on the route and its try, for the request's
// details, beside what was served; a Chat reply relayed to a Chat client
// keeps the quota as it came; a Responses or Anthropic usage's quota is
// read the same.
func TestQuotaModelKeptOnTheRoute(t *testing.T) {
	const counted = "deepseek-v4.1-flash-economy"
	quota := `,"quota":{"model":"` + counted + `"}}`
	chatUsage := strings.TrimSuffix(wbCreditUsage, "}") + quota
	chatStream := sse(`data: {"id":"c","model":"deepseek-v4.1-flash","choices":[{"index":0,"delta":{"content":"hi"}}]}`,
		`data: {"id":"c","model":"deepseek-v4.1-flash","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],`+chatUsage+`}`, "data: [DONE]")
	chatWhole := `{"id":"c","model":"deepseek-v4.1-flash","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],` + chatUsage + `}`
	anthropicStream := sse(
		"event: message_start\ndata: "+`{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"deepseek-v4.1-flash","content":[],"usage":{"input_tokens":5,"output_tokens":0}}}`,
		"event: content_block_start\ndata: "+`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}`,
		"event: content_block_stop\ndata: "+`{"type":"content_block_stop","index":0}`,
		"event: message_delta\ndata: "+`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2`+quota+`}`,
		"event: message_stop\ndata: "+`{"type":"message_stop"}`)
	responsesStream := sse(
		"event: response.created\ndata: "+`{"type":"response.created","response":{"id":"r","model":"deepseek-v4.1-flash","status":"in_progress","output":[]}}`,
		"event: response.output_item.added\ndata: "+`{"type":"response.output_item.added","output_index":0,"item":{"type":"message","id":"i","role":"assistant","content":[]}}`,
		"event: response.output_text.delta\ndata: "+`{"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":"hi"}`,
		"event: response.output_item.done\ndata: "+`{"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"i","role":"assistant","content":[{"type":"output_text","text":"hi"}]}}`,
		"event: response.completed\ndata: "+`{"type":"response.completed","response":{"id":"r","model":"deepseek-v4.1-flash","status":"completed","output":[{"type":"message","id":"i","role":"assistant","content":[{"type":"output_text","text":"hi"}]}],"usage":{"input_tokens":5,"output_tokens":2`+quota+`}}`)
	const chat = `{"model":"m1","messages":[{"role":"user","content":"hi"}]}`
	const chatStreamed = `{"model":"m1","stream":true,"messages":[{"role":"user","content":"hi"}]}`
	const messages = `{"model":"m1","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`
	for _, c := range []struct {
		name         string
		proto        provider.Protocol
		ctype, reply string
		path, body   string
		relayed      bool // the client reads the upstream's own usage
	}{
		{"chat stream relayed", provider.Chat, "", chatStream, "/v1/chat/completions", chatStreamed, true},
		{"chat reply relayed", provider.Chat, "application/json", chatWhole, "/v1/chat/completions", chat, true},
		{"chat translated for Claude Code", provider.Chat, "", chatStream, "/v1/messages", messages, false},
		{"anthropic stream", provider.Anthropic, "", anthropicStream, "/v1/messages", messages, false},
		{"responses stream", provider.Responses, "", responsesStream, "/v1/chat/completions", chatStreamed, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			setup(t, c.proto, &fake{ctype: c.ctype, reply: c.reply})
			s := New()
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", c.path, strings.NewReader(c.body)))
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "hi") {
				t.Fatalf("gateway: %d %s", rec.Code, rec.Body)
			}
			r := lastRoute(s)
			if r.Counted != counted || len(r.Tries) != 1 || r.Tries[0].Counted != counted {
				t.Errorf("route counted %q, tries %+v; want %q", r.Counted, r.Tries, counted)
			}
			if r.Served != "deepseek-v4.1-flash" {
				t.Errorf("served %q: the quota's model is not the one that answered", r.Served)
			}
			if c.relayed && !strings.Contains(rec.Body.String(), `"quota":{"model":"`+counted+`"}`) {
				t.Errorf("the client's usage lost the quota as it came:\n%s", rec.Body)
			}
		})
	}
}

// Only a model's name in usage.quota counts: a quota of another shape, a
// model that is not a string, too long or with control characters, says
// none, and spoils none of the usage's counts.
func TestQuotaModelOf(t *testing.T) {
	for in, want := range map[string]string{
		`{"model":"deepseek-v4.1-flash-economy"}`: "deepseek-v4.1-flash-economy",
		`{"model":"  glm-5  ","left":12}`:         "glm-5",
		`{"model":{"id":"x"}}`:                    "",
		`{"model":7}`:                             "",
		`{"left":12}`:                             "",
		`"economy"`:                               "",
		`12`:                                      "",
		`{"model":"a\nb"}`:                        "",
		`{"model":"` + strings.Repeat("m", 129) + `"}`: "",
		`{"model":"` + strings.Repeat("m", 128) + `"}`: strings.Repeat("m", 128),
	} {
		if got := quotaModel([]byte(in)); got != want {
			t.Errorf("quotaModel(%s) = %q; want %q", in, got, want)
		}
	}
	u := cUsage{}
	if err := json.Unmarshal([]byte(`{"prompt_tokens":9,"completion_tokens":12,"quota":"economy"}`), &u); err != nil {
		t.Fatalf("a quota of another shape spoiled the usage: %v", err)
	}
	if got := u.usage(); got.Output != 12 || got.Counted != "" {
		t.Errorf("usage %+v", got)
	}
}
