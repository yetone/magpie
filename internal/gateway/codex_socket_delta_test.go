package gateway

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// relayToolReply answers each turn as a Responses provider does a tool
// turn: a reasoning item (reasoningOf, its JSON with %d for the turn), what
// the model says on the way (said, a message's text, "" for none), then a
// function call, and response.created naming the previous_response_id it
// followed.
func relayToolReply(f *fakeSocketBackend, reasoningOf, said string) func(socketTurn) []string {
	return relayReplyAs(f, reasoningOf, said, relayTurns{})
}

// relayReplyAs is relayToolReply's answer as how says: the message with
// its own phase, and a call to exec with its arguments as such a provider
// writes them (spaced, & as it is, the rest of the text \u-escaped), not
// as json.Marshal would.
func relayReplyAs(f *fakeSocketBackend, reasoningOf, said string, how relayTurns) func(socketTurn) []string {
	return func(turn socketTurn) []string {
		f.mu.Lock()
		n := len(f.sockets)
		f.mu.Unlock()
		created := fmt.Sprintf(`{"type":"response.created","response":{"id":"resp_%d","object":"response","status":"in_progress","output":[]}}`, n)
		if prev := gjson.GetBytes(turn.msg, "previous_response_id").String(); prev != "" {
			created = fmt.Sprintf(`{"type":"response.created","response":{"id":"resp_%d","object":"response","status":"in_progress","previous_response_id":%q,"output":[]}}`, n, prev)
		}
		reasoning := strings.ReplaceAll(reasoningOf, "%d", fmt.Sprint(n))
		call := fmt.Sprintf(`{"id":"fc_%d","type":"function_call","status":"completed","arguments":"{\"path\":\"shot%d.png\"}","call_id":"call_%d","name":"view_image"}`, n, n, n)
		if how.custom {
			call = fmt.Sprintf(`{"id":"fc_%d","type":"function_call","status":"completed","arguments":"{\"input\": \"pwd && echo \\u4f60\\u597d <%d>\"}","call_id":"call_%d","name":"exec"}`, n, n, n)
		}
		items := []string{reasoning}
		if said != "" {
			phase := ""
			if how.phase != "" {
				phase = fmt.Sprintf(`,"phase":%q`, how.phase)
			}
			items = append(items, fmt.Sprintf(`{"id":"msg_%d","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","annotations":[],"logprobs":[],"text":%q}]%s}`, n, said, phase))
		}
		items = append(items, call)
		frames := []string{created}
		for i, it := range items {
			item := gjson.Get(it, "type").String()
			if how == (relayTurns{}) || item == "reasoning" {
				frames = append(frames,
					fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"id":%q,"type":%q}}`, i, gjson.Get(it, "id").String(), item),
					fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":%s}`, i, it))
				continue
			}
			// as a translated turn reads it: the item added in progress,
			// its text or arguments in deltas, then done
			id := gjson.Get(it, "id").String()
			switch item {
			case "message":
				phase := ""
				if how.phase != "" {
					phase = fmt.Sprintf(`,"phase":%q`, how.phase)
				}
				text := gjson.Get(it, "content.0.text").Raw
				frames = append(frames,
					fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"id":%q,"type":"message","status":"in_progress","role":"assistant","content":[]%s}}`, i, id, phase),
					fmt.Sprintf(`{"type":"response.content_part.added","item_id":%q,"output_index":%d,"content_index":0,"part":{"type":"output_text","annotations":[],"logprobs":[],"text":""}}`, id, i),
					fmt.Sprintf(`{"type":"response.output_text.delta","item_id":%q,"output_index":%d,"content_index":0,"delta":%s,"logprobs":[]}`, id, i, text),
					fmt.Sprintf(`{"type":"response.output_text.done","item_id":%q,"output_index":%d,"content_index":0,"text":%s,"logprobs":[]}`, id, i, text),
					fmt.Sprintf(`{"type":"response.content_part.done","item_id":%q,"output_index":%d,"content_index":0,"part":{"type":"output_text","annotations":[],"logprobs":[],"text":%s}}`, id, i, text))
			case "function_call":
				args := gjson.Get(it, "arguments").Raw
				frames = append(frames,
					fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"id":%q,"type":"function_call","status":"in_progress","arguments":"","call_id":%q,"name":%q}}`, i, id, gjson.Get(it, "call_id").String(), gjson.Get(it, "name").String()),
					fmt.Sprintf(`{"type":"response.function_call_arguments.delta","item_id":%q,"output_index":%d,"delta":%s}`, id, i, args),
					fmt.Sprintf(`{"type":"response.function_call_arguments.done","item_id":%q,"output_index":%d,"arguments":%s}`, id, i, args))
			}
			frames = append(frames, fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":%s}`, i, it))
		}
		return append(frames, fmt.Sprintf(`{"type":"response.completed","response":{"id":"resp_%d","object":"response","status":"completed","output":[%s],"usage":{"input_tokens":700,"output_tokens":20,"total_tokens":720}}}`, n, strings.Join(items, ",")))
	}
}

