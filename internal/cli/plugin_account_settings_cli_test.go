package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// pluginAccountSettingsFixture is a cached plugin with two invented API
// sign-ins, named as a plugin names them ("API key …57c6"), so the CLI's
// real settings writes run without a plugin host or a vendor.
func pluginAccountSettingsFixture(t *testing.T, secondName string) *provider.Provider {
	t.Helper()
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	spec := filepath.Join(home, "account-settings-plugin")
	dir := filepath.Dir(plugin.AuthPath())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path string, value any) {
		t.Helper()
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "plugins.json"), map[string]any{
		"plugins": []map[string]string{{"spec": spec}},
	})
	write(plugin.AuthPath(), map[string]any{
		"account-fixture": map[string]string{"type": "api", "key": strings.Repeat("x", 12) + "57c6"},
		"account-fixture#second": map[string]string{
			"type": "api", "key": strings.Repeat("y", 12) + "e0fb", "accountId": secondName,
		},
	})
	plugin.UseCached([]plugin.Provider{{
		ID: "account-fixture", Name: "Account fixture", Spec: spec,
		Models: []plugin.Model{{ID: "small", NPM: "@ai-sdk/openai-compatible"}},
	}})
	t.Cleanup(func() { plugin.UseCached(nil) })
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	p, err := provider.Find("account-fixture")
	if err != nil {
		t.Fatal(err)
	}
	if !p.IsPlugin() || len(p.AccountIDs()) != 2 {
		t.Fatal("the fixture did not list two plugin accounts")
	}
	return p
}

func TestPluginAccountSettingsListIDs(t *testing.T) {
	p := pluginAccountSettingsFixture(t, "")
	for _, command := range []string{"account-concurrency", "account-cap", "account-models", "account-weight"} {
		t.Run(command, func(t *testing.T) {
			out, err := said(t, func() error { return providerCmd([]string{"provider", command, p.ID}) })
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range p.AccountIDs() {
				if !strings.Contains(out, a.User+" "+a.ID) {
					t.Errorf("%s did not list the stable ID beside %q: %q", command, a.User, out)
				}
			}
			if strings.Contains(out, strings.Repeat("x", 12)) || strings.Contains(out, strings.Repeat("y", 12)) || strings.Contains(out, "account-fixture#second") {
				t.Fatal("the listing exposed a credential or internal auth slot")
			}
		})
	}
}

func TestPluginAccountSettingsByID(t *testing.T) {
	p := pluginAccountSettingsFixture(t, "")
	accounts := p.AccountIDs()
	first, second := accounts[0].User, accounts[1].User
	for _, command := range []struct {
		name string
		args []string
	}{
		{"account-concurrency", []string{"2"}},
		{"account-cap", []string{"70"}},
		{"account-cap", []string{"--window", "Weekly", "60"}},
		{"account-cap", []string{"--window", "Daily credits", "--amount", "300"}},
		{"account-models", []string{"small"}},
		{"account-weight", []string{"3"}},
	} {
		args := append([]string{"provider", command.name, p.ID, strings.ToUpper(accounts[1].ID)}, command.args...)
		out, err := said(t, func() error { return providerCmd(args) })
		if err != nil {
			t.Errorf("%s by stable ID: %v", command.name, err)
			continue
		}
		if !strings.Contains(out, second) || strings.Contains(out, first) {
			t.Errorf("%s showed the wrong account: %q", command.name, out)
		}
	}
	p, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n, own := p.AccountConcurrencyOf(second); !own || n != 2 {
		t.Errorf("the selected account's concurrency = %d, %v", n, own)
	}
	if _, own := p.AccountConcurrencyOf(first); own {
		t.Error("the other account's concurrency changed")
	}
	if caps := p.CapsOf(second); caps.All != 70 || caps.Windows["weekly"] != 60 || caps.Amounts["daily credits"] != 300 {
		t.Errorf("the selected account's caps = %+v", caps)
	}
	if p.CapsOf(first).Holds() {
		t.Error("the other account's cap changed")
	}
	if p.AccountWeight(second) != 3 || p.AccountWeight(first) != 1 {
		t.Errorf("weights = %d and %d", p.AccountWeight(first), p.AccountWeight(second))
	}
	if !p.AccountServes(second, "small") || p.AccountServes(second, "large") || !p.AccountServes(first, "large") {
		t.Error("the model list was not saved for only the selected account")
	}
	if _, exists := p.AccountConcurrency[accounts[1].ID]; exists || !reflect.DeepEqual(p.AccountModels[strings.ToLower(second)], []string{"small"}) {
		t.Error("settings were not saved under the existing canonical account reference")
	}
	for _, command := range []string{"account-concurrency", "account-cap", "account-models", "account-weight"} {
		for _, ref := range []string{accounts[1].ID, second} {
			if _, err := said(t, func() error { return providerCmd([]string{"provider", command, p.ID, ref}) }); err != nil {
				t.Errorf("%s cannot show account by %q: %v", command, ref, err)
			}
		}
	}
	if _, err := said(t, func() error { return providerCmd([]string{"provider", "account-concurrency", p.ID, second, "default"}) }); err != nil {
		t.Errorf("the old display name cannot still update settings: %v", err)
	}
}

