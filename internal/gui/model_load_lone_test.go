package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The provider editor names the account a model's load is from when one
// account alone serves it, as it does over two (Axel Burks on Discord:
// "account1: 28%" said only once a second account reported).
func TestModelLoadNamesItsLoneAccount(t *testing.T) {
	pluginsSandbox(t)
	t.Setenv("MAGPIE_BUN", "")
	spec := "@example/opencode-acme-auth"
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		os.MkdirAll(settings.Dir(), 0o700)
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": spec}}})
	write("plugin-auth.json", map[string]map[string]any{"acme": {"type": "api", "key": "sk-acme-0001"}})
	plugin.UseCached([]plugin.Provider{{ID: "acme", Spec: spec, Name: "Acme",
		Methods:  []plugin.Method{{Type: "api", Label: "API key"}},
		Accounts: []plugin.Account{{Key: "acme", Type: "api", AccountID: "account1"}},
		Models:   []plugin.Model{{ID: "a", Name: "A"}},
	}})
	t.Cleanup(func() { plugin.UseCached(nil) })
	plugin.ForgetLoads()
	t.Cleanup(plugin.ForgetLoads)
	plugin.NoteAccountLoadsForTest("acme", "acme", map[string]float64{"a": 28}, time.Now())
	p, err := provider.Find("acme")
	if err != nil {
		t.Fatal(err)
	}
	ms := []catalog.Model{{ID: "a"}}
	info := providerInfoWith(*p, provider.Listing{Available: ms, Exposed: ms}, nil, nil)
	for _, m := range info.Models {
		if m.ID != "a" {
			continue
		}
		// the account's name is its sign-in's label (pluginLogins)
		if m.Load == nil || *m.Load != 28 || len(m.Loads) != 1 || m.Loads[0].User == "" || m.Loads[0].Load != 28 {
			t.Fatalf("a: load %v, loads %+v; want 28 from its one account, named", ptrVal(m.Load), m.Loads)
		}
		return
	}
	t.Fatalf("no model a in %+v", info.Models)
}

func ptrVal(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}
