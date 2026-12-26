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
