package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// agyCLIHome is a sandbox home with agy-cli added (the fake plugin, under
// agy-cli's id) or not, and two of its accounts, a@x.com first.
func agyCLIHome(t *testing.T, added bool) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Cleanup(func() { plugin.UseCached(nil) })
	plugin.UseCached(nil)
	if !added {
		t.Setenv("MAGPIE_BUN", "") // nothing here runs a plugin
		return
	}
	t.Setenv("MAGPIE_BUN", testenv.Bun(t))
	t.Setenv("FAKE_ID", provider.AgyCLIID)
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{
		"agy-cli":        map[string]any{"type": "api", "key": "agy", "metadata": map[string]any{"email": "a@x.com"}},
		"agy-cli#bbbbbb": map[string]any{"type": "api", "key": "agy:homeb0001", "metadata": map[string]any{"email": "b@x.com", "agyHome": "homeb0001"}},
	})
	if err := os.MkdirAll(filepath.Dir(plugin.AuthPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugin.AuthPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
}

// agy-cli's rows had "windows": [] and nothing more, which reads as a
// reading that failed (#1762): each says why there is none.
func TestAccountsAgyCLISaysWhyNoWindows(t *testing.T) {
	agyCLIHome(t, true)
	out, err := said(t, func() error { return accountsCmd([]string{"accounts", "agy-cli", "--json"}) })
	if err != nil {
		t.Fatal(err)
	}
	var rows []accountRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(rows) != 2 {
		t.Fatalf("rows %+v", rows)
	}
	for _, r := range rows {
		if len(r.Windows) != 0 || !strings.Contains(r.Error, "usage not read") {
			t.Fatalf("row %+v; want no windows and why", r)
		}
	}
}
