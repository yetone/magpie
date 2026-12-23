package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// ServedFor answers what the gateway takes from an agent, listed for it or
// not, and nothing the gateway refuses: an agent's config keeps an entry
// of the model it starts on by it.
func TestServedFor(t *testing.T) {
	azureHome(t)
	listOC(t, catalog.Model{ID: "glm-5"}, catalog.Model{ID: "kimi-k3"}, catalog.Model{ID: "qwen-4"}, catalog.Model{ID: "left"})
	saveOC(t, Provider{Models: []string{"glm-5", "kimi-k3", "qwen-4"}})
	if err := SaveGroup(Group{ID: "duo", Name: "Duo", Members: []string{"oc/glm-5", "oc/kimi-k3"}}); err != nil {
		t.Fatal(err)
	}
	if err := RenameGroup("duo", "pair"); err != nil {
		t.Fatal(err)
	}
	if err := SetHiddenModels("droid", []string{"oc/kimi-k3"}); err != nil {
		t.Fatal(err)
	}
	if err := DisableModels("oc/qwen-4"); err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[string]string{
		"oc/glm-5":      "oc/glm-5",
		"oc/kimi-k3":    "oc/kimi-k3", // unchecked for Droid
		"oc/glm-5[1m]":  "oc/glm-5",
		"oc/not-listed": "oc/not-listed", // asked for as it is (#2642)
		"group/pair":    "group/pair",
		"group/duo":     "group/pair", // its name before
		"oc/qwen-4":     "",           // turned off
		"oc/left":       "",           // left unticked in the provider's list
		"group/no-such": "",
		"no-such/glm-5": "",
		"":              "",
	} {
		e, ok := ServedFor("droid", ref)
		if ok != (want != "") || ok && e.ID != want {
			t.Errorf("ServedFor(%q) = %q, %v, want %q", ref, e.ID, ok, want)
		}
	}
	if err := SetOff("oc", true); err != nil {
		t.Fatal(err)
	}
	if e, ok := ServedFor("droid", "oc/glm-5"); ok {
		t.Errorf("a provider switched off serves %q", e.ID)
	}
}

// A model of a provider kept to other agents (OnlyAgents) is served to
// them alone, unless a request for it goes on to a fallback the agent may
// use; a group passes such a member over.
func TestServedForAProviderKeptToOthers(t *testing.T) {
	refusesHome(t)
	want := func(agent string, served map[string]bool) {
		t.Helper()
		for ref, ok := range served {
			if e, got := ServedFor(agent, ref); got != ok || ok && e.ID != ref {
				t.Errorf("ServedFor(%s, %s) = %q, %v", agent, ref, e.ID, got)
			}
		}
	}
	if err := SetOnlyAgents("oc", []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	want("claude", map[string]bool{"oc/glm-5": true, "group/own": true, "group/mixed": true})
	want("droid", map[string]bool{"oc/glm-5": false, "group/own": false, "group/mixed": true, "acme/a": true})

	p, err := Find("oc")
	if err != nil {
		t.Fatal(err)
	}
	p.Fallback = []string{"acme/a"}
	if err := Save(*p); err != nil {
		t.Fatal(err)
	}
	want("droid", map[string]bool{"oc/glm-5": true, "group/own": false, "group/mixed": true})
}
