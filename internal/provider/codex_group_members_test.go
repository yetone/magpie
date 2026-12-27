package provider

import (
	"slices"
	"testing"
)

// #10198: the Codex list the gateway serves (/v1/codex/models, CodexCatalog)
// carries a routing group's members on its catalog.Model, as the list
// magpie writes for Codex (agent.buildModels) does, so codexcat gives a
// group whose members are all one official model that model's instructions.
func TestCodexCatalogGroupCarriesMembers(t *testing.T) {
	isolate(t)
	for _, p := range []Provider{
		{ID: "prova", Name: "Prov A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-6.3-astra"}},
		{ID: "provb", Name: "Prov B", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-6.3-astra"}},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := SaveGroup(Group{ID: "astra", Name: "Astra", Members: []string{"prova/gpt-6.3-astra", "provb/gpt-6.3-astra"}}); err != nil {
		t.Fatal(err)
	}
	shown, _ := CatalogFor("codex")
	var got []string
	for _, m := range CodexCatalog(shown) {
		if m.ID == "group/astra" {
			got = m.Members
		}
	}
	if want := []string{"prova/gpt-6.3-astra", "provb/gpt-6.3-astra"}; !slices.Equal(got, want) {
		t.Errorf("group/astra members %v, want %v", got, want)
	}
}
