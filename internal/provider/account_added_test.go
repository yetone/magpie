package provider

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// A model id the user added to one key (AccountAdded) is listed with the
// provider's models and exposed whatever the picks, goes to that key
// alone, and a key with a list of its own still serves what it added. One
// the provider lists anyway still goes to every key (DD on Discord: Claude
// Mythos 5.2 given to one setup-token account, and no list saying so).
func TestAccountAddedModelGoesToItsAccountAlone(t *testing.T) {
	claudeHome(t)
	datedCatalog(t)
	p := Provider{ID: "relay", Chat: "https://relay.example/v1", Catalog: "openai", Key: "sk-1", Keys: []KeyAccount{{Key: "sk-2"}},
		AccountAdded: map[string][]string{keyID("sk-2"): {"secret-1", "gpt-5.5"}}}
	has := func(ms []catalog.Model, id string) bool {
		return slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == id })
	}
	if !has(p.Available(), "secret-1") {
		t.Fatalf("the added model isn't listed: %v", p.Available())
	}
	if !has(p.Exposed(), "secret-1") {
		t.Errorf("the added model isn't served to agents: %v", p.Exposed())
	}
	p.Models = []string{"gpt-6-astra"}
	if ms := p.Exposed(); !has(ms, "secret-1") || !has(ms, "gpt-6-astra") {
		t.Errorf("with picks, the added model or the pick is left out: %v", ms)
	}
	p.Models = nil
	if p.AccountServes(keyID("sk-1"), "secret-1") {
		t.Error("a key that didn't add the model is asked for it")
	}
	if !p.AccountServes(keyID("sk-2"), "secret-1") {
		t.Error("the key that added the model doesn't serve it")
	}
	if !p.AccountServes(keyID("sk-1"), "gpt-5.5") || !p.AccountServes(keyID("sk-2"), "gpt-5.5") {
		t.Error("a model the provider lists, added to one key, left the other")
	}
	p.AccountModels = map[string][]string{keyID("sk-2"): {"gpt-6-astra"}}
	if !p.AccountServes(keyID("sk-2"), "secret-1") {
		t.Error("a key with a list of its own doesn't serve what it added")
	}
	if p.AccountServes(keyID("sk-2"), "gpt-6.1-sol") {
		t.Error("the key's own list no longer leaves gpt-6.1-sol out")
	}
}

// SetAccountAdded keeps the ids, trimmed and each once, by the key's id,
// and none takes them off.
func TestSetAccountAdded(t *testing.T) {
	claudeHome(t)
	datedCatalog(t)
	if _, err := Add(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1", Catalog: "openai", Key: "sk-1", Keys: []KeyAccount{{Key: "sk-2"}}}); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountAdded("relay", keyID("sk-2"), []string{" secret-1 ", "secret-1", "", "secret-2"}); err != nil {
		t.Fatal(err)
	}
	got, err := AccountAddedOf("relay", keyID("sk-2"))
	if err != nil || !slices.Equal(got, []string{"secret-1", "secret-2"}) {
		t.Fatalf("kept %v, %v", got, err)
	}
	p, _ := Find("relay")
	if !slices.ContainsFunc(p.Available(), func(m catalog.Model) bool { return m.ID == "secret-2" }) {
		t.Errorf("a saved added model isn't listed: %v", p.Available())
	}
	if err := SetAccountAdded("relay", keyID("sk-2"), nil); err != nil {
		t.Fatal(err)
	}
	if p, _ := Find("relay"); p.AccountAdded != nil {
		t.Errorf("none left %v", p.AccountAdded)
	}
	if err := SetAccountAdded("relay", "nobody", []string{"x"}); err == nil {
		t.Error("an unknown key took added models")
	}
}