// Max on Discord (0.1.6459, Codex, a Responses provider with socket=on):
// Codex continues each turn on its socket to magpie, and magpie sent the
// provider the whole conversation every turn, 14 MB of images included,
// never the new input after previous_response_id. A model other than
// OpenAI's writes its messages with no phase and may write its reasoning
// as text; magpie hands Codex each message with a phase (phase.go) and
// such reasoning as a summary (reasoning_content.go), Codex sends them
// back so, and the turn didn't start with the reply as the provider wrote
// it.
func TestRelayCodexSocketTurnsGoAsDeltas(t *testing.T) {
	sealed := `{"id":"rs_%d","type":"reasoning","summary":[{"type":"summary_text","text":"look again"}],"encrypted_content":"enc%d"}`
	text := `{"id":"rs_%d","type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"look again"}],"encrypted_content":"enc%d"}`
	for _, c := range []struct{ name, reasoning, said string }{
		{"calls alone", sealed, ""},
		{"a message with no phase", sealed, "Let me look at the screenshot."},
		{"reasoning as text", text, ""},
		{"both", text, "Looking again."},
	} {
		t.Run(c.name, func(t *testing.T) { relayDeltaTurns(t, c.reasoning, c.said, relayTurns{}) })
	}
	// #10297 (Codex CLI 0.178.0-alpha.5, a third-party Responses API that
	// had turned Codex's custom tools away, so each turn is translated):
	// the model writes its message with a phase of its own, which the
	// rebuilt turn leaves out, and calls exec, Codex's custom tool, as a
	// function whose arguments it spaces and escapes its own way, which
	// comes back from Codex as a custom_tool_call and is rebuilt as
	// {"input":…} by json.Marshal. Each sent the turn after whole.
	for _, phase := range []string{"commentary", "final_answer"} {
		t.Run("translated, a message with phase "+phase+" and a custom tool's call", func(t *testing.T) {
			relayDeltaTurns(t, sealed, "Running pwd.", relayTurns{phase: phase, custom: true})
		})
	}
	t.Run("translated, a custom tool's call alone", func(t *testing.T) {
		relayDeltaTurns(t, sealed, "", relayTurns{custom: true})
	})
}

// relayTurns is how relayDeltaTurns' provider answers: phase on its
// message, and a call to Codex's custom tool exec, the relay marked as
// having turned custom tools away (so each turn is translated), in place
// of view_image.
type relayTurns struct {
	phase  string
	custom bool
}

