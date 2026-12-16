package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Howard on Discord, after the round left his route alone: a provider added
// by hand in dsh's Models page under the name magpie, holding a model of
// magpie's provider X and started on it, went whole from the desktop
// profile when X was removed in magpie. Reseat moved dsh off X's model to
// its own default, which for dsh takes magpie's route out, and the route
// keyed magpie was the user's. A dsh magpie never set up is the user's: a
// provider removed, switched off or left with fewer models changes nothing
// in its files.
func TestDshHandAddedRouteOutlivesARemovedProvider(t *testing.T) {
	home, dir, _ := dshHandHome(t)
	if err := provider.Save(provider.Provider{ID: "x", Name: "X", Chat: "https://x.example/v1", Key: "k", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	desk := filepath.Join(dir, "profiles", "desktop", "cordis.patch.yml")
	os.MkdirAll(filepath.Dir(desk), 0o755)
	// as dsh writes them: the route from its Add model provider card, the
	// start from its composer's model picker
	own := "# Your patch layer for this dsh profile.\n" +
		"- id: llm-pi-ai\n  name: \"@deepseek-ai/dsh-llm-pi-ai\"\n  config:\n    providers:\n" +
		"      magpie:\n        displayName: Magpie\n        apiKeyEnv: MAGPIE_API_KEY\n        api: openai-completions\n" +
		"        baseURL: " + gatewayV1() + "\n        models:\n          - id: x/m1\n            name: M1\n" +
		"          - id: deepseek/pro\n            name: DeepSeek Pro\n" +
		"- id: agent-default-model\n  config:\n    provider: magpie\n    model: x/m1\n"
	os.WriteFile(desk, []byte(own), 0o644)
	read := func() string { b, _ := os.ReadFile(desk); return string(b) }
	// the route is told from magpie's by its key name (chen on Discord), so
	// the start on it is the user's own model, not one of magpie's
	if a := dsh(home); a.Wired() || strings.HasPrefix(a.Field("model").Get(), magpieID+"/") {
		t.Fatalf("fixture: wired %v, model %q", a.Wired(), a.Field("model").Get())
	}

	moves, err := Reseat(func() error { return provider.Delete("x") })
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range moves {
		if m.Agent == "DeepSeek Harness" {
			t.Errorf("dsh moved: %+v", m)
		}
	}
	if got := read(); got != own {
		t.Fatalf("removing a provider changed a route the user added by hand:\n%s", got)
	}
	SyncCatalog()
	dshWiredOnce()
	if got := read(); got != own {
		t.Fatalf("the sync after removing a provider changed a route the user added by hand:\n%s", got)
	}
}

// Connected, dsh lists magpie's models beside its own, and the model it
// started on was X's: X removed, its start goes back to dsh's own, and
// magpie's route stays with the models magpie still gives it. Reseat set
// dsh to its own default, which for dsh is the route out, and every model
// of magpie's left dsh's list over one provider.
func TestDshConnectedKeepsItsRouteWhenItsStartGoes(t *testing.T) {
	home, _, web := dshHandHome(t)
	if err := provider.Save(provider.Provider{ID: "x", Name: "X", Chat: "https://x.example/v1", Key: "k", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	userStart := "- id: agent-default-model\n  config:\n    provider: deepseek-official\n    model: deepseek-v4-pro\n"
	os.WriteFile(web, []byte("# Your patch layer for this dsh profile.\n"+userStart), 0o644)
	read := func() string { b, _ := os.ReadFile(web); return string(b) }
	a := dsh(home)
	if err := a.Apply("model", magpieID+"/x/m1"); err != nil {
		t.Fatal(err)
	}
	if s := read(); !strings.Contains(s, "- id: x/m1") || !strings.Contains(s, "- id: deepseek/pro") {
		t.Fatalf("fixture:\n%s", s)
	}

	moves, err := Reseat(func() error { return provider.Delete("x") })
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 1 || moves[0].Agent != "DeepSeek Harness" || moves[0].From != "x/m1" || moves[0].To != "" || moves[0].Error != "" {
		t.Fatalf("moves: %+v", moves)
	}
	SyncCatalog()
	s := read()
	if !strings.Contains(s, "      magpie:\n") || !strings.Contains(s, "- id: deepseek/pro") {
		t.Fatalf("magpie's route went with one provider:\n%s", s)
	}
	if strings.Contains(s, "x/m1") {
		t.Fatalf("the removed provider's model is still in dsh's file:\n%s", s)
	}
	if !strings.Contains(s, userStart) {
		t.Fatalf("dsh's own start is not back:\n%s", s)
	}
	if a = dsh(home); !a.Wired() || a.handWired() {
		t.Fatalf("dsh: wired %v, hand-wired %v", a.Wired(), a.handWired())
	}
	// still magpie's: the round keeps the route
	dshWiredOnce()
	if got := read(); got != s {
		t.Fatalf("the round after:\n%s", got)
	}
}
