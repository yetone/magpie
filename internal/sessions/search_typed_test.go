package sessions

import (
	"context"
	"testing"
)

// Only what the user typed, in a session's own files: their messages'
// text, not the model's, a tool's or what the agent put in round them.
func TestSearchSessionTypedFindsOnlyTheUsersWords(t *testing.T) {
	s := claudeFile(t, claudeAsked, claudeTool, claudeSaid,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"toolword"}]},"uuid":"u2"}`,
		`{"type":"user","message":{"role":"user","content":"<local-command-stdout>stdoutword</local-command-stdout>"},"uuid":"u3"}`,
		`{"type":"user","message":{"role":"user","content":"This session is being continued from a previous conversation. summaryword"},"uuid":"u4"}`,
		`{"type":"user","message":{"role":"user","content":"<command-name>/review</command-name>\n<command-args>zebra branch</command-args>"},"uuid":"u5"}`)
	ctx := context.Background()
	for _, w := range []string{"login bug", "zebra branch", "/review"} {
		if _, ok, err := SearchSessionTyped(ctx, s, NeedleOf(w)); !ok || err != nil {
			t.Errorf("%q, typed, not found: %v", w, err)
		}
	}
	for _, w := range []string{"rainbow", "toolword", "stdoutword", "summaryword", "command-name"} {
		if _, ok, err := SearchSessionTyped(ctx, s, NeedleOf(w)); ok || err != nil {
			t.Errorf("%q, not typed, found: %v", w, err)
		}
		if w == "command-name" || w == "stdoutword" { // a command's output isn't shown
			continue
		}
		if _, ok, _ := SearchSession(ctx, s, NeedleOf(w)); !ok {
			t.Errorf("%q isn't in the session at all", w)
		}
	}
}

// A recorded turn's typed words are its own request's, not its history's,
// and a WorkBuddy block's query is told from its context.
func TestGatewayTypedIsTheTurnsOwnAsk(t *testing.T) {
	turn := GatewayTurn{Input: []Part{
		{Role: "system", Kind: "context", Name: "System prompt", Text: "sysword"},
		{Role: "user", Kind: "text", Text: "earlier ask"},
		{Role: "assistant", Kind: "text", Text: "replyword"},
		{Role: "user", Kind: "text", Text: "<user_info>contextword</user_info>\n<user_query>wombat now</user_query>"},
	}}
	got := gatewayTyped(turn)
	if len(got) != 1 || got[0].Text != "wombat now" {
		t.Fatalf("typed: %+v", got)
	}
	turn.Kind = "thread_title"
	if got := gatewayTyped(turn); got != nil {
		t.Fatalf("a call the agent made for itself is typed: %+v", got)
	}
}
