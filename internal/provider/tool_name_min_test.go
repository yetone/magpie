package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/update"
)

// Gemini 4 on Devin names a tool " mcp__example__get_item" now and then. The
// agent had no such tool, and Devin answered every later turn of the
// conversation with a 400 (jjaychen1e, plugins#3002). Devin's plugin trims
// the name since 0.1.59, and mends one a conversation already holds. The
// mover keeps every moved user on one that does.
func TestDevinMoverMendsAToolsName(t *testing.T) {
	const first = "0.1.59"
	if m := movers["devin"]; update.Newer(first, m.min) {
		t.Errorf("Devin's mover installs its plugin's %s; %s is the first that mends a tool's name", m.min, first)
	}
}

// Command Code's and Kiro's plugins gave such a name to the agent as it
// came, too; these are the first versions that trim it (plugins#3002).
func TestMoversTrimAToolsName(t *testing.T) {
	for id, first := range map[string]string{CommandCodePlanID: "0.1.40", "kiro": "0.1.62"} {
		if m, ok := movers[id]; !ok {
			t.Errorf("no mover for %s", id)
		} else if update.Newer(first, m.min) {
			t.Errorf("%s's mover installs its plugin's %s; %s is the first that trims a tool's name", id, m.min, first)
		}
	}
}
