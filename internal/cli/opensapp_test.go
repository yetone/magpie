package cli

import "testing"

// What opens the app leaves the agents' moves behind its window
// (agent.StartMoves); a command that reads the agents' files doesn't.
func TestOpensApp(t *testing.T) {
	for _, c := range []struct {
		args []string
		app  bool
	}{
		{nil, true},
		{[]string{"app"}, true},
		{[]string{"gui", "settings"}, true},
		{[]string{"tray"}, true},
		{[]string{"panel"}, true},
		{[]string{"-Embedding"}, true},
		{[]string{"MAGPIE://import?x=1"}, true},
		{[]string{"tui"}, false},
		{[]string{"web"}, false},
		{[]string{"serve"}, false},
		{[]string{"version"}, false},
		{[]string{"agents"}, false},
		{[]string{"uninstall"}, false},
	} {
		if got := opensApp(c.args); got != (c.app && hasGUI) {
			t.Errorf("magpie %q opens the app: %v", c.args, got)
		}
	}
}