func relayDeltaTurns(t *testing.T, reasoning, said string, how relayTurns) {
	fresh(t)
	socketOn(t)
	f := &fakeSocketBackend{keep: true, whole: true}
	f.frames = relayToolReply(f, reasoning, said)
	if how.phase != "" || how.custom {
		f.frames = relayReplyAs(f, reasoning, said, how)
	}
	relaySocket(t, f, provider.SocketOn)
	s, ts := sockServer(t)
	tools := `[{"type":"function","name":"view_image","parameters":{"type":"object","properties":{"path":{"type":"string"}}}}]`
	if how.custom {
		s.markUnfit("relay", customToolRefused("m1"), provider.Responses)
		tools = `[{"type":"custom","name":"exec","description":"Run JavaScript.","format":{"type":"grammar","syntax":"lark","definition":"start: /[\\s\\S]+/"}}]`
	}
	h := http.Header{"User-Agent": {"codex_cli_rs/0.170.0"}, "Originator": {"codex_cli_rs"},
		"Openai-Beta": {"responses_websockets=2026-02-06"}, "Session_id": {"thr-1"}}
	c, _, err := dialSock(t, ts, "/v1/responses", h)
	if err != nil {
		t.Fatal(err)
	}
	img := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\x89PNG pixels ", 20000)))
	frame := func(prev string, items ...string) string {
		f := `{"type":"response.create","model":"relay/m1","instructions":"be brief","input":[` + strings.Join(items, ",") + `],` +
			`"tools":` + tools + `,` +
			`"tool_choice":"auto","parallel_tool_calls":true,"reasoning":{"effort":"high","summary":"auto"},"store":false,"stream":true,` +
			`"include":["reasoning.encrypted_content"],"prompt_cache_key":"thr-1","text":{"verbosity":"low"},"client_metadata":{"turn_id":"t1"}`
		if prev != "" {
			f += `,"previous_response_id":"` + prev + `"`
		}
		return f + "}"
	}
	first := `{"type":"message","role":"user","content":[{"type":"input_text","text":"what is on screen"},{"type":"input_image","image_url":"` + img + `"}]}`
	got := c.turn(frame("", first))
	if last(got).Get("type").String() != "response.completed" {
		t.Fatalf("turn 1: %v", got)
	}
	const turns = 8
	for i := 2; i <= turns; i++ {
		prev := last(got).Get("response.id").String()
		callID := fmt.Sprintf("call_%d", i-1)
		out := `{"type":"function_call_output","call_id":"` + callID + `","output":[{"type":"input_text","text":"image ` + callID + `"},{"type":"input_image","image_url":"` + img + `"}]}`
		if how.custom {
			out = `{"type":"custom_tool_call_output","call_id":"` + callID + `","output":"/Users/me/project\n"}`
		}
		got = c.turn(frame(prev, out))
		if last(got).Get("type").String() != "response.completed" {
			t.Fatalf("turn %d: %v", i, got)
		}
	}
	posts, sockets := f.counts()
	if posts != 0 || sockets != turns {
		t.Fatalf("%d posts, %d socket turns; want %d on the socket", posts, sockets, turns)
	}
	var whole int
	for i := 1; i < turns; i++ {
		m := f.turn(i).msg
		if !gjson.GetBytes(m, "previous_response_id").Exists() {
			whole++
			t.Logf("turn %d went whole: %d bytes, %d items", i+1, len(m), len(gjson.GetBytes(m, "input").Array()))
		}
	}
	if whole > 0 {
		t.Errorf("%d of %d continued turns went upstream whole; want each the new input after previous_response_id", whole, turns-1)
	}
}

// A turn that can't go as a delta says why, in words that name request
// fields and item kinds and never what they hold.
func TestCodexKeptDeltaSaysWhy(t *testing.T) {
	first, ok := codexShape([]byte(`{"model":"gpt-5.5","tools":[],"input":[` + userPing + `]}`))
	if !ok {
		t.Fatal("first turn is not a shape")
	}
	pongSum, _ := codexSocketItem([]byte(asstPong))
	k := &codexKept{replyID: "resp-1", fields: first.fields, input: first.sums, output: []itemSum{pongSum}, relayed: []itemSum{{}},
		shapes: []codexItemShape{codexShapeOf([]byte(asstPong))}}
	for _, c := range []struct{ body, want string }{
		{`{"model":"gpt-5.5","tools":[],"input":[` + userPing + `,` + asstPong + `,` + userAgain + `]}`, ""},
		{`{"model":"gpt-5.6","tools":[],"input":[` + userPing + `,` + asstPong + `,` + userAgain + `]}`, "changed request fields (model)"},
		{`{"model":"gpt-5.5","input":[` + userPing + `,` + asstPong + `,` + userAgain + `]}`, "changed request fields (tools)"},
		{`{"model":"gpt-5.5","tools":[],"input":[` + userAgain + `,` + asstPong + `,` + userAgain + `]}`, "history mismatch at input item 1 of 1 (user message)"},
		{`{"model":"gpt-5.5","tools":[],"input":[` + userPing + `,` + userAgain + `]}`, "previous output mismatch: the last reply's item 1 of 1 is not next in the input (user message is; the reply's is assistant message, differing in content, role; the input as the client sent it)"},
		{`{"model":"gpt-5.5","tools":[],"input":[` + userPing + `]}`, "previous output mismatch: the last reply's item 1 of 1 is not next in the input (nothing is)"},
	} {
		s, ok := codexShape([]byte(c.body))
		if !ok {
			t.Fatalf("not a shape: %s", c.body)
		}
		_, why := k.delta([]byte(c.body), s, false, false)
		if why != c.want {
			t.Errorf("%s: why %q, want %q", c.body, why, c.want)
		}
		for _, secret := range []string{"ping", "again", "pong"} {
			if strings.Contains(why, secret) {
				t.Errorf("why says what the input holds: %q", why)
			}
		}
	}
}

