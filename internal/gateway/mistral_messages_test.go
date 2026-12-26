package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// mistralMessageMembers are the members of each message in Mistral's
// ChatCompletionRequest, and mistralInside those of what a message and the
// tools hold (https://docs.mistral.ai/openapi.yaml, additionalProperties
// false on every one).
var mistralMessageMembers = map[string][]string{
	"system":    {"role", "content"},
	"user":      {"role", "content"},
	"assistant": {"role", "content", "tool_calls", "prefix"},
	"tool":      {"role", "content", "tool_call_id", "name"},
}

var mistralInside = map[string][]string{
	"text":      {"type", "text"},
	"image_url": {"type", "image_url"},
	"thinking":  {"type", "thinking", "signature", "closed"},
	"call":      {"type", "function", "index", "id"},
	"called":    {"name", "arguments"},
	"tool":      {"type", "function"},
	"function":  {"name", "description", "strict", "parameters"},
}

// mistralRefuseInside answers as Mistral does a body with a member its
// schema has no room for inside the messages or the tools: lumi__88's 422
// extra_forbidden at ["body","messages",4,"assistant","cache_control"].
func mistralRefuseInside(body []byte) (int, string) {
	if code, reply := mistralRefuseNamed(body); code != 0 {
		return code, reply
	}
	var q struct {
		Messages []map[string]any `json:"messages"`
		Tools    []map[string]any `json:"tools"`
	}
	if json.Unmarshal(body, &q) != nil {
		return 400, `{"message":"bad body"}`
	}
	var detail []map[string]any
	look := func(m map[string]any, takes []string, at ...any) {
		for k := range m {
			if !slices.Contains(takes, k) {
				detail = append(detail, map[string]any{"type": "extra_forbidden", "msg": "Extra inputs are not permitted",
					"loc": append(append([]any{"body"}, at...), k)})
			}
		}
	}
	for i, m := range q.Messages {
		role, _ := m["role"].(string)
		look(m, mistralMessageMembers[role], "messages", i, role)
		parts, _ := m["content"].([]any)
		for j, p := range parts {
			part, _ := p.(map[string]any)
			kind, _ := part["type"].(string)
			look(part, mistralInside[kind], "messages", i, role, "content", j, kind)
		}
		calls, _ := m["tool_calls"].([]any)
		for j, c := range calls {
			call, _ := c.(map[string]any)
			look(call, mistralInside["call"], "messages", i, role, "tool_calls", j)
			fn, _ := call["function"].(map[string]any)
			look(fn, mistralInside["called"], "messages", i, role, "tool_calls", j, "function")
		}
	}
	for i, t := range q.Tools {
		look(t, mistralInside["tool"], "tools", i)
		fn, _ := t["function"].(map[string]any)
		look(fn, mistralInside["function"], "tools", i, "function")
	}
	if len(detail) == 0 {
		return 0, ""
	}
	b, _ := json.Marshal(map[string]any{"detail": detail})
	return 422, string(b)
}

const mistralMark = `"cache_control":{"type":"ephemeral"}`

// An agent's prompt cache marks reach a routing group's Mistral member
// where they sit in the messages: the plain turns passed, and the turn
// after any tool call, its mark beside the assistant's tool_calls, was
// refused with 422 extra_forbidden (lumi__88 on X, Alma).
func TestMistralMessagesGoWithoutCacheMarks(t *testing.T) {
	call := `{"id":"abcdefghi","type":"function","function":{"name":"read","arguments":"{\"cache_control\":1}"}`
	for name, body := range map[string]string{
		"beside the tool calls": `{"model":"m1","stream":true,"messages":[{"role":"system","content":"s"},{"role":"user","content":"read it"},` +
			`{"role":"assistant","content":null,"tool_calls":[` + call + `}],` + mistralMark + `},` +
			`{"role":"tool","tool_call_id":"abcdefghi","content":"the file",` + mistralMark + `}]}`,
		"on the parts": `{"model":"m1","stream":true,"messages":[{"role":"system","content":[{"type":"text","text":"s",` + mistralMark + `}]},` +
			`{"role":"user","content":[{` + mistralMark + `,"type":"text","text":"hi"}]}]}`,
		"on the calls and the tools": `{"model":"m1","stream":true,"messages":[{"role":"user","content":"read it"},` +
			`{"role":"assistant","content":"","tool_calls":[` + call + `,` + mistralMark + `}]},` +
			`{"role":"tool","tool_call_id":"abcdefghi","content":"the file"}],` +
			`"tools":[{"type":"function","function":{"name":"read","parameters":{"type":"object","properties":{}},` + mistralMark + `},` + mistralMark + `}]}`,
		"on the request": `{"model":"m1","stream":true,"messages":[{"role":"user","content":"hi"}],` + mistralMark + `}`,
	} {
		f := &fake{t: t, reply: sse(mistralOK...), refuse: mistralRefuseInside}
		srv := mistralChatServer(t, f, "mistral")
		if code, reply := postTo(t, srv, "/v1/chat/completions", body); code != 200 || f.calls != 1 {
			t.Errorf("%s: %d after %d calls: %s", name, code, f.calls, reply)
		}
	}
}

