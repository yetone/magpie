package gateway

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// relayToolReply answers each turn as a Responses provider does a tool
// turn: a reasoning item (reasoningOf, its JSON with %d for the turn), what
// the model says on the way (said, a message's text, "" for none), then a
// function call, and response.created naming the previous_response_id it
// followed.
func relayToolReply(f *fakeSocketBackend, reasoningOf, said string) func(socketTurn) []string {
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
		items := []string{reasoning}
		if said != "" {
			items = append(items, fmt.Sprintf(`{"id":"msg_%d","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":%q}]}`, n, said))
		}
		items = append(items, call)
		frames := []string{created}
		for i, it := range items {
			frames = append(frames,
				fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"id":%q,"type":%q}}`, i, gjson.Get(it, "id").String(), gjson.Get(it, "type").String()),
				fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":%s}`, i, it))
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
		t.Run(c.name, func(t *testing.T) { relayDeltaTurns(t, c.reasoning, c.said) })
	}
}

func relayDeltaTurns(t *testing.T, reasoning, said string) {
	fresh(t)
	socketOn(t)
	f := &fakeSocketBackend{keep: true, whole: true}
	f.frames = relayToolReply(f, reasoning, said)
	relaySocket(t, f, provider.SocketOn)
	_, ts := sockServer(t)
	h := http.Header{"User-Agent": {"codex_cli_rs/0.170.0"}, "Originator": {"codex_cli_rs"},
		"Openai-Beta": {"responses_websockets=2026-02-06"}, "Session_id": {"thr-1"}}
	c, _, err := dialSock(t, ts, "/v1/responses", h)
	if err != nil {
		t.Fatal(err)
	}
	img := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\x89PNG pixels ", 20000)))
	frame := func(prev string, items ...string) string {
		f := `{"type":"response.create","model":"relay/m1","instructions":"be brief","input":[` + strings.Join(items, ",") + `],` +
			`"tools":[{"type":"function","name":"view_image","parameters":{"type":"object","properties":{"path":{"type":"string"}}}}],` +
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
	k := &codexKept{replyID: "resp-1", fields: first.fields, input: first.sums, output: []itemSum{pongSum}, relayed: []itemSum{{}}}
	for _, c := range []struct{ body, want string }{
		{`{"model":"gpt-5.5","tools":[],"input":[` + userPing + `,` + asstPong + `,` + userAgain + `]}`, ""},
		{`{"model":"gpt-5.6","tools":[],"input":[` + userPing + `,` + asstPong + `,` + userAgain + `]}`, "changed request fields (model)"},
		{`{"model":"gpt-5.5","input":[` + userPing + `,` + asstPong + `,` + userAgain + `]}`, "changed request fields (tools)"},
		{`{"model":"gpt-5.5","tools":[],"input":[` + userAgain + `,` + asstPong + `,` + userAgain + `]}`, "history mismatch at input item 1 of 1 (user message)"},
		{`{"model":"gpt-5.5","tools":[],"input":[` + userPing + `,` + userAgain + `]}`, "previous output mismatch: the last reply's item 1 of 1 is not next in the input (user message is)"},
		{`{"model":"gpt-5.5","tools":[],"input":[` + userPing + `]}`, "previous output mismatch: the last reply's item 1 of 1 is not next in the input (nothing is)"},
	} {
		s, ok := codexShape([]byte(c.body))
		if !ok {
			t.Fatalf("not a shape: %s", c.body)
		}
		_, why := k.delta([]byte(c.body), s, false)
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
