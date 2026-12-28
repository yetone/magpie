package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// oneIDUpstream answers every ask on any API with two calls under one id,
// fc_0, and keeps what it was asked.
type oneIDUpstream struct {
	mu   sync.Mutex
	sent []string
}

func (u *oneIDUpstream) last() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.sent[len(u.sent)-1]
}

func (u *oneIDUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	u.mu.Lock()
	u.sent = append(u.sent, string(b))
	u.mu.Unlock()
	stream := gjson.GetBytes(b, "stream").Bool()
	if stream {
		w.Header().Set("Content-Type", "text/event-stream")
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	arg := func(i int) string { return fmt.Sprintf(`{\"cmd\":\"n%d\"}`, i) }
	switch {
	case strings.HasSuffix(r.URL.Path, "/chat/completions") && stream:
		for i := range 2 {
			fmt.Fprintf(w, "data: "+`{"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"id":"fc_0","type":"function","function":{"name":"exec_command","arguments":"%s"}}]},"finish_reason":null}]}`+"\n\n", i, arg(i))
		}
		io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":5,"completion_tokens":5,"total_tokens":10}}`+"\n\ndata: [DONE]\n\n")
	case strings.HasSuffix(r.URL.Path, "/chat/completions"):
		fmt.Fprintf(w, `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"fc_0","type":"function","function":{"name":"exec_command","arguments":"%s"}},{"id":"fc_0","type":"function","function":{"name":"exec_command","arguments":"%s"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":5,"completion_tokens":5,"total_tokens":10}}`, arg(0), arg(1))
	case strings.HasSuffix(r.URL.Path, "/messages") && stream:
		io.WriteString(w, "event: message_start\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":5,"output_tokens":1}}}`+"\n\n")
		for i := range 2 {
			fmt.Fprintf(w, "event: content_block_start\n"+`data: {"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":"fc_0","name":"exec_command","input":{}}}`+"\n\n", i)
			fmt.Fprintf(w, "event: content_block_delta\n"+`data: {"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":"%s"}}`+"\n\n", i, arg(i))
			fmt.Fprintf(w, "event: content_block_stop\n"+`data: {"type":"content_block_stop","index":%d}`+"\n\n", i)
		}
		io.WriteString(w, "event: message_delta\n"+`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":5}}`+"\n\nevent: message_stop\n"+`data: {"type":"message_stop"}`+"\n\n")
	case strings.HasSuffix(r.URL.Path, "/messages"):
		io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[{"type":"tool_use","id":"fc_0","name":"exec_command","input":{"cmd":"n0"}},{"type":"tool_use","id":"fc_0","name":"exec_command","input":{"cmd":"n1"}}],"stop_reason":"tool_use","usage":{"input_tokens":5,"output_tokens":5}}`)
	default:
		http.Error(w, "no such route", 404)
	}
}

// sentCall is one call as an agent got it.
type sentCall struct{ id, args string }

// sentCallsOf are the calls of a reply on proto, streamed or whole.
func sentCallsOf(t *testing.T, proto, body string, stream bool) []sentCall {
	t.Helper()
	var got []sentCall
	if stream {
		lines := ""
		switch proto {
		case "chat":
			lines = strictChatCalls(t, body)
		case "messages":
			lines = messagesCalls(events(body))
		case "responses":
			lines = responsesCalls(events(body))
		}
		for _, l := range strings.Split(strings.TrimSpace(lines), "\n") {
			f := strings.SplitN(l, " ", 3)
			if len(f) != 3 {
				t.Fatalf("a call read as %q in\n%s", l, body)
			}
			got = append(got, sentCall{f[0], f[2]})
		}
		return got
	}
	switch proto {
	case "chat":
		for _, c := range gjson.Get(body, "choices.0.message.tool_calls").Array() {
			got = append(got, sentCall{c.Get("id").String(), c.Get("function.arguments").String()})
		}
	case "messages":
		for _, c := range gjson.Get(body, `content.#(type=="tool_use")#`).Array() {
			got = append(got, sentCall{c.Get("id").String(), c.Get("input").Raw})
		}
	case "responses":
		for _, c := range gjson.Get(body, `output.#(type=="function_call")#`).Array() {
			got = append(got, sentCall{c.Get("call_id").String(), c.Get("arguments").String()})
		}
	}
	return got
}

