package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// cursorPatch is the input a model writes for Cursor's ApplyPatch: quotes
// and new lines, which the arguments carry escaped.
const cursorPatch = "*** Begin Patch\n*** Add File: notes.md\n+say \"hi\"\n*** End Patch"

// patchCaller is an upstream on every API that answers with a call to
// ApplyPatch, its arguments {key: cursorPatch} given in three pieces when
// streamed, and records what it was asked.
func patchCaller(t *testing.T, key string) (*httptest.Server, func() (paths, bodies []string)) {
	t.Helper()
	args, _ := json.Marshal(map[string]string{key: cursorPatch})
	a := string(args)
	cut := []string{a[:12], a[12:40], a[40:]}
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	var mu sync.Mutex
	var paths, bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		paths, bodies = append(paths, r.URL.Path), append(bodies, string(b))
		mu.Unlock()
		stream := streamOf(b)
		if stream {
			w.Header().Set("Content-Type", "text/event-stream")
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		switch {
		case r.URL.Path == "/v1/messages" && stream:
			s := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"x\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n" +
				"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_1\",\"name\":\"ApplyPatch\",\"input\":{}}}\n\n"
			for _, c := range cut {
				s += "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":" + q(c) + "}}\n\n"
			}
			s += "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n" +
				"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"output_tokens\":1}}\n\n" +
				"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
			io.WriteString(w, s)
		case r.URL.Path == "/v1/messages":
			io.WriteString(w, `{"id":"m","type":"message","role":"assistant","model":"x","content":[{"type":"tool_use","id":"toolu_1","name":"ApplyPatch","input":`+a+`}],"stop_reason":"tool_use","usage":{"input_tokens":1,"output_tokens":1}}`)
		case r.URL.Path == "/v1/responses" && stream:
			s := "event: response.output_item.added\ndata: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"function_call\",\"id\":\"fc_1\",\"call_id\":\"call_1\",\"name\":\"ApplyPatch\",\"arguments\":\"\"}}\n\n"
			for _, c := range cut {
				s += "event: response.function_call_arguments.delta\ndata: {\"type\":\"response.function_call_arguments.delta\",\"item_id\":\"fc_1\",\"output_index\":0,\"delta\":" + q(c) + "}\n\n"
			}
			item := `{"type":"function_call","id":"fc_1","call_id":"call_1","name":"ApplyPatch","arguments":` + q(a) + `,"status":"completed"}`
			s += "event: response.output_item.done\ndata: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":" + item + "}\n\n" +
				"event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"r\",\"object\":\"response\",\"status\":\"completed\",\"model\":\"x\",\"output\":[" + item + "],\"usage\":{\"input_tokens\":1,\"output_tokens\":1,\"total_tokens\":2}}}\n\n"
			io.WriteString(w, s)
		case r.URL.Path == "/v1/responses":
			io.WriteString(w, `{"id":"r","object":"response","status":"completed","model":"x","output":[{"type":"function_call","id":"fc_1","call_id":"call_1","name":"ApplyPatch","arguments":`+q(a)+`,"status":"completed"}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
		case stream:
			s := "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":\"x\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"ApplyPatch\",\"arguments\":\"\"}}]}}]}\n\n"
			for _, c := range cut {
				s += "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":\"x\",\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":" + q(c) + "}}]}}]}\n\n"
			}
			s += "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":\"x\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\ndata: [DONE]\n\n"
			io.WriteString(w, s)
		default:
			io.WriteString(w, `{"id":"c","object":"chat.completion","model":"x","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"ApplyPatch","arguments":`+q(a)+`}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() ([]string, []string) {
		mu.Lock()
		defer mu.Unlock()
		p, b := paths, bodies
		paths, bodies = nil, nil
		return p, b
	}
}

// replyCalls is the tool calls of a Chat reply, streamed or whole, each
// call's arguments joined.
func replyCalls(t *testing.T, stream bool, body string) (names, args []string) {
	t.Helper()
	if !stream {
		for _, c := range gjson.Get(body, "choices.0.message.tool_calls").Array() {
			names, args = append(names, c.Get("function.name").String()), append(args, c.Get("function.arguments").String())
		}
		return names, args
	}
	for _, ev := range events(body) {
		raw, _ := json.Marshal(ev)
		for _, c := range gjson.GetBytes(raw, "choices.0.delta.tool_calls").Array() {
			i := int(c.Get("index").Int())
			for len(names) <= i {
				names, args = append(names, ""), append(args, "")
			}
			names[i] += c.Get("function.name").String()
			args[i] += c.Get("function.arguments").String()
		}
	}
	return names, args
}

