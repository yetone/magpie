package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// xuanwo on X: reading agy's usage puts the account at risk, several
// developers said. magpie asks the agy-cli plugin for no account's usage
// on its own: not for an account row, a usage card or routing. Switch
// automatically, which the user turns on, reads it, and so does a refresh
// the user asks for (agy_asked_test.go).
func TestAgyUsageNotAsked(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_ID", agyCLIID)
	var asked atomic.Int32
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Write([]byte("Antigravity Pro"))
	}))
	defer vendor.Close()
	t.Setenv("FAKE_USAGE", vendor.URL)
	t.Cleanup(plugin.Settle)
	forget := func() {
		loginUsageCache.Lock()
		loginUsageCache.m, loginUsageCache.pending = nil, nil
		loginUsageCache.Unlock()
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
	}
	forget()
	t.Cleanup(forget)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	const user = "agy@fake"
	k, err := plugin.Import(ctx, agyCLIID, map[string]any{"type": "oauth", "refresh": "r", "access": "a", "expires": 9e15, "accountId": user})
	if err != nil {
		t.Fatal(err)
	}
	saveLogins(t, savedLogin{Agent: "plugin:" + agyCLIID, User: user, Home: k, On: true})
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if pp, ok := pluginOfAgent(agyCLIID); !ok || !pp.Usage || !pp.SignedIn {
		t.Fatalf("the agy-cli plugin: %+v, %v", pp, ok)
	}

	for _, agent := range []string{agyCLIID, "plugin:" + agyCLIID} {
		if u := LoginUsage(ctx, agent); len(u) != 0 {
			t.Errorf("%s: usage read %+v", agent, u)
		}
	}
	// its card says it is read when the user refreshes it (agy_asked.go)
	for _, q := range fetchSubscriptionUsage(ctx) {
		if q.Provider == agyCLIID && (q.Error != errAgyNotAsked.Error() || len(q.Windows) != 0) {
			t.Errorf("a usage card for agy-cli: %+v", q)
		}
	}
	if q := loginReading(ctx, Login{Agent: "plugin:" + agyCLIID, User: user}).read; q.Error != errUsageWithheld {
		t.Errorf("a reading asked for anyway: %+v", q)
	}
	if n := asked.Load(); n != 0 {
		t.Fatalf("agy's usage was asked %d times", n)
	}
	// the menu bar names a card ticked before (plugins#1761)
	if name, ok := UsageWithheldCard(PluginID(agyCLIID)); !ok || name == "" {
		t.Errorf("UsageWithheldCard(agy-cli) = %q, %v", name, ok)
	}
	if _, ok := UsageWithheldCard("claude"); ok {
		t.Error("UsageWithheldCard(claude): magpie reads Claude's usage")
	}

	// Switch automatically's own reading, of the account agy is on, with
	// an agy-cli that reads it with agy -p /usage alone
	forget()
	oldVersion := agyPluginVersion
	agyPluginVersion = func(plugin.Provider) string { return agyPrintOnlyMin }
	t.Cleanup(func() { agyPluginVersion = oldVersion })
	q, ok := someLoginUsage(agySwitchReading(ctx), agyCLIID, user)[user]
	if !ok || q.Error != "" || q.Plan != "Antigravity Pro" || asked.Load() != 1 {
		t.Fatalf("Switch automatically's reading: %+v, %v; asked %d", q, ok, asked.Load())
	}
	// and it is its own: the account row still reads nothing
	if u := LoginUsage(ctx, agyCLIID); len(u) != 0 || asked.Load() != 1 {
		t.Fatalf("after the switch's reading: %+v; asked %d", u, asked.Load())
	}
}

// `magpie accounts` says why an Antigravity account has no windows
// (#1762): agy-cli's usage is read only when the user asks (agy_asked.go),
// Switch by itself reads it and logs why it didn't switch, and the retired
// built-in's accounts, with no plugin of their own, serve nothing. Another
// provider's says nothing.
func TestUsageUnreadSaysWhy(t *testing.T) {
	agyWorld(t, true)
	for _, agent := range []string{agyCLIID, "plugin:" + agyCLIID} {
		if got := UsageUnread(agent); !strings.Contains(got, "magpie quota refresh agy-cli") || strings.Contains(got, "app.log") {
			t.Fatalf("UsageUnread(%q) = %q", agent, got)
		}
	}
	if err := SetAutoSwitch(agyCLIID, true); err != nil {
		t.Fatal(err)
	}
	if got := UsageUnread(agyCLIID); !strings.Contains(got, "app.log") {
		t.Fatalf("UsageUnread with Switch by itself on = %q", got)
	}
	if got := UsageUnread("antigravity"); !strings.Contains(got, "retired") || !strings.Contains(got, "magpie accounts agy-cli") {
		t.Fatalf("UsageUnread(antigravity) = %q", got)
	}
	for _, agent := range []string{"codex", "claude", "gemini"} {
		if got := UsageUnread(agent); got != "" {
			t.Fatalf("UsageUnread(%q) = %q", agent, got)
		}
	}
	// the withdrawn plugin's accounts are its own, and withheld as agy-cli's
	const withdrawn = "@magpie-community/opencode-antigravity-auth"
	b, _ := json.Marshal(map[string]any{"plugins": []map[string]any{{"spec": agyCLIPackage}, {"spec": withdrawn}}})
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	plugin.UseCached([]plugin.Provider{{ID: agyCLIID, Name: "Antigravity CLI", Spec: agyCLIPackage}, {ID: "antigravity", Name: "Antigravity", Spec: withdrawn}})
	if got := UsageUnread("antigravity"); !strings.Contains(got, "usage not read") {
		t.Fatalf("UsageUnread(antigravity) with its plugin = %q", got)
	}
}