// ownIDAsk is a request on proto whose history holds the turns' calls, each
// answered ANSWER-<turn>-<place>.
func ownIDAsk(proto string, stream bool, turns [][]sentCall) (path, body string) {
	j := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	type m = map[string]any
	items := []any{m{"role": "user", "content": "go"}}
	for n, calls := range turns {
		var blocks, results []any
		for i, c := range calls {
			answer := fmt.Sprintf("ANSWER-%d-%d", n, i)
			switch proto {
			case "chat":
				blocks = append(blocks, m{"id": c.id, "type": "function", "function": m{"name": "exec_command", "arguments": c.args}})
				results = append(results, m{"role": "tool", "tool_call_id": c.id, "content": answer})
			case "messages":
				blocks = append(blocks, m{"type": "tool_use", "id": c.id, "name": "exec_command", "input": json.RawMessage(c.args)})
				results = append(results, m{"type": "tool_result", "tool_use_id": c.id, "content": answer})
			case "responses":
				blocks = append(blocks, m{"type": "function_call", "call_id": c.id, "name": "exec_command", "arguments": c.args})
				results = append(results, m{"type": "function_call_output", "call_id": c.id, "output": answer})
			}
		}
		switch proto {
		case "chat":
			items = append(append(items, m{"role": "assistant", "content": nil, "tool_calls": blocks}), results...)
		case "messages":
			items = append(items, m{"role": "assistant", "content": blocks}, m{"role": "user", "content": results})
		case "responses":
			items = append(append(items, blocks...), results...)
		}
	}
	schema := m{"type": "object", "properties": m{"cmd": m{"type": "string"}}}
	req := m{"model": "one/m", "stream": stream}
	switch proto {
	case "chat":
		path = "/v1/chat/completions"
		req["messages"], req["tools"] = items, []any{m{"type": "function", "function": m{"name": "exec_command", "parameters": schema}}}
	case "messages":
		path = "/v1/messages"
		req["max_tokens"] = 99
		req["messages"], req["tools"] = items, []any{m{"name": "exec_command", "input_schema": schema}}
	case "responses":
		path = "/v1/responses"
		req["input"], req["tools"] = items, []any{m{"type": "function", "name": "exec_command", "parameters": schema}}
	}
	return path, string(j(req))
}

// sentPairs are the calls the upstream was sent, each with its answer.
func sentPairs(proto, body string) []string {
	var calls []string
	answers := map[string]string{}
	for _, m := range gjson.Get(body, "messages").Array() {
		if proto == "chat" {
			for _, c := range m.Get("tool_calls").Array() {
				calls = append(calls, c.Get("id").String())
			}
			if id := m.Get("tool_call_id").String(); id != "" {
				answers[id] += m.Get("content").String()
			}
			continue
		}
		for _, b := range m.Get("content").Array() {
			switch b.Get("type").String() {
			case "tool_use":
				calls = append(calls, b.Get("id").String())
			case "tool_result":
				text := b.Get("content").String()
				if b.Get("content").IsArray() {
					text = b.Get("content.0.text").String()
				}
				answers[b.Get("tool_use_id").String()] += text
			}
		}
	}
	var got []string
	for _, id := range calls {
		got = append(got, answers[id])
	}
	return got
}

// An upstream gives both calls of a reply one id, and the next reply's the
// same. Translated, each call has an id of its own, in the reply and in the
// conversation, and comes back answered as itself.
func TestTranslatedCallsHaveIDsOfTheirOwn(t *testing.T) {
	for _, up := range []string{"chat", "messages"} {
		for _, client := range []string{"chat", "messages", "responses"} {
			if client == up {
				continue
			}
			for _, stream := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s from %s, stream %v", client, up, stream), func(t *testing.T) {
					fresh(t)
					one := &oneIDUpstream{}
					srv := httptest.NewServer(one)
					t.Cleanup(srv.Close)
					p := provider.Provider{ID: "one", Name: "One", Key: "k", Models: []string{"m"}}
					if up == "chat" {
						p.Chat = srv.URL + "/v1"
					} else {
						p.Anthropic = srv.URL
					}
					if err := provider.Save(p); err != nil {
						t.Fatal(err)
					}
					var turns [][]sentCall
					var ids []string
					for range 2 {
						path, body := ownIDAsk(client, stream, turns)
						code, reply := post(t, path, body)
						if code != 200 {
							t.Fatalf("status %d: %s", code, reply)
						}
						calls := sentCallsOf(t, client, reply, stream)
						if len(calls) != 2 || gjson.Get(calls[0].args, "cmd").String() != "n0" || gjson.Get(calls[1].args, "cmd").String() != "n1" {
							t.Fatalf("calls %v in\n%s", calls, reply)
						}
						for _, c := range calls {
							if c.id == "" || slices.Contains(ids, c.id) {
								t.Fatalf("the id %q again, after %q", c.id, ids)
							}
							ids = append(ids, c.id)
						}
						turns = append(turns, calls)
					}
					if ids[0] != "fc_0" {
						t.Errorf("the first call's id is %q, want the upstream's own", ids[0])
					}
					path, body := ownIDAsk(client, stream, turns)
					post(t, path, body)
					want := []string{"ANSWER-0-0", "ANSWER-0-1", "ANSWER-1-0", "ANSWER-1-1"}
					if got := sentPairs(up, one.last()); !slices.Equal(got, want) {
						t.Errorf("the upstream was sent its calls answered by %q, want %q\n%s", got, want, one.last())
					}
				})
			}
		}
	}
}

