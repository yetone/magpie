package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// #10684 (ati121; 7up6666 on X): opencode-go's deepseek-v4.1-flash over
// the Responses socket answered a turn with one function_call and no
// reasoning, and the client gave it back as it came. magpie put its
// placeholder reasoning (noReasoningItem) ahead of the call for DeepSeek,
// then compared the input with the last reply: "the last reply's item 1
// of 1 is not next in the input (reasoning is; the reply's is
// function_call, …; the input as the client sent it)", and 350 KB went
// upstream whole. The fixture is the reporter's, byte for byte.

const callOnlyCall = `{"id":"fc_1","type":"function_call","status":"completed","arguments":"{}","call_id":"call_1","name":"lookup"}`

// callOnlyFrames is the reporter's upstream: resp_1, its one call and no
// reasoning, in output_item.done and in response.completed alike.
func callOnlyFrames(socketTurn) []string {
	return []string{
		`{"type":"response.created","response":{"id":"resp_1","object":"response","status":"in_progress","output":[]}}`,
		`{"type":"response.output_item.added","output_index":0,"item":{"id":"fc_1","type":"function_call","status":"in_progress","arguments":"","call_id":"call_1","name":"lookup"}}`,
		`{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":0,"delta":"{}"}`,
		`{"type":"response.output_item.done","output_index":0,"item":` + callOnlyCall + `}`,
		`{"type":"response.completed","response":{"id":"resp_1","object":"response","status":"completed","output":[` + callOnlyCall + `],"usage":{"input_tokens":90000,"output_tokens":25}}}`,
	}
}

// callOnlyRelay is ocgoRelay answering with callOnlyFrames, taken as
// opencode.ai is, whose socket answers a delta without naming the id it
// followed (codexEcholess, #10640): the frames are the reporter's, and
// name none.
func callOnlyRelay(t *testing.T) *fakeSocketBackend {
	t.Helper()
	f := ocgoRelay(t)
	f.frames = callOnlyFrames
	was := codexEcholess
	t.Cleanup(func() { codexEcholess = was })
	codexEcholess = func(host string) bool { return strings.HasPrefix(host, "127.0.0.1:") }
	return f
}

// callOnlyTurns sends the reporter's two turns, the second's history
// given as tail2, and has the first's prompt_cache_key on the second
// unless key2 names another.
func callOnlyTurns(t *testing.T, tail2, key2 string) {
	t.Helper()
	s := New()
	user := `{"type":"message","role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("a", 350000) + `"}]}`
	for i, turn := range []struct{ key, tail string }{{"call_only_probe", ""}, {key2, tail2}} {
		body := `{"model":"relay/deepseek-v4.1-flash","stream":true,"store":false,"prompt_cache_key":"` + turn.key + `","reasoning":{"effort":"high"},"tools":[{"type":"function","name":"lookup","parameters":{"type":"object","properties":{}}}],"input":[` +
			user + turn.tail + `]}`
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
		req.Header.Set("User-Agent", "Hermes-Agent")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "response.completed") {
			t.Fatalf("turn %d failed: %d %.300s", i+1, rec.Code, rec.Body.String())
		}
	}
}

// callOnlyLog is what the gateway logs while fn runs.
func callOnlyLog(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	fn()
	return buf.String()
}

// The reporter's case: turn 2 goes on the kept socket as the call's
// result alone after resp_1, with no placeholder in it.
func TestResponsesCallOnlyReplayGoesAsDelta(t *testing.T) {
	f := callOnlyRelay(t)
	callOnlyTurns(t, `,`+callOnlyCall+`,{"type":"function_call_output","call_id":"call_1","output":"ok"}`, "call_only_probe")
	if posts, ws := f.counts(); posts != 0 || ws != 2 {
		t.Fatalf("posts=%d ws=%d", posts, ws)
	}
	b := f.turn(1).msg
	in := gjson.GetBytes(b, "input").Array()
	if got := gjson.GetBytes(b, "previous_response_id").String(); got != "resp_1" || len(in) != 1 ||
		in[0].Get("type").String() != "function_call_output" || in[0].Get("call_id").String() != "call_1" || in[0].Get("output").String() != "ok" {
		t.Fatalf("turn 2 went %d bytes, previous_response_id %q, input %s; want call_1's result alone after resp_1",
			len(b), got, gjson.GetBytes(b, "input.#.type").Raw)
	}
}

