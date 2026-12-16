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
// set up is the user's: the round leaves its files as they are. Once
// magpie sets dsh up, its route goes beside the user's.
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

	// set up by magpie since, the route is still the user's (chen on
	// Discord: it is told by its key name, MAGPIE_API_KEY, not by whether
	// magpie set dsh up); magpie's goes beside it under magpie-gateway
	record("dsh", "model", magpieID+"/deepseek/flash")
	dshWiredOnce()
	if got := read(); got != own {
		t.Fatalf("the round of a dsh magpie set up wrote over the user's route:\n%s", got)
	}
	if err := dsh(home).Pick("model", magpieID+"/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	got := read()
	if !strings.Contains(got, own[strings.Index(own, "      magpie:\n"):]) {
		t.Fatalf("a pick wrote over the user's route:\n%s", got)
	}
	if !strings.Contains(got, "      "+dshAltRoute+":\n") || !strings.Contains(got, "apiKeyEnv: "+dshKeyRef+"\n") || !strings.Contains(got, "provider: "+dshAltRoute+"\n") {
		t.Fatalf("magpie's route isn't beside the user's:\n%s", got)
	}
}
