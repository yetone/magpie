package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"gopkg.in/yaml.v3"
)

// chen on Discord: a provider of dsh's own the user named magpie (a magpie
// in Docker on another machine) was written over when magpie was turned on
// for dsh. magpie tells its routes by their key name (apiKeyEnv:
// MAGPIE_GATEWAY_KEY, on every route it has written), not by the route's
// name: a route of the user's under one of magpie's names stays as it is,
// with the start on it, and magpie's goes beside it under magpie-gateway.

// dshRoutesOf are the routes under llm-pi-ai in a patch list or a
// settings.yaml, each as written.
func dshRoutesOf(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if yaml.Unmarshal(b, &list) == nil {
		for _, it := range list {
			if it["id"] == dshPiRow {
				c, _ := it["config"].(map[string]any)
				p, _ := c["providers"].(map[string]any)
				return p
			}
		}
		return nil
	}
	var doc map[string]any
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	pi, _ := doc[dshPiRow].(map[string]any)
	p, _ := pi["providers"].(map[string]any)
	return p
}

// dshUsersRoute is the user's magpie as dshOwnMagpie writes it.
func dshUsersRoute(t *testing.T) any {
	t.Helper()
	var list []map[string]any
	if err := yaml.Unmarshal([]byte(dshOwnMagpie), &list); err != nil {
		t.Fatal(err)
	}
	return list[0]["config"].(map[string]any)["providers"].(map[string]any)[dshRoute]
}

func dshStartIn(t *testing.T, path string) (prov, model string) {
	t.Helper()
	b, _ := os.ReadFile(path)
	var list []map[string]any
	yaml.Unmarshal(b, &list)
	for _, it := range list {
		if it["id"] == "agent-default-model" {
			c, _ := it["config"].(map[string]any)
			p, _ := c["provider"].(string)
			m, _ := c["model"].(string)
			return p, m
		}
	}
	return "", ""
}