// A turn that goes whole still gives DeepSeek the placeholder it asks
// for ahead of the call (#1104): here it names another conversation, so
// no socket is kept for it.
func TestResponsesCallOnlyWholeKeepsPlaceholder(t *testing.T) {
	f := callOnlyRelay(t)
	callOnlyTurns(t, `,`+callOnlyCall+`,{"type":"function_call_output","call_id":"call_1","output":"ok"}`, "call_only_other")
	b := f.turn(1).msg
	if gjson.GetBytes(b, "previous_response_id").Exists() || gjson.GetBytes(b, "input.#.type").Raw != `["message","reasoning","function_call","function_call_output"]` ||
		gjson.GetBytes(b, "input.1.content.0.text").String() != noReasoning || gjson.GetBytes(b, "input.2.call_id").String() != "call_1" {
		t.Fatalf("whole turn went with previous_response_id %q, input %s", gjson.GetBytes(b, "previous_response_id").String(), gjson.GetBytes(b, "input.#.type").Raw)
	}
}

// Only magpie's placeholder is passed over: a call given back with other
// arguments or another call id, or reasoning the client wrote with a text
// of its own, still doesn't carry on from the reply, and the log says
// which of the input's items is magpie's.
func TestResponsesCallOnlyReplayStaysStrict(t *testing.T) {
	for _, c := range []struct{ name, tail, why string }{
		{"other arguments", `,` + strings.Replace(callOnlyCall, `"arguments":"{}"`, `"arguments":"{\"q\":1}"`, 1) + `,{"type":"function_call_output","call_id":"call_1","output":"ok"}`,
			"differing in arguments; the client's input with placeholder reasoning magpie put in"},
		{"another call id", `,` + strings.ReplaceAll(callOnlyCall, "call_1", "call_2") + `,{"type":"function_call_output","call_id":"call_2","output":"ok"}`,
			"differing in call_id"},
		{"reasoning of its own", `,{"type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"look it up"}]},` + callOnlyCall + `,{"type":"function_call_output","call_id":"call_1","output":"ok"}`,
			"(reasoning is; the reply's is function_call, differing in arguments, call_id, content, name, type; the input as the client sent it)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := callOnlyRelay(t)
			logs := callOnlyLog(t, func() { callOnlyTurns(t, c.tail, "call_only_probe") })
			if gjson.GetBytes(f.turn(1).msg, "previous_response_id").Exists() {
				t.Fatalf("turn 2 went as a delta: %s", gjson.GetBytes(f.turn(1).msg, "input.#.type").Raw)
			}
			if !strings.Contains(logs, c.why) {
				t.Fatalf("log says no %q:\n%s", c.why, logs)
			}
			if !strings.Contains(c.why, "as the client sent it") && strings.Contains(logs, "the input as the client sent it") {
				t.Fatalf("log calls an input magpie gave its placeholder the client's as sent:\n%s", logs)
			}
		})
	}
}

// The placeholder is told by its digest, with no id: a reply's reasoning
// the client gave back, even one saying no more than noReasoning, isn't
// it, and so isn't passed over.
func TestPlacedNoReasoningIsMagpiesOnly(t *testing.T) {
	none, _ := json.Marshal(noReasoningItem())
	for _, c := range []struct {
		item string
		want bool
	}{
		{string(none), true},
		{`{"type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":" "}]}`, true},
		{`{"type":"reasoning","content":[{"type":"reasoning_text","text":" "}],"summary":[],"status":null}`, true},
		{`{"id":"rs_1","type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":" "}]}`, false},
		{`{"type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":" "}],"encrypted_content":"e"}`, false},
		{`{"type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"x"}]}`, false},
		{`{"type":"reasoning","summary":[{"type":"summary_text","text":" "}],"content":[{"type":"reasoning_text","text":" "}]}`, false},
		{callOnlyCall, false},
	} {
		if got := placedNoReasoning([]byte(c.item)); got != c.want {
			t.Errorf("%s: placed %v, want %v", c.item, got, c.want)
		}
	}
}