// An account's own name goes before another's stable id, as it goes
// before a name the user gave another account: the GUI passes names.
func TestPluginAccountSettingsNameBeforeID(t *testing.T) {
	id := provider.LoginID("account-fixture", "API key …57c6")
	p := pluginAccountSettingsFixture(t, id)
	if _, err := said(t, func() error { return providerCmd([]string{"provider", "account-concurrency", p.ID, id, "2"}) }); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n, own := p.AccountConcurrencyOf(id); !own || n != 2 {
		t.Errorf("the account named %s has %d, %v", id, n, own)
	}
	if _, own := p.AccountConcurrencyOf("API key …57c6"); own {
		t.Error("the account whose id it is was set instead")
	}
}

func TestPluginAccountSettingsRefuseSharedKeySuffix(t *testing.T) {
	p := pluginAccountSettingsFixture(t, "")
	auth, err := json.Marshal(map[string]any{
		"account-fixture":        map[string]string{"type": "api", "key": strings.Repeat("x", 12) + "57c6"},
		"account-fixture#second": map[string]string{"type": "api", "key": strings.Repeat("y", 12) + "57c6"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugin.AuthPath(), auth, 0o600); err != nil {
		t.Fatal(err)
	}
	provider.ForgetAccounts()
	for _, command := range []struct {
		name  string
		value string
	}{{"account-concurrency", "2"}, {"account-cap", "70"}, {"account-models", "small"}, {"account-weight", "3"}} {
		args := []string{"provider", command.name, p.ID, "57c6", command.value}
		if _, err := said(t, func() error { return providerCmd(args) }); err == nil {
			t.Errorf("%s guessed an account from a shared key suffix", command.name)
		}
	}
	p, err = provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.AccountConcurrency) != 0 || len(p.AccountCaps) != 0 || len(p.AccountModels) != 0 {
		t.Fatal("a shared key suffix changed saved account settings")
	}
}

// A key's secret is no account's name: it changes nothing.
func TestPluginAccountSettingsRefuseCredential(t *testing.T) {
	p := pluginAccountSettingsFixture(t, "")
	before, beforeErr := os.ReadFile(provider.Path())
	if beforeErr != nil && !os.IsNotExist(beforeErr) {
		t.Fatal(beforeErr)
	}
	credential := strings.Repeat("x", 12) + "57c6"
	for _, command := range []string{"account-concurrency", "account-cap", "account-models", "account-weight"} {
		if _, err := said(t, func() error { return providerCmd([]string{"provider", command, p.ID, credential, "2"}) }); err == nil {
			t.Errorf("%s took a key as an account", command)
		}
	}
	after, afterErr := os.ReadFile(provider.Path())
	if afterErr != nil && !os.IsNotExist(afterErr) {
		t.Fatal(afterErr)
	}
	if !bytes.Equal(before, after) || os.IsNotExist(beforeErr) != os.IsNotExist(afterErr) {
		t.Fatal("a key typed as an account changed the settings file")
	}
}

func TestPluginAccountSettingsAliasCompatibility(t *testing.T) {
	p := pluginAccountSettingsFixture(t, "")
	accounts := p.AccountIDs()
	if err := provider.SetAccountName(p.ID, accounts[1].User, "Team spare"); err != nil {
		t.Fatal(err)
	}
	for _, command := range []struct {
		name  string
		value string
	}{{"account-concurrency", "2"}, {"account-cap", "70"}, {"account-models", "small"}, {"account-weight", "3"}} {
		args := []string{"provider", command.name, p.ID, " Team   spare ", command.value}
		if _, err := said(t, func() error { return providerCmd(args) }); err != nil {
			t.Errorf("%s refused an existing alias with normalized whitespace: %v", command.name, err)
		}
	}
	p, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n, own := p.AccountConcurrencyOf(accounts[1].User); !own || n != 2 || p.CapsOf(accounts[1].User).All != 70 || p.AccountServes(accounts[1].User, "large") || p.AccountWeight(accounts[1].User) != 3 {
		t.Fatal("the alias did not update the selected account's settings")
	}
	if _, own := p.AccountConcurrencyOf(accounts[0].User); own || p.CapsOf(accounts[0].User).Holds() || !p.AccountServes(accounts[0].User, "large") || p.AccountWeight(accounts[0].User) != 1 {
		t.Fatal("the alias changed the other account's settings")
	}
}
