package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// specHome is a sandbox with a custom relay whose models no list knows
// (Dani Ariyanto on Discord: kenari/*:free).
func specHome(t *testing.T) {
	t.Helper()
	limitsHome(t)
	if err := Save(Provider{ID: "kenari", Name: "Kenari", Chat: "http://127.0.0.1:1/v1", Key: "k",
		Models: []string{"glm-5:free", "qwen-x:free"}}); err != nil {
		t.Fatal(err)
	}
}

// specFiles are the bytes of the two files a spec is kept in.
func specFiles(t *testing.T) string {
	t.Helper()
	var out string
	for _, f := range []string{"settings.json", "providers.json"} {
		b, _ := os.ReadFile(filepath.Join(settings.Dir(), f))
		out += f + ":" + string(b) + "\n"
	}
	return out
}

// A custom provider's model with nothing known takes a whole spec at once,
// the catalog entry every reader goes by carries it, `magpie model specs`
// lists it, and a reset leaves the model as it was before, unknown on
// every part. The agents are told once for a change that writes both files.
func TestModelSpecSetListReset(t *testing.T) {
	specHome(t)
	e, ok := EntryOf("kenari/glm-5:free")
	if !ok {
		t.Fatal("kenari/glm-5:free is not in the catalog")
	}
	if e.Context != 0 || e.Output != 0 || e.Images || e.ImageInput != nil || len(e.Efforts) != 0 {
		t.Fatalf("before: a model nothing knows has %+v", e)
	}
	told := 0
	catalog.Changed = func() { told++ }
	t.Cleanup(func() { catalog.Changed = nil })

	if err := SetModelSpec("kenari/glm-5:free", SpecChange{
		Context: new(131072), Output: new(16384), Vision: new("on"), Reasoning: new("low-high"),
	}); err != nil {
		t.Fatal(err)
	}
	if told != 1 {
		t.Errorf("the agents were told %d times; want once", told)
	}
	e, _ = EntryOf("kenari/glm-5:free")
	if e.Context != 131072 || e.Output != 16384 || !e.Images || e.ImageInput == nil || !*e.ImageInput {
		t.Errorf("entry after set: context %d output %d images %v", e.Context, e.Output, e.Images)
	}
	if !slices.Equal(e.Efforts, []string{"low", "medium", "high"}) || !e.Reasoning {
		t.Errorf("levels after set: %v reasoning %v", e.Efforts, e.Reasoning)
	}
	// the other model of the provider is left as it was
	if o, _ := EntryOf("kenari/qwen-x:free"); o.Context != 0 || o.Images || len(o.Efforts) != 0 {
		t.Errorf("the model given nothing changed: %+v", o)
	}
	rows := ModelSpecs()
	if len(rows) != 1 || rows[0] != (SpecRow{Key: "kenari/glm-5:free", Context: "131072", Output: "16384", Vision: "on", Reasoning: "low,medium,high"}) {
		t.Errorf("specs: %+v", rows)
	}
	sp, ok := SpecOf("kenari/glm-5:free")
	if !ok || sp.Context.From != "model" || sp.Vision.From != "model" || sp.Reasoning.Value != "low,medium,high" {
		t.Errorf("spec: %+v", sp)
	}

	// one part back to auto leaves the others
	if err := SetModelSpec("kenari/glm-5:free", SpecChange{Vision: new("auto")}); err != nil {
		t.Fatal(err)
	}
	if e, _ = EntryOf("kenari/glm-5:free"); e.Images || e.ImageInput != nil || e.Context != 131072 {
		t.Errorf("vision auto: images %v %v context %d", e.Images, e.ImageInput, e.Context)
	}

	gone, err := ResetModelSpec("kenari/glm-5:free")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gone, []string{"context", "output", "reasoning"}) {
		t.Errorf("reset took away %v", gone)
	}
	e, _ = EntryOf("kenari/glm-5:free")
	if e.Context != 0 || e.Output != 0 || e.Images || len(e.Efforts) != 0 || e.Reasoning {
		t.Errorf("after reset: %+v", e)
	}
	if rows := ModelSpecs(); len(rows) != 0 {
		t.Errorf("specs after reset: %+v", rows)
	}
	if gone, err := ResetModelSpec("kenari/glm-5:free"); err != nil || len(gone) != 0 {
		t.Errorf("a second reset: %v %v", gone, err)
	}
}

