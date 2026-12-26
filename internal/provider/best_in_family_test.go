package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// Best in family (Steven on Discord): with nothing picked, only the newest
// model of each family the vendor lists is served, and one it lists later
// takes the old one's place by itself. A request naming an older one is
// still served, as one naming a model left unpicked is; a pick or Select
// none clears it, and a providers.json without it reads as before.
func TestBestInFamilyExposed(t *testing.T) {
	azureHome(t)
	ids := func(ms []catalog.Model) []string {
		var out []string
		for _, m := range ms {
			out = append(out, m.ID)
		}
		return out
	}
	list := func(ids ...string) {
		t.Helper()
		var ms []catalog.Model
		for _, id := range ids {
			ms = append(ms, catalog.Model{ID: id})
		}
		if err := catalog.SaveLive("fam", "https://fam.example.invalid/v1", ms); err != nil {
			t.Fatal(err)
		}
	}
	find := func() Provider {
		t.Helper()
		p, err := Find("fam")
		if err != nil {
			t.Fatal(err)
		}
		return *p
	}
	p := Provider{ID: "fam", Name: "Fam", Key: "sk-x", Chat: "https://fam.example.invalid/v1"}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	list("claude-opus-5-5", "claude-sonnet-5-5", "claude-opus-4-8", "claude-haiku-5-5", "claude-sonnet-4-5-20250929", "claude-haiku-4-5")
	all := []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-opus-4-8", "claude-haiku-5-5", "claude-sonnet-4-5-20250929", "claude-haiku-4-5"}

	// a file saved before it: the vendor's list, as ever
	if got := find(); got.BestInFamily || !slices.Equal(ids(got.Exposed()), all) {
		t.Fatalf("before: best %v exposed %v", got.BestInFamily, ids(got.Exposed()))
	}
	raw, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if containsKey(file, "bestInFamily") {
		t.Fatalf("a provider saved without it wrote bestInFamily: %s", raw)
	}

	p.BestInFamily = true
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	want := []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"}
	if got := find(); !got.BestInFamily || !slices.Equal(ids(got.Exposed()), want) {
		t.Fatalf("best: %v exposed %v, want %v", got.BestInFamily, ids(got.Exposed()), want)
	}
	if got := ids(ptrTo(find()).NewestInFamily(ptrTo(find()).Available())); !slices.Equal(got, want) {
		t.Errorf("NewestInFamily = %v, want %v", got, want)
	}
	// an older one named by its provider/model id is still served, as an
	// unpicked one is under Picked only
	if q, m, ok := Resolve("fam/claude-opus-4-8"); !ok || q.ID != "fam" || m != "claude-opus-4-8" {
		t.Errorf("fam/claude-opus-4-8: %v %q %v", q.ID, m, ok)
	}
	// Opus 5.6 listed later takes Opus 5.5's place, with nothing saved
	list("claude-opus-5-6", "claude-opus-5-5", "claude-sonnet-5-5", "claude-opus-4-8", "claude-haiku-5-5")
	if got := ids(ptrTo(find()).Exposed()); !slices.Equal(got, []string{"claude-opus-5-6", "claude-sonnet-5-5", "claude-haiku-5-5"}) {
		t.Errorf("after Opus 5.6 is listed: %v", got)
	}
	// a save of something else keeps it
	q := find()
	q.Name = "Fam renamed"
	if err := Save(q); err != nil {
		t.Fatal(err)
	}
	if !find().BestInFamily {
		t.Error("a rename dropped Best in family")
	}
	// a pick clears it
	if err := SetModels("fam", []string{"claude-opus-4-8"}); err != nil {
		t.Fatal(err)
	}
	if got := find(); got.BestInFamily || !slices.Equal(ids(got.Exposed()), []string{"claude-opus-4-8"}) {
		t.Errorf("a pick: best %v exposed %v", got.BestInFamily, ids(got.Exposed()))
	}
	// and so does Select none
	q = find()
	q.Models, q.NoModels, q.BestInFamily = nil, true, true
	if err := Save(q); err != nil {
		t.Fatal(err)
	}
	if got := find(); got.BestInFamily || !got.ServesNone() {
		t.Errorf("Select none: best %v none %v", got.BestInFamily, got.ServesNone())
	}
}

