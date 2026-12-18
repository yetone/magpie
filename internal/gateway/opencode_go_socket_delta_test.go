package gateway

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// #10640 (ati121; 7up6666 on X): OpenCode on opencode-go's
// deepseek-v4.1-flash with socket auto. Every turn went to opencode.ai
// whole over the kept socket, 330 KB growing to 963 KB over 34 turns,
// first because "the last reply's item 2 of 4 is not next in the input
// (reasoning is; …)" while OpenCode spoke Chat Completions, then because
// of "changed request fields (max_output_tokens)" once it spoke Responses.
// The reply is a reasoning item with its text in it and three calls, as in
// the report's log; OpenCode lowers max_output_tokens every turn.

const ocgoModel = "deepseek-v4.1-flash"

// ocgoReasoning is turn n's reasoning item as a DeepSeek model on a
// Responses API writes it: its text in a content part, a seal of its own.
func ocgoReasoning(n int) string {
	return fmt.Sprintf(`{"id":"rs_%d","type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":%q}],"encrypted_content":"enc%d"}`, n, ocgoThought(n), n)
}

func ocgoThought(n int) string {
	return fmt.Sprintf("The user wants the files read. Turn %d: read a%d, b%d and c%d at once.", n, n, n, n)
}

func ocgoCall(n, j int) string {
	return fmt.Sprintf(`{"id":"fc_%d_%d","type":"function_call","status":"completed","arguments":"{\"filePath\":\"/w/%c%d.go\"}","call_id":"call_%d_%d","name":"read"}`, n, j, 'a'+j, n, n, j)
}

// ocgoReply answers each turn with the reasoning streamed as
// reasoning_text deltas, then three calls, and response.created naming
// the previous_response_id the turn followed, as a relay that keeps the
// conversation does.
func ocgoReply(f *fakeSocketBackend) func(socketTurn) []string {
	return func(turn socketTurn) []string {
		f.mu.Lock()
		n := len(f.sockets)
		f.mu.Unlock()
		prev := ""
		if p := gjson.GetBytes(turn.msg, "previous_response_id").String(); p != "" {
			prev = fmt.Sprintf(`,"previous_response_id":%q`, p)
		}
		frames := []string{fmt.Sprintf(`{"type":"response.created","response":{"id":"resp_%d","object":"response","status":"in_progress"%s,"output":[]}}`, n, prev)}
		thought := ocgoThought(n)
		half := len(thought) / 2
		frames = append(frames,
			fmt.Sprintf(`{"type":"response.output_item.added","output_index":0,"item":{"id":"rs_%d","type":"reasoning","summary":[]}}`, n),
			fmt.Sprintf(`{"type":"response.reasoning_text.delta","item_id":"rs_%d","output_index":0,"content_index":0,"delta":%q}`, n, thought[:half]),
			fmt.Sprintf(`{"type":"response.reasoning_text.delta","item_id":"rs_%d","output_index":0,"content_index":0,"delta":%q}`, n, thought[half:]),
			fmt.Sprintf(`{"type":"response.output_item.done","output_index":0,"item":%s}`, ocgoReasoning(n)))
		items := []string{ocgoReasoning(n)}
		for j := range 3 {
			call := ocgoCall(n, j)
			items = append(items, call)
			i := j + 1
			frames = append(frames,
				fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"id":"fc_%d_%d","type":"function_call","status":"in_progress","arguments":"","call_id":"call_%d_%d","name":"read"}}`, i, n, j, n, j),
				fmt.Sprintf(`{"type":"response.function_call_arguments.delta","item_id":"fc_%d_%d","output_index":%d,"delta":%s}`, n, j, i, gjson.Get(call, "arguments").Raw),
				fmt.Sprintf(`{"type":"response.function_call_arguments.done","item_id":"fc_%d_%d","output_index":%d,"arguments":%s}`, n, j, i, gjson.Get(call, "arguments").Raw),
				fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":%s}`, i, call))
		}
		return append(frames, fmt.Sprintf(`{"type":"response.completed","response":{"id":"resp_%d","object":"response","status":"completed","output":[%s],"usage":{"input_tokens":700,"output_tokens":20,"total_tokens":720}}}`, n, strings.Join(items, ",")))
	}
}

