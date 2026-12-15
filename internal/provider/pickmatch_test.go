package provider

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// pickMatchHome is a sandbox with a provider of keys "oc" whose list is
// models, and none other.
func pickMatchHome(t *testing.T, models ...catalog.Model) {
	t.Helper()
	azureHome(t)
	listOC(t, models...)
}

func listOC(t *testing.T, models ...catalog.Model) {
	t.Helper()
	if err := catalog.SaveLive("oc", "https://oc.example.invalid/v1", models); err != nil {
		t.Fatal(err)
	}
}

func saveOC(t *testing.T, p Provider) Provider {
	t.Helper()
	p.ID, p.Name, p.Key, p.Chat = "oc", "OC", "sk-oc", "https://oc.example.invalid/v1"
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	q, err := Find("oc")
	if err != nil {
		t.Fatal(err)
	}
	return *q
}

// entryModels are the models of provider pid the catalog every list,
// routing group and "provider/model" id is read from has (providerEntries).
func entryModels(pid string) []string {
	var out []string
	for _, e := range providerEntries() {
		if e.Provider != nil && e.Provider.ID == pid {
			out = append(out, e.Model)
		}
	}
	return out
}

// abcd___1 on Discord: "提供商选择模型那里，增加类似路由组的模式功能（模式匹配
// 的模型均入组（含供应商日后新增的））". A provider's models picked by a
// pattern, as a routing group's members are, serve every model of its list
// the pattern matches, and one its vendor lists later too, with nothing
// saved: to agents' lists, the routing groups' catalog and a request that
// names it. A model no pattern matches and no one picked is refused as an
// unticked one is, and the matches are never written into the picks.
func TestPatternPicksFollowTheList(t *testing.T) {
	pickMatchHome(t, catalog.Model{ID: "glm-5"}, catalog.Model{ID: "kimi-k3"}, catalog.Model{ID: "glm-5-air"}, catalog.Model{ID: "qwen-4"})
	p := saveOC(t, Provider{Match: []string{"*glm*"}})
	if len(p.Models) != 0 || !slices.Equal(p.Match, []string{"*glm*"}) {
		t.Fatalf("saved Models %v, Match %v", p.Models, p.Match)
	}
	if got := servedIDs(t, "oc"); !slices.Equal(got, []string{"glm-5", "glm-5-air"}) {
		t.Fatalf("served %v, want the GLMs", got)
	}

	// the vendor lists another GLM: served, with nothing saved
	listOC(t, catalog.Model{ID: "glm-5"}, catalog.Model{ID: "kimi-k3"}, catalog.Model{ID: "glm-5-air"}, catalog.Model{ID: "qwen-4"}, catalog.Model{ID: "glm-6"})
	want := []string{"glm-5", "glm-5-air", "glm-6"}
	if got := servedIDs(t, "oc"); !slices.Equal(got, want) {
		t.Fatalf("served after the vendor listed glm-6: %v, want %v", got, want)
	}
	if got := entryModels("oc"); !slices.Equal(got, want) {
		t.Fatalf("the catalog lists and groups read has %v, want %v", got, want)
	}
	if _, _, off := Unticked("oc/glm-6"); off {
		t.Error("oc/glm-6, matched, is refused as unticked")
	}
	if _, _, off := Unticked("oc/kimi-k3"); !off {
		t.Error("oc/kimi-k3, neither picked nor matched, is served when named")
	}
	if p, _ := Find("oc"); len(p.Models) != 0 {
		t.Fatalf("the matches were written into the picks: %v", p.Models)
	}
	if got := p.ChosenOf(p.Available()); !slices.Equal(got, want) {
		t.Fatalf("ChosenOf %v, want %v", got, want)
	}

	// beside picks by hand: the picks, then the matches, each once
	p = saveOC(t, Provider{Models: []string{"qwen-4", "glm-5"}, Match: []string{"*glm*"}})
	if got := servedIDs(t, "oc"); !slices.Equal(got, []string{"qwen-4", "glm-5", "glm-5-air", "glm-6"}) {
		t.Fatalf("picks and patterns: %v", got)
	}

	// over the provider/model id as a group's, and as a regexp
	saveOC(t, Provider{Match: []string{"oc/kimi-*", "re:.*-air"}})
	if got := servedIDs(t, "oc"); !slices.Equal(got, []string{"kimi-k3", "glm-5-air"}) {
		t.Fatalf("oc/kimi-* and re:.*-air: %v", got)
	}

	// matching nothing serves nothing, never the vendor's whole list
	saveOC(t, Provider{Match: []string{"*deepseek*"}})
	if got := servedIDs(t, "oc"); len(got) != 0 {
		t.Fatalf("a pattern matching none served %v", got)
	}
	if _, _, off := Unticked("oc/glm-5"); !off {
		t.Error("with a pattern matching none, oc/glm-5 is served when named")
	}
}

