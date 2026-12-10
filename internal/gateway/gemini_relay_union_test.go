package gateway

import (
	"net/http"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// iridite (#9460): a Gemini model behind a custom OpenAI Responses relay
// (Databricks AI Gateway serving system.ai.gemini-4-neon) is sent a tool
// schema with a list of types ("type": ["string", "null"]), and the relay
// turns it into a list of Google's own, which its Proto API refuses
// ("Proto field is not repeating, cannot start list"). The list goes as
// the one type it holds, a null beside it as nullable.
func TestGeminiRelayTypeListGoesAsOneType(t *testing.T) {
	f := &fake{t: t, reply: sse(
		`data: {"type":"response.created","response":{"id":"r1","model":"system.ai.gemini-4-neon"}}`,
		`data: {"type":"response.completed","response":{"id":"r1","output":[],"usage":{"input_tokens":5,"output_tokens":2}}}`)}
	f.refuse = func(body []byte) (int, string) {
		if strings.Contains(string(body), `"type":[`) {
			return http.StatusBadRequest, `{"error":{"code":400,"message":"Invalid JSON payload received. Unknown name \"type\" at 'tools[0].function_declarations[0].parameters.properties[0].value': Proto field is not repeating, cannot start list.","status":"INVALID_ARGUMENT"}}`
		}
		return 0, ""
	}
	up := setup(t, provider.Responses, f)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k",
		Responses: up.URL + "/v1", Models: []string{"system.ai.gemini-4-neon"}}); err != nil {
		t.Fatal(err)
	}
	code, body := post(t, "/v1/responses", `{"model":"relay/system.ai.gemini-4-neon","stream":true,"input":"hi",`+
		`"tools":[{"type":"function","name":"grep","parameters":{"type":"object","properties":{"pattern":{"type":["string","null"]}}}}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	if strings.Contains(string(f.got), `"type":[`) {
		t.Fatalf("the relay was sent a list of types: %s", f.got)
	}
	if !strings.Contains(string(f.got), `"type":"string"`) {
		t.Fatalf("the relay was sent no type: %s", f.got)
	}
	if !strings.Contains(string(f.got), `"nullable":true`) {
		t.Fatalf("the relay was sent no nullable beside the type: %s", f.got)
	}
}

// A model that does not name a Gemini keeps the client's type list: the
// one-type rule is Google's, not a rewrite of every relay's schema.
func TestGeminiRelayTypeListUntouchedForOtherModels(t *testing.T) {
	f := &fake{t: t, reply: sse(
		`data: {"type":"response.created","response":{"id":"r1","model":"relay/other-model"}}`,
		`data: {"type":"response.completed","response":{"id":"r1","output":[],"usage":{"input_tokens":5,"output_tokens":2}}}`)}
	up := setup(t, provider.Responses, f)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k",
		Responses: up.URL + "/v1", Models: []string{"other-model"}}); err != nil {
		t.Fatal(err)
	}
	code, body := post(t, "/v1/responses", `{"model":"relay/other-model","stream":true,"input":"hi",`+
		`"tools":[{"type":"function","name":"grep","parameters":{"type":"object","properties":{"pattern":{"type":["string","null"]}}}}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	if !strings.Contains(string(f.got), `"type":["string","null"]`) {
		t.Fatalf("a non-Gemini relay's type list was rewritten: %s", f.got)
	}
	if strings.Contains(string(f.got), `"nullable"`) {
		t.Fatalf("a non-Gemini relay got a nullable it did not ask for: %s", f.got)
	}
}

// codermaybe (#9460): OpenCode through DoneHub's gemini-4-neon on Chat
// Completions was refused the same way.
func TestGeminiChatTypeListGoesAsOneType(t *testing.T) {
	f := &fake{t: t, reply: sse(
		`data: {"id":"c1","object":"chat.completion.chunk","model":"gemini-4-neon","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`,
		`data: [DONE]`)}
	f.refuse = func(body []byte) (int, string) {
		if strings.Contains(string(body), `"type":[`) {
			return http.StatusBadRequest, `{"error":{"code":400,"message":"Invalid JSON payload received. Unknown name \"type\" at 'tools[0].function_declarations[6].parameters.properties[5].value': Proto field is not repeating, cannot start list.","status":"INVALID_ARGUMENT"}}`
		}
		return 0, ""
	}
	up := setup(t, provider.Chat, f)
	if err := provider.Save(provider.Provider{ID: "donehub", Name: "DoneHub", Key: "k",
		Chat: up.URL + "/v1", Models: []string{"gemini-4-neon"}}); err != nil {
		t.Fatal(err)
	}
	code, body := post(t, "/v1/chat/completions", `{"model":"donehub/gemini-4-neon","stream":true,"messages":[{"role":"user","content":"hi"}],`+
		`"tools":[{"type":"function","function":{"name":"grep","parameters":{"type":"object","properties":{"limit":{"type":["number","null"]}}}}}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	if limit := gjson.GetBytes(f.got, "tools.0.function.parameters.properties.limit"); limit.Raw != `{"type":"number","nullable":true}` {
		t.Fatalf("the relay was sent %s, want one type, nullable", limit.Raw)
	}
}

// Of a list of two types the one the schema's keywords say is kept, and a
// schema that says nullable itself isn't given a second; a list of null
// alone, and a schema of one type, go as they came.
func TestGeminiTypeListShapes(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{"type":["string","array"],"items":{"type":"string"}}`, `{"type":"array","items":{"type":"string"}}`},
		{`{"type":["null","integer","string"]}`, `{"type":"integer","nullable":true}`},
		{`{"type":["string","null"],"nullable":true}`, `{"type":"string","nullable":true}`},
		{`{"type":"object","properties":{"a":{"anyOf":[{"type":["string","null"]}]}}}`, `{"type":"object","properties":{"a":{"anyOf":[{"type":"string","nullable":true}]}}}`},
		{`{"type":["null"]}`, `{"type":["null"]}`},
		{`{"type":"string"}`, `{"type":"string"}`},
	} {
		body := `{"model":"system.ai.gemini-4-neon","tools":[{"type":"function","name":"f","parameters":{"type":"object","properties":{"p":` + c.in + `}}}]}`
		got := gjson.GetBytes(geminiTypeLists([]byte(body)), "tools.0.parameters.properties.p").Raw
		if got != c.want {
			t.Errorf("%s went as %s, want %s", c.in, got, c.want)
		}
	}
	for id, want := range map[string]bool{
		"system.ai.gemini-4-neon": true, "relay/system.ai.gemini-4-neon": true, "gemini-4-neon": true,
		"google/gemini-3.8-flash": true, "gpt-5.5": false, "claude-opus-5": false, "databricks-meta-llama": false,
	} {
		if geminiNamed(id) != want {
			t.Errorf("geminiNamed(%q) = %v, want %v", id, !want, want)
		}
	}
}