// Cursor's agent, on a model set up with the user's own OpenAI API key
// and base URL, edits files through ApplyPatch, a custom (grammar) tool
// it sends on the Chat route in Responses' flat shape (Anotiaww on X).
// The tool reaches the model, whatever API serves it, and the model's
// call to it reaches Cursor with the patch as its arguments, as written,
// streamed or not; OpenAI's nested shape is read the same. A model that
// names the one argument otherwise ("patch") gives the input the same way,
// streamed once the arguments are whole.
func TestChatCustomToolReachesTheModelAndItsInputComesBack(t *testing.T) {
	for _, key := range []string{"input", "patch"} {
		t.Run(key, func(t *testing.T) { customToolRoutes(t, key) })
	}
}

func customToolRoutes(t *testing.T, key string) {
	srv, seen := patchCaller(t, key)
	tools := map[string]string{
		"flat":   `{"type":"custom","name":"ApplyPatch","description":"Edit files.","format":{"type":"grammar","syntax":"lark","definition":"start: begin_patch hunk+ end_patch"}}`,
		"nested": `{"type":"custom","custom":{"name":"ApplyPatch","description":"Edit files.","format":{"type":"grammar","grammar":{"syntax":"lark","definition":"start: begin_patch hunk+ end_patch"}}}}`,
	}
	for _, route := range []struct {
		name, model, path string
		p                 provider.Provider
	}{
		{"chat", "kimi-k3", "/v1/chat/completions", provider.Provider{Chat: srv.URL + "/v1"}},
		{"messages", "claude-opus-5-5", "/v1/messages", provider.Provider{Anthropic: srv.URL}},
		{"responses", "gpt-5.5", "/v1/responses", provider.Provider{Responses: srv.URL + "/v1"}},
	} {
		for shape, tool := range tools {
			for _, stream := range []bool{false, true} {
				name := route.name + "/" + shape
				if stream {
					name += "/stream"
				}
				t.Run(name, func(t *testing.T) {
					fresh(t)
					p := route.p
					p.ID, p.Name, p.Key, p.Models = "vend", "Vend", "k", []string{route.model}
					if err := provider.Save(p); err != nil {
						t.Fatal(err)
					}
					seen()
					body := `{"model":"` + route.model + `","stream":` + map[bool]string{true: "true", false: "false"}[stream] + `,"user":"u1",
					 "messages":[{"role":"system","content":"You are Cursor."},{"role":"user","content":"Write notes.md"}],
					 "tools":[{"type":"function","function":{"name":"Shell","parameters":{"type":"object","properties":{"command":{"type":"string"}}}}},` + tool + `]}`
					code, got := post(t, "/v1/chat/completions", body)
					if code != 200 {
						t.Fatalf("%d %s", code, got)
					}
					paths, bodies := seen()
					if len(paths) != 1 || paths[0] != route.path {
						t.Fatalf("asked %v, want %s", paths, route.path)
					}
					up := gjson.Parse(bodies[0])
					var offered gjson.Result
					for _, tl := range up.Get("tools").Array() {
						if cmpName := tl.Get("name").String() + tl.Get("function.name").String(); cmpName == "ApplyPatch" {
							offered = tl
						}
					}
					if !offered.Exists() {
						t.Fatalf("ApplyPatch never reached the model: %s", up.Get("tools").Raw)
					}
					if typ := offered.Get("type").String(); typ == "custom" {
						t.Fatalf("offered as %s, in a shape no translated API takes: %s", typ, offered.Raw)
					}
					schema := offered.Get("parameters")
					if !schema.Exists() {
						schema = offered.Get("function.parameters")
					}
					if !schema.Exists() {
						schema = offered.Get("input_schema")
					}
					if schema.Get("properties.input.type").String() != "string" {
						t.Fatalf("ApplyPatch offered without its input: %s", offered.Raw)
					}
					if d := offered.Get("description").String() + offered.Get("function.description").String(); !strings.Contains(d, "begin_patch hunk+") {
						t.Fatalf("the grammar is not in the description: %q", d)
					}
					names, args := replyCalls(t, stream, got)
					if len(names) != 1 || names[0] != "ApplyPatch" || args[0] != cursorPatch {
						t.Fatalf("calls %q args %q, want ApplyPatch with the patch as written; reply %s", names, args, got)
					}
				})
			}
		}
	}
}

