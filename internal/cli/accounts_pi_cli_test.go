package cli

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// ErEbus on Discord: `magpie accounts pi <email>` signs Pi's own ChatGPT
// login in to a saved ChatGPT account, its other logins left as they are;
// `off` signs it out of it again. The one Codex is on isn't Pi's to have.
func TestAccountsPi(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("DSH_HOME", "")
	jwt := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	authPath := filepath.Join(home, ".codex", "auth.json")
	os.MkdirAll(filepath.Dir(authPath), 0o755)
	signIn := func(email, refresh string) {
		auth, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
			"id_token":      jwt(map[string]any{"email": email}),
			"access_token":  jwt(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
			"refresh_token": refresh, "account_id": "acct-" + email}})
		if err := os.WriteFile(authPath, auth, 0o600); err != nil {
			t.Fatal(err)
		}
		provider.ForgetAccounts()
		provider.Logins("codex")
	}
	t.Cleanup(provider.ForgetAccounts)
	signIn("me@example.com", "r")
	signIn("work@example.com", "r-work")

	piPath := filepath.Join(home, ".pi", "agent", "auth.json")
	old := provider.PiAuthPath
	provider.PiAuthPath = func() string { return piPath }
	t.Cleanup(func() { provider.PiAuthPath = old })
	os.MkdirAll(filepath.Dir(piPath), 0o700)
	if err := os.WriteFile(piPath, []byte(`{"anthropic":{"type":"api_key","key":"sk-ant-x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]map[string]any {
		var m map[string]map[string]any
		b, _ := os.ReadFile(piPath)
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		return m
	}

	if err := accountsCmd([]string{"accounts", "pi", "work@example.com"}); err == nil || !strings.Contains(err.Error(), "Codex is signed in") {
		t.Fatalf("Codex's own account given to Pi: %v", err)
	}
	if err := accountsCmd([]string{"accounts", "pi", "Me@Example.com"}); err != nil {
		t.Fatal(err)
	}
	m := read()
	if e := m["openai-codex"]; e["type"] != "oauth" || e["refresh"] != "r" || e["accountId"] != "acct-me@example.com" || m["anthropic"]["key"] != "sk-ant-x" {
		t.Fatalf("pi's auth.json %v", m)
	}
	if u, _ := provider.PiLogin(); u != "me@example.com" {
		t.Fatalf("PiLogin %q", u)
	}
	if err := accountsCmd([]string{"accounts", "pi"}); err != nil {
		t.Fatal(err)
	}
	if err := accountsCmd([]string{"accounts", "pi", "off"}); err != nil {
		t.Fatal(err)
	}
	m = read()
	if _, ok := m["openai-codex"]; ok || m["anthropic"]["key"] != "sk-ant-x" {
		t.Fatalf("pi's auth.json %v", m)
	}
	if u, _ := provider.PiLogin(); u != "" {
		t.Fatalf("PiLogin %q", u)
	}
	if err := accountsCmd([]string{"accounts", "pi", "a", "b"}); err == nil {
		t.Fatal("two accounts taken")
	}

	// Auto-switch & candidate pool subcommands
	if provider.PiAutoSwitchOn() {
		t.Fatal("PiAutoSwitchOn should default off")
	}
	if err := accountsCmd([]string{"accounts", "pi", "auto", "on"}); err != nil {
		t.Fatal(err)
	}
	if !provider.PiAutoSwitchOn() {
		t.Fatal("accounts pi auto on did not enable PiAutoSwitch")
	}
	if err := accountsCmd([]string{"accounts", "pi", "pool", "Me@Example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := provider.PiPool(); len(got) != 1 || got[0] != "me@example.com" {
		t.Fatalf("PiPool = %v, want [me@example.com]", got)
	}
	if err := accountsCmd([]string{"accounts", "pi", "next"}); err != nil {
		t.Fatal(err)
	}
	if u, _ := provider.PiLogin(); u != "me@example.com" {
		t.Fatalf("accounts pi next -> %q, want me@example.com", u)
	}
	if err := accountsCmd([]string{"accounts", "pi", "pool", "all"}); err != nil {
		t.Fatal(err)
	}
	if got := provider.PiPool(); len(got) != 0 {
		t.Fatalf("accounts pi pool all -> %v, want empty", got)
	}
	if err := accountsCmd([]string{"accounts", "pi", "auto", "off"}); err != nil {
		t.Fatal(err)
	}
	if provider.PiAutoSwitchOn() {
		t.Fatal("accounts pi auto off did not disable PiAutoSwitch")
	}
}