// A bad part — a level the model hasn't, a level that is no level, a range
// that runs backwards, a model the provider doesn't serve, vision for a
// whole provider, a model from any provider — is refused, and nothing of
// the change is written, not even its good parts.
func TestModelSpecRefusalWritesNothing(t *testing.T) {
	specHome(t)
	if err := SetModelSpec("kenari/glm-5:free", SpecChange{Context: new(65536)}); err != nil {
		t.Fatal(err)
	}
	before := specFiles(t)
	for name, c := range map[string]struct {
		ref string
		c   SpecChange
	}{
		"not a level":      {"kenari/glm-5:free", SpecChange{Context: new(1 << 20), Reasoning: new("turbo")}},
		"backwards range":  {"kenari/glm-5:free", SpecChange{Output: new(4096), Reasoning: new("high-low")}},
		"bad vision":       {"kenari/glm-5:free", SpecChange{Context: new(1 << 20), Vision: new("maybe")}},
		"unserved model":   {"kenari/nope", SpecChange{Context: new(1 << 20)}},
		"provider vision":  {"kenari/*", SpecChange{Context: new(1 << 20), Vision: new("on")}},
		"provider levels":  {"kenari/*", SpecChange{Reasoning: new("low")}},
		"any provider":     {"*/glm-5:free", SpecChange{Context: new(1 << 20)}},
		"negative":         {"kenari/glm-5:free", SpecChange{Output: new(-1), Vision: new("on")}},
		"nothing said":     {"kenari/glm-5:free", SpecChange{}},
		"no such provider": {"nobody/glm-5:free", SpecChange{Context: new(1 << 20)}},
	} {
		if err := SetModelSpec(c.ref, c.c); err == nil {
			t.Errorf("%s: %s %+v was taken", name, c.ref, c.c)
		}
		if got := specFiles(t); got != before {
			t.Fatalf("%s: a refused spec wrote:\nbefore %s\nafter  %s", name, before, got)
		}
	}
}

// A model's own window and reply limit win over the ones given every model
// of its provider ("kenari/*"), which a model with none of its own takes;
// a reset of the model leaves it the provider's.
func TestModelSpecProviderWildcard(t *testing.T) {
	specHome(t)
	if err := SetModelSpec("kenari/*", SpecChange{Context: new(65536), Output: new(8192)}); err != nil {
		t.Fatal(err)
	}
	if err := SetModelSpec("kenari/glm-5:free", SpecChange{Context: new(131072), Output: new(16384)}); err != nil {
		t.Fatal(err)
	}
	if e, _ := EntryOf("kenari/glm-5:free"); e.Context != 131072 || e.Output != 16384 {
		t.Errorf("the model's own: %d %d", e.Context, e.Output)
	}
	if e, _ := EntryOf("kenari/qwen-x:free"); e.Context != 65536 || e.Output != 8192 {
		t.Errorf("the provider's: %d %d", e.Context, e.Output)
	}
	if sp, _ := SpecOf("kenari/qwen-x:free"); sp.Context.From != "provider" || sp.Output.From != "provider" {
		t.Errorf("spec from: %+v", sp)
	}
	if _, err := ResetModelSpec("kenari/glm-5:free"); err != nil {
		t.Fatal(err)
	}
	if e, _ := EntryOf("kenari/glm-5:free"); e.Context != 65536 || e.Output != 8192 {
		t.Errorf("after the model's reset: %d %d", e.Context, e.Output)
	}
	if gone, err := ResetModelSpec("kenari/*"); err != nil || !slices.Equal(gone, []string{"context", "output"}) {
		t.Errorf("provider reset: %v %v", gone, err)
	}
	if e, _ := EntryOf("kenari/qwen-x:free"); e.Context != 0 || e.Output != 0 {
		t.Errorf("after the provider's reset: %d %d", e.Context, e.Output)
	}
}

