package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// callerContextText is the context a Claude Code client gives as a
// {role: "system"} message after the user's first (2.1.337 to a server,
// captured: its environment, its model, auto mode's rules and the date;
// cut down here to the lines this test needs).
const callerContextText = "# Environment\nYou have been invoked in the following environment: \n - Primary working directory: /Users/someone/proj\n - Platform: darwin\n\nYou are powered by the model named Opus 5.5. The exact model ID is claude-opus-5-5.\n\nWhile auto mode is active: CONTEXT-RULES-7.\n\nToday's date is 2026-12-05."

// callerContextBody is a Claude Code client's request with its context in
// a system message, the messages given after the user's first turn.
func callerContextBody(t *testing.T, later ...map[string]any) string {
	t.Helper()
	msgs := []map[string]any{
		{"role": "user", "content": []map[string]string{
			{"type": "text", "text": "<system-reminder>\nAttribution for git commits.\n</system-reminder>\n"},
			{"type": "text", "text": "hello-turn"},
		}},
		{"role": "system", "content": []map[string]string{{"type": "text", "text": callerContextText}}},
	}
	b, err := json.Marshal(map[string]any{"model": "claude-sonnet-5", "max_tokens": 100,
		"system": []map[string]string{
			{"type": "text", "text": "x-anthropic-billing-header: cc_version=2.1.337.5c1; cc_entrypoint=cli;"},
			{"type": "text", "text": "You are Claude Code, Anthropic's official CLI for Claude."},
			{"type": "text", "text": "Rules."},
		},
		"messages": append(msgs, later...)})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// typedOf is what a run's log says it was typed, its arguments left out.
func typedOf(log string) string {
	if i := strings.Index(log, "\ntold "); i >= 0 {
		return log[i:]
	}
	return ""
}

// A client's context before the conversation's first reply (Claude Code's
// {role: "system"} message: its environment, model and auto mode's rules)
// goes with the caller's instructions, in every mode: as the lean run's
// system prompt, in the file the interactive mode appends, or in the
// instructions' block of a -p run's first message. Typed into the run with
// the user's words, a plain "你好" reached Anthropic as one human message
// of ~11k characters claiming to be the system ("You are powered by the
// model named …"), and Opus 5.5 fell back to Opus 5 on every new
// conversation (kitty123152 on X). The user's own words still go as
// they are.
func TestClaudeCallerContextGoesWithItsInstructions(t *testing.T) {
	body := callerContextBody(t)
	inWords := func(t *testing.T, told string) {
		t.Helper()
		if !strings.Contains(told, "hello-turn") || !strings.Contains(told, "Attribution for git commits.") {
			t.Fatalf("the user's turn lost its words: %s", told)
		}
	}

	t.Run("lean", func(t *testing.T) {
		h, runs := newLeanHarness(t)
		leanSetting(t, true)
		h.from = "127.0.0.1:51000"
		h.post(body)
		one := told(t, runs(), "hello-turn")
		inWords(t, typedOf(one.log))
		if strings.Contains(typedOf(one.log), "CONTEXT-RULES-7") || strings.Contains(typedOf(one.log), "You are powered by") {
			t.Fatalf("the client's context was typed as the human's words: %s", typedOf(one.log))
		}
		if !strings.Contains(one.system, "Rules.\n\n"+callerContextText) {
			t.Fatalf("the run's system prompt doesn't have the client's context after its instructions: %q", one.system)
		}
	})

	t.Run("interactive", func(t *testing.T) {
		h, appended := appendHarness(t, true)
		h.from = "127.0.0.1:51000"
		h.post(body)
		runs := appended()
		if len(runs) != 1 {
			t.Fatalf("%d runs, want 1", len(runs))
		}
		for log, file := range runs {
			inWords(t, typedOf(log))
			if strings.Contains(typedOf(log), "CONTEXT-RULES-7") {
				t.Fatalf("the client's context was typed as the human's words: %s", typedOf(log))
			}
			if !strings.Contains(file, "Rules.\n\n"+callerContextText) {
				t.Fatalf("the appended instructions don't have the client's context: %q", file)
			}
		}
	})

	t.Run("print", func(t *testing.T) {
		h, runs := newLeanHarness(t)
		leanSetting(t, false)
		h.from = "127.0.0.1:51000"
		h.post(body)
		msg := typedOf(told(t, runs(), "hello-turn").log)
		end := strings.Index(msg, "/external_system_instructions")
		if end < 0 {
			t.Fatalf("no instructions' block: %s", msg)
		}
		inWords(t, msg[end:])
		if at := strings.Index(msg, "CONTEXT-RULES-7"); at < 0 || at > end || strings.Count(msg, "CONTEXT-RULES-7") != 1 {
			t.Fatalf("the client's context is not in the instructions' block (at %d, block ends at %d): %s", at, end, msg)
		}
	})

	// Claude Code 2.1.336's environment as a <system-reminder> of its own
	// in the user's turn (claudeEnvReminder) goes the same way
	t.Run("reminder", func(t *testing.T) {
		h, runs := newLeanHarness(t)
		leanSetting(t, true)
		h.from = "127.0.0.1:51000"
		h.post(claudeCodeTurnBody(claudeCodeEnvReminder("/Users/someone/proj"), "hello-turn"))
		one := told(t, runs(), "hello-turn")
		if strings.Contains(typedOf(one.log), "Platform: darwin") {
			t.Fatalf("the client's environment was typed as the human's words: %s", typedOf(one.log))
		}
		if !strings.Contains(one.system, "Rules.\n\n# Environment\n") || !strings.Contains(one.system, "Platform: darwin") || strings.Contains(one.system, "system-reminder") {
			t.Fatalf("the run's system prompt doesn't have the client's environment: %q", one.system)
		}
	})
}

// Every run of a conversation has the same instructions: a later turn's
// run, started anew with the conversation told in its message, has the
// client's context with its instructions too, not in the told history; a
// system message after a reply (a later notice of the client's) is told
// in a <system-reminder>, never bare as the human's words.
func TestClaudeCallerContextInALaterTurn(t *testing.T) {
	body := callerContextBody(t,
		map[string]any{"role": "assistant", "content": "hi"},
		map[string]any{"role": "system", "content": "CONTEXT-LATE-3"},
		map[string]any{"role": "user", "content": "again-turn"},
	)
	h, runs := newLeanHarness(t)
	leanSetting(t, true)
	h.from = "127.0.0.1:51000"
	h.post(body)
	one := told(t, runs(), "again-turn")
	msg := typedOf(one.log)
	if strings.Contains(msg, "CONTEXT-RULES-7") || !strings.Contains(one.system, callerContextText) {
		t.Fatalf("a later turn's run: system %q, told %s", one.system, msg)
	}
	// the log has the line as the stand-in's shell echoed it, its escapes
	// read, so the order is checked and not the JSON
	at := strings.Index(msg, "CONTEXT-LATE-3")
	if at < 0 || !strings.Contains(msg[max(0, at-40):at], "system-reminder") || !strings.Contains(msg[at:], "/system-reminder") || !strings.Contains(msg, "hello-turn") {
		t.Fatalf("a system message after a reply is not told in a reminder: %s", msg)
	}
}
