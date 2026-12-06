package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

// Codex wired by its profile alone (hpnjstar on X): codex -p magpie goes
// through magpie, and config.toml, which plain codex reads, is not touched
// by connecting, switching models or disconnecting.
func TestCodexProfileOnlyLeavesConfigTomlAlone(t *testing.T) {
	const own = "model = \"gpt-5.5\"\nmodel_provider = \"acme\"\nopenai_base_url = \"https://relay.example/v1\"\n\n[model_providers.acme]\nname = \"acme\"\nbase_url = \"https://acme.example/v1\"\n"
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, own)
	dir := filepath.Join(home, ".codex")
	cx := codex(home)
	if err := cx.Field("scope").Set("profile"); err != nil {
		t.Fatal(err)
	}
	cx = codex(home)
	if cx.Path != filepath.Join(dir, "magpie.config.toml") {
		t.Fatalf("path %s", cx.Path)
	}
	if err := cx.Apply("model", "fake/m1"); err != nil {
		t.Fatal(err)
	}
	prof, _ := os.ReadFile(cx.Path)
	for _, want := range []string{`model_provider = "magpie"`, `model = "fake/m1"`, `model_catalog_json = "magpie-models.json"`, "[model_providers.magpie]"} {
		if !strings.Contains(string(prof), want) {
			t.Errorf("profile lacks %q:\n%s", want, prof)
		}
	}
	if read() != own {
		t.Fatalf("config.toml changed:\n%s", read())
	}
	if !cx.Wired() {
		t.Fatalf("not connected:\n%s", prof)
	}
	if d := cx.Drift(); d != nil {
		t.Fatalf("drift %+v", d)
	}
	if err := cx.Apply("effort", "high"); err != nil {
		t.Fatal(err)
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if read() != own {
		t.Fatalf("config.toml changed after effort and sync:\n%s", read())
	}
	// a way around the scope while connected would leave both wirings
	if err := cx.Field("scope").Set(""); err == nil {
		t.Fatal("scope changed while connected")
	}
	if err := cx.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cx.Path); !os.IsNotExist(err) {
		t.Fatalf("profile left: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "magpie-models.json")); !os.IsNotExist(err) {
		t.Fatalf("catalog left: %v", err)
	}
	if read() != own || codex(home).Wired() {
		t.Fatalf("after disconnect:\n%s", read())
	}
}

// A model of Codex's own is not a profile model: plain codex runs those.
func TestCodexProfileOnlyRefusesAnOwnModel(t *testing.T) {
	home, _ := codexHome(t, "", "")
	cx := codex(home)
	if err := cx.Field("scope").Set("profile"); err != nil {
		t.Fatal(err)
	}
	if err := codex(home).Field("model").Set("gpt-5.5"); err == nil {
		t.Fatal("an own model was written to the profile")
	}
}

// The default wiring still writes config.toml, and "applies to" refuses to
// move under it.
func TestCodexScopeWaitsForDisconnect(t *testing.T) {
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "")
	cx := codex(home)
	if err := cx.Apply("model", "fake/m1"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "openai_base_url") {
		t.Fatalf("default wiring changed:\n%s", read())
	}
	if err := cx.Field("scope").Set("profile"); err == nil {
		t.Fatal("scope changed while connected")
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "magpie.config.toml")); err == nil {
		t.Fatal("a profile was written by the default wiring")
	}
}

// Codex routed through magpie by the base URL alone (beside its ChatGPT
// sign-in, or for failover) reads as not wired, yet magpie keeps config.toml
// and its list there. "applies to" moving to the profile then made magpie
// stop looking at config.toml: its wiring stayed behind unmanaged and the
// row read disconnected, Codex on its own list (kakzyanaba on X).
func TestCodexScopeWaitsForBaseURLRouteToo(t *testing.T) {
	const routed = "openai_base_url = \"http://127.0.0.1:3425/backend-api/codex\"\n"
	home, read := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, routed)
	cx := codex(home)
	if cx.Routed == nil || !cx.Routed() {
		t.Fatal("fixture is not routed by the base URL")
	}
	if err := cx.Pick("scope", "profile"); err == nil {
		t.Fatal("scope changed while Codex is routed through magpie")
	}
	if codex(home).Path != filepath.Join(home, ".codex", "config.toml") || read() != routed {
		t.Fatalf("Codex moved off config.toml:\n%s", read())
	}
}

// The window offers Codex's "applies to" only on a connected Codex, and a
// pick there was refused until Codex was disconnected, which took the
// choice off the window again: it could never be set (wendy94ji1 on X). A
// pick on a connected Codex moves it to its profile, on the model and
// effort it was on, and config.toml is the user's own again; All of Codex
// moves it back, and the profile is gone.
func TestCodexScopePickMovesAConnectedCodex(t *testing.T) {
	for _, c := range []struct {
		name, auth, config string
		want               map[string]string
	}{
		{"chatgpt", `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "model = \"gpt-5.5\"\n", map[string]string{"model": "gpt-5.5"}},
		{"own provider", "", "model = \"m0\"\nmodel_provider = \"mine\"\n\n[model_providers.mine]\nname = \"mine\"\nbase_url = \"http://127.0.0.1:2/v1\"\n",
			map[string]string{"model": "m0", "model_provider": "mine"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, read := codexHome(t, c.auth, c.config)
			profile := filepath.Join(home, ".codex", "magpie.config.toml")
			cx := codex(home)
			if err := cx.Pick("model", "fake/m1"); err != nil {
				t.Fatal(err)
			}
			if err := cx.Pick("effort", "high"); err != nil {
				t.Fatal(err)
			}
			if !codex(home).Wired() || read() == c.config {
				t.Fatalf("fixture isn't connected through config.toml:\n%s", read())
			}
			if err := cx.Pick("scope", "profile"); err != nil {
				t.Fatalf("applies to refused on a connected Codex: %v", err)
			}
			// what Codex runs on is the user's again; magpie's provider
			// table stays, as after any disconnect, for threads started on it
			for _, k := range []string{"model", "model_provider", "openai_base_url", "model_catalog_json", "model_reasoning_effort"} {
				got, _ := edit.GetTOMLTop(filepath.Join(home, ".codex", "config.toml"), k)
				if want := c.want[k]; got != want {
					t.Errorf("config.toml's %s = %q, want the user's own %q:\n%s", k, got, want, read())
				}
			}
			p := codex(home)
			if v := p.Values(); p.Path != profile || !p.Wired() || v["model"] != "fake/m1" || v["effort"] != "high" || v["scope"] != "profile" {
				t.Fatalf("not moved to the profile on its model: path %s wired %v values %v", p.Path, p.Wired(), v)
			}
			if err := p.Pick("scope", ""); err != nil {
				t.Fatalf("All of Codex refused on a connected Codex: %v", err)
			}
			b := codex(home)
			if v := b.Values(); b.Path == profile || !b.Wired() || v["model"] != "fake/m1" || v["effort"] != "high" || v["scope"] != "" {
				t.Fatalf("not moved back to config.toml on its model: path %s wired %v values %v\n%s", b.Path, b.Wired(), v, read())
			}
			if _, err := os.Stat(profile); err == nil {
				t.Error("the profile stayed behind after All of Codex")
			}
		})
	}
}