// #10297: a mismatch names the reply's item's kind, the input item's, the
// members they differ in and whether magpie rebuilt the input, so a real
// relay's case can be read from the log; never a value of either.
func TestCodexKeptMismatchNamesTheMember(t *testing.T) {
	first, ok := codexShape([]byte(`{"model":"m1","tools":[],"input":[` + userPing + `]}`))
	if !ok {
		t.Fatal("first turn is not a shape")
	}
	call := `{"id":"fc_1","type":"function_call","status":"completed","arguments":"{\"input\": \"cat secret.txt\"}","call_id":"call_1","name":"exec"}`
	sum, _ := codexSocketItem([]byte(call))
	relayed, _ := codexRelayedItem([]byte(call))
	k := &codexKept{replyID: "resp-1", fields: first.fields, input: first.sums, output: []itemSum{sum}, relayed: []itemSum{relayed},
		shapes: []codexItemShape{codexShapeOf([]byte(call))}}
	other := `{"type":"function_call","call_id":"call_1","name":"exec","arguments":"{\"input\":\"cat other.txt\"}"}`
	body := `{"model":"m1","tools":[],"input":[` + userPing + `,` + other + `]}`
	s, ok := codexShape([]byte(body))
	if !ok {
		t.Fatal("not a shape")
	}
	_, why := k.delta([]byte(body), s, false, true)
	want := "previous output mismatch: the last reply's item 1 of 1 is not next in the input (function_call is; the reply's is function_call, differing in arguments; the input rebuilt by magpie)"
	if why != want {
		t.Errorf("why %q, want %q", why, want)
	}
	for _, secret := range []string{"secret", "other.txt", "cat"} {
		if strings.Contains(why, secret) {
			t.Errorf("why says what an item holds: %q", why)
		}
	}
}

// #10297, rodrigueez (Codex CLI 0.178.0-alpha.5, a third-party Responses
// API, socket on): the upstream's message and custom_tool_call carry
// metadata {"turn_id":…} beside internal_chat_message_metadata_passthrough.
// Codex keeps neither, so after its socket to magpie is made again it
// sends its history back without them, and the turn after went upstream
// whole (60,905 bytes; 22,803 as a delta once only the turn_id was put
// back). The items, as the reporter compared them, differed in those two
// members alone.
const (
	turnID10297     = "019b2c4e-7f1a-7c3d-9e2b-5a6f8d1c4b3e"
	turnMsg10297    = `{"id":"msg_1","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","annotations":[],"logprobs":[],"text":"I'll check the working folder."}],"phase":"commentary","metadata":{"turn_id":"` + turnID10297 + `"},"internal_chat_message_metadata_passthrough":{"turn_id":"` + turnID10297 + `"}}`
	turnCall10297   = `{"id":"ctc_1","type":"custom_tool_call","status":"completed","call_id":"call_1","name":"exec","input":"pwd","metadata":{"turn_id":"` + turnID10297 + `"},"internal_chat_message_metadata_passthrough":{"turn_id":"` + turnID10297 + `"}}`
	replayMsg10297  = `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"I'll check the working folder."}],"phase":"commentary"}`
	replayCall10297 = `{"type":"custom_tool_call","call_id":"call_1","name":"exec","input":"pwd"}`
	userPwd10297    = `{"type":"message","role":"user","content":[{"type":"input_text","text":"say what you'll do, then run pwd"}]}`
	callOut10297    = `{"type":"custom_tool_call_output","call_id":"call_1","output":"/Users/me/project\n"}`
)