// The user's magpie, with their start on it, through a connect, a second
// pick, magpie's own rounds and a disconnect.
func TestDshUsersMagpieRouteKept(t *testing.T) {
	home, _, web := dshHandHome(t)
	os.WriteFile(web, []byte(dshOwnMagpie), 0o644)
	theirs := dshUsersRoute(t)
	a := dsh(home)
	if a.Wired() {
		t.Fatal("the user's own magpie reads as connected")
	}
	kept := func(when string) {
		t.Helper()
		if got := dshRoutesOf(t, web)[dshRoute]; !reflect.DeepEqual(got, theirs) {
			t.Fatalf("%s: the user's magpie was written over:\n%v\nfile:\n%s", when, got, fileText(web))
		}
	}
	ours := func(when, model string) {
		t.Helper()
		r, _ := dshRoutesOf(t, web)[dshAltRoute].(map[string]any)
		if r == nil || r["apiKeyEnv"] != dshKeyRef || !strings.Contains(fileText(web), "- id: deepseek/"+model+"\n") {
			t.Fatalf("%s: magpie's route isn't beside the user's:\n%s", when, fileText(web))
		}
		if p, m := dshStartIn(t, web); p != dshAltRoute || m != "deepseek/"+model {
			t.Fatalf("%s: dsh starts on %s %s:\n%s", when, p, m, fileText(web))
		}
	}

	if err := a.Pick("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	kept("connect")
	ours("connect", "pro")
	if !a.Wired() {
		t.Fatal("magpie's route picked doesn't read as connected")
	}
	if err := a.Pick("model", "magpie/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	kept("a second pick")
	ours("a second pick", "flash")
	SyncCatalog()
	if trouble := dshWiredOnce(); trouble != "" {
		t.Fatal(trouble)
	}
	kept("the rounds")
	ours("the rounds", "flash")

	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := fileText(web); got != dshOwnMagpie {
		t.Fatalf("Disconnect didn't leave the user's file as it was:\n%s", got)
	}
	if a.Wired() {
		t.Fatal("disconnected reads as connected")
	}

	// connected again: magpie-gateway again, and gone again
	if err := a.Pick("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	kept("reconnect")
	ours("reconnect", "pro")
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := fileText(web); got != dshOwnMagpie {
		t.Fatalf("the second Disconnect didn't leave the user's file as it was:\n%s", got)
	}
}

// magpie's own route, with no route of the user's beside it, is still
// magpie's: written under magpie, kept current and taken out.
func TestDshOwnRouteStillMagpies(t *testing.T) {
	home, _, web := dshHandHome(t)
	os.WriteFile(web, []byte(dshProfileTemplate), 0o644)
	a := dsh(home)
	if err := a.Pick("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	r, _ := dshRoutesOf(t, web)[dshRoute].(map[string]any)
	if r == nil || r["apiKeyEnv"] != dshKeyRef {
		t.Fatalf("magpie's route isn't under magpie:\n%s", fileText(web))
	}
	if _, ok := dshRoutesOf(t, web)[dshAltRoute]; ok {
		t.Fatalf("magpie's own route moved aside:\n%s", fileText(web))
	}
	// a model added to magpie reaches the route
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash", "lite"}}); err != nil {
		t.Fatal(err)
	}
	SyncCatalog()
	if trouble := dshWiredOnce(); trouble != "" {
		t.Fatal(trouble)
	}
	if !strings.Contains(fileText(web), "- id: deepseek/lite\n") {
		t.Fatalf("magpie's route isn't kept current:\n%s", fileText(web))
	}
	if err := a.Pick("model", "magpie/deepseek/lite"); err != nil {
		t.Fatal(err)
	}
	if p, m := dshStartIn(t, web); p != dshRoute || m != "deepseek/lite" {
		t.Fatalf("dsh starts on %s %s", p, m)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := fileText(web); strings.Contains(got, dshKeyRef) || strings.Contains(got, dshPiRow) {
		t.Fatalf("magpie's route stayed:\n%s", got)
	}
}

// The user's magpie in settings.yaml, which dsh imports into the profile
// it starts, is theirs as well: magpie's route goes under magpie-gateway
// there and in every profile, so the import can't put one over the other.
func TestDshUsersMagpieInSettingsKept(t *testing.T) {
	home, dir, web := dshHandHome(t)
	os.WriteFile(web, []byte(dshProfileTemplate), 0o644)
	settings := filepath.Join(dir, "settings.yaml")
	own := "llm-pi-ai:\n  providers:\n    magpie:\n      displayName: Docker\n      apiKeyEnv: MAGPIE_API_KEY\n      api: openai-completions\n      baseURL: http://nas.lan:3425/v1\n      models:\n        - id: foo/bar\n"
	os.WriteFile(settings, []byte(own), 0o644)
	theirs := dshRoutesOf(t, settings)[dshRoute]
	if dshOnlyOurRoute([]byte(own)) {
		t.Fatal("the user's settings.yaml reads as magpie's alone")
	}
	a := dsh(home)
	if a.Wired() {
		t.Fatal("the user's own magpie reads as connected")
	}
	if err := a.Pick("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{settings, web} {
		r, _ := dshRoutesOf(t, f)[dshAltRoute].(map[string]any)
		if r == nil || r["apiKeyEnv"] != dshKeyRef {
			t.Fatalf("%s: magpie's route isn't under %s:\n%s", f, dshAltRoute, fileText(f))
		}
	}
	if got := dshRoutesOf(t, settings)[dshRoute]; !reflect.DeepEqual(got, theirs) {
		t.Fatalf("the user's magpie in settings.yaml was written over:\n%s", fileText(settings))
	}
	if _, ok := dshRoutesOf(t, web)[dshRoute]; ok {
		t.Fatalf("magpie's route went under the user's name in the profile:\n%s", fileText(web))
	}
	if p, _ := dshStartIn(t, web); p != dshAltRoute {
		t.Fatalf("dsh starts on %q:\n%s", p, fileText(web))
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := fileText(settings); got != own {
		t.Fatalf("Disconnect didn't leave the user's settings.yaml as it was:\n%s", got)
	}
	if strings.Contains(fileText(web), dshKeyRef) {
		t.Fatalf("magpie's route stayed in the profile:\n%s", fileText(web))
	}
}

// A settings.yaml of magpie's routes alone, and of a switch set on
// magpie's route, is magpie's; one with the user's magpie isn't.
func TestDshOnlyOurRouteByMark(t *testing.T) {
	for raw, want := range map[string]bool{
		"llm-pi-ai:\n  providers:\n    magpie:\n      apiKeyEnv: MAGPIE_GATEWAY_KEY\n      baseURL: http://127.0.0.1:3425/v1\n":           true,
		"llm-pi-ai:\n  providers:\n    magpie-gateway:\n      apiKeyEnv: MAGPIE_GATEWAY_KEY\n      baseURL: http://127.0.0.1:3425/v1\n":   true,
		"llm-pi-ai:\n  providers:\n    magpie:\n      api: openai-responses\n":                                                            true,
		"llm-pi-ai:\n  providers:\n    magpie:\n      apiKeyEnv: MAGPIE_API_KEY\n      baseURL: http://nas.lan:3425/v1\n":                 false,
		"llm-pi-ai:\n  providers:\n    magpie:\n      baseURL: http://nas.lan:3425/v1\n":                                                  false,
		"llm-pi-ai:\n  providers:\n    magpie-gateway:\n      apiKeyEnv: MAGPIE_GATEWAY_API_KEY\n      baseURL: http://nas.lan:3425/v1\n": false,
	} {
		if got := dshOnlyOurRoute([]byte(raw)); got != want {
			t.Errorf("dshOnlyOurRoute = %v, want %v:\n%s", got, want, raw)
		}
	}
}

func fileText(path string) string { b, _ := os.ReadFile(path); return string(b) }
