package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #9967 (sodaa-l, and Orang1soda on X): Muse Ember 1.1 Free through
// OpenCode Go put its calls into a Responses message as Muse's ATEM,
// <atem:function_calls><atem:invoke name="…">, sometimes beside the
// function_call made of the same call, sometimes ending on an invoke
// cut short. The report has no bytes of a reply, so the form is the one
// vLLM's Muse parser reads and its chat template writes
// (vllm/tool_parsers/muse_tool_parser.py, tool_chat_template_muse_*.jinja):
// a parameter's string as written, a list or object as JSON, each tag on
// a line of its own.
const atemBash = "<atem:function_calls>\n<atem:invoke name=\"bash\">\n" +
	"<atem:parameter name=\"command\">ls -la</atem:parameter>\n" +
	"</atem:invoke>\n</atem:function_calls>"

const atemArgs = `{"command":"ls -la"}`

// An invoke the reply ran out in, its parameter cut short.
const atemCut = "<atem:function_calls>\n<atem:invoke name=\"bash\">\n" +
	"<atem:parameter name=\"command\">cat <<'EOF' > main.go\npackage ma"

var atemNames = map[string]bool{"bash": true, "edit": true}

func TestAtemRead(t *testing.T) {
	lead := "先看看目录。\n\n"
	if at, _ := textCallAt(lead + atemBash); at != len(lead) {
		t.Fatalf("not seen: %d", at)
	}
	// a namespaced close begins one too, as a DSML one does
	if at, _ := textCallAt("x </atem:invoke>"); at != 2 {
		t.Fatalf("close not seen: %d", at)
	}
	// each beginning of a mark is held back while it may grow into one
	for _, m := range []string{"<atem:function_calls>", "<atem:invoke ", "</atem:function_calls>"} {
		for n := 1; n < len(m); n++ {
			at, tail := textCallAt("好的 " + m[:n])
			if at >= 0 || tail != n {
				t.Fatalf("%q: at %d tail %d", m[:n], at, tail)
			}
			if n > len("<atem:") && cutMark("好的 "+m[:n]) != m[:n] {
				t.Fatalf("%q: cutMark %q", m[:n], cutMark("好的 "+m[:n]))
			}
		}
	}
	// text that isn't one goes on
	for _, s := range []string{"a <b:c> d", "x<ns:other>", "if a<b: return", "<a href=\"x\">", "<1:invoke name=\"bash\">", "<" + strings.Repeat("n", 33) + ":invoke name=\"bash\">"} {
		if at, tail := textCallAt(s); at >= 0 || tail != 0 {
			t.Fatalf("%q: at %d tail %d", s, at, tail)
		}
	}

	calls, rest, ok := parseTextCalls(atemBash, atemNames)
	if !ok || len(calls) != 1 || calls[0].Name != "bash" || string(calls[0].Args) != atemArgs || rest != "" {
		t.Fatalf("calls %+v rest %q ok %v", calls, rest, ok)
	}
	// a list as JSON, a string as written, two invokes in one wrapper
	two := "<atem:function_calls>\n<atem:invoke name=\"edit\">\n<atem:parameter name=\"path\">a.go</atem:parameter>\n" +
		"<atem:parameter name=\"lines\">[1,2]</atem:parameter>\n</atem:invoke>\n" +
		"<atem:invoke name=\"bash\">\n<atem:parameter name=\"command\">go test ./...</atem:parameter>\n</atem:invoke>\n</atem:function_calls>"
	calls, rest, ok = parseTextCalls(two, atemNames)
	if !ok || len(calls) != 2 || string(calls[0].Args) != `{"lines":[1,2],"path":"a.go"}` || string(calls[1].Args) != `{"command":"go test ./..."}` || rest != "" {
		t.Fatalf("two: calls %+v rest %q ok %v", calls, rest, ok)
	}
	// an invoke with nothing in it is a call of no arguments, as vLLM has it
	calls, _, ok = parseTextCalls("<atem:function_calls>\n<atem:invoke name=\"bash\">\n</atem:invoke>\n</atem:function_calls>", atemNames)
	if !ok || len(calls) != 1 || string(calls[0].Args) != "{}" {
		t.Fatalf("empty: calls %+v ok %v", calls, ok)
	}
	// one cut short is no call, and its tags go: the turn ends, clean
	for _, s := range []string{atemCut, "<atem:function_calls>\n<atem:invoke name=\"bash\">\n", "<atem:function_calls>\n<atem:invoke name=\"bash\">"} {
		calls, rest, ok = parseTextCalls(s, atemNames)
		if !ok || len(calls) != 0 || rest != "" || !tagsOnly(s) {
			t.Fatalf("cut %q: calls %+v rest %q ok %v", s, calls, rest, ok)
		}
	}
	// ...after a whole one, which is made
	calls, rest, ok = parseTextCalls(strings.TrimSuffix(atemBash, "</atem:function_calls>")+strings.TrimPrefix(atemCut, "<atem:function_calls>\n"), atemNames)
	if !ok || len(calls) != 1 || string(calls[0].Args) != atemArgs || rest != "" {
		t.Fatalf("whole then cut: calls %+v rest %q ok %v", calls, rest, ok)
	}
	// a tool not offered stays text
	if _, _, ok := parseTextCalls(strings.ReplaceAll(atemBash, `"bash"`, `"rm_rf"`), atemNames); ok {
		t.Fatal("unoffered tool read as a call")
	}

	// Muse's name.rest, as vLLM's _normalize_name reads it
	for _, c := range []struct {
		name  string
		names []string
		want  string
	}{
		{"Write.Write", []string{"Write"}, "Write"},
		{"Write.path", []string{"Write"}, "Write"},
		{"Write.path", []string{"Write", "Write.file"}, "Write.path"},
		{"Write.Write", []string{"Write", "Write.file"}, "Write"},
		{"read.read", []string{"read"}, "read"},
		{"path", []string{"Write"}, "path"},
		{"mcp.fs.read", []string{"mcp.fs.read"}, "mcp.fs.read"},
		{"Edit.Write", []string{"Write"}, "Edit.Write"},
	} {
		var tools []Tool
		for _, n := range c.names {
			tools = append(tools, Tool{Name: n})
		}
		names := textCallNames(tools)
		if got := calledAs(c.name, names); got != c.want {
			t.Fatalf("calledAs(%q, %v) = %q, want %q", c.name, c.names, got, c.want)
		}
	}
	calls, _, ok = parseTextCalls(strings.ReplaceAll(atemBash, `"bash"`, `"bash.bash"`), atemNames)
	if !ok || len(calls) != 1 || calls[0].Name != "bash" {
		t.Fatalf("bash.bash: calls %+v ok %v", calls, ok)
	}

	// beside the call the reply made itself, the one it wrote of the
	// same tool goes; one of another tool stays
	if rest, ok := echoed(atemBash+"\n", atemNames, map[string]bool{"bash": true}); !ok || rest != "" {
		t.Fatalf("echoed: rest %q ok %v", rest, ok)
	}
	if _, ok := echoed(atemBash, atemNames, map[string]bool{"edit": true}); ok {
		t.Fatal("a call of another tool read as echoed")
	}
	if rest, ok := echoed(atemCut, atemNames, nil); !ok || rest != "" {
		t.Fatalf("cut: rest %q ok %v", rest, ok)
	}
}

