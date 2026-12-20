package gateway

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

const execRefusal = "unsupported custom tool call: exec"

// Yohmien's Codex Desktop request (#7099). A refusal arrives as plain
// text, with no error flag. Each attempt has a fresh call id.
func refusedExec(n int) string {
	const input = "const r = await tools.exec_command({cmd:\"git status --short\",\"max_output_tokens\":2000});\ntext(r.output);\n"
	items := []string{`{"role":"user","content":"请检查当前代码的状态"}`}
	for i := range n {
		items = append(items,
			fmt.Sprintf(`{"type":"custom_tool_call","name":"exec","call_id":"call_%d","input":%q}`, i, input),
			fmt.Sprintf(`{"type":"custom_tool_call_output","call_id":"call_%d","output":%q}`, i, execRefusal))
	}
	return `{"model":"wb/deepseek-v4-pro","stream":true,"tools":[{"type":"custom","name":"exec"}],"input":[` + strings.Join(items, ",") + `]}`
}

func TestToolLoopExplainsClientRefusal(t *testing.T) {
	v := &countingVendor{}
	url := toolLoopOn(t, v) + "/v1/responses"
	got := askAgent(t, url, refusedExec(toolLoopStops))
	if v.asked.Load() != 0 || !strings.Contains(got, `"type":"response.completed"`) {
		t.Fatalf("not answered locally: %d requests, %s", v.asked.Load(), got)
	}
	if !strings.Contains(got, "客户端拒绝") || !strings.Contains(got, execRefusal) || strings.Contains(got, "模型陷入了重复") {
		t.Errorf("notice: %s", got)
	}
	rec := lastRecord(t)
	if rec.Provider != "magpie" || !rec.Rejected || !strings.HasPrefix(rec.Error, "tool loop:") || !strings.Contains(rec.Error, "client refused") || !strings.Contains(rec.Error, execRefusal) {
		t.Errorf("usage: %+v", rec)
	}
	got = askAgent(t, url, refusedExec(toolLoopRepeats))
	if v.asked.Load() != 1 || !strings.Contains(got, "read it") || !strings.Contains(*v.last.Load(), fmt.Sprintf(toolLoopNudge, toolLoopRepeats)) {
		t.Fatalf("missing nudge: %s", got)
	}
	changed := strings.Replace(refusedExec(toolLoopStops), execRefusal, "done", 2)
	if _, _, ok := loopIn(provider.Responses, []byte(changed)); ok {
		t.Fatal("changed result did not reset the count")
	}
}

func TestToolLoopNoticeNamesTheResult(t *testing.T) {
	// The earlier #7099 fixture uses a function call to exec_command.
	reject := func(int) (string, string) {
		return `{"cmd":"git status --short"}`, execRefusal
	}
	v := &countingVendor{}
	got := askAgent(t, toolLoopOn(t, v)+"/v1/responses", toolTurns(provider.Responses, 30, reject, true))
	if v.asked.Load() != 0 || !strings.Contains(got, "git status --short") || !strings.Contains(got, execRefusal) || !strings.Contains(lastRecord(t).Error, execRefusal) {
		t.Fatalf("missing refusal: %s", got)
	}
}

func TestToolLoopRefusalLanguages(t *testing.T) {
	_, loop, ok := loopIn(provider.Responses, []byte(refusedExec(toolLoopStops)))
	if !ok {
		t.Fatal("no loop")
	}
	words := map[string]string{
		langEN: "client refused", langZH: "客户端拒绝", langZHTW: "用戶端拒絕",
		langJA: "クライアント", langKO: "클라이언트", langDE: "Client", "unknown": "client refused",
	}
	for lang, word := range words {
		got := loop.notice(lang)
		if !strings.Contains(got, word) || !strings.Contains(got, execRefusal) || !strings.Contains(got, "9") || strings.Contains(got, "%!") || strings.Contains(strings.ToLower(got), "magpie") {
			t.Errorf("%s: %s", lang, got)
		}
	}
}

