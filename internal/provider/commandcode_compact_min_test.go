package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/update"
)

// Codex compacts a long thread with its custom tool calls in the history and
// no tools declared, which Command Code refuses with a 400 (plugins#2959,
// shiinakaze). Its plugin sends them as function calls from 0.1.38 on, and
// the mover keeps every moved user on a version that does.
func TestCommandCodeMoverCompactsCustomCalls(t *testing.T) {
	if update.Newer("0.1.38", movers[CommandCodePlanID].min) {
		t.Fatalf("the Command Code mover installs opencode-commandcode-auth %s; 0.1.38 is the first that compacts a Codex thread with custom tool calls", movers[CommandCodePlanID].min)
	}
}
