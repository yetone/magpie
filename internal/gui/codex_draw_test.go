package gui

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
)

// drawSandbox is a home with Codex and Claude Code in it.
func drawSandbox(t *testing.T) (codex string) {
	t.Helper()
	home := sandboxHome(t)
	t.Cleanup(provider.ForgetAccounts)
	codex = filepath.Join(home, ".codex")
	if err := os.MkdirAll(codex, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	return codex
}

// installCodex puts a codex on the PATH, with a config file: a folder alone
// is what an uninstall leaves, which the library gives nothing to.
func installCodex(t *testing.T, codex string) {
	t.Helper()
	bin, name := t.TempDir(), "codex"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for path, text := range map[string]string{
		filepath.Join(bin, name):            "#!/bin/sh\necho codex-cli 0.180.0\n",
		filepath.Join(codex, "config.toml"): "model = \"gpt-5\"\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
}

// Codex signed in to a Free ChatGPT account has no image tool of its own
// (xiaoxiaofeihh on X): the settings say how it stands with Magpie Image,
// and only then. The click gives it to Codex, the other agents keep what
// they have, and one switched off in the Library stays off.
func TestCodexDrawOnAFreeAccount(t *testing.T) {
	codex := drawSandbox(t)
	mode := map[string]any{"auth_mode": "chatgpt"}
	signIn := func(plan string) {
		t.Helper()
		jwt := func(claims any) string {
			b, _ := json.Marshal(claims)
			return "e30." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
		}
		who := map[string]any{"chatgpt_account_id": "acct-1"}
		if plan != "" {
			who["chatgpt_plan_type"] = plan
		}
		mode["tokens"] = map[string]any{
			"id_token":     jwt(map[string]any{"email": "me@example.com", "https://api.openai.com/auth": who}),
			"access_token": jwt(map[string]any{"exp": time.Now().Add(24 * time.Hour).Unix()}), "refresh_token": "r", "account_id": "acct-1",
		}
		b, _ := json.Marshal(mode)
		if err := os.WriteFile(filepath.Join(codex, "auth.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		provider.ForgetAccounts()
	}
	call := func(method, path string) (int, string, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader("{}")))
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		says, _ := out["codexNoDraw"].(string)
		return rec.Code, says, out
	}
	says := func() string { t.Helper(); _, s, _ := call("GET", "/api/settings"); return s }
	config := func() string { b, _ := os.ReadFile(filepath.Join(codex, "config.toml")); return string(b) }
	has := func(agent string) string {
		t.Helper()
		at, err := library.SelfDrawing(agent)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}

	for _, plan := range []string{"plus", "go", ""} {
		signIn(plan)
		if got := says(); got != "" {
			t.Errorf("plan %q: %q, want nothing said", plan, got)
		}
	}
	// on an API key Codex has its image tool, whatever account its file
	// still holds
	mode = map[string]any{"auth_mode": "apikey", "OPENAI_API_KEY": "sk-made-up"}
	signIn("free")
	if got := says(); got != "" {
		t.Errorf("on an API key: %q, want nothing said", got)
	}
	mode = map[string]any{"auth_mode": "chatgpt"}
	os.Remove(filepath.Join(codex, "auth.json"))
	provider.ForgetAccounts()
	if got := says(); got != "" {
		t.Errorf("not signed in: %q, want nothing said", got)
	}

	signIn("free")
	if got := says(); got != "add" {
		t.Fatalf("Free without Magpie Image: %q, want add", got)
	}
	// another agent has it already, which isn't Codex's having it
	if _, err := library.InstallServer("magpie-image", nil, []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	if got := says(); got != "add" {
		t.Fatalf("Free with it on another agent: %q, want add", got)
	}
	if strings.Contains(config(), "magpie-image") {
		t.Fatal("given to Codex before any click")
	}
	// a Codex magpie doesn't find here isn't given it, and the click says so
	if code, _, out := call("POST", "/api/settings/codex-draw"); code < 400 || says() != "add" {
		t.Fatalf("with no Codex here the click answered %d %v", code, out)
	}
	installCodex(t, codex)
	if code, got, out := call("POST", "/api/settings/codex-draw"); code != 200 || got != "on" {
		t.Fatalf("the click: %d %q %v", code, got, out["error"])
	}
	if !strings.Contains(config(), "magpie-image") {
		t.Fatalf("Codex's config.toml doesn't have it:\n%s", config())
	}
	if got := has("claude"); got != "on" {
		t.Fatalf("Claude Code: %q, want on: Codex's click took it away", got)
	}
	// the user's own switch in the Library isn't turned by this one
	if _, err := library.ServerOn("magpie-image", false); err != nil {
		t.Fatal(err)
	}
	if got := says(); got != "off" {
		t.Errorf("switched off in the Library: %q, want off", got)
	}
	if code, _, _ := call("POST", "/api/settings/codex-draw"); code < 400 || says() != "off" {
		t.Errorf("a click turned on what the Library has off: %d %q", code, says())
	}
	// on a paid plan nothing is said, whatever the Library has
	signIn("plus")
	if got := says(); got != "" {
		t.Errorf("Plus: %q, want nothing said", got)
	}
}

// With nothing in the library, the click adds Magpie Image for Codex alone.
func TestCodexDrawAddsForCodexAlone(t *testing.T) {
	installCodex(t, drawSandbox(t))
	if _, err := library.GiveSelfDrawing("codex"); err != nil {
		t.Fatal(err)
	}
	for agent, want := range map[string]string{"codex": "on", "claude": "add"} {
		if at, err := library.SelfDrawing(agent); at != want || err != nil {
			t.Errorf("%s: %q %v, want %s", agent, at, err, want)
		}
	}
}