// responsesWithCall is responsesSSE(text) with a function_call of name
// made after its message, as an upstream that made the call itself and
// left it written in its text too sends it.
func responsesWithCall(t *testing.T, text, name, args string) string {
	t.Helper()
	item := map[string]any{"type": "function_call", "id": "fc_up", "call_id": "call_up", "name": name, "arguments": args, "status": "completed"}
	var lines []string
	line := func(e map[string]any) {
		b, _ := json.Marshal(e)
		lines = append(lines, "event: "+e["type"].(string)+"\ndata: "+string(b))
	}
	for _, e := range events(responsesSSE(text)) {
		if e["type"] == "response.completed" {
			line(map[string]any{"type": "response.output_item.added", "output_index": 1,
				"item": map[string]any{"type": "function_call", "id": "fc_up", "call_id": "call_up", "name": name, "arguments": "", "status": "in_progress"}})
			line(map[string]any{"type": "response.function_call_arguments.delta", "item_id": "fc_up", "output_index": 1, "delta": args})
			line(map[string]any{"type": "response.function_call_arguments.done", "item_id": "fc_up", "output_index": 1, "arguments": args})
			line(map[string]any{"type": "response.output_item.done", "output_index": 1, "item": item})
			res := e["response"].(map[string]any)
			res["output"] = append(res["output"].([]any), item)
		}
		line(e)
	}
	return sse(lines...)
}

