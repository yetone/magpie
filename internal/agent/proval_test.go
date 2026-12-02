package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/usage"
)

// Proval, a code-review server, sends its model calls with the User-Agent
// "Proval" and nothing else (apps/api/src/agent/llm/sender.ts), and its
// model list with the OpenAI SDK's, so the key magpie-proval names it
// there. Unknown, its calls were drawn as the cube under the raw name
// "Proval", and /agent/proval/v1 wasn't taken as its address. It is a
// client, not an agent magpie configures: its model providers are kept in
// its own database.
func TestProvalIsAClient(t *testing.T) {
	a, _ := FindIn(ClientsIn(nil), "proval")
	if a == nil || a.Name != "Proval" || a.Icon != "proval-color" {
		t.Fatalf("Proval's client entry = %+v", a)
	}
	if a.Bin != "" || a.Path != "" || len(a.Fields) != 0 {
		t.Errorf("Proval has agent configuration: %+v", a)
	}
	if a, _ := FindIn(All(), "proval"); a != nil {
		t.Error("Proval became an agent row")
	}
	if !usage.IsAgent("proval") || usage.AgentName("proval") != "Proval" || usage.AgentOf("proval") != "proval" {
		t.Errorf("the key's id isn't known: IsAgent %v, name %q, id %q", usage.IsAgent("proval"), usage.AgentName("proval"), usage.AgentOf("proval"))
	}
	// its literal User-Agent, and names that only begin like it
	for ua, want := range map[string]string{
		"Proval":            "proval",
		"provalidator/1":    "provalidator",
		"OpenAI/JS 4.104.0": "OpenAI",
	} {
		if got := usage.AgentOf(ua); got != want {
			t.Errorf("AgentOf(%q) = %q, want %q", ua, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join("..", "gui", "assets", "icons", "proval-color.svg")); err != nil {
		t.Errorf("Proval has no icon file: %v", err)
	}
}
