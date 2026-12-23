package gateway

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// jinpwng on #11235: Infinitary refuses a whole reply for one call it can't
// read. A call whose first fragment had its id alone and whose name came in
// a later one was dropped by the relay, and the turn ended as if the model
// had called nothing; translated, it went out with no name, or was dropped
// the same way.

func lateCallChunk(call string) string {
	return `{"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"tool_calls":[` + call + `]},"finish_reason":null}]}`
}

const lateCallsEnd = `{"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`

// lateNamed are the ways a stream names a call after its first fragment,
// each the call call_up, exec_command {"cmd":"ls -la"}.
var lateNamed = map[string][]string{
	"absent, then the name alone": {
		`{"index":0,"id":"call_up","type":"function","function":{"arguments":""}}`,
		`{"index":0,"function":{"name":"exec_command"}}`,
		`{"index":0,"function":{"arguments":"{\"cmd\":"}}`,
		`{"index":0,"function":{"arguments":"\"ls -la\"}"}}`,
	},
	"null, then the name with arguments": {
		`{"index":0,"id":"call_up","type":"function","function":{"name":null,"arguments":""}}`,
		`{"index":0,"id":null,"function":{"name":"exec_command","arguments":"{\"cmd\":"}}`,
		`{"index":0,"function":{"name":null,"arguments":"\"ls -la\"}"}}`,
	},
	"empty, the id on every fragment": {
		`{"index":0,"id":"call_up","type":"function","function":{"name":"","arguments":""}}`,
		`{"index":0,"id":"call_up","function":{"name":"exec_command","arguments":""}}`,
		`{"index":0,"id":"call_up","function":{"name":"","arguments":"{\"cmd\":\"ls -la\"}"}}`,
	},
	"no function, the name after some arguments": {
		`{"index":0,"id":"call_up","type":"function"}`,
		`{"index":0,"function":{"arguments":"{\"cmd\":"}}`,
		`{"index":0,"function":{"name":"exec_command","arguments":"\"ls"}}`,
		`{"index":0,"function":{"arguments":" -la\"}"}}`,
	},
	"the id with the name": {
		`{"index":0,"type":"function","function":{"arguments":""}}`,
		`{"index":0,"id":"call_up","function":{"name":"exec_command","arguments":"{\"cmd\":\"ls -la\"}"}}`,
	},
	"no index": {
		`{"id":"call_up","type":"function","function":{"arguments":""}}`,
		`{"function":{"name":"exec_command","arguments":"{\"cmd\":\"ls -la\"}"}}`,
	},
}

const wantLateCall = "call_up exec_command {\"cmd\":\"ls -la\"}\n"

// strictChatCalls reads a streamed Chat reply's calls as the AI SDK does:
// each one's first fragment has to carry its id and its name.
func strictChatCalls(t *testing.T, body string) string {
	t.Helper()
	seen := map[float64]bool{}
	for _, ev := range events(body) {
		for _, c := range choices(ev) {
			d, _ := c["delta"].(map[string]any)
			parts, _ := d["tool_calls"].([]any)
			for _, x := range parts {
				tc, _ := x.(map[string]any)
				i, ok := tc["index"].(float64)
				if !ok {
					t.Fatalf("a fragment with no index: %v", tc)
				}
				if seen[i] {
					continue
				}
				seen[i] = true
				fn, _ := tc["function"].(map[string]any)
				if id, _ := tc["id"].(string); id == "" {
					t.Fatalf("call %v starts with no id: %v", i, tc)
				}
				if name, _ := fn["name"].(string); name == "" {
					t.Fatalf("call %v starts with no name: %v", i, tc)
				}
			}
		}
	}
	return readChatCalls(t, body)
}

func TestLateNamedCallRelayed(t *testing.T) {
	for name, call := range lateNamed {
		t.Run(name, func(t *testing.T) {
			var up []string
			for _, f := range call {
				up = append(up, "data: "+lateCallChunk(f))
			}
			_, _, finish, raw := relayedChat(t,
				`{"model":"a/m","stream":true,"messages":[{"role":"user","content":"go"}],`+execChatTool+`}`,
				append(up, "data: "+lateCallsEnd)...)
			if got := strictChatCalls(t, raw); got != wantLateCall || finish != "tool_calls" {
				t.Fatalf("calls %q, finish %q\n%s", got, finish, raw)
			}
		})
	}
}