// The reported route: a Responses client (pi-ai's) to a provider that
// speaks Responses itself, relayed as it came, streamed and whole.
func TestAtemResponsesPassthrough(t *testing.T) {
	fresh(t)
	a := &scripted{}
	scriptedOn(t, "a", provider.Responses, a)
	ask := func(stream bool, up reply) string {
		a.replies, a.n = []reply{up}, 0
		rec := httptest.NewRecorder()
		s := "false"
		if stream {
			s = "true"
		}
		New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(
			`{"model":"a/m","stream":`+s+`,"store":false,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"看看目录"}]}],
"tools":[{"type":"function","name":"bash","parameters":{"type":"object"}},{"type":"function","name":"edit","parameters":{"type":"object"}}]}`)))
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	lead := "先看看目录。\n\n"

	// written alone: the call, and no ATEM
	raw := ask(true, reply{200, "text/event-stream", responsesSSE(lead + atemBash)})
	text, names, args, _, output := responsesStreamRead(t, raw)
	if text != lead || len(names) != 1 || names[0] != "bash" || args[0] != atemArgs || strings.Contains(raw, "atem") || len(output) != 2 {
		t.Fatalf("written: text %q names %v args %v\n%s", text, names, args, raw)
	}

	// written beside the function_call made of it: the call once, the
	// text before it, and no ATEM in the stream or the completed reply
	raw = ask(true, reply{200, "text/event-stream", responsesWithCall(t, lead+atemBash, "bash", atemArgs)})
	text, names, args, done, output := responsesStreamRead(t, raw)
	if text != lead || len(names) != 1 || args[0] != atemArgs || strings.Contains(raw, "atem") {
		t.Fatalf("beside: text %q names %v args %v\n%s", text, names, args, raw)
	}
	if len(output) != 2 || output[0]["type"] != "message" || output[1]["type"] != "function_call" {
		t.Fatalf("beside: completed's output %v", output)
	}
	for _, it := range append(done, output[0]) {
		if it["type"] == "message" {
			if got := it["content"].([]any)[0].(map[string]any)["text"]; got != strings.TrimSpace(lead) {
				t.Fatalf("beside: message says %q\n%s", got, raw)
			}
		}
	}

	// beside a call of another tool, what it wrote isn't that call: it
	// goes as it came
	raw = ask(true, reply{200, "text/event-stream", responsesWithCall(t, lead+atemBash, "edit", "{}")})
	text, names, _, _, _ = responsesStreamRead(t, raw)
	if text != lead+atemBash || len(names) != 1 || names[0] != "edit" {
		t.Fatalf("another: text %q names %v\n%s", text, names, raw)
	}

	// an invoke the reply ran out in: no call, no ATEM, the turn ends
	raw = ask(true, reply{200, "text/event-stream", responsesSSE(lead + atemCut)})
	text, names, _, _, output = responsesStreamRead(t, raw)
	if strings.TrimSpace(text) != strings.TrimSpace(lead) || len(names) != 0 || strings.Contains(raw, "atem") || !strings.Contains(raw, "response.completed") {
		t.Fatalf("cut: text %q names %v\n%s", text, names, raw)
	}

	// whole: beside its function_call, and alone cut short
	msg := func(s string) map[string]any {
		return map[string]any{"type": "message", "role": "assistant", "id": "msg_1", "status": "completed",
			"content": []any{map[string]any{"type": "output_text", "text": s}}}
	}
	for _, c := range []struct {
		out   []any
		text  string
		calls int
	}{
		{[]any{msg(lead + atemBash), map[string]any{"type": "function_call", "id": "fc_up", "call_id": "call_up", "name": "bash", "arguments": atemArgs}}, strings.TrimSpace(lead), 1},
		{[]any{msg(lead + atemCut)}, strings.TrimSpace(lead), 0},
		{[]any{msg(lead + atemBash)}, strings.TrimSpace(lead), 1},
	} {
		whole, _ := json.Marshal(map[string]any{"id": "r1", "object": "response", "model": "m", "status": "completed", "output": c.out})
		raw = ask(false, reply{200, "application/json", string(whole)})
		var got struct {
			Output []struct {
				Type    string `json:"type"`
				Name    string `json:"name"`
				Args    string `json:"arguments"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"output"`
		}
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatalf("%v: %s", err, raw)
		}
		if len(got.Output) != 1+c.calls || strings.TrimSpace(got.Output[0].Content[0].Text) != c.text || strings.Contains(raw, "atem") {
			t.Fatalf("whole: %s", raw)
		}
		for _, it := range got.Output[1:] {
			if it.Type != "function_call" || it.Name != "bash" || it.Args != atemArgs {
				t.Fatalf("whole: %s", raw)
			}
		}
	}
}

