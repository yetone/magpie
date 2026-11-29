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
	info := acmeInfo(t, func() {
		plugin.NoteAccountLoadsForTest("acme", "acme", map[string]float64{"a": 28}, time.Now())
	})
	m := info["a"]
	// the account's name is its sign-in's label (pluginLogins)
	if m.Load == nil || *m.Load != 28 || len(m.Loads) != 1 || m.Loads[0].User == "" || m.Loads[0].Load != 28 {
		t.Fatalf("a: load %v, loads %+v; want 28 from its one account, named", ptrVal(m.Load), m.Loads)
	}
}

// The provider editor opens with the tag a plugin gave a model since it
// listed it (magpie.tag), not the listed one: "" hides it, and a model
// it gave none keeps its own (Axel Burks on Discord).
func TestEditorOpensWithAChangedTag(t *testing.T) {
	info := acmeInfo(t, func() {
		busy, none := "busy hour", ""
		plugin.NoteTagsForTest("acme", map[string]*string{"a": &busy, "B": &none})
	})
	if got := [3]string{info["a"].Tag, info["b"].Tag, info["c"].Tag}; got != [3]string{"busy hour", "", "listed"} {
		t.Fatalf("tags %q; want the changed a's, b's hidden, c's as listed", got)
	}
	// the listed tag beside a changed one, for the editor to go back to
	// when the plugin takes its change back after the editor opened
	if a, b, c := info["a"].TagListed, info["b"].TagListed, info["c"].TagListed; a == nil || *a != "listed" || b == nil || *b != "listed" || c != nil {
		t.Fatalf("listed tags %v %v %v; want a's and b's, none beside c's", a, b, c)
	}
}

// acmeInfo is the editor's models of a plugin provider acme with one
// account and models a, b and c, each listed with the tag "listed", after
// note has told the plugin's loads or tags.
func acmeInfo(t *testing.T, note func()) map[string]modelJSON {
	t.Helper()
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
		Models:   []plugin.Model{{ID: "a", Name: "A", Tag: "listed"}, {ID: "b", Name: "B", Tag: "listed"}, {ID: "c", Name: "C", Tag: "listed"}},
	}})
	t.Cleanup(func() { plugin.UseCached(nil) })
	plugin.ForgetLoads()
	t.Cleanup(plugin.ForgetLoads)
	plugin.ForgetTags()
	t.Cleanup(plugin.ForgetTags)
	note()
	p, err := provider.Find("acme")
	if err != nil {
		t.Fatal(err)
	}
	ms := []catalog.Model{{ID: "a", Tag: "listed"}, {ID: "b", Tag: "listed"}, {ID: "c", Tag: "listed"}}
	out := map[string]modelJSON{}
	for _, m := range providerInfoWith(*p, provider.Listing{Available: ms, Exposed: ms}, nil, nil).Models {
		out[m.ID] = m
	}
	for _, id := range []string{"a", "b", "c"} {
		if _, ok := out[id]; !ok {
			t.Fatalf("no model %s in %+v", id, out)
		}
	}
	return out
}

func ptrVal(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}