// OpenCode on Chat Completions, the same reply of a call alone: the
// assistant message comes back with its tool_calls and no
// reasoning_content, magpie rebuilds it with the placeholder ahead of the
// call, and the turn carries on from the reply as a delta.
func TestChatCallOnlyReplayGoesAsDelta(t *testing.T) {
	f := callOnlyRelay(t)
	s := New()
	msgs := []string{`{"role":"system","content":"You are opencode."}`, `{"role":"user","content":"look it up"}`}
	for n := 1; n <= 2; n++ {
		body := `{"model":"relay/` + ocgoModel + `","stream":true,"prompt_cache_key":"ses_call_only","reasoning_effort":"high",` +
			`"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object","properties":{}}}}],` +
			`"messages":[` + strings.Join(msgs, ",") + `]}`
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("x-opencode-session-id", "ses_call_only")
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "call_1") {
			t.Fatalf("turn %d: %d %.300s", n, rec.Code, rec.Body.String())
		}
		msgs = append(msgs, `{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{}"}}]}`,
			`{"role":"tool","tool_call_id":"call_1","content":"ok"}`)
	}
	if whole := ocgoWhole(t, f, 2); whole > 0 {
		t.Fatalf("turn 2 went whole: %s", gjson.GetBytes(f.turn(1).msg, "input.#.type").Raw)
	}
	if in := gjson.GetBytes(f.turn(1).msg, "input.#.type").Raw; in != `["function_call_output"]` {
		t.Fatalf("turn 2's delta is %s; want the call's result alone", in)
	}
}

// To another magpie (remote_delta.go) the same: the turn after a reply of
// a call alone goes as its new input after the turn kept there, though
// this magpie put its placeholder ahead of the call.
func TestRemoteCallOnlyReplayGoesAsDelta(t *testing.T) {
	freshRemoteTurns(t)
	vendor, hop := &hopLog{}, &hopLog{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vendor.add(r)
		n := vendor.n()
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			fmt.Fprint(w, `{"id":"resp_v1","object":"response","model":"deepseek-v4","status":"completed","output":[`+callOnlyCall+`],"usage":{"input_tokens":3,"output_tokens":1}}`)
			return
		}
		fmt.Fprintf(w, `{"id":"resp_v%d","object":"response","model":"deepseek-v4","status":"completed","output":[{"type":"message","id":"msg_v%d","role":"assistant","content":[{"type":"output_text","text":"answer %d"}]}],"usage":{"input_tokens":3,"output_tokens":1}}`, n, n, n)
	}))
	t.Cleanup(up.Close)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"deepseek-v4"}, Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			b := hop.add(r)
			r.Body = io.NopCloser(strings.NewReader(string(b)))
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(remote.Close)
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "rk", Models: []string{"fake/deepseek-v4"},
		Chat: remote.URL + "/v1", Responses: remote.URL + "/v1", Anthropic: remote.URL}); err != nil {
		t.Fatal(err)
	}
	const ua = "codex_cli_rs/0.50.0"
	if rec := askHop(t, h, ua, storeFalseTurn("office/fake/deepseek-v4", userAsks("look it up")), nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "call_1") {
		t.Fatalf("turn 1: %d %s", rec.Code, rec.Body.String())
	}
	if rec := askHop(t, h, ua, storeFalseTurn("office/fake/deepseek-v4", userAsks("look it up"), callOnlyCall, `{"type":"function_call_output","call_id":"call_1","output":"ok"}`), nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "answer 2") {
		t.Fatalf("turn 2: %d %s", rec.Code, rec.Body.String())
	}
	if hop.n() != 2 {
		t.Fatalf("the other magpie asked %d times", hop.n())
	}
	q := hop.body(1)
	in, _ := json.Marshal(q["input"])
	if q["previous_response_id"] == nil || strings.Contains(string(in), "look it up") || strings.Contains(string(in), `"reasoning"`) || !strings.Contains(string(in), `"ok"`) {
		t.Fatalf("turn 2 to the other magpie: prev %v input %s; want call_1's result alone", q["previous_response_id"], in)
	}
	// the vendor is still sent the whole conversation, the placeholder
	// ahead of the call as DeepSeek wants it
	if v := vendor.raw(1); !strings.Contains(v, "look it up") || !strings.Contains(v, `"call_1"`) || !strings.Contains(v, `"reasoning"`) {
		t.Fatalf("vendor's turn 2: %.400s", v)
	}
}

