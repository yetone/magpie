package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Codex's "applies to" picked on the window's connected Codex, the only
// place the window offers it (wendy94ji1 on X): Codex moves to its profile
// and the answer says how to start it there, the profile wiring's notice,
// not the one of the config.toml wiring it moved off.
func TestCodexScopePickedWhileConnected(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	cfg := filepath.Join(home, ".codex", "config.toml")
	os.WriteFile(cfg, []byte("model = \"gpt-5.4\"\n"), 0o600)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	h := Handler(nil, nil)
	set := func(body string) stateJSON {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/set", strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body)
		}
		var s stateJSON
		json.Unmarshal(rec.Body.Bytes(), &s)
		return s
	}
	codex := func(s stateJSON) (agentJSON, map[string]string) {
		for _, a := range s.Agents {
			if a.ID == "codex" {
				vals := map[string]string{}
				for _, f := range a.Fields {
					vals[f.Key] = f.Value
				}
				return a, vals
			}
		}
		t.Fatalf("no codex in %+v", s.Agents)
		return agentJSON{}, nil
	}
	if a, _ := codex(set(`{"agent":"codex","field":"model","value":"relay/m1"}`)); !a.Wired {
		t.Fatal("not wired on a magpie model")
	}
	s := set(`{"agent":"codex","field":"scope","value":"profile"}`)
	a, vals := codex(s)
	if !a.Wired || vals["scope"] != "profile" || vals["model"] != "relay/m1" || !strings.HasSuffix(filepath.ToSlash(a.Path), ".codex/magpie.config.toml") {
		t.Fatalf("not moved to the profile: wired %v path %s values %v", a.Wired, a.Path, vals)
	}
	if !strings.Contains(s.Notice, "codex -p magpie") {
		t.Fatalf("notice %q doesn't say to start codex -p magpie", s.Notice)
	}
	if b, _ := os.ReadFile(cfg); string(b) == "" || strings.Contains(string(b), "model = \"relay/m1\"") || !strings.Contains(string(b), "model = \"gpt-5.4\"") {
		t.Fatalf("config.toml isn't on the user's own model again:\n%s", b)
	}
}