// ocgoRelay is a Responses relay serving ocgoModel over its socket, so
// its reasoning goes back to it as text (replaysReasoning).
func ocgoRelay(t *testing.T) *fakeSocketBackend {
	t.Helper()
	fresh(t)
	socketOn(t)
	f := &fakeSocketBackend{keep: true, whole: true}
	f.frames = ocgoReply(f)
	up, _ := relaySocket(t, f, provider.SocketAuto)
	p := provider.Provider{ID: "relay", Name: "relay", Key: "sk-relay", Models: []string{ocgoModel}, Responses: up.URL + "/v1", Socket: provider.SocketAuto}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	return f
}

// ocgoWhole is how many of the turns after the first went upstream
// whole.
func ocgoWhole(t *testing.T, f *fakeSocketBackend, turns int) int {
	t.Helper()
	posts, sockets := f.counts()
	if posts != 0 || sockets != turns {
		t.Fatalf("%d posts, %d socket turns; want %d on the socket", posts, sockets, turns)
	}
	whole := 0
	for i := 1; i < turns; i++ {
		m := f.turn(i).msg
		if !gjson.GetBytes(m, "previous_response_id").Exists() {
			whole++
			t.Logf("turn %d went whole: %d bytes, %d items", i+1, len(m), len(gjson.GetBytes(m, "input").Array()))
		}
	}
	return whole
}

// OpenCode on @ai-sdk/openai-compatible: Chat Completions, each turn its
// history with the assistant's reasoning_content and tool_calls, then
// each call's result.
func TestOpenCodeGoChatTurnsGoAsDeltas(t *testing.T) {
	f := ocgoRelay(t)
	ocgoChatTurns(t, f)
}

// ocgoChatTurns sends five of OpenCode's Chat Completions turns and
// wants each after the first upstream as a delta.
func ocgoChatTurns(t *testing.T, f *fakeSocketBackend) {
	t.Helper()
	s := New()
	msgs := []string{`{"role":"system","content":"You are opencode."}`, `{"role":"user","content":"read the files"}`}
	const turns = 5
	for n := 1; n <= turns; n++ {
		body := `{"model":"relay/` + ocgoModel + `","stream":true,"stream_options":{"include_usage":true},"prompt_cache_key":"ses_ocgo","reasoning_effort":"high",` +
			`"tools":[{"type":"function","function":{"name":"read","parameters":{"type":"object","properties":{"filePath":{"type":"string"}}}}}],` +
			`"messages":[` + strings.Join(msgs, ",") + `]}`
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("x-opencode-session-id", "ses_ocgo")
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "call_") {
			t.Fatalf("turn %d: %d %s", n, rec.Code, rec.Body.String())
		}
		var calls []string
		for j := range 3 {
			calls = append(calls, fmt.Sprintf(`{"id":"call_%d_%d","type":"function","function":{"name":"read","arguments":"{\"filePath\":\"/w/%c%d.go\"}"}}`, n, j, 'a'+j, n))
		}
		thought := jsonString(ocgoThought(n))
		msgs = append(msgs, `{"role":"assistant","content":"","reasoning_content":`+thought+`,"tool_calls":[`+strings.Join(calls, ",")+`]}`)
		for j := range 3 {
			msgs = append(msgs, fmt.Sprintf(`{"role":"tool","tool_call_id":"call_%d_%d","content":"package x // %d %d"}`, n, j, n, j))
		}
	}
	if whole := ocgoWhole(t, f, turns); whole > 0 {
		t.Errorf("%d of %d continued turns went upstream whole; want each the new input after previous_response_id", whole, turns-1)
	}
	next := gjson.ParseBytes(f.turn(1).msg)
	if in := next.Get("input").Array(); len(in) != 3 || in[0].Get("type").String() != "function_call_output" {
		t.Errorf("the second turn is not the calls' results alone: %s", next.Get("input").Raw)
	}
}

