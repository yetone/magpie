package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/update"
)

// Claude Code and Codex stopped at half a sentence when Devin, Command Code
// or Zed broke a reply off: the plugin ended it as whole, for clients that
// stream Chat (jjaychen1e, plugins#2685). These are the first versions that
// go by the API the agent speaks (CallerAPIHeader) and give those two the
// error, which they ask again on. The movers keep every moved user on one
// that does.
func TestMoversEndACutReplyAsTheAgentTakesIt(t *testing.T) {
	for id, first := range map[string]string{"devin": "0.1.58", CommandCodePlanID: "0.1.39", "zed": "0.1.23"} {
		m, ok := movers[id]
		if !ok {
			t.Errorf("no mover for %s", id)
		} else if update.Newer(first, m.min) {
			t.Errorf("%s's mover installs its plugin's %s; %s is the first that ends a reply cut short as an error for Claude Code and Codex", id, m.min, first)
		}
	}
}