// Codex makes its socket to magpie again and replays the conversation
// whole, its items without the upstream's metadata: the turn still goes
// upstream as a delta on the conversation's kept socket.
func TestRelayCodexReplayWithoutTurnIDGoesAsDelta(t *testing.T) {
	fresh(t)
	socketOn(t)
	f := &fakeSocketBackend{keep: true, whole: true}
	f.frames = func(turn socketTurn) []string {
		f.mu.Lock()
		n := len(f.sockets)
		f.mu.Unlock()
		items := []string{turnMsg10297, turnCall10297}
		if n > 1 {
			items = []string{strings.NewReplacer(`"msg_1"`, `"msg_2"`, `"phase":"commentary"`, `"phase":"final_answer"`, "I'll check the working folder.", "It is /Users/me/project.").Replace(turnMsg10297)}
		}
		frames := []string{fmt.Sprintf(`{"type":"response.created","response":{"id":"resp_%d","object":"response","status":"in_progress","output":[]}}`, n)}
		for i, it := range items {
			frames = append(frames,
				fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"id":%q,"type":%q}}`, i, gjson.Get(it, "id").String(), gjson.Get(it, "type").String()),
				fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":%s}`, i, it))
		}
		return append(frames, fmt.Sprintf(`{"type":"response.completed","response":{"id":"resp_%d","object":"response","status":"completed","output":[%s],"usage":{"input_tokens":700,"output_tokens":20,"total_tokens":720}}}`, n, strings.Join(items, ",")))
	}
	relaySocket(t, f, provider.SocketOn)
	_, ts := sockServer(t)
	h := http.Header{"User-Agent": {"codex_cli_rs/0.178.0-alpha.5"}, "Originator": {"codex_cli_rs"},
		"Openai-Beta": {"responses_websockets=2026-02-06"}, "Session_id": {"thr-1"}}
	frame := func(items ...string) string {
		return `{"type":"response.create","model":"relay/m1","instructions":"be brief","input":[` + strings.Join(items, ",") + `],` +
			`"tools":[{"type":"custom","name":"exec","description":"Run a command.","format":{"type":"grammar","syntax":"lark","definition":"start: /[\\s\\S]+/"}}],` +
			`"tool_choice":"auto","parallel_tool_calls":true,"reasoning":{"effort":"high","summary":"auto"},"store":false,"stream":true,` +
			`"include":["reasoning.encrypted_content"],"prompt_cache_key":"thr-1","text":{"verbosity":"low"}}`
	}
	c, _, err := dialSock(t, ts, "/v1/responses", h)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.turn(frame(userPwd10297)); last(got).Get("type").String() != "response.completed" {
		t.Fatalf("turn 1: %v", got)
	}
	c.c.Close(websocket.StatusNormalClosure, "")
	again, _, err := dialSock(t, ts, "/v1/responses", h)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.turn(frame(userPwd10297, replayMsg10297, replayCall10297, callOut10297)); last(got).Get("type").String() != "response.completed" {
		t.Fatalf("turn 2: %v", got)
	}
	if posts, sockets := f.counts(); posts != 0 || sockets != 2 {
		t.Fatalf("%d posts, %d socket turns; want 2 on the socket", posts, sockets)
	}
	m := f.turn(1)
	if prev := gjson.GetBytes(m.msg, "previous_response_id").String(); prev != "resp_1" {
		t.Fatalf("the replayed turn went whole (%d bytes, %d items); want the new input after resp_1", len(m.msg), len(gjson.GetBytes(m.msg, "input").Array()))
	}
	if in := gjson.GetBytes(m.msg, "input").Array(); len(in) != 1 || in[0].Get("type").String() != "custom_tool_call_output" {
		t.Errorf("delta input %s; want the call's output alone", gjson.GetBytes(m.msg, "input").Raw)
	}
	if m.socket != 1 {
		t.Errorf("the replayed turn went on socket %d; want the kept one", m.socket)
	}
}

