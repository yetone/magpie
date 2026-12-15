package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// #10256: codexSocketItem ignores internal_chat_message_metadata_passthrough
// on its comparison copy (an intermediate magpie's forVendor strips it before
// forwarding), while ordinary metadata, text, arguments, call_id and
// encrypted_content stay strictly compared.
func TestCodexSocketItemIgnoresInternalPassthroughOnly(t *testing.T) {
	items := []struct {
		name     string
		withMeta string
		stripped string
		mutated  []string
	}{
		{
			name:     "reasoning",
			withMeta: `{"id":"rs_1","type":"reasoning","status":"completed","summary":[{"type":"summary_text","text":"plan"}],"encrypted_content":"enc1","internal_chat_message_metadata_passthrough":{"turn_id":"t1"}}`,
			stripped: `{"type":"reasoning","summary":[{"type":"summary_text","text":"plan"}],"encrypted_content":"enc1"}`,
			mutated: []string{
				`{"type":"reasoning","summary":[{"type":"summary_text","text":"other"}],"encrypted_content":"enc1"}`,
				`{"type":"reasoning","summary":[{"type":"summary_text","text":"plan"}],"encrypted_content":"enc2"}`,
			},
		},
		{
			name:     "function_call",
			withMeta: `{"id":"fc_1","type":"function_call","status":"completed","name":"shell","arguments":"{\"cmd\":\"ls\"}","call_id":"call_1","metadata":{"k":"v"},"internal_chat_message_metadata_passthrough":{"turn_id":"t1","create_time":123}}`,
			stripped: `{"type":"function_call","name":"shell","arguments":"{\"cmd\":\"ls\"}","call_id":"call_1","metadata":{"k":"v"}}`,
			mutated: []string{
				`{"type":"function_call","name":"shell","arguments":"{\"cmd\":\"pwd\"}","call_id":"call_1","metadata":{"k":"v"}}`,
				`{"type":"function_call","name":"shell","arguments":"{\"cmd\":\"ls\"}","call_id":"call_2","metadata":{"k":"v"}}`,
				`{"type":"function_call","name":"shell","arguments":"{\"cmd\":\"ls\"}","call_id":"call_1","metadata":{"k":"changed"}}`,
				`{"type":"function_call","name":"shell","arguments":"{\"cmd\":\"ls\"}","call_id":"call_1"}`,
			},
		},
		{
			name:     "custom_tool_call",
			withMeta: `{"id":"ctc_1","type":"custom_tool_call","status":"completed","name":"apply_patch","input":"*** Begin Patch","call_id":"call_c1","internal_chat_message_metadata_passthrough":{"turn_id":"t1","create_time":456}}`,
			stripped: `{"type":"custom_tool_call","name":"apply_patch","input":"*** Begin Patch","call_id":"call_c1"}`,
			mutated: []string{
				`{"type":"custom_tool_call","name":"apply_patch","input":"*** Different","call_id":"call_c1"}`,
				`{"type":"custom_tool_call","name":"apply_patch","input":"*** Begin Patch","call_id":"call_c2"}`,
			},
		},
		{
			name:     "assistant_message",
			withMeta: `{"id":"msg_1","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"done"}],"metadata":{"src":"a"},"internal_chat_message_metadata_passthrough":{"turn_id":"t1"}}`,
			stripped: `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}],"metadata":{"src":"a"}}`,
			mutated: []string{
				`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"changed"}],"metadata":{"src":"a"}}`,
				`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}],"metadata":{"src":"b"}}`,
			},
		},
	}

	for _, c := range items {
		t.Run(c.name, func(t *testing.T) {
			a, ok := codexSocketItem([]byte(c.withMeta))
			if !ok {
				t.Fatalf("withMeta failed to digest")
			}
			b, ok := codexSocketItem([]byte(c.stripped))
			if !ok {
				t.Fatalf("stripped failed to digest")
			}
			if a != b {
				t.Fatalf("internal_chat_message_metadata_passthrough changed digest")
			}
			for i, mut := range c.mutated {
				m, ok := codexSocketItem([]byte(mut))
				if !ok {
					t.Fatalf("mutated[%d] failed to digest", i)
				}
				if m == a {
					t.Errorf("mutated[%d] (%s) unexpectedly matched original digest", i, mut)
				}
			}
		})
	}
}