func TestLateNamedCallTranslated(t *testing.T) {
	for name, call := range lateNamed {
		t.Run(name, func(t *testing.T) {
			var up []string
			for _, f := range call {
				up = append(up, lateCallChunk(f))
			}
			up = append(up, lateCallsEnd, "[DONE]")
			if got := messagesCalls(chatToAnthropic(t, up...)); got != wantLateCall {
				t.Errorf("Messages: calls %q", got)
			}
			if got := responsesCalls(chatToResponses(t, up...)); got != wantLateCall {
				t.Errorf("Responses: calls %q", got)
			}
		})
	}
}

// messagesCalls are the calls a Messages stream makes, a line each.
func messagesCalls(out []map[string]any) string {
	var got strings.Builder
	args := ""
	for _, ev := range out {
		switch ev["type"] {
		case "content_block_start":
			if b, _ := ev["content_block"].(map[string]any); b["type"] == "tool_use" {
				fmt.Fprintf(&got, "%v %v ", b["id"], b["name"])
				args = ""
			}
		case "content_block_delta":
			if d, _ := ev["delta"].(map[string]any); d["type"] == "input_json_delta" {
				args += d["partial_json"].(string)
			}
		case "content_block_stop":
			if args != "" {
				got.WriteString(args + "\n")
				args = ""
			}
		}
	}
	return got.String()
}

// responsesCalls are the calls a Responses stream's done items hold.
func responsesCalls(out []map[string]any) string {
	var got strings.Builder
	for _, ev := range out {
		if it, _ := ev["item"].(map[string]any); ev["type"] == "response.output_item.done" && it["type"] == "function_call" {
			fmt.Fprintf(&got, "%v %v %v\n", it["call_id"], it["name"], it["arguments"])
		}
	}
	return got.String()
}

// Two calls by turns, the second named late, the first streaming as it
// comes: both go whole, in order. A third never named stays out.
func TestLateNamedCallBesideOthers(t *testing.T) {
	up := []string{
		`{"index":0,"id":"call_1","type":"function","function":{"name":"exec_command","arguments":"{\"cmd\":"}},{"index":1,"id":"call_2","type":"function","function":{"arguments":""}},{"index":2,"id":"call_3","type":"function","function":{"arguments":""}}`,
		`{"index":1,"function":{"arguments":"{\"cmd\":"}}`,
		`{"index":0,"function":{"arguments":"\"ls\"}"}}`,
		`{"index":1,"function":{"name":"exec_command","arguments":"\"pwd\"}"}}`,
		`{"index":2,"function":{"arguments":"{}"}}`,
	}
	want := "call_1 exec_command {\"cmd\":\"ls\"}\ncall_2 exec_command {\"cmd\":\"pwd\"}\n"
	var lines, chunks []string
	for _, f := range up {
		chunks = append(chunks, lateCallChunk(f))
		lines = append(lines, "data: "+lateCallChunk(f))
	}
	_, _, finish, raw := relayedChat(t,
		`{"model":"a/m","stream":true,"messages":[{"role":"user","content":"go"}],`+execChatTool+`}`,
		append(lines, "data: "+lateCallsEnd)...)
	if got := strictChatCalls(t, raw); got != want || finish != "tool_calls" {
		t.Errorf("relayed: calls %q, finish %q\n%s", got, finish, raw)
	}
	chunks = append(chunks, lateCallsEnd, "[DONE]")
	for client, path := range map[string]string{"Messages": "/v1/messages", "Responses": "/v1/responses"} {
		body := lateNameTranslated(t, path, chunks)
		var got string
		if client == "Messages" {
			got = messagesCalls(events(body))
		} else {
			got = responsesCalls(events(body))
		}
		if got != want {
			t.Errorf("%s: calls %q\n%s", client, got, body)
		}
	}
}