// The reasoning before a call is kept by the id the upstream gave the call
// (reasoning_recall.go). A call that went out under a new one gets its
// reasoning back all the same.
func TestDistinctCallIDKeepsItsReasoning(t *testing.T) {
	setup(t, provider.Chat, &fake{})
	up := &deepseekToolLoop{think: "Read main.go before answering.", id: "call_00_same"}
	us := httptest.NewServer(up)
	t.Cleanup(us.Close)
	chatProvider(t, us.URL, provider.Provider{ID: "ds", Models: []string{"deepseek-v4.1-flash"}})
	srv := New()
	msgs := `{"role":"user","content":"where is the login bug?"}`
	ask := func() string {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"ds/deepseek-v4.1-flash","max_tokens":1000,"stream":true,"tools":[{"name":"read_file","input_schema":{"type":"object","properties":{"path":{"type":"string"}}}}],"messages":[`+msgs+`]}`))
		req.Header.Set("x-api-key", TokenFor("grok"))
		req.Header.Set("User-Agent", "Cursor-CLI/unknown")
		req.Header.Set("anthropic-version", "2023-06-01")
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	var ids []string
	for range 2 {
		id := toolCallID(t, ask())
		ids = append(ids, id)
		msgs += `,{"role":"assistant","content":[{"type":"tool_use","id":"` + id + `","name":"read_file","input":{"path":"main.go"}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"` + id + `","content":"package main"}]}`
		ask()
		msgs += `,{"role":"assistant","content":"It is in main.go."},{"role":"user","content":"look again"}`
	}
	if ids[0] != up.id || ids[1] == ids[0] {
		t.Fatalf("the calls went out as %q", ids)
	}
	msgs = strings.TrimSuffix(msgs, `,{"role":"assistant","content":"It is in main.go."},{"role":"user","content":"look again"}`)
	ask()
	got := map[string]string{}
	for _, m := range gjson.GetBytes(up.last(), "messages").Array() {
		for _, c := range m.Get("tool_calls").Array() {
			got[c.Get("id").String()] = m.Get("reasoning_content").String()
		}
	}
	if got[ids[1]] != up.think {
		t.Errorf("the call %s went back with the reasoning %q, want %q", ids[1], got[ids[1]], up.think)
	}
}

// Ids of their own go as they came, an empty one stays the encoder's to
// make, and one with a Gemini signature on it keeps it. A new one keeps the
// key of the reasoning before its call, and is no longer than a Responses
// upstream takes.
func TestDistinctCallIDLeavesOthers(t *testing.T) {
	key := reasonTail + strings.Repeat("a", reasonKeyLen)
	long := strings.Repeat("x", 60)
	held := []Message{{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "call_1"}, {Kind: ToolCall, ID: long}}}, {Role: "tool", Parts: []Part{{Kind: ToolResult, CallID: "call_7"}}}}
	signed := signedID("call_1", "c2lnbmVk")
	// as the next call's id of a reply that said said, both while its few
	// calls look through held and after
	distinct := func(id string, said ...string) string {
		t.Helper()
		few, many := replyCallIDs{msgs: held}, replyCallIDs{msgs: held, looked: scanFew}
		for _, s := range said {
			few.say(s)
			many.say(s)
		}
		got := few.distinct(id)
		if m := many.distinct(id); (m == id) != (got == id) || len(m) != len(got) {
			t.Errorf("%q went as %q, and as %q after many calls", id, got, m)
		}
		return got
	}
	for _, id := range []string{"call_2", "call_7", "", signed, "call_2" + key} {
		if got := distinct(id, "call_3", signed); got != id {
			t.Errorf("%q went as %q", id, got)
		}
	}
	for _, id := range []string{"call_1", "call_3", long, "call_1" + key, "call_3" + key} {
		got := distinct(id, "call_3")
		if got == id || got == "" || len(reasonlessID(got)) > 64 || strings.HasSuffix(id, key) != strings.HasSuffix(got, key) {
			t.Errorf("%q went as %q", id, got)
		}
		if again := distinct(id, got, reasonlessID(id)); again == got {
			t.Errorf("%q went as %q twice", id, got)
		}
		if first := firstCallID(reasonlessID(got)); id != long && first != reasonlessID(id) {
			t.Errorf("%q, made of %q, reads as %q", got, id, first)
		}
	}
	for _, id := range []string{"call_1", distinctMark + "0123abcd", "call_1" + distinctMark + "0123abcz", "call_1" + distinctMark + "0123abc"} {
		if got := firstCallID(id); got != id {
			t.Errorf("%q reads as %q", id, got)
		}
	}
	res := Result{Parts: []Part{{Kind: ToolCall, ID: "a"}, {Kind: ToolCall, ID: "a"}}}
	if got := distinctIDResult(res, nil); got.Parts[0].ID != "a" || got.Parts[1].ID == "a" || res.Parts[1].ID != "a" {
		t.Errorf("whole: %v, and the reply given %v", got.Parts, res.Parts)
	}
}
