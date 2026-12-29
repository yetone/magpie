package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// shapes is each item's type:call_id, in order.
func shapes(in []map[string]any) []string {
	var out []string
	for _, it := range in {
		id, _ := it["call_id"].(string)
		out = append(out, fmt.Sprint(it["type"])+":"+id)
	}
	return out
}

// openaiPairing answers a Responses input as OpenAI's Responses API and
// the ChatGPT backend check it: each call wants its output after it, and
// each output a call before it. "" when the exchange pairs.
func openaiPairing(body []byte) string {
	var q struct {
		Input []map[string]any `json:"input"`
	}
	if json.Unmarshal(body, &q) != nil {
		return "unreadable body"
	}
	open := map[string]int{}
	for _, it := range q.Input {
		id, _ := it["call_id"].(string)
		switch it["type"] {
		case "function_call", "custom_tool_call":
			open[id]++
		case "function_call_output", "custom_tool_call_output":
			if open[id] == 0 {
				return "No tool call found for function call output with call_id " + id + "."
			}
			open[id]--
		}
	}
	for _, it := range q.Input {
		id, _ := it["call_id"].(string)
		if (it["type"] == "function_call" || it["type"] == "custom_tool_call") && open[id] > 0 {
			return "No tool output found for function call " + id + "."
		}
	}
	return ""
}

// JiYiice on X: Pi through magpie on a ChatGPT account's model, with a
// context-compression proxy in front ("billion-context") whose own
// "compress" call reached magpie with no result after it, its result
// before it. The ChatGPT backend refused every retry of the conversation:
// "No tool output found for function call
// call_3fb6650014564573902ff01943f48f2e". pairToolItems counted a result
// anywhere in the input as the call's answer, so a call answered only
// before itself, or a call id used again after its first exchange, went
// unanswered.
func TestPairToolItemsWantsTheResultAfterItsCall(t *testing.T) {
	const id = "call_3fb6650014564573902ff01943f48f2e"
	// the call's only result sits before it: the result itself goes after
	// the call, so what it said is kept and no id is answered twice
	got := pairToolItems([]byte(`{"model":"m","input":[` +
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"go"}]},` +
		`{"type":"function_call_output","call_id":"` + id + `","output":"compressed: 40 turns"},` +
		`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]},` +
		`{"type":"function_call","call_id":"` + id + `","name":"compress","arguments":"{}"},` +
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}]}`))
	in := inputOf(t, got)
	want := []string{"message:", "message:", "function_call:" + id, "function_call_output:" + id, "message:"}
	if s := shapes(in); strings.Join(s, ",") != strings.Join(want, ",") {
		t.Fatalf("items %v, want %v", s, want)
	}
	if in[3]["output"] != "compressed: 40 turns" {
		t.Fatalf("the call's own result was not kept: %v", in[3])
	}
	if refusal := openaiPairing(got); refusal != "" {
		t.Fatalf("OpenAI would refuse: %s\n%s", refusal, got)
	}

	// an id used again after its first exchange: the second call gets its
	// own result, the first exchange stays as it was
	got = pairToolItems([]byte(`{"model":"m","input":[` +
		`{"type":"function_call","call_id":"` + id + `","name":"compress","arguments":"{}"},` +
		`{"type":"function_call_output","call_id":"` + id + `","output":"first"},` +
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"more"}]},` +
		`{"type":"function_call","call_id":"` + id + `","name":"compress","arguments":"{}"},` +
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}]}`))
	in = inputOf(t, got)
	want = []string{"function_call:" + id, "function_call_output:" + id, "message:", "function_call:" + id, "function_call_output:" + id, "message:"}
	if s := shapes(in); strings.Join(s, ",") != strings.Join(want, ",") {
		t.Fatalf("items %v, want %v", s, want)
	}
	if in[1]["output"] != "first" || in[4]["output"] != interruptedTool {
		t.Fatalf("results %v / %v", in[1], in[4])
	}

	// in a batch of calls, the early result goes after the batch's
	// results, never between two calls; a custom call takes its own kind
	got = pairToolItems([]byte(`{"model":"m","input":[` +
		`{"type":"custom_tool_call_output","call_id":"p1","output":"patched"},` +
		`{"type":"message","role":"user","content":[{"type":"input_text","text":"go"}]},` +
		`{"type":"custom_tool_call","call_id":"p1","name":"apply_patch","input":"x"},` +
		`{"type":"function_call","call_id":"c2","name":"echo","arguments":"{}"},` +
		`{"type":"function_call_output","call_id":"c2","output":"two"}]}`))
	in = inputOf(t, got)
	want = []string{"message:", "custom_tool_call:p1", "function_call:c2", "function_call_output:c2", "custom_tool_call_output:p1"}
	if s := shapes(in); strings.Join(s, ",") != strings.Join(want, ",") {
		t.Fatalf("items %v, want %v", s, want)
	}
	if in[4]["output"] != "patched" {
		t.Fatalf("the custom call's own result was not kept: %v", in[4])
	}

	// a result of another kind than its call isn't taken for it: the call
	// gets a synthetic one, and the other stays where it was
	got = pairToolItems([]byte(`{"model":"m","input":[` +
		`{"type":"function_call_output","call_id":"p1","output":"other kind"},` +
		`{"type":"custom_tool_call","call_id":"p1","name":"apply_patch","input":"x"}]}`))
	in = inputOf(t, got)
	want = []string{"function_call_output:p1", "custom_tool_call:p1", "custom_tool_call_output:p1"}
	if s := shapes(in); strings.Join(s, ",") != strings.Join(want, ",") {
		t.Fatalf("items %v, want %v", s, want)
	}
}

