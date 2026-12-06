package agent

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/usage"
)

// Kettu runs the user's own `codex app-server` and gives it its name in
// clientInfo, which Codex makes its originator and User-Agent, so a Codex
// turn of Kettu's says "Kettu/0.169.0 (...) (Kettu; 0.1.10)" and was drawn
// as the cube, an unknown client. The User-Agent is the one codex-cli 0.169.0
// sent for an initialize naming "Kettu".
func TestKettuIsAClient(t *testing.T) {
	for ua, want := range map[string]string{
		"Kettu/0.169.0 (Mac OS 27.0.1; arm64) unknown (Kettu; 0.1.10)": "kettu",
		"Kettu/0.1.10": "kettu",
		"codex_cli_rs/0.169.0 (Mac OS 27.0.1; arm64) unknown (codex_cli_rs; 0.1.10)": "codex",
	} {
		if got := usage.AgentOf(ua); got != want {
			t.Errorf("%q: %q, want %q", ua, got, want)
		}
	}
	if !slices.ContainsFunc(Clients(), func(a *Agent) bool { return a.ID == "kettu" && a.Name == "Kettu" && a.Icon == "kettu-color" }) {
		t.Error("kettu isn't a client the Routing page and Usage draw")
	}
	if _, err := os.Stat(filepath.Join("..", "gui", "assets", "icons", "kettu-color.svg")); err != nil {
		t.Errorf("kettu has no icon file: %v", err)
	}
}

// Kettu is a client its requests are known by, not an agent magpie
// configures, and Codex's own requests stay Codex's.
func TestKettuIsOnlyARequestClient(t *testing.T) {
	for _, ua := range []string{"kettu", "Kettu", "KETTU/0.1.10"} {
		if got := usage.AgentOf(ua); got != "kettu" {
			t.Errorf("AgentOf(%q) = %q, want kettu", ua, got)
		}
	}
	a, _ := FindIn(ClientsIn(nil), "kettu")
	if a == nil || a.Name != "Kettu" || a.Icon != "kettu-color" {
		t.Fatalf("Kettu request-client metadata = %+v", a)
	}
	if a.Bin != "" || a.Path != "" || len(a.Fields) != 0 {
		t.Fatalf("Kettu unexpectedly has editable agent configuration: %+v", a)
	}
	if a, _ := FindIn(All(), "kettu"); a != nil {
		t.Fatal("Kettu became a configurable agent row")
	}
	if got := usage.AgentOf("codex_cli_rs/0.169.0"); got != "codex" {
		t.Fatalf("Codex itself became %q", got)
	}
}
