package provider

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// Every subscription and moved built-in is asked for a model only its
// saved list has. One not named here goes by models.dev, whatever its list
// says: before a new one is named, read where its saved list comes from,
// for a name an organization or the user made would go out with the usage
// count.
func TestVendorListsAreNamed(t *testing.T) {
	sandboxHome(t)
	isolate(t)
	builtIn := []string{"antigravity", "codex"}
	plugins := []string{"commandcode-plan", "cursor", "grok", "kiro", "zcode", "zed"}
	const id = "listed-only-here"
	for _, sub := range accountIDs {
		base := "https://vendor.example"
		if from := vendorLists[sub]; from != nil {
			base = *from
		}
		if err := catalog.SaveLive(sub, base, []catalog.Model{{ID: id, Name: id}}); err != nil {
			t.Fatal(err)
		}
		p := Provider{ID: sub, Account: &Account{Agent: sub}}
		if got, want := p.PublicModel(id), slices.Contains(builtIn, sub); got != want {
			t.Errorf("%s: its saved list is taken for the vendor's names: %v, want %v", sub, got, want)
		}
	}
	for _, sub := range slices.Concat(accountIDs, MovableIDs()) {
		pp := &plugin.Provider{ID: sub, Spec: "@magpie-community/opencode-x-auth", Models: []plugin.Model{{ID: id}}}
		p := Provider{ID: sub, Account: &Account{Agent: "plugin", plugin: pp}}
		if got, want := p.PublicModel(id), slices.Contains(plugins, sub); got != want {
			t.Errorf("%s's plugin: its list is taken for the vendor's names: %v, want %v", sub, got, want)
		}
	}
}

// A list that isn't the vendor's answer is no list of public names: one
// that fell back, one with the user's own config in it, and a built-in's
// fetched from another address.
func TestOnlyTheVendorsAnswerIsPublic(t *testing.T) {
	sandboxHome(t)
	isolate(t)
	const id = "listed-only-here"
	pp := plugin.Provider{ID: "kiro", Spec: "@magpie-community/opencode-kiro-auth", Models: []plugin.Model{{ID: id}}}
	of := func(pp plugin.Provider) bool {
		return (&Provider{ID: pp.ID, Account: &Account{Agent: "plugin", plugin: &pp}}).PublicModel(id)
	}
	if !of(pp) {
		t.Fatal("the vendor's answer isn't taken for public")
	}
	fell := pp
	fell.FellBack = true
	if of(fell) {
		t.Error("a list that fell back is taken for the vendor's")
	}
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"),
		[]byte(`{"plugins":[],"config":{"provider":{"kiro":{"models":{"`+id+`":{}}}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if of(pp) {
		t.Error("a list with the user's config in it is taken for the vendor's")
	}
	if err := catalog.SaveLive("codex", "https://relay.example", []catalog.Model{{ID: id, Name: id}}); err != nil {
		t.Fatal(err)
	}
	if (&Provider{ID: "codex", Account: &Account{Agent: "codex"}}).PublicModel(id) {
		t.Error("a list from another address is taken for ChatGPT's")
	}
}
