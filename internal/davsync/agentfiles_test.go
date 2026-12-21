package davsync

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/backup"
)

// The agents' own settings in sync (@Elizabe38532427 on X): with the
// switch on, a computer joining gets the other's Claude Code and Codex
// settings key by key, keeps its own keys and magpie's, and its own go to
// the other, so both end with the union; nothing magpie writes or any
// key goes up. A computer with it off neither sends nor takes them, and
// leaves the server's as they are.
func TestSyncAgentFiles(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", AgentFiles: true}
	now := func(t *testing.T) {
		t.Helper()
		if err := Now(context.Background()); err != nil {
			t.Fatal(err)
		}
		if v := Status(); v.Error != "" {
			t.Fatalf("sync: %s", v.Error)
		}
	}
	write := func(t *testing.T, p, s string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	doc := func(t *testing.T, p string) map[string]any {
		t.Helper()
		var m map[string]any
		raw, _ := os.ReadFile(p)
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("%s: %v\n%s", p, err, raw)
		}
		return m
	}
	allow := func(m map[string]any) string {
		p, _ := m["permissions"].(map[string]any)
		j, _ := json.Marshal(p["allow"])
		return string(j)
	}
	server := func(t *testing.T) backup.Bundle {
		t.Helper()
		b, err := backup.Open(fake.files["/dav/magpie/magpie.magpie-backup"], "correct horse")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	a, b := newComputer(t), newComputer(t)
	a.use(t)
	aClaude := filepath.Join(string(a), ".claude", "settings.json")
	write(t, aClaude, `{"theme": "dark", "permissions": {"allow": ["Bash(ls:*)"]}, "model": "opus",
		"env": {"ANTHROPIC_BASE_URL": "http://127.0.0.1:3425", "ANTHROPIC_AUTH_TOKEN": "sk-secret"}}`)
	write(t, filepath.Join(string(a), ".codex", "config.toml"), "model = \"gpt-5\"\napproval_policy = \"on-request\"\n")
	write(t, filepath.Join(string(a), ".codex", "auth.json"), `{"OPENAI_API_KEY": "sk-proj-secret"}`)
	write(t, filepath.Join(string(a), ".omp", "agent", "config.yml"), "theme: nord\nmodelRoles:\n  default: magpie/deepseek/v4-pro\n")
	Configure(cfg)
	now(t)
	sealed := server(t)
	if sealed.AgentFiles == nil || len(*sealed.AgentFiles) != 3 {
		t.Fatalf("the server's agents' settings: %+v", sealed.AgentFiles)
	}
	j, _ := json.Marshal(sealed.AgentFiles)
	for _, gone := range []string{"opus", "gpt-5", "3425", "sk-", "env", "OPENAI_API_KEY"} {
		if strings.Contains(string(j), gone) {
			t.Errorf("%q went to the server: %s", gone, j)
		}
	}

	b.use(t)
	bClaude := filepath.Join(string(b), ".claude", "settings.json")
	bCodex := filepath.Join(string(b), ".codex", "config.toml")
	bOmp := filepath.Join(string(b), ".omp", "agent", "config.yml")
	write(t, bClaude, `{"permissions": {"allow": ["Bash(git:*)"]}, "model": "sonnet", "spinnerTipsEnabled": false}`)
	write(t, bCodex, "model = \"o3\"\n")
	write(t, bOmp, "modelRoles:\n  default: anthropic/claude-opus-5\nbash:\n  timeout: 60\n")
	Configure(cfg)
	now(t)
	m := doc(t, bClaude)
	if m["theme"] != "dark" || m["model"] != "sonnet" || m["spinnerTipsEnabled"] != false || allow(m) != `["Bash(git:*)","Bash(ls:*)"]` {
		t.Errorf("b's settings.json after joining: %v", m)
	}
	if _, ok := m["env"]; ok {
		t.Errorf("a's env reached b: %v", m)
	}
	if s, _ := os.ReadFile(bCodex); !strings.Contains(string(s), `model = "o3"`) || !strings.Contains(string(s), `approval_policy = "on-request"`) {
		t.Errorf("b's config.toml after joining:\n%s", s)
	}
	if s, _ := os.ReadFile(bOmp); !strings.Contains(string(s), "anthropic/claude-opus-5") || !strings.Contains(string(s), "theme: nord") || !strings.Contains(string(s), "timeout: 60") || strings.Contains(string(s), "v4-pro") {
		t.Errorf("b's omp config.yml after joining:\n%s", s)
	}
	// b's own went up with a's
	j, _ = json.Marshal(server(t).AgentFiles)
	if !strings.Contains(string(j), "spinnerTipsEnabled") || !strings.Contains(string(j), "Bash(git:*)") {
		t.Errorf("b's own didn't go up: %s", j)
	}

	// a gets b's, keeping its own model and wiring
	a.use(t)
	now(t)
	m = doc(t, aClaude)
	if m["model"] != "opus" || m["spinnerTipsEnabled"] != false || allow(m) != `["Bash(ls:*)","Bash(git:*)"]` {
		t.Errorf("a's settings.json after b joined: %v", m)
	}
	if env, _ := m["env"].(map[string]any); env["ANTHROPIC_AUTH_TOKEN"] != "sk-secret" {
		t.Errorf("a's own env: %v", m["env"])
	}

	// both the same now: nothing more goes up
	puts := fake.puts
	now(t)
	b.use(t)
	now(t)
	a.use(t)
	now(t)
	if fake.puts != puts {
		t.Errorf("the union went up again (%d puts)", fake.puts-puts)
	}

	// a change on b reaches a
	write(t, bClaude, strings.Replace(string(must(os.ReadFile(bClaude))), `"dark"`, `"light"`, 1))
	b.use(t)
	now(t)
	a.use(t)
	now(t)
	if m = doc(t, aClaude); m["theme"] != "light" {
		t.Errorf("a's theme after b changed it: %v", m["theme"])
	}

	// a computer with it off: its own stay, and the server's are kept
	c := newComputer(t)
	c.use(t)
	cClaude := filepath.Join(string(c), ".claude", "settings.json")
	write(t, cClaude, `{"theme": "auto"}`)
	off := cfg
	off.AgentFiles = false
	Configure(off)
	now(t)
	if s, _ := os.ReadFile(cClaude); string(s) != `{"theme": "auto"}` {
		t.Errorf("c's settings.json with it off: %s", s)
	}
	if b := server(t); b.AgentFiles == nil || len(*b.AgentFiles) != 3 {
		t.Errorf("the server's after c synced: %+v", b.AgentFiles)
	}
	if _, ok := hashes(backup.Bundle{})[agentFilesPart]; ok {
		t.Error("a bundle without them hashes them")
	}
}
