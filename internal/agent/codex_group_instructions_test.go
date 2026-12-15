package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/provider"
)

// #10198: a routing group's entry in Codex's catalog ran on Codex's prompt
// for an unknown model even when every member was the same official model
// (group/astra = two providers' gpt-6.3-astra), because officialFor only saw
// the group/ id. The group's catalog.Model carries its members, as the ids
// they are served under, so the catalog takes their instructions when all
// members resolve to the same ones; a mixed group keeps prompt.md.
func TestCodexGroupTakesMembersInstructions(t *testing.T) {
	syncHome(t)
	for _, p := range []provider.Provider{
		{ID: "prova", Name: "Prov A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-6.3-astra", "glm-4.6"}},
		{ID: "provb", Name: "Prov B", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-6.3-astra", "glm-4.6"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "astra", Name: "Astra", Members: []string{"prova/gpt-6.3-astra", "provb/gpt-6.3-astra"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "mixed", Name: "Mixed", Members: []string{"prova/gpt-6.3-astra", "provb/glm-4.6"}}); err != nil {
		t.Fatal(err)
	}
	ms := magpieModels("codex")
	members := map[string][]string{}
	for _, m := range ms {
		if strings.HasPrefix(m.ID, "group/") {
			members[m.ID] = m.Members
		}
	}
	if got := members["group/astra"]; !slices.Equal(got, []string{"prova/gpt-6.3-astra", "provb/gpt-6.3-astra"}) {
		t.Errorf("group/astra members %v", got)
	}
	if got := members["group/mixed"]; !slices.Equal(got, []string{"prova/gpt-6.3-astra", "provb/glm-4.6"}) {
		t.Errorf("group/mixed members %v", got)
	}

	// the catalog Codex is handed: the group on one model takes that model's
	// official text, as the model picked directly does; a mixed group keeps
	// Codex's prompt for an unknown model
	var cat struct {
		Models []struct {
			Slug         string `json:"slug"`
			Instructions string `json:"base_instructions"`
		} `json:"models"`
	}
	if err := json.Unmarshal(codexcat.Catalog(ms), &cat); err != nil {
		t.Fatal(err)
	}
	text := map[string]string{}
	for _, e := range cat.Models {
		text[e.Slug] = e.Instructions
	}
	direct := text["prova/gpt-6.3-astra"]
	if direct == "" || direct == codexcat.Prompt {
		t.Fatalf("setup: a direct gpt-6.3-astra took %.60q", direct)
	}
	if text["group/astra"] != direct {
		t.Errorf("group/astra took %.60q, want its direct model's text %.60q", text["group/astra"], direct)
	}
	if text["group/mixed"] != codexcat.Prompt {
		t.Errorf("group/mixed took %.60q, want Codex's unknown-model prompt", text["group/mixed"])
	}
}