// What the user set wins over what the vendor's own list says — a plugin
// listing a 32K window, images and reasoning — and survives the list being
// fetched again with other numbers. A model with no spec keeps its list's.
func TestModelSpecWinsOverTheListAndASync(t *testing.T) {
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", "")
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	spec := "@magpie-community/opencode-x-auth"
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		os.MkdirAll(settings.Dir(), 0o700)
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": spec}}})
	write("plugin-auth.json", map[string]map[string]any{"xp": {"type": "api", "key": "sk-1234"}})
	list := func(ctx int) {
		plugin.UseCached([]plugin.Provider{{ID: "xp", Spec: spec, Name: "XP",
			Methods:  []plugin.Method{{Type: "api", Label: "API key"}},
			Accounts: []plugin.Account{{Key: "xp", Type: "api"}},
			Models: []plugin.Model{
				{ID: "deepseek-v4.1-flash-uncensored", Name: "DS", Context: ctx, Output: 8192, Image: true, ImageSaid: true, Reasoning: true},
				{ID: "other", Name: "Other", Context: ctx, Output: 8192, Image: true, ImageSaid: true},
			}}})
	}
	list(32768)
	t.Cleanup(func() { plugin.UseCached(nil) })
	if e, ok := EntryOf("xp/deepseek-v4.1-flash-uncensored"); !ok || e.Context != 32768 || !e.Images {
		t.Fatalf("the list's: %+v %v", e, ok)
	}
	if err := SetModelSpec("xp/deepseek-v4.1-flash-uncensored", SpecChange{
		Context: new(1 << 20), Output: new(65536), Vision: new("off"), Reasoning: new("off"),
	}); err != nil {
		t.Fatal(err)
	}
	check := func(when string, listed int) {
		t.Helper()
		e, _ := EntryOf("xp/deepseek-v4.1-flash-uncensored")
		if e.Context != 1<<20 || e.Output != 65536 || e.Images || e.ImageInput == nil || *e.ImageInput || !e.Reasonless || e.Reasoning {
			t.Errorf("%s: context %d output %d images %v reasonless %v reasoning %v", when, e.Context, e.Output, e.Images, e.Reasonless, e.Reasoning)
		}
		if o, _ := EntryOf("xp/other"); o.Context != listed || o.Output != 8192 || !o.Images {
			t.Errorf("%s: the model with no spec: context %d output %d images %v", when, o.Context, o.Output, o.Images)
		}
	}
	check("set", 32768)
	list(200000) // fetched again: the vendor says another window
	check("after the list is fetched again", 200000)
}

// Resetting a removed provider's spec must clear the literal stored key rather
// than resolving to a live provider whose display name matches the removed ID.
func TestResetModelSpecPrefersStoredKeyOverDisplayName(t *testing.T) {
	limitsHome(t)
	if err := Save(Provider{ID: "retired", Name: "Old", Chat: "http://127.0.0.1:1/v1", Key: "k1", Models: []string{"sample"}}); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{ID: "current", Name: "retired", Chat: "http://127.0.0.1:2/v1", Key: "k2", Models: []string{"sample"}}); err != nil {
		t.Fatal(err)
	}
	if err := SetModelSpec("retired/sample", SpecChange{Output: new(1234)}); err != nil {
		t.Fatal(err)
	}
	if err := SetModelSpec("current/sample", SpecChange{Context: new(131072), Output: new(5678)}); err != nil {
		t.Fatal(err)
	}
	if err := Delete("retired"); err != nil {
		t.Fatal(err)
	}

	gone, err := ResetModelSpec("retired/sample")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gone, []string{"output"}) {
		t.Fatalf("reset retired/sample took away %v, want [output]", gone)
	}
	s := settings.Load()
	if _, ok := s.ModelOutputs["retired/sample"]; ok {
		t.Errorf("retired/sample still present in ModelOutputs: %v", s.ModelOutputs)
	}
	if got := s.ModelOutputs["current/sample"]; got != 5678 {
		t.Errorf("current/sample output = %d, want 5678", got)
	}
	cur, err := Find("current")
	if err != nil {
		t.Fatal(err)
	}
	if got := cur.Contexts["sample"]; got != 131072 {
		t.Errorf("current/sample context = %d, want 131072", got)
	}

	// Once the retired key is gone, resetting by display name still resets the live provider.
	gone, err = ResetModelSpec("retired/sample")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gone, []string{"context", "output"}) {
		t.Fatalf("reset by display name took away %v, want [context output]", gone)
	}
	if got := settings.Load().ModelOutputs["current/sample"]; got != 0 {
		t.Errorf("current/sample output after display-name reset = %d, want 0", got)
	}
}