// #10256: even when an older local magpie strips
// internal_chat_message_metadata_passthrough on replayed items, the remote
// magpie's kept socket still sends only the new input after
// previous_response_id; real content or argument edits still fall back whole.
func TestCodexKeptDeltaWithStrippedPassthrough(t *testing.T) {
	first, ok := codexShape([]byte(`{"model":"gpt-6.3-astra","tools":[],"input":[` + userPing + `]}`))
	if !ok {
		t.Fatal("first turn is not a shape")
	}
	rsOut := `{"id":"rs_1","type":"reasoning","status":"completed","summary":[{"type":"summary_text","text":"check"}],"encrypted_content":"enc1","internal_chat_message_metadata_passthrough":{"turn_id":"t1"}}`
	fcOut := `{"id":"fc_1","type":"function_call","status":"completed","name":"shell","arguments":"{\"cmd\":\"ls\"}","call_id":"call_1","metadata":{"tag":"keep"},"internal_chat_message_metadata_passthrough":{"turn_id":"t1","create_time":1700000000}}`
	rsSum, _ := codexSocketItem([]byte(rsOut))
	fcSum, _ := codexSocketItem([]byte(fcOut))
	k := &codexKept{
		replyID: "resp-1",
		fields:  first.fields,
		input:   first.sums,
		output:  []itemSum{rsSum, fcSum},
		relayed: []itemSum{{}, {}},
	}

	// Replayed without internal_chat_message_metadata_passthrough, plus new tool output -> delta
	rsBack := `{"type":"reasoning","summary":[{"type":"summary_text","text":"check"}],"encrypted_content":"enc1"}`
	fcBack := `{"type":"function_call","name":"shell","arguments":"{\"cmd\":\"ls\"}","call_id":"call_1","metadata":{"tag":"keep"}}`
	toolOut := `{"type":"function_call_output","call_id":"call_1","output":"ok"}`
	nextBody := `{"model":"gpt-6.3-astra","tools":[],"input":[` + userPing + `,` + rsBack + `,` + fcBack + `,` + toolOut + `]}`
	s, ok := codexShape([]byte(nextBody))
	if !ok {
		t.Fatal("nextBody not a shape")
	}
	delta, why := k.delta([]byte(nextBody), s, false)
	if why != "" {
		t.Fatalf("stripped passthrough rejected delta: %s", why)
	}
	if prev := gjson.GetBytes(delta, "previous_response_id").String(); prev != "resp-1" {
		t.Fatalf("delta previous_response_id = %q, want resp-1", prev)
	}
	if n := len(gjson.GetBytes(delta, "input").Array()); n != 1 {
		t.Fatalf("delta input len = %d, want 1 (%s)", n, delta)
	}

	// Changing arguments or ordinary metadata must still fall back whole
	for _, bad := range []struct{ name, fc string }{
		{"changed arguments", `{"type":"function_call","name":"shell","arguments":"{\"cmd\":\"rm\"}","call_id":"call_1","metadata":{"tag":"keep"}}`},
		{"changed metadata", `{"type":"function_call","name":"shell","arguments":"{\"cmd\":\"ls\"}","call_id":"call_1","metadata":{"tag":"other"}}`},
	} {
		body := `{"model":"gpt-6.3-astra","tools":[],"input":[` + userPing + `,` + rsBack + `,` + bad.fc + `,` + toolOut + `]}`
		sb, ok := codexShape([]byte(body))
		if !ok {
			t.Fatalf("%s: not a shape", bad.name)
		}
		if _, why := k.delta([]byte(body), sb, false); !strings.HasPrefix(why, "previous output mismatch:") {
			t.Errorf("%s: why = %q, want previous output mismatch", bad.name, why)
		}
	}
}

