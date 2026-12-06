package gui

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Paseo is on the page once ~/.paseo is there, with magpie to put in its
// Claude model picker (@TheMist016 on X).
func TestStateListsPaseo(t *testing.T) {
	home := sandboxHome(t)
	t.Setenv("PASEO_HOME", "")
	find := func() *agentJSON {
		for _, a := range state().Agents {
			if a.ID == "paseo" {
				return &a
			}
		}
		return nil
	}
	if find() != nil {
		t.Fatal("listed with no ~/.paseo")
	}
	os.MkdirAll(filepath.Join(home, ".paseo"), 0o755)
	a := find()
	if a == nil {
		t.Fatal("Paseo not listed")
	}
	if a.Name != "Paseo" || len(a.Fields) != 1 || a.Fields[0].Key != "provider" || a.Fields[0].Options[0].Value != "magpie" {
		t.Fatalf("Paseo: %+v", a)
	}
	if a.MenuIn != "" || a.MenuOff {
		t.Errorf("not connected, yet says where its models are: %+v", a)
	}
	// connected, its row says the models are in Claude Code's menu, and
	// that Claude is off where Paseo has it off (BoYanZh, #9088)
	path := filepath.Join(home, ".paseo", "config.json")
	for _, c := range []struct {
		claude string
		off    bool
	}{{``, false}, {`"enabled":true,`, false}, {`"enabled":false,`, true}} {
		os.WriteFile(path, []byte(`{"agents":{"providers":{"claude":{`+c.claude+`"additionalModels":[{"id":"x/y","label":"Y","description":"`+provider.ViaMagpie+`"}]}}}}`), 0o600)
		a = find()
		if !a.Wired || a.MenuIn != "Claude Code" || a.MenuOff != c.off {
			t.Errorf("claude {%s}: wired %v, menuIn %q, menuOff %v", c.claude, a.Wired, a.MenuIn, a.MenuOff)
		}
	}
}

// Connected while Claude Code here isn't, Paseo's row is told Claude
// Code's id, for it to say that the models in Paseo's Claude Code menu
// answer /login until Claude Code is connected, and to connect it with
// Claude Code's own connect; never once it is (BoYanZh on Discord).
func TestStatePaseoSaysConnectClaudeCode(t *testing.T) {
	home := sandboxHome(t)
	t.Setenv("PASEO_HOME", "")
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, ".paseo"), 0o755)
	row := func(id string) agentJSON {
		t.Helper()
		for _, a := range state().Agents {
			if a.ID == id {
				return a
			}
		}
		t.Fatalf("%s not listed", id)
		return agentJSON{}
	}
	h := Handler(nil, nil)
	post := func(path string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader("{}")))
		if rec.Code != 200 {
			t.Fatalf("%s %d %s", path, rec.Code, rec.Body)
		}
	}
	post("/api/agents/connect/paseo")
	if p := row("paseo"); !p.Wired {
		t.Fatal("Paseo not connected")
	}
	cfg := filepath.Join(home, ".claude", "settings.json")
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte(`{}`), 0o600)
	if p := row("paseo"); p.MenuConnect != "claude" {
		t.Fatalf("Claude Code here and not connected: menuConnect %q", p.MenuConnect)
	}
	if c := row("claude"); c.Wired {
		t.Fatal("Claude Code connected along with Paseo")
	}
	post("/api/agents/disconnect/paseo")
	if p := row("paseo"); p.Wired || p.MenuConnect != "" {
		t.Fatalf("Paseo not connected: wired %v, menuConnect %q", p.Wired, p.MenuConnect)
	}
	post("/api/agents/connect/paseo")
	if p := row("paseo"); p.MenuConnect != "claude" {
		t.Fatalf("Paseo connected again: menuConnect %q", p.MenuConnect)
	}
	post("/api/agents/connect/claude")
	if c, p := row("claude"), row("paseo"); !c.Wired || p.MenuConnect != "" {
		t.Fatalf("Claude Code connected: wired %v, Paseo's menuConnect %q", c.Wired, p.MenuConnect)
	}
}
