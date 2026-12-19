package gateway

import (
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// cursorAgentBody is a Responses request as Cursor's agent sends it to
// /chat/completions on the user's own OpenAI key and base URL: input with
// a "messages": [] stub, flat tools with ApplyPatch, reasoning, include,
// store false and stream_options (as LiteLLM's Cursor endpoint takes it,
// tests/integration/providers/test_cursor_responses_wire.py), here with a
// turn of history: a reasoning item, a function call and a custom tool
// call with their outputs, and the assistant's text.
const cursorAgentBody = `{"model":"MODEL","stream":STREAM,"stream_options":{"include_usage":true},"store":false,"user":"u1",
 "include":["reasoning.encrypted_content"],"reasoning":{"effort":"high","summary":"auto"},"text":{"verbosity":"low"},
 "messages":[],
 "instructions":"You are Cursor's agent.",
 "input":[
  {"role":"user","content":[{"type":"input_text","text":"Add notes.md"}]},
  {"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"Look first."}],"encrypted_content":"gAAAA-sealed"},
  {"type":"function_call","id":"fc_1","call_id":"call_1","name":"Shell","arguments":"{\"command\":\"ls\"}"},
  {"type":"function_call_output","call_id":"call_1","output":"README.md"},
  {"type":"custom_tool_call","id":"ctc_1","call_id":"call_2","name":"ApplyPatch","input":"*** Begin Patch\n*** Add File: notes.md\n+hi\n*** End Patch"},
  {"type":"custom_tool_call_output","call_id":"call_2","output":"Done"},
  {"type":"message","role":"assistant","content":[{"type":"output_text","text":"Added notes.md.","annotations":[]}]},
  {"role":"user","content":[{"type":"input_text","text":"Thanks"}]}
 ],
 "tools":[{"type":"function","name":"Shell","description":"Run a command.","parameters":{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]},"strict":false},
  {"type":"custom","name":"ApplyPatch","description":"Edit files.","format":{"type":"grammar","syntax":"lark","definition":"start: begin_patch hunk+ end_patch"}}],
 "tool_choice":"auto"}`

// Cursor's agent's Responses request on the Chat route reaches the model
// whole, whatever API serves it: the conversation, its calls and their
// outputs, and both tools, where before a Messages or Responses upstream
// was asked with no conversation at all and a Chat one handed Responses'
// fields (Anotiaww on X). The reply is Chat's, as Cursor reads it.
func TestCursorResponsesBodyOnChatReachesTheModel(t *testing.T) {
	srv, seen := relayOfEvery(t)
	for _, route := range []struct {
		name, model, path string
		p                 provider.Provider
	}{
		{"chat", "kimi-k3", "/v1/chat/completions", provider.Provider{Chat: srv.URL + "/v1"}},
		{"messages", "claude-opus-5-5", "/v1/messages", provider.Provider{Anthropic: srv.URL}},
		{"responses", "gpt-5.5", "/v1/responses", provider.Provider{Responses: srv.URL + "/v1"}},
	} {
		for _, stream := range []string{"false", "true"} {
			t.Run(route.name+"/stream="+stream, func(t *testing.T) {
				fresh(t)
				p := route.p
				p.ID, p.Name, p.Key, p.Models = "vend", "Vend", "k", []string{route.model}
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
				seen()
				body := strings.NewReplacer("MODEL", route.model, "STREAM", stream).Replace(cursorAgentBody)
				code, got := post(t, "/v1/chat/completions", body)
				if code != 200 {
					t.Fatalf("%d %s", code, got)
				}
				paths, bodies := seen()
				if len(paths) != 1 || paths[0] != route.path {
					t.Fatalf("asked %v, want %s", paths, route.path)
				}
				up := bodies[0]
				for _, want := range []string{"You are Cursor's agent.", "Add notes.md", "README.md", "Added notes.md.", "Thanks", "*** Add File: notes.md"} {
					if !strings.Contains(up, want) {
						t.Errorf("%q never reached the model: %s", want, up)
					}
				}
				if strings.Contains(up, "gAAAA-sealed") {
					t.Errorf("sealed reasoning sent to another API: %s", up)
				}
				names := 0
				for _, tl := range gjson.Get(up, "tools").Array() {
					switch tl.Get("name").String() + tl.Get("function.name").String() {
					case "Shell", "ApplyPatch":
						names++
					}
				}
				if names != 2 {
					t.Errorf("tools reached the model as %s", gjson.Get(up, "tools").Raw)
				}
				if route.name == "chat" {
					u := gjson.Parse(up)
					for _, k := range []string{"input", "instructions", "include", "store", "reasoning", "text"} {
						if u.Get(k).Exists() {
							t.Errorf("Responses' %s handed to a Chat API: %s", k, up)
						}
					}
					if u.Get("reasoning_effort").String() != "high" {
						t.Errorf("effort lost: %s", up)
					}
				}
				if stream == "false" {
					if gjson.Get(got, "choices.0.message.content").String() != "ok" {
						t.Fatalf("reply is not Chat's: %s", got)
					}
				} else if !strings.Contains(got, `"chat.completion.chunk"`) {
					t.Fatalf("reply is not Chat's: %s", got)
				}
			})
		}
	}
}

// The Chat request a Responses body means, field by field.
func TestChatFromResponses(t *testing.T) {
	b, err := chatFromResponses([]byte(strings.NewReplacer("MODEL", "m", "STREAM", "false").Replace(cursorAgentBody)))
	if err != nil {
		t.Fatal(err)
	}
	c := gjson.ParseBytes(b)
	ms := c.Get("messages").Array()
	roles := []string{}
	for _, m := range ms {
		roles = append(roles, m.Get("role").String())
	}
	if got := strings.Join(roles, " "); got != "system user assistant tool assistant tool assistant user" {
		t.Fatalf("roles %q: %s", got, b)
	}
	a := ms[2]
	if a.Get("reasoning_content").String() != "Look first." {
		t.Errorf("the reasoning's text isn't the assistant's reasoning_content: %s", a.Raw)
	}
	if calls := a.Get("tool_calls").Array(); len(calls) != 1 || calls[0].Get("function.name").String() != "Shell" || calls[0].Get("id").String() != "call_1" {
		t.Fatalf("calls %s", a.Get("tool_calls").Raw)
	}
	calls := ms[4].Get("tool_calls").Array()
	if len(calls) != 1 || calls[0].Get("id").String() != "call_2" || ms[4].Get("reasoning_content").Exists() {
		t.Fatalf("ApplyPatch's call %s", ms[4].Raw)
	}
	if in := gjson.Get(calls[0].Get("function.arguments").String(), "input").String(); !strings.HasPrefix(in, "*** Begin Patch\n") {
		t.Errorf("ApplyPatch's input is %q", in)
	}
	if ms[3].Get("tool_call_id").String() != "call_1" || ms[5].Get("tool_call_id").String() != "call_2" || ms[5].Get("content").String() != "Done" {
		t.Errorf("outputs %s %s", ms[3].Raw, ms[5].Raw)
	}
	if ms[6].Get("content").String() != "Added notes.md." {
		t.Errorf("assistant text %s", ms[6].Raw)
	}
	if c.Get("tools.0.function.name").String() != "Shell" || c.Get("tools.1.type").String() != "custom" {
		t.Errorf("tools %s", c.Get("tools").Raw)
	}
	for k, want := range map[string]string{"reasoning_effort": "high", "verbosity": "low", "user": "u1", "stream_options.include_usage": "true", "tool_choice": "auto"} {
		if got := c.Get(k).String(); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	r, err := parseChat(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tools) != 2 || !r.Namespaced["ApplyPatch"].Custom {
		t.Errorf("read as tools %+v", r.Tools)
	}

	b, err = chatFromResponses([]byte(`{"model":"m","input":"hi","max_output_tokens":99,"tool_choice":{"type":"function","name":"Shell"},
	 "tools":[{"type":"function","name":"Shell"},{"type":"web_search"}],
	 "text":{"format":{"type":"json_schema","name":"out","schema":{"type":"object"},"strict":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	c = gjson.ParseBytes(b)
	for k, want := range map[string]string{"messages.0.content": "hi", "max_completion_tokens": "99", "tool_choice.function.name": "Shell",
		"tools.#": "1", "response_format.type": "json_schema", "response_format.json_schema.name": "out", "response_format.json_schema.strict": "true"} {
		if got := c.Get(k).String(); got != want {
			t.Errorf("%s = %q, want %q: %s", k, got, want, b)
		}
	}

	for _, bad := range []string{
		`{"model":"m","input":"hi","previous_response_id":"resp_1"}`,
		`{"model":"m","input":[{"type":"item_reference","id":"msg_1"}]}`,
		`{"model":"m","input":[{"role":"user","content":[{"type":"input_image","file_id":"file_1"}]}]}`,
	} {
		if _, err := chatFromResponses([]byte(bad)); err == nil {
			t.Errorf("%s read as a Chat request", bad)
		}
	}
}

// Only a body with an input and no messages in it is Responses'.
func TestResponsesShaped(t *testing.T) {
	for body, want := range map[string]bool{
		`{"model":"m","input":"hi"}`: true,
		`{"model":"m","input":[{"role":"user","content":"hi"}],"messages":[]}`:  true,
		`{"model":"m","input":[],"messages":null}`:                              true,
		`{"model":"m","messages":[{"role":"user","content":"hi"}]}`:             false,
		`{"model":"m","messages":[{"role":"user","content":"hi"}],"input":"x"}`: false,
		`{"model":"m","input":null,"messages":[]}`:                              false,
		`{"model":"m","messages":[{"role":"user","content":"\"input\""}]}`:      false,
	} {
		if got := responsesShaped([]byte(body)); got != want {
			t.Errorf("%s: %v, want %v", body, got, want)
		}
	}
}

// A flat function tool_choice (Cursor's, beside its flat tools) names the
// function, nested as Chat's for a relay and read for a translation.
func TestChatFlatFunctionChoice(t *testing.T) {
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"lookup"}}],"tool_choice":{"type":"function","name":"lookup"}}`)
	if got := gjson.GetBytes(shapeChatChoice(body), "tool_choice.function.name").String(); got != "lookup" {
		t.Fatalf("shaped %s", shapeChatChoice(body))
	}
	r, err := parseChat(body)
	if err != nil {
		t.Fatal(err)
	}
	if r.ToolChoice != "name:lookup" {
		t.Fatalf("read as %q", r.ToolChoice)
	}
}

// A Responses request that names a stored conversation or carries an item
// Chat has no place for is a 400 saying so, not a request with less in it.
func TestCursorResponsesBodyRefusedSaysWhy(t *testing.T) {
	srv, seen := relayOfEvery(t)
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "vend", Name: "Vend", Key: "k", Models: []string{"kimi-k3"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	seen()
	code, got := post(t, "/v1/chat/completions", `{"model":"kimi-k3","input":[{"type":"item_reference","id":"msg_1"}],"messages":[]}`)
	if code != 400 || !strings.Contains(got, "item_reference") {
		t.Fatalf("%d %s", code, got)
	}
	if paths, _ := seen(); len(paths) != 0 {
		t.Fatalf("asked %v", paths)
	}
}
