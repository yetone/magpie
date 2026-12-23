package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// takenThere says whether customCallId of Infinitary's customApiProtocol.ts,
// v0.8.21-alpha.247, takes a call's id: its own pattern, whose {1,65536} Go
// can't compile, in two.
func takenThere(id string) bool {
	if own, sig, ok := strings.Cut(id, "__thought__"); ok && len(sig) <= 65536 &&
		regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`).MatchString(own) && regexp.MustCompile(`^[A-Za-z0-9_+/=.-]+$`).MatchString(sig) {
		return true
	}
	return regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}(?:\|[A-Za-z0-9_+/=.-]{1,512})?$`).MatchString(id)
}

// piCall is a call as an agent keeps it: a Responses call's item beside
// its id.
type piCall struct{ id, item, arg string }

// kimiReply is a reply of proto calling read twice, side by side, under
// the ids Kimi gives.
func kimiReply(proto provider.Protocol) string {
	switch proto {
	case provider.Chat:
		return sse(
			`data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"functions.read:0","type":"function","function":{"name":"read","arguments":""}}]}}]}`,
			`data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"path\":\"a\"}"}}]}}]}`,
			`data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"functions.read:1","type":"function","function":{"name":"read","arguments":"{\"path\":\"b\"}"}}]}}]}`,
			`data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
			`data: [DONE]`)
	case provider.Anthropic:
		return sse(
			`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":1,"output_tokens":1}}}`,
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"functions.read:0","name":"read","input":{}}}`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"a\"}"}}`,
			`data: {"type":"content_block_stop","index":0}`,
			`data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"functions.read:1","name":"read","input":{}}}`,
			`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"b\"}"}}`,
			`data: {"type":"content_block_stop","index":1}`,
			`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":9}}`,
			`data: {"type":"message_stop"}`)
	}
	item := func(n int, args, status string) string {
		return fmt.Sprintf(`{"id":"fc_functions.read:%d","type":"function_call","status":"%s","call_id":"functions.read:%d","name":"read","arguments":%q}`, n, status, n, args)
	}
	lines := []string{`data: {"type":"response.created","response":{"id":"resp_1","status":"in_progress","output":[]}}`}
	for n, args := range []string{`{"path":"a"}`, `{"path":"b"}`} {
		lines = append(lines,
			fmt.Sprintf(`data: {"type":"response.output_item.added","output_index":%d,"item":%s}`, n, item(n, "", "in_progress")),
			fmt.Sprintf(`data: {"type":"response.function_call_arguments.delta","item_id":"fc_functions.read:%d","output_index":%d,"delta":%q}`, n, n, args),
			fmt.Sprintf(`data: {"type":"response.function_call_arguments.done","item_id":"fc_functions.read:%d","output_index":%d,"arguments":%q}`, n, n, args),
			fmt.Sprintf(`data: {"type":"response.output_item.done","output_index":%d,"item":%s}`, n, item(n, args, "completed")))
	}
	return sse(append(lines, fmt.Sprintf(`data: {"type":"response.completed","response":{"id":"resp_1","status":"completed","output":[%s,%s],"usage":{"input_tokens":1,"output_tokens":9,"total_tokens":10}}}`,
		item(0, `{"path":"a"}`, "completed"), item(1, `{"path":"b"}`, "completed")))...)
}

// callsRead is the calls an agent on proto reads in a reply.
func callsRead(t *testing.T, proto provider.Protocol, reply string) (calls []piCall) {
	t.Helper()
	for _, m := range events(reply) {
		b, _ := json.Marshal(m)
		e := gjson.ParseBytes(b)
		switch proto {
		case provider.Chat:
			e.Get("choices.0.delta.tool_calls").ForEach(func(_, c gjson.Result) bool {
				if id := c.Get("id").Str; id != "" && (len(calls) == 0 || calls[len(calls)-1].id != id) {
					calls = append(calls, piCall{id: id})
				}
				calls[len(calls)-1].arg += c.Get("function.arguments").Str
				return true
			})
		case provider.Anthropic:
			if b := e.Get("content_block"); b.Get("type").Str == "tool_use" {
				calls = append(calls, piCall{id: b.Get("id").Str})
			}
			if d := e.Get("delta.partial_json").Str; d != "" {
				calls[len(calls)-1].arg += d
			}
		case provider.Responses:
			it := e.Get("item")
			if e.Get("type").Str == "response.output_item.done" && it.Get("type").Str == "function_call" {
				calls = append(calls, piCall{it.Get("call_id").Str, it.Get("id").Str, it.Get("arguments").Str})
			}
			// each event of an item names it alike
			if id := e.Get("item_id").Str; id != "" && it.Exists() && id != it.Get("id").Str {
				t.Errorf("an event of item %s holds %s", id, it)
			}
			if e.Get("type").Str == "response.completed" {
				for i, o := range e.Get("response.output").Array() {
					if i < len(calls) && o.Get("type").Str == "function_call" && (o.Get("call_id").Str != calls[i].id || o.Get("id").Str != calls[i].item) {
						t.Errorf("the last event lists %s for %+v", o, calls[i])
					}
				}
			}
		}
	}
	return calls
}