// chatgptPairing stands in for the ChatGPT backend: it lists one model
// and answers a turn whose tool exchange pairs, and refuses one that
// doesn't as the backend did the reporter's.
type chatgptPairing struct {
	mu     sync.Mutex
	bodies [][]byte
}

func (c *chatgptPairing) last(t *testing.T) []byte {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.bodies) == 0 {
		t.Fatal("the backend was never asked")
	}
	return c.bodies[len(c.bodies)-1]
}

func newChatGPTPairing(t *testing.T) *chatgptPairing {
	t.Helper()
	c := &chatgptPairing{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			io.WriteString(w, `{"models":[{"slug":"gpt-5.5","display_name":"GPT-5.5","visibility":"list","supported_reasoning_levels":[{"effort":"medium"}],"context_window":272000}]}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.bodies = append(c.bodies, b)
		c.mu.Unlock()
		if refusal := openaiPairing(b); refusal != "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"`+refusal+`","type":"invalid_request_error","param":"input","code":null}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
			`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"OK"}]}}`,
			`data: {"type":"response.completed","response":{"id":"r1","status":"completed","output":[],"usage":{"input_tokens":5,"output_tokens":1}}}`))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	return c
}

// The reporter's conversation, on each API a client can send it on, to a
// ChatGPT account's model: a call whose only result sits before it (the
// compressor's), and a call no result answers at all, with Pi's call_ ids
// and the toolu_ ids a conversation begun on Claude carries. The relayed
// Responses request was sent to a ChatGPT account with no mend at all,
// and a translated one was mended only for a call answered nowhere.
func TestChatGPTAccountGetsEachCallAnsweredAfterIt(t *testing.T) {
	codexSignedIn(t)
	up := newChatGPTPairing(t)
	const early = "call_3fb6650014564573902ff01943f48f2e"
	const lone = "toolu_01BE1WQFDWNsGYdPjtaByLnx"
	for _, c := range []struct{ name, path, body string }{
		{"responses, result before its call", "/v1/responses", `{"model":"codex/gpt-5.5","stream":true,"input":[
		  {"type":"message","role":"user","content":[{"type":"input_text","text":"go"}]},
		  {"type":"function_call_output","call_id":"` + early + `","output":"compressed: 40 turns"},
		  {"type":"function_call","call_id":"` + early + `","name":"compress","arguments":"{}"},
		  {"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}]}`},
		{"responses, no result", "/v1/responses", `{"model":"codex/gpt-5.5","stream":true,"input":[
		  {"type":"message","role":"user","content":[{"type":"input_text","text":"go"}]},
		  {"type":"function_call","call_id":"` + lone + `","name":"read","arguments":"{}"},
		  {"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}]}`},
		{"chat, result before its call", "/v1/chat/completions", `{"model":"codex/gpt-5.5","stream":true,"messages":[
		  {"role":"user","content":"go"},
		  {"role":"tool","tool_call_id":"` + early + `","content":"compressed: 40 turns"},
		  {"role":"assistant","tool_calls":[{"id":"` + early + `","type":"function","function":{"name":"compress","arguments":"{}"}}]},
		  {"role":"user","content":"go on"}]}`},
		{"chat, no result", "/v1/chat/completions", `{"model":"codex/gpt-5.5","stream":true,"messages":[
		  {"role":"user","content":"go"},
		  {"role":"assistant","tool_calls":[{"id":"` + lone + `","type":"function","function":{"name":"read","arguments":"{}"}}]},
		  {"role":"user","content":"go on"}]}`},
		{"messages, result before its call", "/v1/messages", `{"model":"codex/gpt-5.5","stream":true,"max_tokens":64,"messages":[
		  {"role":"user","content":[{"type":"text","text":"go"},{"type":"tool_result","tool_use_id":"` + early + `","content":"compressed: 40 turns"}]},
		  {"role":"assistant","content":[{"type":"tool_use","id":"` + early + `","name":"compress","input":{}}]},
		  {"role":"user","content":"go on"}]}`},
		{"messages, no result", "/v1/messages", `{"model":"codex/gpt-5.5","stream":true,"max_tokens":64,"messages":[
		  {"role":"user","content":"go"},
		  {"role":"assistant","content":[{"type":"tool_use","id":"` + lone + `","name":"read","input":{}}]},
		  {"role":"user","content":"go on"}]}`},
	} {
		code, out := post(t, c.path, c.body)
		sent := up.last(t)
		var q struct {
			Input json.RawMessage `json:"input"`
		}
		json.Unmarshal(sent, &q)
		if code != 200 || strings.Contains(out, "No tool") {
			t.Errorf("%s: %d %s\nthe backend was sent %s", c.name, code, out, q.Input)
			continue
		}
		if refusal := openaiPairing(sent); refusal != "" {
			t.Errorf("%s: %s\n%s", c.name, refusal, q.Input)
		}
		if strings.Contains(c.name, "before") && !strings.Contains(string(q.Input), "compressed: 40 turns") {
			t.Errorf("%s: the call's own result was lost: %s", c.name, q.Input)
		}
	}
}

// Results that come before the calls they belong to are kept by kind and
// id: each call looked through all the results with its id, taken or not,
// so 60,000 of each under one id were read 60,000 times over.
func TestManyResultsBeforeTheirCalls(t *testing.T) {
	const n = 60_000
	for _, c := range []struct{ name, result, call string }{
		{"of the calls' kind", "function_call_output", "function_call"},
		{"of the other kind", "custom_tool_call_output", "function_call"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var b strings.Builder
			b.WriteString(`{"model":"m1","input":[`)
			for i := range n {
				fmt.Fprintf(&b, `{"type":%q,"call_id":"c","output":"%d"},`, c.result, i)
			}
			for i := range n {
				if i > 0 {
					b.WriteString(",")
				}
				fmt.Fprintf(&b, `{"type":%q,"call_id":"c","name":"f","arguments":"{}"}`, c.call)
			}
			b.WriteString(`]}`)
			body := []byte(b.String())
			var out []byte
			inOneGo(t, fmt.Sprint(n, " results ", c.name), func() { out = pairToolItems(body) })
			var q struct {
				Input []struct {
					Type   string `json:"type"`
					Output string `json:"output"`
				} `json:"input"`
			}
			if err := json.Unmarshal(out, &q); err != nil {
				t.Fatal(err)
			}
			answers := q.Input[len(q.Input)-n:]
			if c.result == "function_call_output" {
				// the first call takes the latest result, and so on back
				if len(q.Input) != 2*n || answers[0].Output != fmt.Sprint(n-1) || answers[n-1].Output != "0" {
					t.Errorf("%d items, first answer %+v, last %+v", len(q.Input), answers[0], answers[n-1])
				}
			} else if len(q.Input) != 3*n || answers[0].Output != interruptedTool || answers[n-1].Type != "function_call_output" {
				t.Errorf("%d items, first answer %+v, last %+v", len(q.Input), answers[0], answers[n-1])
			}
		})
	}
}
