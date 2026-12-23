package cli

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// sleepy_bin_cat on X: a model ChatGPT's list no longer has, named on the
// command line for the Codex subscription, is offered as one typed in the
// editor is; the picks a command leaves as they were aren't taken for
// typed ones (#4772).
func TestCodexModelNamedInTheCLIOffered(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("DSH_HOME", "")
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	auth, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":      claims(map[string]any{"email": "dev@example.com"}),
		"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
		"refresh_token": "r", "account_id": "acct-1"}})
	if err := os.WriteFile(filepath.Join(home, ".codex", "auth.json"), auth, 0o600); err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"models":[{"slug":"gpt-6-sol","display_name":"GPT-6-Sol","visibility":"list","priority":1,"context_window":272000}]}`))
	}))
	defer up.Close()
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	codex := func() *provider.Provider {
		t.Helper()
		p, err := provider.Find("codex")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, err := codex().Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	// picked while ChatGPT listed it
	if err := provider.SetModels("codex", []string{"gpt-5.5", "gpt-6-sol"}); err != nil {
		t.Fatal(err)
	}
	offered := func() (out []string) {
		for _, m := range codex().Exposed() {
			out = append(out, m.ID)
		}
		return out
	}
	for _, step := range []struct {
		args []string
		want []string
	}{
		{[]string{"provider", "models", "codex", "+gpt-5.6-sol"}, []string{"gpt-6-sol", "gpt-5.6-sol"}},
		{[]string{"provider", "models", "codex", "-gpt-5.6-sol"}, []string{"gpt-6-sol"}},
		{[]string{"provider", "models", "codex", "gpt-6-sol", "gpt-5.6-sol"}, []string{"gpt-6-sol", "gpt-5.6-sol"}},
		{[]string{"provider", "models", "codex", "+codex/gpt-5.5"}, []string{"gpt-6-sol", "gpt-5.6-sol", "gpt-5.5"}},
	} {
		if err := providerCmd(step.args); err != nil {
			t.Fatalf("%v: %v", step.args, err)
		}
		if got := offered(); !slices.Equal(got, step.want) {
			t.Fatalf("after %v offered %v, want %v", step.args, got, step.want)
		}
	}
}