// askedWith is a request of proto whose conversation holds a turn for each of
// turns, its calls answered.
func askedWith(proto provider.Protocol, turns ...[]piCall) string {
	type m = map[string]any
	msgs := []any{m{"role": "user", "content": "read both"}}
	for _, calls := range turns {
		var said, given []any
		for _, c := range calls {
			switch proto {
			case provider.Chat:
				said = append(said, m{"id": c.id, "type": "function", "function": m{"name": "read", "arguments": c.arg}})
				given = append(given, m{"role": "tool", "tool_call_id": c.id, "content": "text of " + c.arg})
			case provider.Anthropic:
				said = append(said, m{"type": "tool_use", "id": c.id, "name": "read", "input": json.RawMessage(c.arg)})
				given = append(given, m{"type": "tool_result", "tool_use_id": c.id, "content": "text of " + c.arg})
			case provider.Responses:
				said = append(said, m{"type": "function_call", "id": c.item, "call_id": c.id, "name": "read", "arguments": c.arg})
				given = append(given, m{"type": "function_call_output", "call_id": c.id, "output": "text of " + c.arg})
			}
		}
		switch proto {
		case provider.Chat:
			msgs = append(append(msgs, m{"role": "assistant", "content": nil, "tool_calls": said}), given...)
		case provider.Anthropic:
			msgs = append(msgs, m{"role": "assistant", "content": said}, m{"role": "user", "content": given})
		case provider.Responses:
			msgs = append(append(msgs, said...), given...)
		}
	}
	params := m{"type": "object", "properties": m{"path": m{"type": "string"}}}
	q := m{"model": "fake/m1", "stream": true}
	switch proto {
	case provider.Chat:
		q["messages"], q["tools"] = msgs, []any{m{"type": "function", "function": m{"name": "read", "parameters": params}}}
	case provider.Anthropic:
		q["messages"], q["tools"], q["max_tokens"] = msgs, []any{m{"name": "read", "input_schema": params}}, 1000
	case provider.Responses:
		q["input"], q["tools"] = msgs, []any{m{"type": "function", "name": "read", "parameters": params}}
	}
	b, _ := json.Marshal(q)
	return string(b)
}

var idPaths = map[provider.Protocol]string{provider.Chat: "/v1/chat/completions", provider.Anthropic: "/v1/messages", provider.Responses: "/v1/responses"}

// askKeyed is a request with key's agent, as this computer sends it.
func askKeyed(t *testing.T, proto provider.Protocol, key, body string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "http://127.0.0.1:3425"+idPaths[proto], strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Authorization", "Bearer "+key)
	lanGuard(New().Handler()).ServeHTTP(rec, r)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return rec.Body.String()
}

