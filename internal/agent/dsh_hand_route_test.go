package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Howard on Discord: a provider added by hand in dsh's Models page, named
// magpie and pointed at the gateway, was rewritten in the desktop
// profile's cordis.patch.yml: magpie's round read it as its own route and
// wrote its whole list and key name over the user's. A dsh magpie never
// set up is the user's: the round leaves its files as they are, and
// writes the route once magpie has set dsh up.
func TestDshHandAddedRouteIsTheUsers(t *testing.T) {
	home, dir, _ := dshHandHome(t)
	desk := filepath.Join(dir, "profiles", "desktop", "cordis.patch.yml")
	os.MkdirAll(filepath.Dir(desk), 0o755)
	// as dsh's Add model provider card writes one (CustomProviderCard:
	// apiKeyEnv is deriveKeyRef of the route, models the ones picked
	// from the fetched list)
	own := "# Your patch layer for this dsh profile.\n" +
		"- id: llm-pi-ai\n  name: \"@deepseek-ai/dsh-llm-pi-ai\"\n  config:\n    providers:\n" +
		"      magpie:\n        displayName: Magpie\n        apiKeyEnv: MAGPIE_API_KEY\n        api: openai-completions\n" +
		"        baseURL: " + gatewayV1() + "\n        models:\n          - id: deepseek/pro\n            name: DeepSeek Pro\n"
	os.WriteFile(desk, []byte(own), 0o644)
	read := func() string { b, _ := os.ReadFile(desk); return string(b) }

	if trouble := dshWiredOnce(); trouble != "" {
		t.Fatal(trouble)
	}
	if got := read(); got != own {
		t.Fatalf("the round wrote over a provider the user added by hand:\n%s", got)
	}
	SyncCatalog()
	if got := read(); got != own {
		t.Fatalf("the catalog sync wrote over a provider the user added by hand:\n%s", got)
	}
	if a := dsh(home); a.Wired() {
		t.Fatal("a dsh magpie never set up reads as connected")
	}

	// set up by magpie, the route is magpie's to keep
	record("dsh", "model", magpieID+"/deepseek/flash")
	dshWiredOnce()
	if got := read(); !strings.Contains(got, "- id: deepseek/flash\n") || !strings.Contains(got, "apiKeyEnv: "+dshKeyRef+"\n") {
		t.Fatalf("the route of a dsh magpie set up is not written again:\n%s", got)
	}
}