// The new input a client names after previous_response_id is cut where
// it starts though magpie gave a step of the conversation its placeholder:
// those aren't counted, and one leading a new item goes with it.
func TestPrevCutPassesPlaceholders(t *testing.T) {
	none, _ := json.Marshal(noReasoningItem())
	p := json.RawMessage(none)
	it := func(s string) json.RawMessage {
		return json.RawMessage(`{"type":"message","role":"user","content":"` + s + `"}`)
	}
	call := json.RawMessage(callOnlyCall)
	out := json.RawMessage(`{"type":"function_call_output","call_id":"call_1","output":"ok"}`)
	for _, c := range []struct {
		name         string
		total, fresh int
		items        []json.RawMessage
		placed       bool
		cut          int
		ok           bool
	}{
		{"as magpie gave it", 3, 1, []json.RawMessage{it("a"), call, out}, false, 2, true},
		{"a placeholder ahead of the old call", 3, 1, []json.RawMessage{it("a"), p, call, out}, true, 3, true},
		{"not marked placed", 3, 1, []json.RawMessage{it("a"), p, call, out}, false, 0, false},
		{"a placeholder ahead of a new call", 3, 2, []json.RawMessage{it("a"), p, call, out}, true, 1, true},
		{"an item more of another kind", 3, 1, []json.RawMessage{it("a"), it("b"), call, out}, true, 0, false},
		{"an item fewer", 3, 1, []json.RawMessage{it("a"), out}, true, 0, false},
	} {
		cut, ok := prevCut(&prevAsk{total: c.total, fresh: c.fresh}, c.items, c.placed)
		if cut != c.cut || ok != c.ok {
			t.Errorf("%s: cut %d %v, want %d %v", c.name, cut, ok, c.cut, c.ok)
		}
	}
}

// A relay that keeps what it is sent, a DeepSeek model on it, a reply of a
// call alone: the client's next turn names it and sends the call's result,
// and that goes alone after the relay's id though magpie put its
// placeholder ahead of the call in the conversation it gave back.
func TestRelayCallOnlyPrevGoesAsDelta(t *testing.T) {
	up := newPrevUp(t, func(n int, body []byte) (int, string, string) {
		if n == 1 {
			return 200, "application/json", `{"id":"resp_up1","object":"response","status":"completed","output":[` + callOnlyCall + `],"usage":{"input_tokens":3,"output_tokens":1}}`
		}
		return 200, "application/json", keptReplyAfter(n, body)
	})
	s := prevSandbox(t, provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"deepseek-v4"}, Responses: up.srv.URL + "/v1"})
	if rec := askResponses(t, s, "", `{"model":"relay/deepseek-v4","input":"look it up"}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), "call_1") {
		t.Fatalf("turn 1: %d %s", rec.Code, rec.Body.String())
	}
	rec := askResponses(t, s, "", `{"model":"relay/deepseek-v4","previous_response_id":"resp_up1","input":[{"type":"function_call_output","call_id":"call_1","output":"ok"}]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "answer 2") {
		t.Fatalf("turn 2: %d %s", rec.Code, rec.Body.String())
	}
	q := up.last()
	in, _ := json.Marshal(q["input"])
	if up.calls() != 2 || q["previous_response_id"] != "resp_up1" || strings.Contains(string(in), "look it up") || strings.Contains(string(in), `"reasoning"`) {
		t.Fatalf("%d calls, prev %v input %s; want the call's result alone after resp_up1", up.calls(), q["previous_response_id"], in)
	}
}

// The issue's other case stays as it was: the upstream did reason, the
// client gave the reply back without it, and magpie's placeholder where
// the reasoning was is not taken for it. The log says the item is
// magpie's.
func TestResponsesLeftOutReasoningStaysStrict(t *testing.T) {
	f := ocgoRelay(t)
	s := New()
	input := []string{`{"role":"user","content":[{"type":"input_text","text":"read the files"}]}`}
	logs := callOnlyLog(t, func() {
		for n := 1; n <= 2; n++ {
			body := `{"model":"relay/` + ocgoModel + `","stream":true,"store":false,"prompt_cache_key":"ses_left_out","reasoning":{"effort":"high"},` +
				`"tools":[{"type":"function","name":"read","parameters":{"type":"object","properties":{"filePath":{"type":"string"}}}}],` +
				`"input":[` + strings.Join(input, ",") + `]}`
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("turn %d: %d %.300s", n, rec.Code, rec.Body.String())
			}
			for j := range 3 {
				input = append(input, ocgoCall(n, j))
			}
			for j := range 3 {
				input = append(input, fmt.Sprintf(`{"type":"function_call_output","call_id":"call_%d_%d","output":"x"}`, n, j))
			}
		}
	})
	if whole := ocgoWhole(t, f, 2); whole != 1 {
		t.Fatalf("turn 2 went as a delta without the reasoning the upstream gave")
	}
	const why = "(reasoning is; the reply's is reasoning, differing in content, encrypted_content; the item a placeholder magpie put in, not the client's)"
	if !strings.Contains(logs, why) {
		t.Fatalf("log says no %q:\n%s", why, logs)
	}
}