// Infinitary refuses a reply over a call id with a dot or a colon in it, as
// Kimi's have (jinpwng, #11235). It is given one it takes, on each API and
// from each, and the upstream is asked on the next turn with exactly what
// it is asked by an agent that kept the vendor's own ids.
func TestInfinitaryTakesAnyCallID(t *testing.T) {
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known { return []usage.Known{{ID: "infinitary", Names: []string{"infinitary"}}} }
	t.Cleanup(func() { usage.PluginAgents = was })
	// a turn from before magpie wrote ids anew, and one another vendor gave
	before := []piCall{{"functions.read:9", "fc_functions.read:9", `{"path":"old"}`}, {"call_Ab12", "fc_0a1b", `{"path":"other"}`}}
	for _, up := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		for _, from := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
			t.Run(string(up)+" to "+string(from), func(t *testing.T) {
				f := &fake{t: t, reply: kimiReply(up)}
				setup(t, up, f)
				plain := callsRead(t, from, askKeyed(t, from, "magpie", askedWith(from, before)))
				reply := askKeyed(t, from, "magpie-infinitary", askedWith(from, before))
				got := callsRead(t, from, reply)
				if len(got) != 2 || len(plain) != 2 {
					t.Fatalf("read %+v, another agent %+v, in %s", got, plain, reply)
				}
				for i, c := range got {
					id := c.id
					if from == provider.Responses {
						id += "|" + c.item // as Pi joins them
						if !strings.HasPrefix(c.item, "fc_") {
							t.Errorf("Pi drops the item id %q", c.item)
						}
					}
					if !takenThere(id) {
						t.Errorf("Infinitary refuses the id %q", id)
					}
					if want := fmt.Sprintf(`{"path":"%c"}`, 'a'+i); c.arg != want {
						t.Errorf("call %d has arguments %s, want %s", i, c.arg, want)
					}
				}
				if got[0].id == got[1].id {
					t.Errorf("both calls are %q", got[0].id)
				}
				if up == from && plain[0].id != "functions.read:0" {
					t.Errorf("another agent was given %q", plain[0].id)
				}

				askKeyed(t, from, "magpie", askedWith(from, before, plain))
				want := upstreamAsked(t, f)
				askKeyed(t, from, "magpie-infinitary", askedWith(from, before, got))
				if have := upstreamAsked(t, f); !reflect.DeepEqual(have, want) {
					t.Errorf("the upstream was asked\n%v\nwant what another agent has it asked\n%v", have, want)
				}
				if up == from && strings.Count(string(f.got), `"functions.read:1"`) != 2 {
					t.Errorf("the vendor's own id isn't on the call and its result: %s", f.got)
				}
			})
		}
	}
}

// upstreamAsked is the request the upstream was last sent.
func upstreamAsked(t *testing.T, f *fake) map[string]any {
	t.Helper()
	var q map[string]any
	if err := json.Unmarshal(f.got, &q); err != nil {
		t.Fatalf("%v: %s", err, f.got)
	}
	return q
}

func TestInfinitaryIDs(t *testing.T) {
	long := "functions." + strings.Repeat("r", 200) + ":0"
	for _, c := range []struct {
		from     provider.Protocol
		id, want string // want empty: written anew
	}{
		{provider.Chat, "call_Ab-12", "call_Ab-12"},
		{provider.Chat, "call_1|fc_a+/=.", "call_1|fc_a+/=."},
		{provider.Chat, "call_1__thought__ab+/=", "call_1__thought__ab+/="},
		{provider.Chat, "call_1__thought__" + strings.Repeat("s", 4096), "call_1__thought__" + strings.Repeat("s", 4096)},
		{provider.Chat, "", ""},
		{provider.Chat, long, long}, // no room for it
		{provider.Chat, "functions.read:0", ""},
		{provider.Chat, "functions.read:0__thought__ab+/=", ""},
		{provider.Chat, "mpi_1", ""}, // the mark, on a vendor's own
		{provider.Chat, "读:0", ""},
		{provider.Anthropic, "functions.read:0", ""},
		{provider.Responses, "functions.read:0", ""},
		{provider.Responses, "call_1|fc_1", ""}, // its item goes behind it
		{provider.Responses, "functions." + strings.Repeat("r", 81) + ":0", ""},
	} {
		got := infinitaryID(c.from, c.id)
		if c.want == "" && c.id != "" {
			held := got
			if c.from == provider.Responses {
				held += "|fc_1"
			}
			if got == c.id || !takenThere(held) {
				t.Errorf("%s: %q is given as %q", c.from, c.id, got)
			}
		} else if got != c.want {
			t.Errorf("%s: %q is given as %q, want it as it came", c.from, c.id, got)
		}
		if back := vendorCallID(got); back != c.id {
			t.Errorf("%s: %q comes back as %q", c.from, c.id, back)
		}
	}
	for _, id := range []string{"fc_functions.read:0", "ctc_a:b", "item:1", "fc_mpi_1", "fc_a.b", "fc_", ""} {
		got := infinitaryItemID(id)
		if id != "" && !infinitaryItems.MatchString(got) || itemKind(got) != itemKind(id) {
			t.Errorf("the item %q is given as %q", id, got)
		}
		if back := vendorItemID(got); back != id {
			t.Errorf("the item %q comes back as %q", id, back)
		}
	}
}

