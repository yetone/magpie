package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/tui"
)

// magpie tui --gateway is gateway mode, as magpie web --gateway is; a word
// it doesn't know starts nothing.
func TestTUIGatewayFlag(t *testing.T) {
	old := tuiRun
	t.Cleanup(func() { tuiRun = old; tui.Gateway.Store(false) })
	ran := false
	tuiRun = func(ready func()) error { ran = true; return nil }
	if err := tuiCmd([]string{"--gtaeway"}); err == nil || ran || tui.Gateway.Load() {
		t.Fatalf("an unknown word: err %v, ran %v, gateway %v", err, ran, tui.Gateway.Load())
	}
	if err := tuiCmd([]string{"--gateway"}); err != nil || !ran || !tui.Gateway.Load() {
		t.Fatalf("--gateway: err %v, ran %v, gateway %v", err, ran, tui.Gateway.Load())
	}
}

// magpie ls on a computer with no agents (a server, a container: sppp on
// Discord) says how an agent on another computer connects, not only that
// none is here.
func TestListNoAgentsSaysAgentConfig(t *testing.T) {
	err := list(nil, true, 0)
	if err == nil || !strings.Contains(err.Error(), "magpie agent config <agent> --gateway") {
		t.Fatalf("no agents: %v", err)
	}
}