func TestToolLoopRefusalMatchesTheCall(t *testing.T) {
	for _, name := range []string{strings.Repeat("a", 64), strings.Repeat("a", 65), "exec\nsecret"} {
		body := strings.ReplaceAll(refusedExec(toolLoopStops), `"name":"exec"`, fmt.Sprintf(`"name":%q`, name))
		result := "unsupported custom tool call: " + name
		body = strings.ReplaceAll(body, fmt.Sprintf("%q", execRefusal), fmt.Sprintf("%q", result))
		_, loop, ok := loopIn(provider.Responses, []byte(body))
		want := len(name) == 64
		if !ok || strings.Contains(loop.why(), "unsupported custom tool call:") != want || strings.Contains(loop.notice(langEN), "unsupported custom tool call:") != want {
			t.Errorf("unexpected diagnosis for %q: %s", name, loop.why())
		}
	}
}

func TestToolLoopRefusalNeedsACallID(t *testing.T) {
	// An output with no call_id is a standalone Responses notification,
	// even when the preceding call also has no id.
	body := refusedExec(toolLoopStops)
	for i := range toolLoopStops {
		body = strings.ReplaceAll(body, fmt.Sprintf(`"call_id":"call_%d",`, i), "")
	}
	_, loop, ok := loopIn(provider.Responses, []byte(body))
	if !ok || strings.Contains(loop.notice(langEN), execRefusal) || strings.Contains(loop.why(), execRefusal) {
		t.Fatalf("standalone notification: loop=%v, reason=%s", ok, loop.why())
	}
}

func TestToolLoopRefusalFollowsParallelCallIDs(t *testing.T) {
	for _, tc := range []struct {
		exec, read string
		want       bool
	}{
		{"done", execRefusal, false},
		{execRefusal, "done", true},
	} {
		var msgs []Message
		for range toolLoopStops {
			msgs = append(msgs, Message{Role: "assistant", Parts: []Part{
				{Kind: ToolCall, ID: "a", Name: "read_file"},
				{Kind: ToolCall, ID: "b", Name: "exec"},
			}}, Message{Role: "user", Parts: []Part{
				{Kind: ToolResult, CallID: "b", Text: tc.exec},
				{Kind: ToolResult, CallID: "a", Text: tc.read},
			}})
		}
		loop, ok := toolLoopOf(msgs)
		if !ok || strings.Contains(loop.notice(langEN), execRefusal) != tc.want || strings.Contains(loop.why(), execRefusal) != tc.want {
			t.Errorf("exec returned %q: loop=%v, reason=%s", tc.exec, ok, loop.why())
		}
	}
}

func TestToolLoopKeepsResultBodiesPrivate(t *testing.T) {
	const secret = "private-token"
	for _, p := range []Part{
		{Text: secret + strings.Repeat("界", 1<<16)},
		{Text: "\x00\xff" + secret},
		{Text: execRefusal + " " + secret, IsError: true},
		{Text: "unsupported custom tool call: " + secret},
		{Text: execRefusal, Images: []Part{{Data: secret}}},
		{Text: execRefusal, Audio: []Part{{URL: secret}}},
		{Text: execRefusal, CallID: "orphan"},
	} {
		p.Kind = ToolResult
		if p.CallID == "" {
			p.CallID = "c"
		}
		var msgs []Message
		for range toolLoopStops {
			msgs = append(msgs, Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "c", Name: "exec"}}}, Message{Role: "user", Parts: []Part{p}})
		}
		loop, ok := toolLoopOf(msgs)
		if !ok {
			t.Fatal("lost loop")
		}
		for _, s := range []string{loop.notice(langEN), loop.why()} {
			if len(s) > 1024 || strings.Contains(s, secret) || strings.Contains(s, "unsupported custom tool call") {
				t.Errorf("unexpected result in %d-byte diagnostic", len(s))
			}
		}
	}
}