// A free: rule takes the models the list marks free, as a group's does.
func TestPatternPicksFree(t *testing.T) {
	pickMatchHome(t, catalog.Model{ID: "glm-5", Free: true}, catalog.Model{ID: "glm-6"}, catalog.Model{ID: "kimi-k3", Free: true})
	saveOC(t, Provider{Match: []string{"free:*glm*"}})
	if got := servedIDs(t, "oc"); !slices.Equal(got, []string{"glm-5"}) {
		t.Fatalf("free:*glm*: %v", got)
	}
}

// What is saved: each pattern once, trimmed, one magpie can't read or a
// model's id left out; a pattern is a pick, so it clears Select none,
// Best in family and Free only; a provider saved without one serves as
// before, its picks and its vendor's list alike.
func TestPatternPicksSaved(t *testing.T) {
	pickMatchHome(t, catalog.Model{ID: "glm-5"}, catalog.Model{ID: "kimi-k3"})
	p := saveOC(t, Provider{Match: []string{" *glm* ", "*glm*", "kimi-k3", "re:(", ""}, NoModels: true, FreeOnly: true})
	if !slices.Equal(p.Match, []string{"*glm*"}) || p.NoModels || p.FreeOnly || p.ServesNone() {
		t.Fatalf("saved Match %q, NoModels %v, FreeOnly %v", p.Match, p.NoModels, p.FreeOnly)
	}
	p = saveOC(t, Provider{Match: []string{"*glm*"}, BestInFamily: true})
	if p.BestInFamily {
		t.Fatal("Best in family kept beside a pattern")
	}

	// none: the vendor's list, as before
	saveOC(t, Provider{})
	if got := servedIDs(t, "oc"); !slices.Equal(got, []string{"glm-5", "kimi-k3"}) {
		t.Fatalf("no picks: %v", got)
	}
	// picks alone: those, and a model listed since not among them
	saveOC(t, Provider{Models: []string{"kimi-k3"}})
	listOC(t, catalog.Model{ID: "glm-5"}, catalog.Model{ID: "kimi-k3"}, catalog.Model{ID: "glm-6"})
	if got := servedIDs(t, "oc"); !slices.Equal(got, []string{"kimi-k3"}) {
		t.Fatalf("picks alone: %v", got)
	}

	// the CLI's models= with none is the vendor's list again: patterns too
	saveOC(t, Provider{Match: []string{"*glm*"}})
	if err := SetModels("oc", nil); err != nil {
		t.Fatal(err)
	}
	if p, _ := Find("oc"); len(p.Match) != 0 {
		t.Fatalf("models= none kept the patterns %v", p.Match)
	}
	if got := servedIDs(t, "oc"); !slices.Equal(got, []string{"glm-5", "kimi-k3", "glm-6"}) {
		t.Fatalf("models= none: %v", got)
	}
}

// The provider editor's look at a pattern typed (groups/patterns with a
// provider) reads it over the list the editor holds as the picks will,
// and offers the pattern meant for one that matches none.
func TestProviderPatternModels(t *testing.T) {
	list := []catalog.Model{{ID: "glm-5"}, {ID: "zai/glm-6"}, {ID: "kimi-k3", Free: true}}
	if got, meant, _ := ProviderPatternModels("oc", list, "*glm*"); !slices.Equal(got, []string{"glm-5", "zai/glm-6"}) || meant != "" {
		t.Fatalf("*glm*: %v, meant %q", got, meant)
	}
	if got, _, _ := ProviderPatternModels("oc", list, "free:*"); !slices.Equal(got, []string{"kimi-k3"}) {
		t.Fatalf("free:*: %v", got)
	}
	got, meant, mm := ProviderPatternModels("oc", list, "re:glm")
	if got != nil || meant != "re:.*glm.*" || !slices.Equal(mm, []string{"glm-5", "zai/glm-6"}) {
		t.Fatalf("re:glm: %v, meant %q %v", got, meant, mm)
	}
}
