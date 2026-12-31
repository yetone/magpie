package gateway

import (
	"net/http/httptest"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// deepJSON is a text of nothing but levels, 262,144 of them. Followed down a
// call a level it fills the stack these tests leave, which ends the process
// and not only the request: a red here is the test binary's end.
func deepJSON() (open, arrays, inString string) {
	const n = 1 << 18
	open = strings.Repeat("[", n)
	return open, open + strings.Repeat("]", n), strings.Repeat(`{\"a\":`, n) + "1" + strings.Repeat("}", n)
}

// smallStack leaves a goroutine 8 MB of the 1 GB it may have, 32 bytes for
// each of deepJSON's levels: a call takes more. The test is skipped under
// the race detector, which has nothing to find in one reader's calls and
// makes reading the brackets so slow that it ran past CI's 8 minutes.
func smallStack(t *testing.T) {
	if raceOn {
		t.Skip("run without the race detector")
	}
	was := debug.SetMaxStack(8 << 20)
	t.Cleanup(func() { debug.SetMaxStack(was) })
}

// What a vendor or a relay answers is as deep as it likes: an error, or an
// event of a stream, of nothing but brackets is passed on or said, and
// the gateway goes on serving.
func TestDeepVendorReply(t *testing.T) {
	smallStack(t)
	quickRetries(t) // most of these replies are asked for again
	open, arrays, inString := deepJSON()
	const js, ev = "application/json", "text/event-stream"
	replies := map[string]fake{
		"an error":           {code: 400, ctype: js, reply: open},
		"in an error":        {code: 500, ctype: js, reply: `{"error":{"message":"no","error_type":"x","x":` + arrays + `}}`},
		"in what it says":    {code: 429, ctype: js, reply: `{"error":{"message":"` + inString + `"}}`},
		"an answer":          {ctype: js, reply: `{"id":"x","error_type":1,"x":` + arrays + `}`},
		"an event":           {ctype: ev, reply: "data: " + open + "\n\n"},
		"in an event":        {ctype: ev, reply: `data: {"type":"tool_use","error_type":1,"x":` + arrays + "}\n\n"},
		"in a function call": {ctype: ev, reply: `data: {"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"f","args":{"a":` + arrays + `}}}]},"finishReason":"STOP"}]}` + "\n\n"},
		"in a tool's arguments": {ctype: ev, reply: `data: {"id":"x","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"f","arguments":"` + inString + `"}}]}}]}` +
			"\n\n" + `data: {"id":"x","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n"},
	}
	asks := map[string]string{
		"/v1/chat/completions": `{"model":"fake/m1","stream":true,"messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"f","parameters":{"type":"object","properties":{"a":{},"b":{"type":"object"}}}}}]}`,
		"/v1/responses":        `{"model":"fake/m1","stream":true,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}],"tools":[{"type":"function","name":"f","parameters":{"type":"object","properties":{"a":{},"b":{"type":"object"}}}}]}`,
		"/v1/messages":         `{"model":"fake/m1","max_tokens":99,"stream":true,"messages":[{"role":"user","content":"hi"}],"tools":[{"name":"f","input_schema":{"type":"object","properties":{"a":{},"b":{"type":"object"}}}}]}`,
		"/v1beta/models/fake/m1:streamGenerateContent?alt=sse": `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"tools":[{"functionDeclarations":[{"name":"f","parameters":{"type":"object","properties":{"a":{}}}}]}]}`,
		interactionsPath: `{"model":"fake/m1","stream":true,"input":"hi","tools":[{"type":"function","name":"f","parameters":{"type":"object","properties":{"a":{}}}}]}`,
	}
	for _, spoken := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		for path, body := range asks {
			for where, reply := range replies {
				t.Run(string(spoken)+strings.ReplaceAll(path, "/", " ")+" "+where, func(t *testing.T) {
					up := &fake{code: reply.code, ctype: reply.ctype, reply: reply.reply}
					setup(t, spoken, up)
					w := httptest.NewRecorder()
					New().Handler().ServeHTTP(w, jsonPost(path, body))
					if up.calls == 0 {
						t.Errorf("the vendor wasn't asked: %d %.200s", w.Code, w.Body)
					}
				})
			}
		}
	}
}

// So is what a caller sends, and what its tools and model said: such a
// body is refused or sent on, never followed down.
func TestDeepRequestBody(t *testing.T) {
	smallStack(t)
	open, arrays, inString := deepJSON()
	bodies := map[string]string{
		"/v1/chat/completions a body":                          `{"model":"fake/m1","messages":` + open,
		"/v1/chat/completions a member":                        `{"model":"fake/m1","messages":[{"role":"user","content":"hi"}],"thinking":` + arrays + `}`,
		"/v1/chat/completions a call's args":                   `{"model":"fake/m1","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"f","arguments":"` + inString + `"}}]},{"role":"tool","tool_call_id":"c1","content":"` + inString + `"}]}`,
		"/v1/responses a body":                                 `{"model":"fake/m1","input":` + open,
		"/v1/responses a member":                               `{"model":"fake/m1","input":"hi","reasoning":` + arrays + `}`,
		"/v1/responses a call's args":                          `{"model":"fake/m1","input":[{"role":"user","content":"hi"},{"type":"function_call","call_id":"c1","name":"f","arguments":"` + inString + `"},{"type":"function_call_output","call_id":"c1","output":"` + inString + `"}]}`,
		"/v1/messages a body":                                  `{"model":"fake/m1","max_tokens":9,"messages":` + open,
		"/v1/messages a member":                                `{"model":"fake/m1","max_tokens":9,"messages":[{"role":"user","content":"hi"}],"output_config":` + arrays + `,"thinking":` + arrays + `}`,
		"/v1/messages a call's input":                          `{"model":"fake/m1","max_tokens":9,"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"f","input":{"a":` + arrays + `}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"` + inString + `"}]}]}`,
		"/v1/messages/count_tokens a body":                     `{"model":"fake/m1","messages":` + open,
		"/v1/messages/count_tokens a member":                   `{"model":"fake/m1","messages":[{"role":"user","content":"hi"}],"thinking":` + arrays + `}`,
		"/v1/embeddings a member":                              `{"model":"fake/m1","input":` + arrays + `}`,
		"/v1/images/generations a member":                      `{"model":"fake/m1","prompt":"hi","x":` + arrays + `}`,
		"/v1/responses/compact a body":                         `{"model":"fake/m1","input":` + open,
		"/v1/decisions a body":                                 `{"model":"fake/m1","state":` + open,
		"/v1/rerank a member":                                  `{"model":"fake/m1","query":"a","documents":` + arrays + `}`,
		"/api/chat a member":                                   `{"model":"fake/m1","messages":[{"role":"user","content":"hi"}],"format":` + arrays + `}`,
		interactionsPath + " a call's args":                    `{"model":"fake/m1","input":[{"type":"text","text":"hi"},{"type":"function_call","id":"c1","name":"f","arguments":{"a":` + arrays + `}}]}`,
		"/v1beta/models/fake/m1:generateContent a call's args": `{"contents":[{"role":"user","parts":[{"text":"hi"}]},{"role":"model","parts":[{"functionCall":{"name":"f","args":{"a":` + arrays + `}}}]},{"role":"user","parts":[{"functionResponse":{"name":"f","response":{"a":"` + inString + `"}}}]}]}`,
	}
	for _, spoken := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		for what, body := range bodies {
			path, where, _ := strings.Cut(what, " ")
			t.Run(string(spoken)+strings.ReplaceAll(path, "/", " ")+" "+where, func(t *testing.T) {
				setup(t, spoken, &fake{ctype: "application/json", code: 400, reply: `{"error":{"message":"no"}}`})
				w := httptest.NewRecorder()
				New().Handler().ServeHTTP(w, jsonPost(path, body))
				if w.Code < 400 {
					t.Errorf("%d %.200s", w.Code, w.Body)
				}
				t.Logf("%d %.120s", w.Code, w.Body)
			})
		}
	}
}
