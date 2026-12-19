package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/update"
)

// Command Code's plugin before 0.1.34 listed a model its Provider API
// serves on chat completions and Responses on chat completions alone, so
// Codex's and DeepSeek Harness's Responses requests through the plan were
// translated to chat ("Responses → Chat" in the request log, L on
// Discord), where the key-based commandcode provider sends them as they
// were. 0.1.34 lists Responses as the model's also. The mover keeps every
// moved user on a version that does.
func TestCommandCodeMoverListsResponses(t *testing.T) {
	if update.Newer("0.1.34", movers[CommandCodePlanID].min) {
		t.Fatalf("the Command Code mover installs opencode-commandcode-auth %s, which sends Responses clients through chat completions", movers[CommandCodePlanID].min)
	}
}
