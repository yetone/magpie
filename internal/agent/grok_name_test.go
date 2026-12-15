package agent

import (
	"slices"
	"testing"
)

// loveklmn (#10255) mistook the Agents page's "Grok Build" row for the
// official Grok Build desktop app (3.34), whereas it configures the CLI's
// ~/.grok/config.toml. The row is named Grok Build CLI to tell them apart,
// mirroring Cursor CLI (#486ea82378).
func TestGrokIsGrokBuildCLI(t *testing.T) {
	a := grok(t.TempDir())
	if a.Name != "Grok Build CLI" {
		t.Errorf("Name = %q, want Grok Build CLI", a.Name)
	}
	if a.ID != "grok" || !slices.Equal(a.Aliases, []string{"grok-build", "grok-cli"}) {
		t.Errorf("id or aliases changed: %q %v", a.ID, a.Aliases)
	}
	if got := a.SharedName(); got != "Grok Build CLI" {
		t.Errorf("SharedName = %q, want Grok Build CLI", got)
	}
	foundWSL := false
	for _, w := range wslKinds {
		if w.id == "grok" {
			foundWSL = true
			if w.name != "Grok Build CLI" {
				t.Errorf("wsl grok name = %q, want Grok Build CLI", w.name)
			}
		}
	}
	if !foundWSL {
		t.Error("wsl grok agent missing")
	}
}
