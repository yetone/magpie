package gateway

import (
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// missdeerme on X: Claude Code's turn was cut short, by Esc while a tool
// ran or by magpie restarted once the tool had answered, and what the user
// said next came in one message with the tool's result. Read as the old
// turn going on, it stayed on the model the group had before its edit.
// The user's words begin a turn; what Claude Code itself puts beside a
// result doesn't.
func TestTurnBeginsAfterOneCutShort(t *testing.T) {
	const result = `{"type":"tool_result","tool_use_id":"t1","content":"ok"}`
	const image = `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}`
	text := func(s string) string { return `{"type":"text","text":` + strconv.Quote(s) + `}` }
	const stopped, stoppedTool = "[Request interrupted by user]", "[Request interrupted by user for tool use]"
	for _, c := range []struct {
		name  string
		parts []string
		part  int // where the user's turn begins, 0 when the old one goes on
	}{
		{"stopped, then words", []string{result, text(stoppedTool), text("use the other one")}, 2},
		{"stopped while it wrote, then words", []string{result, text(stopped), text("use the other one")}, 2},
		{"stopped, then words like a note's", []string{result, text(stopped), text("# Plan\nDo this")}, 2},
		{"stopped, then a picture and words", []string{result, text(stopped), image, text("like this")}, 2},
		{"broken off, then words", []string{result, text("continue")}, 1},
		{"broken off, a reminder before the words", []string{result, text("<system-reminder>\nToday is Monday.\n</system-reminder>"), text("continue")}, 2},
		{"two results, then words", []string{result, strings.Replace(result, "t1", "t2", 1), text("continue")}, 2},

		{"a result alone", []string{result}, 0},
		{"stopped, nothing said yet", []string{result, text(stoppedTool)}, 0},
		{"stopped, a reminder only", []string{result, text(stopped), text("<system-reminder>\nToday is Monday.\n</system-reminder>")}, 0},
		{"a tool's picture", []string{result, image}, 0},
		{"a reminder", []string{result, text("<system-reminder>\nThe task tools haven't been used recently.\n</system-reminder>")}, 0},
		{"a message sent mid-turn", []string{result, text("The user sent a new message while you were working:\nand the tests")}, 0},
		{"the coordinator's message", []string{result, text("The coordinator sent a message while you were working:\ngo on")}, 0},
		{"a skill's text", []string{result, text("Base directory for this skill: /s/pdf\n\n# PDF")}, 0},
		{"a skill of Claude Code's own", []string{result, text("# Simplify\n\nReview the diff.")}, 0},
		{"a hook's output", []string{result, text("PreToolUse:Read hook additional context: x")}, 0},
		{"a reply cut off", []string{result, text("Your response above was cut off. Go on.")}, 0},
		{"a task's end", []string{result, text("[SYSTEM NOTIFICATION - NOT USER INPUT]\n<task-notification>done</task-notification>")}, 0},
		{"a sub-agent's progress asked", []string{result, text("Describe your most recent action in 3-5 words using present tense.")}, 0},
		{"its conversation summed up", []string{result, text("CRITICAL: Respond with TEXT ONLY.\n\nYour task is to create a detailed summary of the conversation so far")}, 0},
	} {
		body := []byte(`{"model":"m","max_tokens":10,"messages":[{"role":"user","content":"go"},` +
			`{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{}},{"type":"tool_use","id":"t2","name":"Bash","input":{}}]},` +
			`{"role":"user","content":[` + strings.Join(c.parts, ",") + `]}]}`)
		want, wantAt := 1, turnAt{0, 0}
		if c.part > 0 {
			want, wantAt = 2, turnAt{2, c.part}
		}
		// as a request is read whole, and as routing's facts are
		for _, facts := range []bool{false, true} {
			req, err := parseIn(provider.Anthropic, body, facts)
			if err != nil {
				t.Fatal(err)
			}
			turn, within, at := turnBegun(req)
			if turn != want || within != (c.part == 0) || at != wantAt {
				t.Errorf("%s (facts %v): turn %d within %v at %v, want %d %v %v", c.name, facts, turn, within, at, want, c.part == 0, wantAt)
			}
			if n := turnResults(req, at); c.part > 0 && n != 0 {
				t.Errorf("%s: the new turn has %d of the old one's results", c.name, n)
			}
		}
	}
}