// From a Chat upstream: relayed to a Chat client, streamed, and
// translated for a Responses client, streamed and whole.
func TestAtemChat(t *testing.T) {
	tools := `"tools":[{"type":"function","function":{"name":"bash","parameters":{"type":"object"}}},{"type":"function","function":{"name":"edit","parameters":{"type":"object"}}}]`
	body := `{"model":"a/m","stream":true,"messages":[{"role":"user","content":"看看目录"}],` + tools + `}`
	pieces := func(s string) []string {
		var up []string
		for _, p := range cutInto(s, 7) {
			up = append(up, chunkOf(p))
		}
		return up
	}
	native := func(name, args string) string {
		b, _ := json.Marshal(args)
		return `data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_up","type":"function","function":{"name":"` +
			name + `","arguments":` + string(b) + `}}]},"finish_reason":null}]}`
	}
	const toolsDone = `data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`

	text, calls, finish, raw := relayedChat(t, body, append(pieces("好的。\n"+atemBash), stopChunk)...)
	if text != "好的。\n" || len(calls) != 1 || calls["bash"] != atemArgs || finish != "tool_calls" || strings.Contains(raw, "atem") {
		t.Fatalf("written: text %q calls %v finish %q\n%s", text, calls, finish, raw)
	}
	// written, then made: the made call alone
	text, calls, finish, raw = relayedChat(t, body, append(pieces("好的。\n"+atemBash), native("bash", atemArgs), toolsDone)...)
	if strings.TrimSpace(text) != "好的。" || len(calls) != 1 || calls["bash"] != atemArgs || finish != "tool_calls" || strings.Contains(raw, "atem") {
		t.Fatalf("beside: text %q calls %v finish %q\n%s", text, calls, finish, raw)
	}
	// made, then written
	text, calls, _, raw = relayedChat(t, body, append([]string{native("bash", atemArgs)}, append(pieces("\n"+atemBash), toolsDone)...)...)
	if strings.TrimSpace(text) != "" || len(calls) != 1 || calls["bash"] != atemArgs || strings.Contains(raw, "atem") {
		t.Fatalf("after: text %q calls %v\n%s", text, calls, raw)
	}
	// beside a call of another tool it stays
	text, calls, _, _ = relayedChat(t, body, append(pieces(atemBash), native("edit", "{}"), toolsDone)...)
	if text != atemBash || len(calls) != 1 || calls["edit"] != "{}" {
		t.Fatalf("another: text %q calls %v", text, calls)
	}
	// cut short: no call, no ATEM, the turn stops
	text, calls, finish, raw = relayedChat(t, body, append(pieces("好的。\n"+atemCut), stopChunk)...)
	if text != "好的。\n" || len(calls) != 0 || finish != "stop" || strings.Contains(raw, "atem") {
		t.Fatalf("cut: text %q calls %v finish %q\n%s", text, calls, finish, raw)
	}

	// a whole Chat reply's message
	msg := map[string]json.RawMessage{"role": json.RawMessage(`"assistant"`), "content": mustPlain("好的。\n" + atemBash),
		"tool_calls": json.RawMessage(`[{"id":"call_up","type":"function","function":{"name":"bash","arguments":"{\"command\":\"ls -la\"}"}}]`)}
	if wrote, _ := wholeTextCalls(msg, atemNames); !wrote || string(msg["content"]) != `"好的。"` {
		t.Fatalf("whole beside: wrote %v content %s", wrote, msg["content"])
	}
	msg = map[string]json.RawMessage{"role": json.RawMessage(`"assistant"`), "content": mustPlain(atemBash),
		"tool_calls": json.RawMessage(`[{"id":"call_up","type":"function","function":{"name":"edit","arguments":"{}"}}]`)}
	if wrote, _ := wholeTextCalls(msg, atemNames); wrote {
		t.Fatalf("whole another: content %s", msg["content"])
	}

	// translated for a Responses client
	fresh(t)
	a := &scripted{}
	scriptedOn(t, "a", provider.Chat, a)
	for _, stream := range []bool{true, false} {
		for _, up := range [][]string{
			append(pieces("好的。\n"+atemBash), stopChunk),
			append(pieces("好的。\n"+atemBash), native("bash", atemArgs), toolsDone),
		} {
			a.replies, a.n = []reply{{200, "text/event-stream", sse(append(up, `data: [DONE]`)...)}}, 0
			s := "false"
			if stream {
				s = "true"
			}
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(
				`{"model":"a/m","stream":`+s+`,"store":false,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"看看目录"}]}],
"tools":[{"type":"function","name":"bash","parameters":{"type":"object"}},{"type":"function","name":"edit","parameters":{"type":"object"}}]}`)))
			raw := rec.Body.String()
			if rec.Code != 200 || strings.Contains(raw, "atem") || strings.Count(raw, `"type":"function_call"`) == 0 {
				t.Fatalf("translated stream=%v: %d %s", stream, rec.Code, raw)
			}
			if !stream {
				var got struct {
					Output []struct {
						Type string `json:"type"`
						Args string `json:"arguments"`
					} `json:"output"`
				}
				if err := json.Unmarshal([]byte(raw), &got); err != nil {
					t.Fatalf("%v: %s", err, raw)
				}
				n := 0
				for _, it := range got.Output {
					if it.Type == "function_call" {
						n++
						if it.Args != atemArgs {
							t.Fatalf("translated whole: %s", raw)
						}
					}
				}
				if n != 1 {
					t.Fatalf("translated whole: %d calls\n%s", n, raw)
				}
			} else if _, names, _, _, _ := responsesStreamRead(t, raw); len(names) != 1 {
				t.Fatalf("translated stream: names %v\n%s", names, raw)
			}
		}
	}
}