// #9501 (dongkid), #10640: OpenCode's gateway takes previous_response_id
// but never names it in response.created. Held to that echo, its first
// delta was thrown away and the conversation went whole; at OpenCode a
// missing echo hands the reply on, while another relay is still held to
// it (TestRelayDeltaNotAnsweredAsOneGoesWhole).
func TestOpenCodeDeltaHandedOnWithoutItsEcho(t *testing.T) {
	f := ocgoRelay(t)
	reply := f.frames
	f.frames = func(turn socketTurn) []string {
		frames := reply(turn)
		created := gjson.Parse(frames[0])
		if !created.Get("response.previous_response_id").Exists() {
			return frames
		}
		frames[0] = fmt.Sprintf(`{"type":"response.created","response":{"id":%q,"object":"response","status":"in_progress","output":[]}}`, created.Get("response.id").String())
		return frames
	}
	was := codexEcholess
	t.Cleanup(func() { codexEcholess = was })
	codexEcholess = func(host string) bool { return strings.HasPrefix(host, "127.0.0.1:") }
	ocgoChatTurns(t, f)
}

func TestCodexEcholessIsOpenCodeOnly(t *testing.T) {
	for host, want := range map[string]bool{
		"opencode.ai":         true,
		"OpenCode.ai":         true,
		"zen.opencode.ai":     true,
		"opencode.ai:443":     true,
		"api.openai.com":      false,
		"opencode.ai.example": false,
		"notopencode.ai":      false,
		"relay.example":       false,
	} {
		if got := codexEcholess(host); got != want {
			t.Errorf("codexEcholess(%q) = %v, want %v", host, got, want)
		}
	}
}

// OpenCode on @ai-sdk/openai: Responses, each turn its history with the
// reasoning magpie handed it (one summary, nothing sealed) and the calls,
// and max_output_tokens lowered as the prompt grows.
func TestOpenCodeGoResponsesTurnsGoAsDeltas(t *testing.T) {
	f := ocgoRelay(t)
	s := New()
	input := []string{`{"role":"user","content":[{"type":"input_text","text":"read the files"}]}`}
	const turns = 5
	for n := 1; n <= turns; n++ {
		body := `{"model":"relay/` + ocgoModel + `","stream":true,"store":false,"prompt_cache_key":"ses_ocgo","instructions":"You are opencode.",` +
			`"include":["reasoning.encrypted_content"],"reasoning":{"effort":"high","summary":"auto"},` +
			fmt.Sprintf(`"max_output_tokens":%d,`, 32000-n*731) +
			`"tools":[{"type":"function","name":"read","parameters":{"type":"object","properties":{"filePath":{"type":"string"}}},"strict":false}],` +
			`"input":[` + strings.Join(input, ",") + `]}`
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
		req.Header.Set("x-opencode-session-id", "ses_ocgo")
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "event: response.completed\n") {
			t.Fatalf("turn %d: %d %s", n, rec.Code, rec.Body.String())
		}
		// what the client was handed, as @ai-sdk/openai sends it back:
		// each output item done, the reasoning with a null seal of its
		// own when it was given none
		for _, line := range strings.Split(rec.Body.String(), "\n") {
			data, ok := strings.CutPrefix(line, "data: ")
			if !ok || gjson.Get(data, "type").String() != "response.output_item.done" {
				continue
			}
			it := gjson.Get(data, "item")
			switch it.Get("type").String() {
			case "reasoning":
				if it.Get("content").Exists() || it.Get("encrypted_content").String() != "" {
					t.Fatalf("turn %d: reasoning handed on as the upstream wrote it: %s", n, it.Raw)
				}
				input = append(input, fmt.Sprintf(`{"type":"reasoning","id":%q,"encrypted_content":null,"summary":%s}`, it.Get("id").String(), it.Get("summary").Raw))
			case "function_call":
				input = append(input, fmt.Sprintf(`{"type":"function_call","call_id":%q,"name":%q,"arguments":%s,"id":%q}`,
					it.Get("call_id").String(), it.Get("name").String(), it.Get("arguments").Raw, it.Get("id").String()))
			}
		}
		for j := range 3 {
			input = append(input, fmt.Sprintf(`{"type":"function_call_output","call_id":"call_%d_%d","output":"package x // %d %d"}`, n, j, n, j))
		}
	}
	if whole := ocgoWhole(t, f, turns); whole > 0 {
		t.Errorf("%d of %d continued turns went upstream whole; want each the new input after previous_response_id", whole, turns-1)
	}
	for i := 1; i < turns; i++ {
		m := gjson.ParseBytes(f.turn(i).msg)
		if got, want := m.Get("max_output_tokens").Int(), int64(32000-(i+1)*731); got != want {
			t.Errorf("turn %d went with max_output_tokens %d, want the turn's own %d", i+1, got, want)
		}
	}
}

