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

// magpie provider account-cap caps a subscription account at a share of
// each usage window (70, 70%), off lifts it; a share out of 1–99, an
// account the subscription hasn't, or a provider with keys is an error.
func TestAccountCapCmd(t *testing.T) {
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
	auth, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":      jwt(map[string]any{"email": "me@example.com"}),
		"access_token":  jwt(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
		"refresh_token": "r", "account_id": "acct-1"}})
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	if err := os.WriteFile(filepath.Join(home, ".codex", "auth.json"), auth, 0o600); err != nil {
		t.Fatal(err)
	}
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)

	if err := providerCmd([]string{"provider", "account-cap", "codex", "Me@Example.com", "70%"}); err != nil {
		t.Fatal(err)
	}
	if c := provider.AccountCapOf("codex", "me@example.com"); c != 70 {
		t.Fatalf("cap %v", c)
	}
	// shown, for one account or all
	for _, args := range [][]string{{"provider", "account-cap", "codex"}, {"provider", "account-cap", "codex", "me@example.com"}} {
		if err := providerCmd(args); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"0.05", "99.95", "150", "lots"} {
		if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", bad}); err == nil {
			t.Fatalf("%s taken", bad)
		}
	}
	if c := provider.AccountCapOf("codex", "me@example.com"); c != 70 {
		t.Fatalf("a refused share changed the cap to %v", c)
	}
	if err := providerCmd([]string{"provider", "account-cap", "codex", "nobody@example.com", "50"}); err == nil {
		t.Fatal("an account it hasn't was capped")
	}
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "off"}); err != nil {
		t.Fatal(err)
	}
	if c := provider.AccountCapOf("codex", "me@example.com"); c != 0 {
		t.Fatalf("off left %v", c)
	}
	// one decimal place (dzxx on Discord): 99.9, 99,5 with a comma, and
	// said back as set, never "99" or "99.0"
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "99.9%"}); err != nil {
		t.Fatal(err)
	}
	if c := provider.AccountCapOf("codex", "me@example.com"); c != 99.9 {
		t.Fatalf("99.9%% read as %v", c)
	}
	if out, err := stdoutOf(t, func() error {
		return providerCmd([]string{"provider", "account-cap", "codex", "me@example.com"})
	}); err != nil || !strings.Contains(out, "capped at 99.9% of each usage window") {
		t.Fatalf("shown as %q (%v)", out, err)
	}
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "--window", "Weekly", "99,5"}); err != nil {
		t.Fatal(err)
	}
	if out, err := stdoutOf(t, func() error {
		return providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "--window", "weekly"})
	}); err != nil || !strings.Contains(out, "capped at 99.5%") {
		t.Fatalf("the week shown as %q (%v)", out, err)
	}
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "70"}); err != nil {
		t.Fatal(err)
	}
	if out, _ := stdoutOf(t, func() error {
		return providerCmd([]string{"provider", "account-cap", "codex", "me@example.com"})
	}); !strings.Contains(out, "capped at 70% of each usage window") {
		t.Fatalf("a whole cap shown as %q", out)
	}
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "--window", "weekly", "default"}); err != nil {
		t.Fatal(err)
	}
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "off"}); err != nil {
		t.Fatal(err)
	}
	// a window's own (willz on Discord): the five hours at 50%, the week
	// with none, then back to the account's
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "--window", "5 Hours", "50%"}); err != nil {
		t.Fatal(err)
	}
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "--window=Weekly", "none"}); err != nil {
		t.Fatal(err)
	}
	c := provider.AccountCapsOf("codex", "me@example.com")
	if five, _ := c.Of("5 hours"); five != 50 || c.Windows["weekly"] != 100 || c.All != 0 {
		t.Fatalf("window caps %+v", c)
	}
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "--window", "5 hours"}); err != nil {
		t.Fatal(err) // shown
	}
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "--window", "5 hours", "lots"}); err == nil {
		t.Fatal("a window's share of lots taken")
	}
	if err := providerCmd([]string{"provider", "account-cap", "codex", "--window", "5 hours"}); err == nil {
		t.Fatal("a window with no account taken")
	}
	for _, w := range []string{"5 hours", "weekly"} {
		if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "--window", w, "default"}); err != nil {
			t.Fatal(err)
		}
	}
	if c := provider.AccountCapsOf("codex", "me@example.com"); c.Windows != nil {
		t.Fatalf("default left %+v", c)
	}
	// a fixed amount of a window's unit (9won_25273 on Discord): 300
	// credits a day, then off; a bad amount, or one with no window, refused
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "--window", "Daily credits", "--amount", "1,000"}); err != nil {
		t.Fatal(err)
	}
	if c := provider.AccountCapsOf("codex", "me@example.com"); c.Amounts["daily credits"] != 1000 {
		t.Fatalf("amount %+v", c)
	}
	for _, bad := range [][]string{{"--window", "Daily credits", "--amount", "-3"}, {"--window", "Daily credits", "--amount", "lots"}, {"--amount", "300"}, {"--window", "Daily credits", "--amount", "300", "50"}} {
		if err := providerCmd(append([]string{"provider", "account-cap", "codex", "me@example.com"}, bad...)); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
	if c := provider.AccountCapsOf("codex", "me@example.com"); c.Amounts["daily credits"] != 1000 {
		t.Fatalf("a refused amount changed it: %+v", c)
	}
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "--window=Daily credits", "--amount=off"}); err != nil {
		t.Fatal(err)
	}
	if c := provider.AccountCapsOf("codex", "me@example.com"); c.Amounts != nil {
		t.Fatalf("off left %+v", c)
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k1", Chat: "http://127.0.0.1:1/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := providerCmd([]string{"provider", "account-cap", "relay", "k1", "50"}); err == nil {
		t.Fatal("a key provider was capped")
	}
}