// anthropicWithCall is a Messages stream of a text block saying text and
// a tool_use of name after it.
func anthropicWithCall(text, name, input string) string {
	ev := func(typ string, v any) string {
		b, _ := json.Marshal(v)
		return "event: " + typ + "\ndata: " + string(b)
	}
	lines := []string{
		ev("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "model": "m", "content": []any{}, "usage": map[string]any{"input_tokens": 9, "output_tokens": 1}}}),
		ev("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}}),
	}
	for _, p := range cutInto(text, 9) {
		lines = append(lines, ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": p}}))
	}
	lines = append(lines,
		ev("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0}),
		ev("content_block_start", map[string]any{"type": "content_block_start", "index": 1, "content_block": map[string]any{"type": "tool_use", "id": "toolu_up", "name": name, "input": map[string]any{}}}),
		ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "input_json_delta", "partial_json": input}}),
		ev("content_block_stop", map[string]any{"type": "content_block_stop", "index": 1}),
		ev("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "tool_use"}, "usage": map[string]any{"output_tokens": 40}}),
		ev("message_stop", map[string]any{"type": "message_stop"}))
	return sse(lines...)
}

// A Messages reply relayed as it came, streamed and whole.
func TestAtemMessages(t *testing.T) {
	run := func(stream string) string {
		tc := &anthropicTextCalls{names: atemNames, sse: true}
		var out []byte
		for _, p := range cutInto(stream, 13) {
			out = append(out, tc.write([]byte(p))...)
		}
		return string(append(out, tc.flush()...))
	}
	raw := run(anthropicSSE("好的。\n" + atemBash))
	text, names, inputs, stop := anthropicRead(t, raw)
	if text != "好的。\n" || len(names) != 1 || names[0] != "bash" || inputs[0] != atemArgs || stop != "tool_use" || strings.Contains(raw, "atem") {
		t.Fatalf("written: text %q names %v inputs %v stop %q\n%s", text, names, inputs, stop, raw)
	}
	raw = run(anthropicWithCall("好的。\n"+atemBash, "bash", atemArgs))
	text, names, inputs, stop = anthropicRead(t, raw)
	if strings.TrimSpace(text) != "好的。" || len(names) != 1 || inputs[0] != atemArgs || stop != "tool_use" || strings.Contains(raw, "atem") {
		t.Fatalf("beside: text %q names %v inputs %v stop %q\n%s", text, names, inputs, stop, raw)
	}
	raw = run(anthropicWithCall(atemBash, "edit", "{}"))
	text, names, _, _ = anthropicRead(t, raw)
	if text != atemBash || len(names) != 1 || names[0] != "edit" {
		t.Fatalf("another: text %q names %v\n%s", text, names, raw)
	}
	raw = run(anthropicSSE("好的。\n" + atemCut))
	text, names, _, stop = anthropicRead(t, raw)
	if strings.TrimSpace(text) != "好的。" || len(names) != 0 || stop != "end_turn" || strings.Contains(raw, "atem") {
		t.Fatalf("cut: text %q names %v stop %q\n%s", text, names, stop, raw)
	}

	whole := func(content ...any) string {
		b, _ := json.Marshal(map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "model": "m",
			"content": content, "stop_reason": "tool_use", "usage": map[string]any{"input_tokens": 9, "output_tokens": 40}})
		tc := &anthropicTextCalls{names: atemNames}
		tc.write(b)
		return string(tc.flush())
	}
	useOf := func(name string) map[string]any {
		return map[string]any{"type": "tool_use", "id": "toolu_up", "name": name, "input": map[string]any{"command": "ls -la"}}
	}
	got := whole(map[string]any{"type": "text", "text": "好的。\n" + atemBash}, useOf("bash"))
	if strings.Contains(got, "atem") || !strings.Contains(got, `"text":"好的。"`) || strings.Count(got, `"tool_use"`) != 2 {
		t.Fatalf("whole beside: %s", got)
	}
	// a text block that was only the call goes
	got = whole(map[string]any{"type": "text", "text": atemBash}, useOf("bash"))
	if strings.Contains(got, "atem") || strings.Contains(got, `"type":"text"`) {
		t.Fatalf("whole beside, alone: %s", got)
	}
	got = whole(map[string]any{"type": "text", "text": atemBash}, useOf("edit"))
	if !strings.Contains(got, "atem:invoke") {
		t.Fatalf("whole another: %s", got)
	}
}

// A Gemini reply relayed as it came, streamed and whole.
func TestAtemGemini(t *testing.T) {
	run := func(stream string) string {
		tc := &geminiTextCalls{names: atemNames, sse: true}
		var out []byte
		for _, p := range cutInto(stream, 11) {
			out = append(out, tc.write([]byte(p))...)
		}
		return string(append(out, tc.flush()...))
	}
	call := func(name string) string {
		return geminiTextChunk([]map[string]any{{"functionCall": map[string]any{"name": name, "args": map[string]any{"command": "ls -la"}}}}, "STOP")
	}
	withCall := func(text, name string) string {
		var chunks []string
		for _, p := range cutInto(text, 9) {
			chunks = append(chunks, geminiTextChunk([]map[string]any{{"text": p}}, ""))
		}
		return sse(append(chunks, call(name))...)
	}
	raw := run(geminiSSE("好的。\n" + atemBash))
	text, names, args := geminiRead(t, raw)
	if text != "好的。\n" || len(names) != 1 || string(args[0]) != atemArgs || strings.Contains(raw, "atem") {
		t.Fatalf("written: text %q names %v args %s\n%s", text, names, args, raw)
	}
	raw = run(withCall("好的。\n"+atemBash, "bash"))
	text, names, _ = geminiRead(t, raw)
	if strings.TrimSpace(text) != "好的。" || len(names) != 1 || strings.Contains(raw, "atem") {
		t.Fatalf("beside: text %q names %v\n%s", text, names, raw)
	}
	raw = run(withCall(atemBash, "edit"))
	text, names, _ = geminiRead(t, raw)
	if text != atemBash || len(names) != 1 || names[0] != "edit" {
		t.Fatalf("another: text %q names %v\n%s", text, names, raw)
	}
	raw = run(geminiSSE("好的。\n" + atemCut))
	text, names, _ = geminiRead(t, raw)
	if strings.TrimSpace(text) != "好的。" || len(names) != 0 || strings.Contains(raw, "atem") {
		t.Fatalf("cut: text %q names %v\n%s", text, names, raw)
	}

	whole := func(parts ...any) string {
		b, _ := json.Marshal(map[string]any{"candidates": []any{map[string]any{
			"content": map[string]any{"role": "model", "parts": parts}, "finishReason": "STOP"}}})
		tc := &geminiTextCalls{names: atemNames}
		tc.write(b)
		return string(tc.flush())
	}
	fc := func(name string) map[string]any {
		return map[string]any{"functionCall": map[string]any{"name": name, "args": map[string]any{"command": "ls -la"}}}
	}
	got := whole(map[string]any{"text": "好的。\n" + atemBash}, fc("bash"))
	if strings.Contains(got, "atem") || !strings.Contains(got, `"text":"好的。"`) || strings.Count(got, "functionCall") != 1 {
		t.Fatalf("whole beside: %s", got)
	}
	got = whole(map[string]any{"text": atemBash}, fc("edit"))
	if !strings.Contains(got, "atem:invoke") {
		t.Fatalf("whole another: %s", got)
	}
}

// Translated for a Messages client, a call a Chat model wrote beside the
// one it made reaches Claude Code once.
func TestAtemTranslatedMessages(t *testing.T) {
	fresh(t)
	native := `data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_up","type":"function","function":{"name":"bash","arguments":"{\"command\":\"ls -la\"}"}}]},"finish_reason":null}]}`
	var up []string
	for _, p := range cutInto("好的。\n"+atemBash, 5) {
		up = append(up, chunkOf(p))
	}
	body := sse(append(up, native, `data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`, `data: [DONE]`)...)
	a := &scripted{}
	scriptedOn(t, "a", provider.Chat, a)
	for _, stream := range []bool{true, false} {
		a.replies, a.n = []reply{{200, "text/event-stream", body}}, 0
		s := "false"
		if stream {
			s = "true"
		}
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(
			`{"model":"a/m","max_tokens":100,"stream":`+s+`,"messages":[{"role":"user","content":"hi"}],"tools":[{"name":"bash","input_schema":{"type":"object"}},{"name":"edit","input_schema":{"type":"object"}}]}`)))
		raw := rec.Body.String()
		if rec.Code != 200 || strings.Contains(raw, "atem") || strings.Count(raw, `"name":"bash"`) != 1 {
			t.Fatalf("stream=%v %d %s", stream, rec.Code, raw)
		}
		if stream {
			if text, names, inputs, stop := anthropicRead(t, raw); strings.TrimSpace(text) != "好的。" || len(names) != 1 || inputs[0] != atemArgs || stop != "tool_use" {
				t.Fatalf("text %q names %v inputs %v stop %q\n%s", text, names, inputs, stop, raw)
			}
		} else if !strings.Contains(raw, `"text":"好的。`) {
			t.Fatalf("whole: %s", raw)
		}
	}
}