// The call Cursor sends back with the turn, the patch as its arguments,
// reaches the model as the input it gave, and a function tool's call
// beside it is as it was.
func TestChatCustomToolCallGoesBackAsItsInput(t *testing.T) {
	srv, seen := relayOfEvery(t)
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "vend", Name: "Vend", Key: "k", Models: []string{"claude-opus-5-5"}, Anthropic: srv.URL}); err != nil {
		t.Fatal(err)
	}
	patch, _ := json.Marshal(cursorPatch)
	body := `{"model":"claude-opus-5-5","messages":[{"role":"user","content":"Write notes.md"},
	 {"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"ApplyPatch","arguments":` + string(patch) + `}},
	  {"id":"call_2","type":"function","function":{"name":"Shell","arguments":"{\"command\":\"ls\"}"}}]},
	 {"role":"tool","tool_call_id":"call_1","content":"Done"},{"role":"tool","tool_call_id":"call_2","content":"notes.md"}],
	 "tools":[{"type":"function","function":{"name":"Shell","parameters":{"type":"object","properties":{"command":{"type":"string"}}}}},
	  {"type":"custom","name":"ApplyPatch","format":{"type":"grammar","syntax":"lark","definition":"start: /.+/"}}]}`
	if code, got := post(t, "/v1/chat/completions", body); code != 200 {
		t.Fatalf("%d %s", code, got)
	}
	_, bodies := seen()
	if len(bodies) != 1 {
		t.Fatalf("asked %d times", len(bodies))
	}
	var input, shell string
	for _, m := range gjson.Get(bodies[0], "messages").Array() {
		for _, c := range m.Get("content").Array() {
			switch c.Get("name").String() {
			case "ApplyPatch":
				input = c.Get("input.input").String()
			case "Shell":
				shell = c.Get("input").Raw
			}
		}
	}
	if input != cursorPatch {
		t.Fatalf("ApplyPatch's call went back with input %q, want the patch; %s", input, bodies[0])
	}
	if shell != `{"command":"ls"}` {
		t.Fatalf("Shell's call went back as %s", shell)
	}
}

// A tool choice naming a custom tool names it, in either shape.
func TestChatCustomToolChoice(t *testing.T) {
	for _, choice := range []string{
		`{"type":"custom","custom":{"name":"ApplyPatch"}}`,
		`{"type":"custom","name":"ApplyPatch"}`,
	} {
		r, err := parseChat([]byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"custom","name":"ApplyPatch"}],"tool_choice":` + choice + `}`))
		if err != nil {
			t.Fatal(err)
		}
		if r.ToolChoice != "name:ApplyPatch" {
			t.Fatalf("%s read as %q", choice, r.ToolChoice)
		}
		if len(r.Tools) != 1 || r.Tools[0].Name != "ApplyPatch" || !r.Namespaced["ApplyPatch"].Custom {
			t.Fatalf("tools %+v named %+v", r.Tools, r.Namespaced)
		}
	}
}

// Every struct a Chat request is read into is read field by field
// (fastjson.go): a field embedded to share the custom tool's would send
// every Chat request through encoding/json.
func TestChatRequestReadFieldByField(t *testing.T) {
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type, string)
	walk = func(ty reflect.Type, path string) {
		for ty.Kind() == reflect.Pointer || ty.Kind() == reflect.Slice || ty.Kind() == reflect.Map {
			ty = ty.Elem()
		}
		if ty.Kind() != reflect.Struct || seen[ty] || ty == reflect.TypeFor[json.RawMessage]() {
			return
		}
		seen[ty] = true
		if f := jsonFieldsOf(ty); f.err != nil {
			t.Errorf("%s (%s): %v", path, ty, f.err)
			return
		}
		for i := range ty.NumField() {
			walk(ty.Field(i).Type, path+"."+ty.Field(i).Name)
		}
	}
	walk(reflect.TypeFor[cRequest](), "cRequest")
}
