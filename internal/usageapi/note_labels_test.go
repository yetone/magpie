package usageapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// quentin_hsu on X: the Usage page's accounts, and a model's row split
// by the account that answered, name the account as the user named it;
// Named says the name is the user's, for the page to show the vendor's
// beside it.
func TestUsageNamesRenamedAccounts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	if err := os.MkdirAll(filepath.Dir(provider.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(provider.Path(), []byte(`{"providers":[{"id":"codex","accountNames":{"dee@example.com":"work"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := stateOf(usage.Summary{
		Models: []usage.Group{
			{ID: "codex/gpt-5 @ dee@example.com", Provider: "codex", Model: "gpt-5", Host: "dee@example.com"},
			{ID: "codex/gpt-5 @ api.example.com", Provider: "codex", Model: "gpt-5", Host: "api.example.com"},
		},
		Accounts: []usage.Group{
			{ID: "codex@dee@example.com", Provider: "codex", Account: "dee@example.com"},
			{ID: "codex@other@example.com", Provider: "codex", Account: "other@example.com"},
		},
	})
	if len(s.Models) != 2 || !strings.HasSuffix(s.Models[0].Sub, " · work") || !strings.HasSuffix(s.Models[1].Sub, " · api.example.com") {
		t.Fatalf("models' subs %q, %q", s.Models[0].Sub, s.Models[1].Sub)
	}
	if len(s.Accounts) != 2 || s.Accounts[0].Name != "work" || !s.Accounts[0].Named || s.Accounts[1].Name != "other@example.com" || s.Accounts[1].Named {
		t.Fatalf("accounts %+v", s.Accounts)
	}
}