// #9967 follow-ups (sodaa-l, Orang1soda on X):
//  1. Orphan stream-tail fragments starting at <atem:parameter ...> (no
//     <atem:function_calls> or <atem:invoke>) ending in </atem:invoke> /
//     </atem:function_calls> are held from the opening parameter tag and
//     dropped cleanly, while prose quoting ATEM tags stays intact.
//  2. Attribute-bearing <atem:invoke>/<atem:parameter> tags (as vLLM's
//     muse_tool_parser.py accepts), wrapper prefixes (functions.bash,
//     default_api:bash), and single-char delta splits all parse cleanly.
func TestAtemOrphanTailAndAttributes(t *testing.T) {
	orphan := "<atem:parameter name=\"command\">echo hi</atem:parameter>\n" +
		"<atem:parameter name=\"description\">check output</atem:parameter>\n" +
		"<atem:parameter name=\"extra\">{\"wrapped\":true}</atem:parameter>\n" +
		"</atem:invoke>\n</atem:function_calls>"
	if at, _ := textCallAt(orphan); at != 0 {
		t.Fatalf("orphan parameter open not detected: at %d", at)
	}
	if at, tail := textCallAt("好的 <atem:para"); at >= 0 || tail != len("<atem:para") {
		t.Fatalf("partial parameter open not held: at %d tail %d", at, tail)
	}
	calls, rest, ok := parseTextCalls(orphan, atemNames)
	if !ok || len(calls) != 0 || rest != "" || !tagsOnly(orphan) {
		t.Fatalf("orphan tail: calls %+v rest %q ok %v", calls, rest, ok)
	}
	// prose quoting ATEM parameter tags or lacking closing invoke/function_calls stays text
	for _, prose := range []string{
		"Look at " + orphan + " when explaining the bug.",
		"<atem:parameter name=\"command\">echo hi</atem:parameter>",
	} {
		if _, _, ok := parseTextCalls(prose, atemNames); ok {
			t.Fatalf("prose mistakenly stripped: %q", prose)
		}
	}

	// extra attributes on invoke & parameter, single quotes, and wrapper prefixes
	attrCall := "<atem:function_calls>\n<atem:invoke id=\"1\" name=\"functions.bash\" call_id=\"c1\">\n" +
		"<atem:parameter string=\"true\" name=\"command\">123</atem:parameter>\n" +
		"<atem:parameter name='description' data-k='v'>extract frames</atem:parameter>\n" +
		"</atem:invoke>\n</atem:function_calls>"
	calls, rest, ok = parseTextCalls(attrCall, atemNames)
	if !ok || len(calls) != 1 || calls[0].Name != "bash" || rest != "" {
		t.Fatalf("attrCall: calls %+v rest %q ok %v", calls, rest, ok)
	}
	if string(calls[0].Args) != `{"command":"123","description":"extract frames"}` {
		t.Fatalf("attrCall args: %s", calls[0].Args)
	}
	if got := calledAs("default_api:bash", atemNames); got != "bash" {
		t.Fatalf("calledAs(default_api:bash) = %q, want bash", got)
	}
	if got := calledAs("Edit.bash", atemNames); got != "Edit.bash" {
		t.Fatalf("calledAs(Edit.bash) = %q, want unchanged", got)
	}

	// Responses passthrough: sole-text complete call (no reasoning, no lead),
	// orphan parameter tail split at 1-byte boundaries, and delta-less output_text.done
	fresh(t)
	a := &scripted{}
	scriptedOn(t, "a", provider.Responses, a)
	ask := func(up reply) string {
		a.replies, a.n = []reply{up}, 0
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(
			`{"model":"a/m","stream":true,"store":false,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"run"}]}],
"tools":[{"type":"function","name":"bash","parameters":{"type":"object"}}]}`)))
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	// orphan tail streamed 1 byte at a time: no ATEM leaks into output_text
	var orphanEvents []string
	orphanEvents = append(orphanEvents,
		`event: response.created`+"\n"+`data: {"type":"response.created","sequence_number":0,"response":{"id":"r1","model":"m","status":"in_progress","output":[]}}`,
		`event: response.output_item.added`+"\n"+`data: {"type":"response.output_item.added","sequence_number":1,"output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","status":"in_progress","content":[]}}`,
		`event: response.content_part.added`+"\n"+`data: {"type":"response.content_part.added","sequence_number":2,"item_id":"msg_1","output_index":0,"content_index":0,"part":{"type":"output_text","text":"","annotations":[]}}`,
	)
	seq := 3
	for i := 0; i < len(orphan); i += 3 {
		end := min(i+3, len(orphan))
		d, _ := json.Marshal(orphan[i:end])
		orphanEvents = append(orphanEvents, `event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","sequence_number":`+strconv.Itoa(seq)+`,"item_id":"msg_1","output_index":0,"content_index":0,"delta":`+string(d)+`}`)
		seq++
	}
	fullOrphan, _ := json.Marshal(orphan)
	orphanEvents = append(orphanEvents,
		`event: response.output_text.done`+"\n"+`data: {"type":"response.output_text.done","sequence_number":`+strconv.Itoa(seq)+`,"item_id":"msg_1","output_index":0,"content_index":0,"text":`+string(fullOrphan)+`}`,
		`event: response.content_part.done`+"\n"+`data: {"type":"response.content_part.done","sequence_number":`+strconv.Itoa(seq+1)+`,"item_id":"msg_1","output_index":0,"content_index":0,"part":{"type":"output_text","text":`+string(fullOrphan)+`,"annotations":[]}}`,
		`event: response.output_item.done`+"\n"+`data: {"type":"response.output_item.done","sequence_number":`+strconv.Itoa(seq+2)+`,"item_id":"msg_1","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":`+string(fullOrphan)+`,"annotations":[]}]}}`,
		`event: response.completed`+"\n"+`data: {"type":"response.completed","sequence_number":`+strconv.Itoa(seq+3)+`,"response":{"id":"r1","model":"m","status":"completed","output":[{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":`+string(fullOrphan)+`,"annotations":[]}]}]}}`,
	)
	raw := ask(reply{200, "text/event-stream", sse(orphanEvents...)})
	text, names, _, _, _ := responsesStreamRead(t, raw)
	if text != "" || len(names) != 0 || strings.Contains(raw, "atem") {
		t.Fatalf("orphan stream leaked: text %q names %v\n%s", text, names, raw)
	}

	// delta-less output_text.done carrying a complete ATEM call as the only content
	fullCall, _ := json.Marshal(atemBash)
	noDelta := sse(
		`event: response.created`+"\n"+`data: {"type":"response.created","sequence_number":0,"response":{"id":"r2","model":"m","status":"in_progress","output":[]}}`,
		`event: response.output_item.added`+"\n"+`data: {"type":"response.output_item.added","sequence_number":1,"output_index":0,"item":{"id":"msg_2","type":"message","role":"assistant","status":"in_progress","content":[]}}`,
		`event: response.content_part.added`+"\n"+`data: {"type":"response.content_part.added","sequence_number":2,"item_id":"msg_2","output_index":0,"content_index":0,"part":{"type":"output_text","text":"","annotations":[]}}`,
		`event: response.output_text.done`+"\n"+`data: {"type":"response.output_text.done","sequence_number":3,"item_id":"msg_2","output_index":0,"content_index":0,"text":`+string(fullCall)+`}`,
		`event: response.content_part.done`+"\n"+`data: {"type":"response.content_part.done","sequence_number":4,"item_id":"msg_2","output_index":0,"content_index":0,"part":{"type":"output_text","text":`+string(fullCall)+`,"annotations":[]}}`,
		`event: response.output_item.done`+"\n"+`data: {"type":"response.output_item.done","sequence_number":5,"output_index":0,"item":{"id":"msg_2","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":`+string(fullCall)+`,"annotations":[]}]}}`,
		`event: response.completed`+"\n"+`data: {"type":"response.completed","sequence_number":6,"response":{"id":"r2","model":"m","status":"completed","output":[{"id":"msg_2","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":`+string(fullCall)+`,"annotations":[]}]}]}}`,
	)
	raw = ask(reply{200, "text/event-stream", noDelta})
	text, names, args, _, output := responsesStreamRead(t, raw)
	if text != "" || len(names) != 1 || names[0] != "bash" || args[0] != atemArgs || strings.Contains(raw, "atem") || len(output) != 2 {
		t.Fatalf("delta-less ATEM: text %q names %v args %v output %d\n%s", text, names, args, len(output), raw)
	}
}

