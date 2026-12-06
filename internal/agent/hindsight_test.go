package agent

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/usage"
)

// Hindsight calls the gateway as an OpenAI-compatible client. Its own and
// its agent User-Agent must name one built-in client with the official mark,
// not a one-off product name and the generic cube (#6177)
func TestHindsightIsNamed(t *testing.T) {
	for ua, want := range map[string]string{
		"hindsight/1.2.3":        "hindsight",
		"Hindsight/1.2.3":        "hindsight",
		"Hindsight-Agent/0.10.2": "hindsight",
	} {
		if got := usage.AgentOf(ua); got != want {
			t.Errorf("%q: %q, want %q", ua, got, want)
		}
	}
	if !slices.ContainsFunc(Clients(), func(a *Agent) bool {
		return a.ID == "hindsight" && a.Name == "Hindsight" && a.Icon == "hindsight"
	}) {
		t.Error("Hindsight isn't a client the Usage and Routing views draw")
	}
	if _, err := os.Stat(filepath.Join("..", "gui", "assets", "icons", "hindsight.png")); err != nil {
		t.Errorf("Hindsight has no icon file: %v", err)
	}
}

// A memory backend is a client, not a configurable agent row
func TestHindsightHasNoAgentConfig(t *testing.T) {
	a, _ := FindIn(ClientsIn(nil), "hindsight")
	if a == nil {
		t.Fatal("Hindsight isn't a client")
	}
	if a.Bin != "" || a.Path != "" || len(a.Fields) != 0 {
		t.Fatalf("client unexpectedly has an editable agent config: %+v", a)
	}
	if a, _ := FindIn(All(), "hindsight"); a != nil {
		t.Fatal("Hindsight became a configurable agent row")
	}
}