// Pi writes the ids of a chat anew when its model changes: call and item in
// one, only safe letters, cut at 64. Call and result are written alike, so
// they go on as they are, still a pair.
func TestInfinitaryCutIDsStayAPair(t *testing.T) {
	cut := func(id string) string {
		id = regexp.MustCompile(`[^A-Za-z0-9_-]`).ReplaceAllString(id, "_")
		return strings.TrimRight(id[:min(len(id), 64)], "_")
	}
	for n := range 80 {
		vendor := strings.Repeat("f", n) + ".read:0"
		id := infinitaryID(provider.Responses, vendor)
		held := cut(id + "|" + infinitaryItemID("fc_"+vendor))
		body := vendorCallIDs(provider.Chat, []byte(askedWith(provider.Chat, []piCall{{id: held, arg: "{}"}})))
		call, result := gjson.GetBytes(body, "messages.1.tool_calls.0.id").Str, gjson.GetBytes(body, "messages.2.tool_call_id").Str
		if call == "" || call != result {
			t.Fatalf("%q, cut to %q, comes back as %q and its result as %q", vendor, held, call, result)
		}
	}
}

// What Infinitary takes reaches it byte for byte, however the reply is cut
// into writes; so does an error's body.
func TestInfinitaryReplyUntouched(t *testing.T) {
	stream := unendedStream(endedLines)
	for _, c := range []struct{ ctype, body string }{
		{"text/event-stream; charset=utf-8", stream},
		{"text/event-stream", stream[:len(stream)-9]}, // broken off
		{"text/event-stream", "data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"function_call\",\"call_id\":\"functions.read:0\",}}\n\n"}, // not JSON
		{"application/json", `{"error":{"message":"no","id":"functions.read:0"}}`},
	} {
		for _, step := range []int{1, 7, 4096, len(c.body)} {
			rec := httptest.NewRecorder()
			w := &infinitaryReply{ResponseWriter: rec, from: provider.Responses}
			w.Header().Set("Content-Type", c.ctype)
			for i := 0; i < len(c.body); i += step {
				b := []byte(c.body[i:min(i+step, len(c.body))])
				if n, err := w.Write(b); n != len(b) || err != nil {
					t.Fatal(n, err)
				}
				clear(b)
			}
			w.end()
			if got := rec.Body.String(); got != c.body {
				t.Errorf("%s, %d bytes a write: got\n%s\nwant\n%s", c.ctype, step, got, c.body)
			}
		}
	}
}

// nowhere is a client that keeps nothing of its reply.
type nowhere struct{}

func (nowhere) Header() http.Header         { return http.Header{} }
func (nowhere) Write(b []byte) (int, error) { return len(b), nil }
func (nowhere) WriteHeader(int)             {}

// BenchmarkInfinitaryLarge is a 24 MB Responses reply on its way to
// Infinitary, with a call id it takes and with one written anew.
func BenchmarkInfinitaryLarge(b *testing.B) {
	const size, chunk = 24 << 20, 1 << 10
	text := strings.Repeat("0123456789abcde ", chunk/16)
	for name, id := range map[string]string{"taken": "call_1", "written anew": "functions.read:0"} {
		var s bytes.Buffer
		for range size / chunk {
			fmt.Fprintf(&s, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"item_id\":\"msg_1\",\"output_index\":0,\"content_index\":0,\"delta\":\"%s\"}\n\n", text)
		}
		message := `{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","annotations":[],"text":"` + strings.Repeat(text, size/chunk) + `"}]}`
		call := `{"id":"fc_1","type":"function_call","status":"completed","name":"read","call_id":"` + id + `","arguments":"{}"}`
		s.WriteString("event: response.output_item.done\ndata: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":" + message + "}\n\n")
		s.WriteString("event: response.output_item.done\ndata: {\"type\":\"response.output_item.done\",\"output_index\":1,\"item\":" + call + "}\n\n")
		s.WriteString("event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"status\":\"completed\",\"output\":[" + message + "," + call + "]}}\n\n")
		b.Run(name, func(b *testing.B) {
			in := s.Bytes()
			for b.Loop() {
				w := &infinitaryReply{ResponseWriter: nowhere{}, from: provider.Responses, begun: true, stream: true}
				for i := 0; i < len(in); i += 32 << 10 {
					_, _ = w.Write(in[i:min(i+32<<10, len(in))])
				}
				w.end()
			}
		})
	}
}
