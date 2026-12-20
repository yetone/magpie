package gateway

import (
	"strings"
	"testing"
)

// pluginSealedAnswer is a Responses upstream's answer to a lead's turn and to its
// subagent's, as relayOfChatGPT gives it.
var pluginSealedAnswer = sse(`data: {"type":"response.output_text.delta","delta":"on it"}`,
	`data: {"type":"response.completed","response":{"id":"r1","status":"completed","output":[]}}`)

// #10456: a plugin whose config hook says its upstream seals Codex's
// subagent tasks (seals) is sent the task its lead's turn sealed, as it
// came, as a relay of the ChatGPT backend is (#1109); passthrough or not.
func TestSealedTaskGoesBackToAPluginThatSeals(t *testing.T) {
	for _, passthrough := range []bool{true, false} {
		t.Run(map[bool]string{true: "passthrough", false: "translated"}[passthrough], func(t *testing.T) {
			t.Setenv("FAKE_SEALS", "1")
			pid, seen := asSentFake(t, passthrough, "text/event-stream", pluginSealedAnswer)
			if !canSeal(pid) {
				t.Fatalf("%s, which says it seals, is not one that could have", pid)
			}
			s := New()
			model := pid + "/fake-resp"
			if rec := codexSubTurn(s, model, "lead-1", "", leadAsk); rec.Code != 200 {
				t.Fatalf("lead: %d %s", rec.Code, rec.Body.String())
			}
			rec := codexSubTurn(s, model, "worker-1", "lead-1", sealedHandoff)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "on it") {
				t.Fatalf("subagent: %d %s", rec.Code, rec.Body.String())
			}
			got := seen()
			if len(got) != 2 || !strings.Contains(got[1].body, `"encrypted_content":"gAAAAATest_ciphertext=="`) || !strings.Contains(got[1].body, `"agent_message"`) {
				t.Fatalf("the plugin was sent %d requests; the last: %+v", len(got), got[len(got)-1:])
			}
		})
	}
}

// A plugin that doesn't say so is still turned away before it is asked:
// magpie can't tell its upstream opens what it sealed.
func TestSealedTaskRefusedByAPluginThatDoesNotSeal(t *testing.T) {
	pid, seen := asSentFake(t, true, "text/event-stream", pluginSealedAnswer)
	if canSeal(pid) {
		t.Fatalf("%s, which doesn't say it seals, could have", pid)
	}
	s := New()
	model := pid + "/fake-resp"
	if rec := codexSubTurn(s, model, "lead-1", "", leadAsk); rec.Code != 200 {
		t.Fatalf("lead: %d %s", rec.Code, rec.Body.String())
	}
	rec := codexSubTurn(s, model, "worker-1", "lead-1", sealedHandoff)
	if rec.Code != 400 || len(seen()) != 1 {
		t.Fatalf("subagent: %d %s, plugin asked %d times", rec.Code, rec.Body.String(), len(seen()))
	}
}