// #10256: two-hop Codex -> local magpie -> remote magpie -> Codex Responses
// WebSocket upstream whose output items include
// internal_chat_message_metadata_passthrough. Continued turns must go to the
// upstream socket as deltas after previous_response_id, never whole history.
func TestTwoHopRemoteMagpieCodexSocketGoesAsDeltas(t *testing.T) {
	fresh(t)
	freshRemoteTurns(t)
	socketOn(t)

	up := &fakeSocketBackend{keep: true, whole: true}
	up.frames = func(turn socketTurn) []string {
		up.mu.Lock()
		n := len(up.sockets)
		up.mu.Unlock()
		created := fmt.Sprintf(`{"type":"response.created","response":{"id":"resp_%d","object":"response","status":"in_progress","output":[]}}`, n)
		if prev := gjson.GetBytes(turn.msg, "previous_response_id").String(); prev != "" {
			created = fmt.Sprintf(`{"type":"response.created","response":{"id":"resp_%d","object":"response","status":"in_progress","previous_response_id":%q,"output":[]}}`, n, prev)
		}
		rs := fmt.Sprintf(`{"id":"rs_%d","type":"reasoning","status":"completed","summary":[{"type":"summary_text","text":"step %d"}],"encrypted_content":"enc%d","internal_chat_message_metadata_passthrough":{"turn_id":"t%d"}}`, n, n, n, n)
		fc := fmt.Sprintf(`{"id":"fc_%d","type":"function_call","status":"completed","name":"shell","arguments":"{\"cmd\":\"echo %d\"}","call_id":"call_%d","metadata":{"m":%d},"internal_chat_message_metadata_passthrough":{"turn_id":"t%d","create_time":%d}}`, n, n, n, n, n, 1700000000+n)
		items := []string{rs, fc}
		frames := []string{created}
		for i, it := range items {
			frames = append(frames,
				fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"id":%q,"type":%q}}`, i, gjson.Get(it, "id").String(), gjson.Get(it, "type").String()),
				fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":%s}`, i, it))
		}
		return append(frames, fmt.Sprintf(`{"type":"response.completed","response":{"id":"resp_%d","object":"response","status":"completed","output":[%s],"usage":{"input_tokens":500,"output_tokens":20,"total_tokens":520}}}`, n, strings.Join(items, ",")))
	}
	relaySocket(t, up, provider.SocketOn)

	// Remote magpie serving "relay/m1" over upstream Responses WebSocket
	remoteSrv := httptest.NewServer(New().Handler())
	t.Cleanup(remoteSrv.Close)

	// Local magpie configured with RemoteMagpiePreset pointing at remoteSrv
	if err := provider.Save(provider.Provider{
		ID:        "office",
		Name:      "Office",
		Preset:    provider.RemoteMagpiePreset,
		Key:       "rk",
		Models:    []string{"relay/m1"},
		Chat:      remoteSrv.URL + "/v1",
		Responses: remoteSrv.URL + "/v1",
		Anthropic: remoteSrv.URL,
	}); err != nil {
		t.Fatal(err)
	}

	_, localTS := sockServer(t)
	h := http.Header{
		"User-Agent":  {"codex_cli_rs/0.170.0"},
		"Originator":  {"codex_cli_rs"},
		"Openai-Beta": {"responses_websockets=2026-02-06"},
		"Session_id":  {"thr-two-hop"},
	}
	c, _, err := dialSock(t, localTS, "/v1/responses", h)
	if err != nil {
		t.Fatal(err)
	}
	frame := func(prev string, items ...string) string {
		f := `{"type":"response.create","model":"office/relay/m1","instructions":"be brief","input":[` + strings.Join(items, ",") + `],` +
			`"tools":[{"type":"function","name":"shell","parameters":{"type":"object","properties":{"cmd":{"type":"string"}}}}],` +
			`"tool_choice":"auto","parallel_tool_calls":true,"reasoning":{"effort":"high","summary":"auto"},"store":false,"stream":true,` +
			`"include":["reasoning.encrypted_content"],"prompt_cache_key":"thr-two-hop","text":{"verbosity":"low"},"client_metadata":{"turn_id":"t1"}`
		if prev != "" {
			f += `,"previous_response_id":"` + prev + `"`
		}
		return f + "}"
	}

	first := `{"type":"message","role":"user","content":[{"type":"input_text","text":"run echo 1"}]}`
	got := c.turn(frame("", first))
	if last(got).Get("type").String() != "response.completed" {
		t.Fatalf("turn 1: %v", got)
	}
	const turns = 4
	for i := 2; i <= turns; i++ {
		prev := last(got).Get("response.id").String()
		out := fmt.Sprintf(`{"type":"function_call_output","call_id":"call_%d","output":"%d"}`, i-1, i-1)
		got = c.turn(frame(prev, out))
		if last(got).Get("type").String() != "response.completed" {
			t.Fatalf("turn %d: %v", i, got)
		}
	}
	posts, sockets := up.counts()
	if posts != 0 || sockets != turns {
		t.Fatalf("%d posts, %d socket turns; want %d on upstream socket", posts, sockets, turns)
	}
	for i := 1; i < turns; i++ {
		m := up.turn(i).msg
		if !gjson.GetBytes(m, "previous_response_id").Exists() {
			t.Errorf("turn %d went upstream whole (%d bytes, %d items): %s", i+1, len(m), len(gjson.GetBytes(m, "input").Array()), m)
		}
	}
}