func containsKey(v any, key string) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if k == key || containsKey(e, key) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if containsKey(e, key) {
				return true
			}
		}
	}
	return false
}

// #9871: OpenCode Go lists its newest GLM and MiniMax last, past the 24
// served. Best in family serves them in their family's place, and the
// editor marks best exactly what is served, so no model it draws solid is
// left out.
func TestBestInFamilyListedLast(t *testing.T) {
	autolistHome(t)
	modelsDevZenFree(t)
	body, err := os.ReadFile(filepath.Join("testdata", "opencode-go-models-2026-12-12.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list struct{ Data []struct{ ID string } }
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	var live []catalog.Model
	for _, m := range list.Data {
		live = append(live, catalog.Model{ID: m.ID})
	}
	if err := catalog.SaveLive("go", OpenCodeGoChat, live); err != nil {
		t.Fatal(err)
	}
	p := Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go",
		Chat: OpenCodeGoChat, Responses: OpenCodeGoChat, Anthropic: OpenCodeGoAnthropic, BestInFamily: true}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	q, err := Find("go")
	if err != nil {
		t.Fatal(err)
	}
	ids := func(ms []catalog.Model) (out []string) {
		for _, m := range ms {
			out = append(out, m.ID)
		}
		return out
	}
	exposed := ids(q.Exposed())
	for _, id := range []string{"glm-5.4", "minimax-m4", "deepseek-v4-pro", "kimi-k3.1-pro"} {
		if !slices.Contains(exposed, id) {
			t.Errorf("%s not served: %v", id, exposed)
		}
	}
	for _, id := range []string{"glm-5.3", "minimax-m3"} {
		if slices.Contains(exposed, id) {
			t.Errorf("older %s served: %v", id, exposed)
		}
	}
	if len(exposed) > bestMany {
		t.Errorf("%d served, over %d", len(exposed), bestMany)
	}
	if newest := ids(q.NewestInFamily(q.Available())); !slices.Equal(newest, exposed) {
		t.Errorf("the editor marks %v, served %v", newest, exposed)
	}
}

// Clay on Discord (12-22): OpenCode Go lists 30 families, its newest last
// (deepseek-v4.1-flash-fast 36th of 40). Best in family cut the first 24
// families, so the new ones fell out and the editor drew them solid. It
// now cuts at bestMany (48), so every family of the 12-22 list is served,
// in the list's order, and the editor marks exactly those.
func TestBestInFamilyKeepsTheNewestFamilies(t *testing.T) {
	autolistHome(t)
	b, err := os.ReadFile(filepath.Join("testdata", "modelsdev-opencode-go-2026-12-22.json"))
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	if err := os.WriteFile(catalog.CachePath(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	body, err := os.ReadFile(filepath.Join("testdata", "opencode-go-models-2026-12-22.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list struct{ Data []struct{ ID string } }
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	var live []catalog.Model
	for _, m := range list.Data {
		live = append(live, catalog.Model{ID: m.ID})
	}
	if err := catalog.SaveLive("go", OpenCodeGoChat, live); err != nil {
		t.Fatal(err)
	}
	p := Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go",
		Chat: OpenCodeGoChat, Responses: OpenCodeGoChat, Anthropic: OpenCodeGoAnthropic, BestInFamily: true}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	q, err := Find("go")
	if err != nil {
		t.Fatal(err)
	}
	ids := func(ms []catalog.Model) (out []string) {
		for _, m := range ms {
			out = append(out, m.ID)
		}
		return out
	}
	best := ids(catalog.BestInFamily(q.servable(q.Available())))
	if len(best) <= manyModels {
		t.Fatalf("the fixture has %d families, not over %d: it tests nothing", len(best), manyModels)
	}
	exposed := ids(q.Exposed())
	if !slices.Equal(exposed, best) {
		t.Errorf("served %v, want every family's newest %v", exposed, best)
	}
	for _, id := range []string{"deepseek-v4.1-flash-fast", "glm-5.3-fast", "kimi-k3.1-pro-fast", "glm-5.4", "minimax-m4"} {
		if !slices.Contains(exposed, id) {
			t.Errorf("%s not served: %v", id, exposed)
		}
	}
	if newest := ids(q.NewestInFamily(q.Available())); !slices.Equal(newest, exposed) {
		t.Errorf("the editor marks %v, served %v", newest, exposed)
	}
}
