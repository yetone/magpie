package settings

import (
	"strings"
	"testing"
)

// Antigravity CLI's subagent model is kept trimmed, and a bare name,
// which names no model of magpie's, is turned away.
func TestAgySubagentModelSetting(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, id := range []string{"deepseek/deepseek-v4-flash", " group/workers ", ""} {
		if err := Save(Settings{AgySubagentModel: id}); err != nil {
			t.Fatal(err)
		}
		if got := Load().AgySubagentModel; got != strings.TrimSpace(id) {
			t.Fatalf("saved %q, loaded %q", id, got)
		}
	}
	if err := Save(Settings{AgySubagentModel: "gemini-3.8-flash"}); err == nil || !strings.Contains(err.Error(), "Antigravity CLI's subagents") {
		t.Fatalf("a bare name: %v", err)
	}
}
