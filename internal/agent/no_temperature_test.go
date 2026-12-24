package agent

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"gopkg.in/yaml.v3"
)

// strictRelay saves relay's list: strict takes no temperature unless it is
// said to, plain takes one, and nothing is said of unsaid.
func strictRelay(t *testing.T, strict bool) {
	t.Helper()
	yes := true
	if err := catalog.SaveLive("relay", "http://127.0.0.1:1/v1", []catalog.Model{
		{ID: "strict", Name: "Strict", Temperature: &strict},
		{ID: "plain", Name: "Plain", Temperature: &yes},
		{ID: "unsaid", Name: "Unsaid"},
	}); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
}

// noTemperatureHome is a sandbox with relay's models (strictRelay), Kimi's
// API with one model whose server fixes its sampling and nothing said of it
// anywhere, and two groups: fixed, whose members all take no temperature,
// and mixed, one of whose does.
func noTemperatureHome(t *testing.T) string {
	t.Helper()
	home := syncHome(t)
	strictRelay(t, false)
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"strict", "plain", "unsaid"}},
		{ID: "moon", Name: "Moonshot", Key: "k", Chat: "https://api.moonshot.cn/v1", Models: []string{"kimi-k3.2-flash", "kimi-k2-0905-preview"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "fixed", Name: "Fixed", Members: []string{"relay/strict", "moon/kimi-k3.2-flash"}},
		{ID: "mixed", Name: "Mixed", Members: []string{"relay/strict", "relay/plain"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

var (
	noTemperatureModels = []string{"group/fixed", "moon/kimi-k3.2-flash", "relay/strict"}
	temperatureModels   = []string{"group/mixed", "moon/kimi-k2-0905-preview", "relay/plain", "relay/unsaid"}
)

func TestNoTemperatureIn(t *testing.T) {
	noTemperatureHome(t)
	ms := sharedModels("omp")
	for _, id := range slices.Concat(noTemperatureModels, temperatureModels) {
		if !slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == id }) {
			t.Errorf("%s isn't listed", id)
		}
	}
	if got := slices.Sorted(maps.Keys(noTemperatureIn(ms))); !slices.Equal(got, noTemperatureModels) {
		t.Errorf("no temperature: %v, want %v", got, noTemperatureModels)
	}
}

// ompCompats is the compat of each model of magpie's in the models.yml at
// path, those with none left out.
func ompCompats(t *testing.T, path string) map[string]map[string]any {
	t.Helper()
	raw, _ := os.ReadFile(path)
	var doc struct {
		Providers map[string]struct {
			Models []struct {
				ID     string         `yaml:"id"`
				Compat map[string]any `yaml:"compat"`
			} `yaml:"models"`
		} `yaml:"providers"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	out := map[string]map[string]any{}
	for _, m := range doc.Providers[magpieID].Models {
		if m.Compat != nil {
			out[m.ID] = m.Compat
		}
	}
	return out
}

// ompTyped is the user's editor: compat typed into models of magpie's, a
// nil one taken out.
func ompTyped(t *testing.T, path string, compat map[string]map[string]any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	ms := doc["providers"].(map[string]any)[magpieID].(map[string]any)["models"].([]any)
	for _, x := range ms {
		m := x.(map[string]any)
		c, typed := compat[m["id"].(string)]
		if !typed {
			continue
		}
		if m["compat"] = c; c == nil {
			delete(m, "compat")
		}
	}
	b, _ := yaml.Marshal(doc)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// heliar126 on X: with Kimi K3.2 Flash, whose server fixes its temperature,
// omp still had one among the model's samplingParameters. magpie writes
// supportsSamplingParams: false on a model known to take none, with every
// version of omp, and on no other; what the user types into a model's
// compat stays.
func TestOmpNoSamplingWhereFixed(t *testing.T) {
	home := noTemperatureHome(t)
	if err := omp(home).Field("model").Set("magpie/relay/strict"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".omp", "agent", "models.yml")
	sync := func() {
		t.Helper()
		if err := omp(home).Sync(); err != nil {
			t.Fatal(err)
		}
	}
	want := func(when string, want map[string]map[string]any) {
		t.Helper()
		if got := ompCompats(t, path); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: compat %v, want %v\n%s", when, got, want, readFile(path))
		}
	}
	none := map[string]any{"supportsSamplingParams": false}
	want("set", map[string]map[string]any{"group/fixed": none, "moon/kimi-k3.2-flash": none, "relay/strict": none})
	was := readFile(path)
	sync()
	if readFile(path) != was {
		t.Fatalf("a second sync wrote\n%s\nover\n%s", readFile(path), was)
	}

	// the user's: strict is let have a temperature after all, the group a
	// list of its own, plain none, and other keys beside magpie's
	typed := map[string]map[string]any{
		"relay/strict":         {"supportsSamplingParams": true, "supportsStore": false},
		"group/fixed":          {"samplingParameters": []any{"top_p"}},
		"relay/plain":          {"supportsSamplingParams": false},
		"moon/kimi-k3.2-flash": {"supportsSamplingParams": false, "maxTokensField": "max_tokens"},
	}
	ompTyped(t, path, typed)
	sync()
	want("typed", typed)
	sync()
	want("typed, synced again", typed)

	// strict's own taken out again, magpie's is back; then the vendor takes
	// a temperature: magpie's goes, and the user's on plain stays
	ompTyped(t, path, map[string]map[string]any{"relay/strict": nil})
	sync()
	typed["relay/strict"] = none
	want("strict's taken out", typed)
	strictRelay(t, true)
	omp(home).Drift() // a look at the file before the write forgets nothing
	sync()
	delete(typed, "relay/strict")
	want("strict takes one now", typed)
}

// A compat the user gave magpie's whole provider block says it for each
// model of it, and a file magpie can't read is left to say it.
func TestOmpNoSamplingProvidersOwn(t *testing.T) {
	home := noTemperatureHome(t)
	path := filepath.Join(home, ".omp", "agent", "models.yml")
	for _, key := range []string{"supportsSamplingParams", "samplingParameters"} {
		os.RemoveAll(filepath.Dir(path))
		if err := omp(home).Field("model").Set("magpie/relay/strict"); err != nil {
			t.Fatal(err)
		}
		if got := ompCompats(t, path); len(got) != 3 {
			t.Fatalf("compat %v", got)
		}
		var v any = true
		if key == "samplingParameters" {
			v = []string{"temperature"}
		}
		if err := edit.SetYAML(path, edit.KV{Path: "providers.magpie.compat." + key, Value: v}); err != nil {
			t.Fatal(err)
		}
		if err := omp(home).Sync(); err != nil {
			t.Fatal(err)
		}
		if got := ompCompats(t, path); len(got) != 0 {
			t.Errorf("provider's %s: models' compat %v", key, got)
		}
	}
	bad := filepath.Join(home, "bad.yml")
	writeFile(t, bad, "providers:\n  magpie: [\n")
	e := ompSamplingKept(bad, ompProviderAt("http://127.0.0.1:3425", ""))
	for _, m := range e.Models {
		if m.Compat != nil {
			t.Errorf("%s: compat %v over a file that doesn't parse", m.ID, m.Compat)
		}
	}
}

// OpenCode 2 is told in a model's capabilities, beside what it says of
// itself; the user's word that one takes a temperature stays. OpenCode 1,
// which sends a temperature only to a model said to take one, is told
// nothing, as before.
func TestOpenCodeNoTemperatureWhereFixed(t *testing.T) {
	home := noTemperatureHome(t)
	openCodeAt(t, "2.0.4") // one that has the list in its file (openCodeDiscovers)
	oc := opencode(home, filepath.Join(home, ".config"))
	if err := oc.Apply("model", "magpie/relay/strict"); err != nil {
		t.Fatal(err)
	}
	said := func() map[string]any {
		out := map[string]any{}
		raw, _ := edit.GetJSON(oc.Path, openCodeNativeKey+".models")
		gjson.Parse(raw).ForEach(func(id, m gjson.Result) bool {
			if v := m.Get("capabilities.temperature"); v.Exists() {
				out[id.String()] = v.Value()
			}
			return true
		})
		return out
	}
	want := map[string]any{}
	for _, id := range noTemperatureModels {
		want[id] = false
	}
	if got := said(); !reflect.DeepEqual(got, want) {
		t.Fatalf("capabilities.temperature %v, want %v\n%s", got, want, readFile(oc.Path))
	}
	// the three an OpenCode 2 before 2.0.25 wants beside it, its own
	// defaults for a model that says none
	raw, _ := edit.GetJSON(oc.Path, openCodeNativeKey+`.models.relay/strict.capabilities`)
	if !sameJSON(raw, map[string]any{"tools": true, "input": []string{"text", "image"}, "output": []string{"text"}, "temperature": false}) {
		t.Errorf("relay/strict's capabilities %s", raw)
	}
	if raw, ok := edit.GetJSON(oc.Path, openCodeNativeKey+`.models.relay/plain.capabilities`); ok {
		t.Errorf("relay/plain's capabilities %s", raw)
	}
	if err := edit.SetJSON(oc.Path, edit.KV{Path: openCodeNativeKey + ".models.relay/strict.capabilities.temperature", Value: true}); err != nil {
		t.Fatal(err)
	}
	if err := oc.Sync(); err != nil {
		t.Fatal(err)
	}
	want["relay/strict"] = true
	if got := said(); !reflect.DeepEqual(got, want) {
		t.Fatalf("with the user's: %v, want %v\n%s", got, want, readFile(oc.Path))
	}

	b, _ := json.Marshal(magpieProviderJSONAt("opencode", "opencode", "http://127.0.0.1:3425"))
	gjson.GetBytes(b, "models").ForEach(func(id, m gjson.Result) bool {
		if m.Get("temperature").Exists() || m.Get("capabilities").Exists() {
			t.Errorf("OpenCode 1's %s: %s", id, m.Raw)
		}
		return true
	})
}

// Zoo Code's supportsTemperature, VS Code's modelOptions and Raycast's
// temperature ability say the same of the same models.
func TestNoTemperatureInOtherAgents(t *testing.T) {
	noTemperatureHome(t)
	for i, id := range slices.Concat(noTemperatureModels, temperatureModels) {
		fixed := i < len(noTemperatureModels)
		b, _ := json.Marshal(zooCodeModelInfo(catalog.Model{ID: id}))
		if v := gjson.GetBytes(b, "supportsTemperature"); v.Exists() != fixed || v.Bool() {
			t.Errorf("Zoo Code's %s: %s", id, b)
		}
		for _, vendor := range []string{vscodeEndpoint, vscodeOAI} {
			b, _ := json.Marshal(vscodeGroupJSON(vscodeStable, vendor))
			got := gjson.GetBytes(b, `models.#(id=="`+id+`").modelOptions`).Raw
			want := ""
			if fixed && vendor == vscodeEndpoint {
				want = `{"temperature":null,"top_p":null}`
			}
			if got != want {
				t.Errorf("VS Code's %s for %s: modelOptions %s, want %s", id, vendor, got, want)
			}
		}
		ms := raycastProviderYAML("http://127.0.0.1:3425").Models
		at := slices.IndexFunc(ms, func(m raycastModel) bool { return m.ID == id })
		if at < 0 {
			t.Errorf("Raycast has no %s", id)
		} else if ms[at].Abilities.Temperature.Supported == fixed {
			t.Errorf("Raycast's %s: temperature supported %v", id, !fixed)
		}
	}
}
