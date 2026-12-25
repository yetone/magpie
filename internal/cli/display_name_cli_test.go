package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// name= on a subscription is the name the user gives it (VIDDsys39 on X):
// it was taken and thrown away. Its vendor's stays under it, and name=
// with nothing gives that back; a provider of keys is renamed as before.
func TestProviderSetSubscriptionName(t *testing.T) {
	groupsHome(t)
	dir := filepath.Join(os.Getenv("HOME"), ".codex")
	t.Setenv("CODEX_HOME", dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"auth_mode":"chatgpt","tokens":{"access_token":"name-test","account_id":"acct-name"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	name := func(id string) string {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		return p.Shown()
	}
	vendor := name("codex")
	for _, c := range []struct{ value, want string }{{"CX", "CX"}, {"", vendor}} {
		if out, err := runOut(t, "provider", "set", "codex", "name="+c.value); err != nil {
			t.Fatalf("name=%q: %v (%s)", c.value, err, out)
		}
		if n := name("codex"); n != c.want {
			t.Errorf("name=%q: it's %q, want %q", c.value, n, c.want)
		}
	}
	if out, err := runOut(t, "provider", "set", "a", "name=Mine"); err != nil || name("a") != "Mine" {
		t.Fatalf("a provider of keys: %q %v (%s)", name("a"), err, out)
	}
	out, err := runOut(t, "provider", "set", "codex", "name=mine")
	if err == nil || !strings.Contains(err.Error(), "taken") || name("codex") != vendor {
		t.Errorf("a name taken: %v (%s), it's %q", err, out, name("codex"))
	}
}
