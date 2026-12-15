package cli

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// #10276: magpie group and magpie groups agree with provider.ResolveRoute for
// members served without appearing in provider.Served(): Codex's hidden
// codex-auto-review and a model typed for a provider with no picks and no
// fetched list (#2642). Models truly missing from a fetched list stay skipped.
func TestGroupCLIUnlistedServedMembers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("DSH_HOME", "")

	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	authJSON, _ := json.Marshal(map[string]any{
		"auth_mode": "chatgpt",
		"tokens": map[string]any{
			"id_token":      claims(map[string]any{"email": "dev@example.com"}),
			"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix(), "who": "acct-1"}),
			"refresh_token": "r-acct-1",
			"account_id":    "acct-1",
		},
	})
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "auth.json"), authJSON, 0o600); err != nil {
		t.Fatal(err)
	}

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"models":[` +
			`{"slug":"gpt-5.5","display_name":"GPT-5.5","visibility":"list","priority":13,"context_window":272000},` +
			`{"slug":"codex-auto-review","display_name":"Codex Auto Review","visibility":"hide","priority":43,"context_window":272000}]}`))
	}))
	defer up.Close()
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })

	codex, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := codex.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Custom provider with no picks and no fetched list (#2642).
	if err := provider.Save(provider.Provider{ID: "raw", Name: "Raw", Key: "k", Chat: "http://127.0.0.1:1/v1"}); err != nil {
		t.Fatal(err)
	}

	if err := provider.SaveGroup(provider.Group{
		ID:      "codex-auto-review",
		Name:    "AutoReview",
		Members: []string{"codex/codex-auto-review", "codex/gpt-gone"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{
		ID:      "typed-raw",
		Name:    "TypedRaw",
		Members: []string{"raw/typed-model"},
	}); err != nil {
		t.Fatal(err)
	}

	names := catalogByID()
	if _, inServed := names["codex/codex-auto-review"]; inServed {
		t.Fatal("fixture setup: codex/codex-auto-review should not appear in provider.Served()")
	}

	if label, ok := memberLabel("codex/codex-auto-review", names); !ok || !strings.Contains(label, "codex-auto-review") || !strings.Contains(label, codex.Name) {
		t.Fatalf("memberLabel(codex/codex-auto-review) = %q, %v", label, ok)
	}
	if label, ok := memberLabel("codex/gpt-gone", names); ok {
		t.Fatalf("memberLabel(codex/gpt-gone) = %q, true; want false", label)
	}
	if label, ok := memberLabel("raw/typed-model", names); !ok || label != "Raw · typed-model" {
		t.Fatalf("memberLabel(raw/typed-model) = %q, %v", label, ok)
	}

	g, err := findGroup("codex-auto-review")
	if err != nil {
		t.Fatal(err)
	}
	shown, err := stdoutOf(t, func() error { return showGroup(g) })
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(shown, "\n") {
		if strings.Contains(line, "codex/codex-auto-review") && (strings.Contains(line, "skipped") || strings.Contains(line, "not served")) {
			t.Errorf("showGroup marked codex/codex-auto-review skipped:\n%s", shown)
		}
		if strings.Contains(line, "codex/gpt-gone") && !strings.Contains(line, "skipped") {
			t.Errorf("showGroup failed to mark codex/gpt-gone skipped:\n%s", shown)
		}
	}

	rawGroup, err := findGroup("typed-raw")
	if err != nil {
		t.Fatal(err)
	}
	shownRaw, err := stdoutOf(t, func() error { return showGroup(rawGroup) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(shownRaw, "Raw · typed-model") || strings.Contains(shownRaw, "skipped") {
		t.Errorf("showGroup(typed-raw):\n%s", shownRaw)
	}

	listed, err := stdoutOf(t, groups)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(listed, "\n") {
		if strings.Contains(line, "AutoReview") && strings.Contains(line, "no member ready") {
			t.Errorf("groups marked AutoReview no member ready:\n%s", listed)
		}
		if strings.Contains(line, "TypedRaw") && (strings.Contains(line, "not served") || strings.Contains(line, "no member ready")) {
			t.Errorf("groups marked TypedRaw not served:\n%s", listed)
		}
	}
}