// Only metadata that is a turn_id alone, missing from the replay, is let
// go: a turn_id that differs, metadata the replay has of its own, or
// other metadata on the reply's item is compared strictly.
func TestCodexKeptReplayWithoutTurnID(t *testing.T) {
	first, ok := codexShape([]byte(`{"model":"m1","tools":[],"input":[` + userPwd10297 + `]}`))
	if !ok {
		t.Fatal("first turn is not a shape")
	}
	kept := func(items ...string) *codexKept {
		k := &codexKept{replyID: "resp-1", fields: first.fields, input: first.sums}
		for _, it := range items {
			sum, _ := codexSocketItem([]byte(it))
			relayed, _ := codexRelayedItem([]byte(it))
			k.output = append(k.output, sum)
			k.sealed = append(k.sealed, false)
			k.relayed = append(k.relayed, relayed)
			k.shapes = append(k.shapes, codexShapeOf([]byte(it)))
			k.turnless = append(k.turnless, codexTurnlessItem([]byte(it)))
		}
		return k
	}
	other := strings.ReplaceAll(turnMsg10297, `"metadata":{"turn_id"`, `"metadata":{"user":"u1","turn_id"`)
	for _, c := range []struct {
		name   string
		reply  []string
		replay []string
		want   string
	}{
		{"replay without metadata", []string{turnMsg10297, turnCall10297}, []string{replayMsg10297, replayCall10297}, ""},
		{"replay with metadata null", []string{turnCall10297}, []string{strings.Replace(replayCall10297, `}`, `,"metadata":null}`, 1)}, ""},
		{"replay as the upstream wrote it", []string{turnMsg10297, turnCall10297}, []string{turnMsg10297, turnCall10297}, ""},
		{"replay with another turn_id", []string{turnCall10297}, []string{strings.Replace(replayCall10297, `}`, `,"metadata":{"turn_id":"019b0000-0000-7000-8000-000000000000"}}`, 1)},
			"previous output mismatch: the last reply's item 1 of 1 is not next in the input (custom_tool_call is; the reply's is custom_tool_call, differing in metadata; the input as the client sent it)"},
		{"replay with metadata of its own", []string{turnCall10297}, []string{strings.Replace(replayCall10297, `}`, `,"metadata":{}}`, 1)},
			"previous output mismatch: the last reply's item 1 of 1 is not next in the input (custom_tool_call is; the reply's is custom_tool_call, differing in metadata; the input as the client sent it)"},
		{"reply's metadata more than a turn_id", []string{other}, []string{replayMsg10297},
			"previous output mismatch: the last reply's item 1 of 1 is not next in the input (assistant message is; the reply's is assistant message, differing in metadata; the input as the client sent it)"},
		{"replay that says otherwise", []string{turnCall10297}, []string{strings.Replace(replayCall10297, `"pwd"`, `"ls"`, 1)},
			"previous output mismatch: the last reply's item 1 of 1 is not next in the input (custom_tool_call is; the reply's is custom_tool_call, differing in input, metadata; the input as the client sent it)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			body := `{"model":"m1","tools":[],"input":[` + userPwd10297 + `,` + strings.Join(c.replay, ",") + `,` + callOut10297 + `]}`
			s, ok := codexShape([]byte(body))
			if !ok {
				t.Fatal("not a shape")
			}
			out, why := kept(c.reply...).delta([]byte(body), s, false, false)
			if why != c.want {
				t.Fatalf("why %q, want %q", why, c.want)
			}
			if why == "" && gjson.GetBytes(out, "input.#").Int() != 1 {
				t.Errorf("delta input %s; want the call's output alone", gjson.GetBytes(out, "input").Raw)
			}
			if strings.Contains(why, turnID10297) || strings.Contains(why, "pwd") {
				t.Errorf("why says what an item holds: %q", why)
			}
		})
	}
}
