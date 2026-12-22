package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/usage"
)

// Delta, the Zed team's agent app (delta.dev), names itself as its
// requests' User-Agent's first word, "delta". Unknown, its calls were
// drawn with the cube under the raw name "Delta" (Chars Whitney on
// Discord). It is a client known by its requests, not an agent magpie
// configures.
func TestDeltaIsAClient(t *testing.T) {
	a, _ := FindIn(ClientsIn(nil), "delta")
	if a == nil || a.Name != "Delta" || a.Icon != "delta" {
		t.Fatalf("Delta's client entry = %+v", a)
	}
	if a.Bin != "" || a.Path != "" || len(a.Fields) != 0 {
		t.Errorf("Delta has agent configuration: %+v", a)
	}
	if a, _ := FindIn(All(), "delta"); a != nil {
		t.Error("Delta became an agent row")
	}
	if !usage.IsAgent("delta") || usage.AgentName("delta") != "Delta" {
		t.Errorf("the id isn't known: IsAgent %v, name %q", usage.IsAgent("delta"), usage.AgentName("delta"))
	}
	// its name in either case, with a version or alone; and names that
	// only begin like it are not Delta
	for ua, want := range map[string]string{
		"Delta":             "delta",
		"Delta/0.3.1":       "delta",
		"delta/0.3.1 (mac)": "delta",
		"deltachat/1.2":     "deltachat",
		"delta-rs/0.18":     "delta-rs",
	} {
		if got := usage.AgentOf(ua); got != want {
			t.Errorf("AgentOf(%q) = %q, want %q", ua, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join("..", "gui", "assets", "icons", "delta.svg")); err != nil {
		t.Errorf("Delta has no icon file: %v", err)
	}
}