// --window <name> pace keeps a window to its pace (chet030714 on X), beside
// the share set on it, and no-pace no longer; the listing and the pool say
// so. A pace is one window's: without --window it is refused, with what to
// type.
func TestAccountCapPaceCmd(t *testing.T) {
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
	auth, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":      jwt(map[string]any{"email": "me@example.com"}),
		"access_token":  jwt(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
		"refresh_token": "r", "account_id": "acct-1"}})
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	if err := os.WriteFile(filepath.Join(home, ".codex", "auth.json"), auth, 0o600); err != nil {
		t.Fatal(err)
	}
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	run := func(args ...string) string {
		t.Helper()
		out, err := stdoutOf(t, func() error { return providerCmd(append([]string{"provider"}, args...)) })
		if err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		return out
	}

	run("account-cap", "codex", "me@example.com", "--window", "Weekly", "pace")
	c := provider.AccountCapsOf("codex", "me@example.com")
	if !c.Paced("weekly") || c.Paced("5 hours") || c.HoldsAt() {
		t.Fatalf("set as %+v", c)
	}
	if out := run("account-cap", "codex"); !strings.Contains(out, "weekly · kept to its pace") || !strings.Contains(out, "no cap on its other windows") {
		t.Fatalf("listed as %s", out)
	}
	if out := run("pool", "codex"); !strings.Contains(out, "capped on some windows") {
		t.Fatalf("the pool says %s", out)
	}
	run("account-cap", "codex", "me@example.com", "--window=weekly", "90")
	if out := run("account-cap", "codex"); !strings.Contains(out, "weekly · capped at 90%") || !strings.Contains(out, "weekly · kept to its pace") {
		t.Fatalf("with a share, listed as %s", out)
	}
	err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "pace"})
	if err == nil || !strings.Contains(err.Error(), "--window weekly pace") {
		t.Fatalf("with no window: %v", err)
	}
	if err := providerCmd([]string{"provider", "account-cap", "codex", "me@example.com", "--window", "weekly", "paced"}); err == nil || !strings.Contains(err.Error(), "no-pace") {
		t.Fatalf("a word it doesn't know: %v", err)
	}
	run("account-cap", "codex", "me@example.com", "--window", "weekly", "no-pace")
	if c := provider.AccountCapsOf("codex", "me@example.com"); c.Paces != nil || c.Window("weekly") != 90 {
		t.Fatalf("no-pace left %+v", c)
	}
}
