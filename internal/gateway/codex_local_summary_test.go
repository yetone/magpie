package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/codexsummary"
)

// A local summary keeps what the user said and the summaries before it,
// not the context Codex put in as the user: Codex puts its AGENTS.md and
// environment back after every compaction, as its own local compaction
// leaves them out (collect_user_messages), so a summary holding them
// carries them twice. A large AGENTS.md also took the room the user's
// messages had and left their first ask out (plugins#1414).
func TestLocalSummaryLeavesOutCodexContext(t *testing.T) {
	agents := "# AGENTS.md instructions for C:\\work\n\n<INSTRUCTIONS>\n" + strings.Repeat("always run the linter. ", 4000) + "\n</INSTRUCTIONS>"
	env := "<environment_context>\n  <cwd>C:\\work</cwd>\n  <shell>powershell</shell>\n</environment_context>"
	part := func(text string) map[string]any { return map[string]any{"type": "input_text", "text": text} }
	user := func(parts ...map[string]any) map[string]any {
		return map[string]any{"type": "message", "role": "user", "content": parts}
	}
	before, _ := codexsummary.Message(codexsummary.Encrypted("earlier: the parser was split in two"))
	input := []any{
		before,
		user(part(agents), part(env)),
		user(part("fix the login bug")),
		map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": "I fixed main.go"}}},
		user(part("<turn_aborted>\nThe user interrupted.\n</turn_aborted>")),
		user(part("<system-reminder>be brief</system-reminder>\nnow add a test")),
	}
	body, _ := json.Marshal(map[string]any{"model": "fake/m1", "input": input})
	got := localSummary(body, "test")
	for _, want := range []string{"earlier: the parser was split in two", "fix the login bug", "now add a test", "I fixed main.go"} {
		if !strings.Contains(got, want) {
			t.Errorf("local summary lacks %q", want)
		}
	}
	for _, not := range []string{"always run the linter", "<environment_context>", "<turn_aborted>", "be brief"} {
		if strings.Contains(got, not) {
			t.Errorf("local summary holds Codex's %q", not)
		}
	}
	if strings.Contains(got, "the latest") {
		t.Errorf("a message of the user's was left out:\n%.600s", got)
	}
}