// #8803's siblings: taking one part of a spec away (`magpie model spec …
// --vision auto`, `--reasoning auto`, `--output auto`, `magpie model
// efforts … --reset`) for a provider that has gone, whose id is another's
// display name, takes it off the gone provider's key, and the live
// provider's spec stays.
func TestGoneProviderSpecPartsComeOffItsOwnKey(t *testing.T) {
	limitsHome(t)
	for _, p := range []Provider{
		{ID: "retired", Name: "Old", Chat: "http://127.0.0.1:1/v1", Key: "k1", Models: []string{"sample"}},
		{ID: "current", Name: "retired", Chat: "http://127.0.0.1:2/v1", Key: "k2", Models: []string{"sample"}},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, ref := range []string{"retired/sample", "current/sample"} {
		if err := SetModelSpec(ref, SpecChange{Output: new(1234), Vision: new("on"), Reasoning: new("low,high")}); err != nil {
			t.Fatal(err)
		}
		if err := SetModelSpec(ref, SpecChange{ReasoningOverride: new("low,high")}); err != nil {
			t.Fatal(err)
		}
	}
	if err := Delete("retired"); err != nil {
		t.Fatal(err)
	}
	held := func(key string) []string {
		s := settings.Load()
		var parts []string
		if _, ok := s.ModelOutputs[key]; ok {
			parts = append(parts, "output")
		}
		if _, ok := s.ModelImages[key]; ok {
			parts = append(parts, "vision")
		}
		if _, ok := s.ModelEfforts[key]; ok {
			parts = append(parts, "efforts")
		}
		if len(s.ModelEffortOverrides[key]) > 0 {
			parts = append(parts, "override")
		}
		return parts
	}
	all := []string{"output", "vision", "efforts", "override"}
	if got := held("retired/sample"); !slices.Equal(got, all) {
		t.Fatalf("retired/sample holds %v before, want %v", got, all)
	}
	steps := []struct {
		part string
		take func() (bool, error)
	}{
		{"vision", func() (bool, error) { return ChangeModelSpec("retired/sample", SpecChange{Vision: new(Auto)}) }},
		{"efforts", func() (bool, error) { return ChangeModelEfforts("retired/sample", nil) }},
		{"override", func() (bool, error) {
			return ChangeModelSpec("retired/sample", SpecChange{ReasoningOverride: new(Auto)})
		}},
		{"output", func() (bool, error) { return ChangeModelSpec("magpie/retired/sample", SpecChange{Output: new(0)}) }},
	}
	left := slices.Clone(all)
	for _, st := range steps {
		changed, err := st.take()
		if err != nil || !changed {
			t.Fatalf("taking %s off retired/sample: changed %v, %v", st.part, changed, err)
		}
		left = slices.DeleteFunc(left, func(p string) bool { return p == st.part })
		if got := held("retired/sample"); !slices.Equal(got, left) {
			t.Errorf("after taking %s off, retired/sample holds %v, want %v", st.part, got, left)
		}
		if got := held("current/sample"); !slices.Equal(got, all) {
			t.Fatalf("taking %s off retired/sample took the live provider's: current/sample holds %v, want %v", st.part, got, all)
		}
	}
	// the gone key emptied, the display name names the live provider again
	if changed, err := ChangeModelSpec("retired/sample", SpecChange{Vision: new(Auto)}); err != nil || !changed {
		t.Fatalf("by display name: changed %v, %v", changed, err)
	}
	if got := held("current/sample"); slices.Contains(got, "vision") {
		t.Errorf("current/sample still has its vision after the display-name reset: %v", got)
	}
}
