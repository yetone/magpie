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

// codexSignedIn is a home of t's own whose Codex is signed in to
// me@example.com.
func codexSignedIn(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("CODEX_HOME", "")
	t.Setenv("MAGPIE_BUN", "")
	t.Setenv("DSH_HOME", "")
	jwt := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	auth, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":      jwt(map[string]any{"email": "me@example.com"}),
		"access_token":  jwt(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
		"refresh_token": "r", "account_id": "acct-1"}})
	authPath := filepath.Join(home, ".codex", "auth.json")
	os.MkdirAll(filepath.Dir(authPath), 0o755)
	if err := os.WriteFile(authPath, auth, 0o600); err != nil {
		t.Fatal(err)
	}
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
}

// `magpie accounts auto-continue codex` turns on going on with a Codex task
// the used-up account stopped (AAAblwzw on X), says it is off outside
// switch-only, and never takes a flag or an unknown shape as the word.
func TestAccountsAutoContinue(t *testing.T) {
	codexSignedIn(t)
	run := func(args ...string) (string, error) {
		return said(t, func() error { return accountsCmd(append([]string{"accounts", "auto-continue"}, args...)) })
	}
	if out, err := run("codex"); err != nil || !strings.HasPrefix(out, "off") {
		t.Fatalf("before: %v %q", err, out)
	}
	if _, err := run("codex", "on"); err != nil || provider.CodexContinueOf() != "继续" {
		t.Fatalf("on: %v %q", err, provider.CodexContinueOf())
	}
	// outside switch-only it sends nothing, and says so
	if out, _ := run("codex"); !strings.HasPrefix(out, "off") || !strings.Contains(out, "switch-only codex on") {
		t.Fatalf("on without switch-only: %q", out)
	}
	if err := provider.SetSwitchOnly("codex", true); err != nil {
		t.Fatal(err)
	}
	if out, _ := run("codex"); !strings.HasPrefix(out, "on") || !strings.Contains(out, "继续") {
		t.Fatalf("on: %q", out)
	}
	if _, err := run("codex", "go on"); err != nil || provider.CodexContinueOf() != "go on" {
		t.Fatalf("a word of the user's: %v %q", err, provider.CodexContinueOf())
	}
	for _, bad := range [][]string{{"--help"}, {"codex", "--help"}, {"codex", "-x"}, {"claude", "on"}, {"codex", "on", "x"}, {}} {
		if _, err := run(bad...); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if provider.CodexContinueOf() != "go on" {
		t.Fatalf("a refused value was written: %q", provider.CodexContinueOf())
	}
	if _, err := run("codex", "off"); err != nil || provider.CodexContinueOf() != "" {
		t.Fatalf("off: %v %q", err, provider.CodexContinueOf())
	}
}

// `magpie accounts auto-switch codex soonest` has the sign-in go to the
// account whose week resets soonest (nidhogg1024 on X), in-order back to
// the list's; neither is there for agy, nor without switch-only.
func TestAccountsAutoSwitchSoonest(t *testing.T) {
	codexSignedIn(t)
	run := func(args ...string) (string, error) {
		return said(t, func() error { return accountsCmd(append([]string{"accounts", "auto-switch"}, args...)) })
	}
	next := func() string {
		t.Helper()
		p, err := provider.Find("codex")
		if err != nil {
			t.Fatal(err)
		}
		return p.SwitchNext
	}
	if _, err := run("codex", "soonest"); err == nil || next() != "" {
		t.Fatalf("without switch-only: %v %q", err, next())
	}
	if err := provider.SetSwitchOnly("codex", true); err != nil {
		t.Fatal(err)
	}
	if out, _ := run("codex"); !strings.HasPrefix(out, "on") || strings.Contains(out, "soonest") {
		t.Fatalf("before: %q", out)
	}
	if err := provider.SetAutoSwitch("codex", false); err != nil {
		t.Fatal(err)
	}
	if out, err := run("codex", "soonest"); err != nil || next() != provider.SwitchSoonest || !strings.Contains(out, "resets soonest") {
		t.Fatalf("soonest: %v %q %q", err, next(), out)
	}
	if out, _ := run("codex"); !strings.HasPrefix(out, "on") || !strings.Contains(out, "resets soonest") {
		t.Fatalf("it isn't on, or doesn't say so: %q", out)
	}
	for _, bad := range [][]string{{"codex", "--help"}, {"codex", "later"}, {"agy-cli", "soonest"}, {"agy-cli", "in-order"}, {"codex", "soonest", "x"}} {
		if _, err := run(bad...); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	// off and on again keep the order chosen
	if _, err := run("codex", "off"); err != nil || next() != provider.SwitchSoonest {
		t.Fatalf("off: %v %q", err, next())
	}
	if out, err := run("codex", "on"); err != nil || !strings.Contains(out, "resets soonest") {
		t.Fatalf("on: %v %q", err, out)
	}
	if out, err := run("codex", "in-order"); err != nil || next() != "" || strings.Contains(out, "soonest") {
		t.Fatalf("in-order: %v %q %q", err, next(), out)
	}
}
