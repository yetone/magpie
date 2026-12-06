package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// "Sign in again" on a plugin account's row signs in to that row: the GUI
// sends the row's user, and the sign-in is kept under that account when
// it is that account. WorkBuddy's sign-in again was added as a new account
// "31" beside its row by phone, which still said to sign in again
// (Yanzhongixuy on X). Here the account is in two rows already, as the
// user's was after that sign-in; the one signed in to again is kept, by
// its name, and the other goes.
func TestPluginSignInAgainKeepsItsRow(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_SAME", "1")
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	old := map[string]any{
		"fakeco":        map[string]any{"type": "oauth", "refresh": "r-dead1", "access": "a", "expires": 0, "accountId": "17100571056", "uid": "u1"},
		"fakeco#bbbbbb": map[string]any{"type": "oauth", "refresh": "r-31", "access": "a", "expires": 0, "accountId": "31@fake", "uid": "u1"},
	}
	b, _ := json.Marshal(old)
	if err := os.MkdirAll(filepath.Dir(plugin.AuthPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugin.AuthPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if k := PluginAccountKey("fakeco", "31@fake"); k != "fakeco#bbbbbb" {
		t.Fatalf("PluginAccountKey = %q", k)
	}
	if k := PluginAccountKey("fakeco", "nobody"); k != "" {
		t.Fatalf("PluginAccountKey(nobody) = %q", k)
	}

	st, err := StartPluginSignInWith("fakeco", 1, map[string]string{"where": "work", "team": "nick/u1"}, SignInOptions{User: "31@fake"})
	if err != nil {
		t.Fatal(err)
	}
	if err := SubmitSignInCallback(st.ID, "good"); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if st, _ = SignInStatus(st.ID); st.State != "waiting" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.State != "done" || st.User != "31@fake" {
		t.Fatalf("after the code: %+v", st)
	}
	var m map[string]map[string]any
	b, _ = os.ReadFile(plugin.AuthPath())
	json.Unmarshal(b, &m)
	if len(m) != 1 || m["fakeco#bbbbbb"]["refresh"] != "r-nick/u1" || m["fakeco#bbbbbb"]["accountId"] != "31@fake" {
		t.Fatalf("saved %v", m)
	}
}