// #9967 follow-up: OpenCode's free tier (zenFreeTools) renames a client's
// bash tool to "shell" while the client's system prompt still names "bash"
// (and its description parameter). When Muse writes a complete closed
// <atem:invoke name="bash"> in text, textCallSee resolves it via zen's
// aliases to "shell", zenReply maps it back to "bash" keeping description,
// and no ATEM XML leaks into the assistant message.
func TestAtemZenFreeRenamedToolBecomesCall(t *testing.T) {
	req := &Request{
		Tools: []Tool{{
			Name:   "bash",
			Schema: json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"},"description":{"type":"string"}},"required":["command","description"]}`),
		}},
	}
	zen := &zenReply{z: zenFreeTools(req)}
	names := textCallNames(req.Tools)
	if names["bash"] || !names["shell"] {
		t.Fatalf("expected zenFreeTools to rename bash -> shell, got %v", names)
	}
	var got []Event
	see := zenSee(zen, func(ev Event) { got = append(got, ev) })
	tc := &textCallSee{names: names, aliases: zen.textCallAliases(names), see: see}
	atem := "<atem:function_calls>\n<atem:invoke name=\"bash\">\n" +
		"<atem:parameter name=\"command\">ffmpeg -i a.mp4 out.png</atem:parameter>\n" +
		"<atem:parameter name=\"description\">extract frame</atem:parameter>\n" +
		"</atem:invoke>\n</atem:function_calls>"
	for _, piece := range cutInto(atem, 4) {
		tc.event(Event{Kind: KText, Text: piece})
	}
	tc.event(Event{Kind: KStop, Stop: "stop"})
	tc.release()
	zen.end(func(ev Event) { got = append(got, ev) })

	var toolName, toolArgs, text string
	var stop string
	for _, ev := range got {
		switch ev.Kind {
		case KText:
			text += ev.Text
		case KToolStart:
			toolName = ev.Name
		case KToolArgs:
			toolArgs += ev.Text
		case KStop:
			stop = ev.Stop
		}
	}
	if text != "" || toolName != "bash" || stop != "tool" {
		t.Fatalf("got text=%q tool=%q args=%q stop=%q (events=%+v)", text, toolName, toolArgs, stop, got)
	}
	var parsed map[string]string
	if err := json.Unmarshal([]byte(toolArgs), &parsed); err != nil || parsed["command"] != "ffmpeg -i a.mp4 out.png" || parsed["description"] != "extract frame" {
		t.Fatalf("tool args = %s, want command + preserved description", toolArgs)
	}
}
