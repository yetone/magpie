package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

// `magpie models <agent>` ends on the address magpie writes the agent:
// for Infinitary its connection file's /agent/infinitary/v1, where it
// printed the gateway's /v1 for every agent (Arobotmaster, #10853).
func TestModelsPrintsTheAgentsAddress(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, c := range []struct {
		args      []string
		want, not string
	}{
		{[]string{"infinitary"}, gateway.URL() + "/agent/infinitary/v1", ""},
		{[]string{"--agent", "tinycast"}, gateway.URL() + "/agent/tinycast/v1", ""},
		{[]string{"claude"}, gateway.URL() + "/v1", "/agent/"},
	} {
		out, err := captureStdout(t, func() error { return models(c.args) })
		if err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		last := strings.TrimSpace(lines[len(lines)-1])
		if !strings.Contains(last, c.want) || c.not != "" && strings.Contains(last, c.not) {
			t.Errorf("magpie models %v ends on %q, want %s", c.args, last, c.want)
		}
	}
}
