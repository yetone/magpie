package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// An agent magpie doesn't know isn't noted as seen, which lasts as long
// as magpie does; one it knows is.
func TestOnlyKnownAgentsAreSeen(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", testenv.TempDir(t))
	old := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "an-agent", Names: []string{"an-agent"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = old })
	sawAgent("a-name-of-its-own")
	if at := usage.LastSeen("a-name-of-its-own"); !at.IsZero() {
		t.Errorf("an unknown agent is kept as seen at %v", at)
	}
	sawAgent("an-agent")
	if usage.LastSeen("an-agent").IsZero() {
		t.Error("a known agent wasn't seen")
	}
}

// A model's name as vendors have them passes, a Bedrock profile's ARN
// too; one longer is refused without being said back.
func TestModelNameLength(t *testing.T) {
	arn := "arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/" + strings.Repeat("a", 64)
	for _, m := range []string{"fake/m1", "bedrock/" + arn, strings.Repeat("m", budget.NameMost)} {
		if got, err := validateModel(m); err != nil || got != m {
			t.Errorf("validateModel(%.40q…) = %.40q…, %v", m, got, err)
		}
	}
	_, err := validateModel(strings.Repeat("m", budget.NameMost+1))
	if err == nil || len(err.Error()) > 200 {
		t.Errorf("a name past the most: %v", err)
	}
}
