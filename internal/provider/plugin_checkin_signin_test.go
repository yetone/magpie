package provider

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// A check-in whose plugin says the sign-in expired marks that account,
// whether returned or thrown (#8626), as a refused request does
// A vendor failure says nothing about the sign-in, kept preserves a mark,
// and a renewal clears only the account it belongs to
func TestPluginCheckinTellsSignInState(t *testing.T) {
	bun := testenv.Bun(t)
	home := claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_CHECKIN", filepath.Join(home, "presses"))
	t.Cleanup(plugin.Settle)
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"ck-expired", "ck-expired-throw", "ck-throw", "ck-kept", "ck-renewed"} {
		if _, err := PluginAPIKey(ctx, "fakeco", 0, nil, key); err != nil {
			t.Fatal(err)
		}
	}
	pp := mustPlugin(t)
	credentials := map[string]string{}
	for key, auth := range plugin.Auths("fakeco") {
		credentials[key], _ = auth["key"].(string)
	}
	users := map[string]string{}
	for _, l := range pluginLogins(pp) {
		credential := credentials[l.acct.Key]
		users[l.User] = credential
		if credential == "ck-kept" || credential == "ck-renewed" {
			notePluginSaid(pp, l.acct.Key, "expired", 0)
		}
	}
	results := CheckInPlugins(ctx, "fakeco")
	if len(results) != 5 {
		t.Fatalf("check-ins: %+v", results)
	}
	plugin.Told()
	want := map[string]bool{"ck-expired": true, "ck-expired-throw": true, "ck-throw": false, "ck-kept": true, "ck-renewed": false}
	for _, l := range pluginLogins(pp) {
		credential := credentials[l.acct.Key]
		expired, ok := want[credential]
		if !ok {
			t.Fatalf("unexpected account: %+v", l)
		}
		if got := l.Lapsed != ""; got != expired {
			t.Errorf("%s needs sign-in = %v, want %v: %s", credential, got, expired, l.Lapsed)
		}
		delete(want, credential)
	}
	if len(want) != 0 {
		t.Fatalf("accounts missing: %v", want)
	}
	for _, r := range results {
		if strings.HasPrefix(users[r.User], "ck-expired") && (r.Outcome != CheckinFailed || !strings.Contains(r.Msg, "device token refresh was refused")) {
			t.Errorf("the check-in failure was lost: %+v", r)
		}
	}
}
