package agent

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Models added in magpie after Claude Desktop's profile was written reach
// the profile's inferenceModels in the same magpie, through the catalog's
// change (catalog.Changed, as the app sets it): Desktop then shows them
// once it is reopened, with no restart of magpie.
func TestClaudeDesktopModelsFollowAddedModels(t *testing.T) {
	names, id := desktopFollowing(t)
	catalog.Changed = SyncCatalog
	t.Cleanup(func() { catalog.Changed = nil })

	// a model added to the provider
	if err := provider.Save(provider.Provider{ID: "v", Name: "V", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	if n := names(); !slices.Contains(n, id("v/b")) {
		t.Fatalf("v/b added, Desktop's list: %v", n)
	}
	// a provider added
	if err := provider.Save(provider.Provider{ID: "w", Name: "W", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"c"}}); err != nil {
		t.Fatal(err)
	}
	if n := names(); !slices.Contains(n, id("w/c")) {
		t.Fatalf("w added, Desktop's list: %v", n)
	}
	// a model turned off, then on again
	wc, vb := id("w/c"), id("v/b")
	if err := provider.SetDisabledModels([]string{"w/c"}); err != nil {
		t.Fatal(err)
	}
	if n := names(); slices.Contains(n, wc) {
		t.Fatalf("w/c turned off, Desktop's list: %v", n)
	}
	if err := provider.SetDisabledModels(nil); err != nil {
		t.Fatal(err)
	}
	if n := names(); !slices.Contains(n, wc) {
		t.Fatalf("w/c turned on, Desktop's list: %v", n)
	}
	// a model hidden from Desktop alone, then shown
	if err := provider.SetHiddenModels("claude-desktop", []string{"v/b"}); err != nil {
		t.Fatal(err)
	}
	if n := names(); slices.Contains(n, vb) {
		t.Fatalf("v/b hidden, Desktop's list: %v", n)
	}
	if err := provider.SetHiddenModels("claude-desktop", nil); err != nil {
		t.Fatal(err)
	}
	if n := names(); !slices.Contains(n, vb) {
		t.Fatalf("v/b shown, Desktop's list: %v", n)
	}
}
