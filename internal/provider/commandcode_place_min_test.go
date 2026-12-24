package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/update"
)

// A request from another computer is always told its own folder and system
// (jian_man58203 on X). Command Code's plugin does so from 0.1.37 on, and the
// mover keeps every moved user on a version that does.
func TestCommandCodeMoverTellsTheCallersPlace(t *testing.T) {
	if update.Newer("0.1.37", movers[CommandCodePlanID].min) {
		t.Fatalf("the Command Code mover installs opencode-commandcode-auth %s; 0.1.37 is the first that tells a request from another computer its own folder and system", movers[CommandCodePlanID].min)
	}
}