// A reasoning item with its text in it is taken back in each shape magpie
// carries that text in, and in no other: another text, another seal, or
// an item that holds no text can't be told the same.
func TestCodexSaidTakesTheSameTextOnly(t *testing.T) {
	up := `{"id":"rs_1","type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"Read a."},{"type":"reasoning_text","text":" Then b."}],"encrypted_content":"enc1"}`
	said := codexSaidOf([]byte(up))
	for _, c := range []struct {
		name, item string
		want       bool
	}{
		{"as the upstream wrote it", up, true},
		{"rebuilt from a Chat client's reasoning_content", `{"type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"Read a. Then b."}]}`, true},
		{"as magpie handed it to a Responses client", `{"id":"rs_1","type":"reasoning","encrypted_content":null,"summary":[{"type":"summary_text","text":"Read a. Then b."}]}`, true},
		{"that, its text copied back (withReasoningText)", `{"id":"rs_1","type":"reasoning","summary":[{"type":"summary_text","text":"Read a. Then b."}],"content":[{"type":"reasoning_text","text":"Read a. Then b."}]}`, true},
		{"another text", `{"type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"Read c."}]}`, false},
		{"another seal", `{"type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"Read a. Then b."}],"encrypted_content":"enc2"}`, false},
		{"its own seal", `{"type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"Read a. Then b."}],"encrypted_content":"enc1"}`, true},
		{"no text", `{"type":"reasoning","summary":[]}`, false},
		{"a message with the text", `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Read a. Then b."}]}`, false},
	} {
		if got := codexSaysAgain(said, []byte(c.item)); got != c.want {
			t.Errorf("%s: taken %v, want %v", c.name, got, c.want)
		}
	}
	// a summary in parts reaches a Chat client a blank line apart
	parts := codexSaidOf([]byte(`{"type":"reasoning","summary":[{"type":"summary_text","text":"**Plan**"},{"type":"summary_text","text":"Read a."}],"encrypted_content":"e"}`))
	for _, text := range []string{"**Plan**\n\nRead a.", "**Plan**Read a."} {
		in := jsonString(text)
		if !codexSaysAgain(parts, []byte(`{"type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":`+in+`}]}`)) {
			t.Errorf("a summary in parts not taken back as %q", text)
		}
	}
	// only sealed: nothing to tell it by
	sealed := codexSaidOf([]byte(`{"type":"reasoning","summary":[],"encrypted_content":"enc1"}`))
	if codexSaysAgain(sealed, []byte(`{"type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"anything"}]}`)) {
		t.Error("reasoning that was only sealed was taken back as some text")
	}
}

// The same on a route to another magpie (remote_delta.go): that magpie
// hands its reasoning on as one summary, and this one copies the summary
// back into a reasoning_text part for a model that wants it back.
func TestRemoteTurnTakesReasoningBackAsText(t *testing.T) {
	made := `{"id":"rs_1","type":"reasoning","status":"completed","summary":[{"type":"summary_text","text":"Read a."}]}`
	call := `{"id":"fc_1","type":"function_call","status":"completed","arguments":"{}","call_id":"call_1","name":"read"}`
	want := []itemMark{markOf([]byte(made)), markOf([]byte(call))}
	back := `{"id":"rs_1","type":"reasoning","summary":[{"type":"summary_text","text":"Read a."}],"content":[{"type":"reasoning_text","text":"Read a."}]}`
	if !marksMatch(want, []json.RawMessage{json.RawMessage(back), json.RawMessage(call)}) {
		t.Error("the reasoning sent back with its text copied in didn't carry on from the turn")
	}
	other := strings.ReplaceAll(back, "Read a.", "Read b.")
	if marksMatch(want, []json.RawMessage{json.RawMessage(other), json.RawMessage(call)}) {
		t.Error("other reasoning carried on from the turn")
	}
}