// lateNameTranslated is what a client on path gets from a Chat upstream
// streaming chunks, through the gateway.
func lateNameTranslated(t *testing.T, path string, chunks []string) string {
	t.Helper()
	fresh(t)
	lines := make([]string, len(chunks))
	for i, c := range chunks {
		lines[i] = "data: " + c
	}
	scriptedOn(t, "a", provider.Chat, &scripted{replies: []reply{{200, "text/event-stream", sse(lines...)}}})
	ask := `{"model":"a/m","stream":true,"input":"go","tools":[{"type":"function","name":"exec_command","parameters":{"type":"object"}}]}`
	if path == "/v1/messages" {
		ask = `{"model":"a/m","stream":true,"max_tokens":99,"messages":[{"role":"user","content":"go"}],"tools":[{"name":"exec_command","input_schema":{"type":"object"}}]}`
	}
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(ask)))
	if rec.Code != 200 {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
	}
	return rec.Body.String()
}

// Once named, a translated call streams on as it comes: it is not held to
// the reply's end.
func TestLateNamedCallStreamsOn(t *testing.T) {
	var d chatDecoder
	var got []string
	emit := func(e Event) {
		switch e.Kind {
		case KToolStart:
			got = append(got, "start "+e.ID+" "+e.Name)
		case KToolArgs:
			got = append(got, "args "+e.Text)
		}
	}
	for i, f := range lateNamed["no function, the name after some arguments"] {
		if err := d.decode(lateCallChunk(f), emit); err != nil {
			t.Fatal(err)
		}
		if i < 2 && len(got) > 0 {
			t.Fatalf("given before its name: %q", got)
		}
	}
	if want := []string{"start call_up exec_command", `args {"cmd":"ls`, `args  -la"}`}; fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		t.Fatalf("before the reply ended: %q, want %q", got, want)
	}
}

// A Responses upstream that adds a call without its name and names it when
// its arguments, or its item, are done: a Chat and a Messages client get it
// named.
func TestLateNamedResponsesCallTranslated(t *testing.T) {
	added := `{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_up","arguments":""}}`
	delta := `{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":0,"delta":"{\"cmd\":\"ls -la\"}"}`
	for name, lines := range map[string][]string{
		"by its item": {added, delta,
			`{"type":"response.function_call_arguments.done","item_id":"fc_1","output_index":0,"arguments":"{\"cmd\":\"ls -la\"}"}`,
			`{"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","id":"fc_1","call_id":"call_up","name":"exec_command","arguments":"{\"cmd\":\"ls -la\"}"}}`},
		"by its arguments": {added, delta,
			`{"type":"response.function_call_arguments.done","item_id":"fc_1","output_index":0,"name":"exec_command","arguments":"{\"cmd\":\"ls -la\"}"}`},
	} {
		t.Run(name, func(t *testing.T) {
			lines = append(append([]string{`{"type":"response.created","response":{"id":"resp_1","model":"gpt-5.5","status":"in_progress","output":[]}}`}, lines...), responsesCompleted())
			fresh(t)
			responsesCallsUpstream(t, lines)
			code, body := post(t, "/v1/chat/completions", `{"model":"up/gpt-5.5","stream":true,"messages":[{"role":"user","content":"go"}],`+execChatTool+`}`)
			if code != 200 {
				t.Fatalf("status %d: %s", code, body)
			}
			if got := strictChatCalls(t, body); got != wantLateCall {
				t.Errorf("Chat: calls %q\n%s", got, body)
			}
			code, body = post(t, "/v1/messages", `{"model":"up/gpt-5.5","stream":true,"max_tokens":99,"messages":[{"role":"user","content":"go"}],"tools":[{"name":"exec_command","input_schema":{"type":"object"}}]}`)
			if code != 200 {
				t.Fatalf("status %d: %s", code, body)
			}
			if got := messagesCalls(events(body)); got != wantLateCall {
				t.Errorf("Messages: calls %q\n%s", got, body)
			}
		})
	}
}