// What an agent keeps for itself on a message has no room there either:
// CodeBuddy's skipRun (#7639), and the empty fields a reply of OpenAI's
// SDK is sent back with.
func TestMistralMessagesGoWithoutAgentFields(t *testing.T) {
	body := `{"model":"m1","stream":true,"messages":[{"role":"user","content":"hi","skipRun":false,"name":"ann"},` +
		`{"role":"assistant","content":"ok","refusal":null,"annotations":[],"audio":null,"function_call":null},{"role":"user","content":"go on"}]}`
	f := &fake{t: t, reply: sse(mistralOK...), refuse: mistralRefuseInside}
	srv := mistralChatServer(t, f, "mistral")
	if code, reply := postTo(t, srv, "/v1/chat/completions", body); code != 200 || f.calls != 1 {
		t.Errorf("%d after %d calls: %s", code, f.calls, reply)
	}
}

// Another vendor's request keeps its marks where they came: it is their
// prompt cache.
func TestAnotherVendorKeepsCacheMarks(t *testing.T) {
	body := `{"model":"m1","stream":true,"messages":[{"role":"user","content":"hi",` + mistralMark + `},` +
		`{"role":"assistant","content":"ok"},{"role":"user","content":[{"type":"text","text":"go on",` + mistralMark + `}]}]}`
	f := &fake{t: t, reply: sse(mistralOK...)}
	up := setup(t, provider.Chat, f)
	p, _ := provider.Find("fake")
	p.Chat = up.URL + "/v1"
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if code, reply := postTo(t, New(), "/v1/chat/completions", body); code != 200 {
		t.Fatalf("%d: %s", code, reply)
	}
	if n := bytes.Count(f.got, []byte(mistralMark)); n != 2 {
		t.Errorf("%d of 2 marks reached another vendor: %s", n, f.got)
	}
}

// Only the members Mistral has no room for go: every other byte keeps its
// place, the same words in a text, a call's arguments or a tool's
// parameters are the conversation's, and a member that holds what the
// model said is left for Mistral to answer for, not lost unsaid.
func TestMistralMessagesFitBytes(t *testing.T) {
	for _, c := range [][2]string{
		{`{"model":"m1", "messages" : [ {"role":"user", "content":"\"cache_control\":1" , ` + mistralMark + ` } , {"role":"user","content":[ {"type":"text", ` + mistralMark + `, "text":"a"} ]}]}`,
			`{"model":"m1", "messages" : [ {"role":"user", "content":"\"cache_control\":1" } , {"role":"user","content":[ {"type":"text", "text":"a"} ]}]}`},
		{`{"messages":[{` + mistralMark + `,"role":"assistant","tool_calls":[{"id":"a","extra_content":{"google":{"thought_signature":"x"}},"function":{"name":"f","arguments":"{\"cache_control\":{}}"}}]}]}`,
			`{"messages":[{"role":"assistant","tool_calls":[{"id":"a","function":{"name":"f","arguments":"{\"cache_control\":{}}"}}]}]}`},
		{`{"tools":[{"type":"function",` + mistralMark + `,"function":{"name":"f","parameters":{"properties":{"cache_control":{"type":"string"}}}}}],"messages":[]}`,
			`{"tools":[{"type":"function","function":{"name":"f","parameters":{"properties":{"cache_control":{"type":"string"}}}}}],"messages":[]}`},
		{`{"messages":[{"role":"tool","name":"f","tool_call_id":"a","content":"x"},{"role":"assistant","prefix":true,"content":"x"}]}`, ""},
		{`{"messages":[{"role":"assistant","content":null,"function_call":{"name":"f","arguments":"{}"}},{"role":"assistant","refusal":"no"}]}`, ""},
		{`{"messages":"cache_control","tools":{"cache_control":1}}`, ""},
		{`{"messages":[1,null,"cache_control",[],{}],"tools":[1]}`, ""},
		{`{"messages":[{"role":"user","cache_control"`, ""},
	} {
		want := c[1]
		if want == "" {
			want = c[0]
		}
		if got := string(mistralChatFit([]byte(c[0]))); got != want {
			t.Errorf("fit:\n%s\nwant\n%s", got, want)
		}
	}
}

// A long conversation's marks are taken out in one pass.
func BenchmarkMistralMessagesFit(b *testing.B) {
	var msgs []string
	for i := range 400 {
		msgs = append(msgs, fmt.Sprintf(`{"role":"user","content":"%d %s"}`, i, strings.Repeat("some text \\n", 450)))
	}
	plain := []byte(`{"model":"m1","messages":[` + strings.Join(msgs, ",") + `]}`)
	msgs[len(msgs)-1] = `{"role":"user","content":"last",` + mistralMark + `}`
	marked := []byte(`{"model":"m1","messages":[` + strings.Join(msgs, ",") + `]}`)
	for name, body := range map[string][]byte{"plain": plain, "marked": marked} {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				mistralChatFit(body)
			}
		})
	}
}
