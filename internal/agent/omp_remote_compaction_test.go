package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"gopkg.in/yaml.v3"
)

// OipsAnthony on X: with "Codex 在此服务商上原生压缩" on for a provider, omp
// still summarised long conversations itself, as magpie's models.yml gave
// its models no remoteCompaction. A model asked on openai-responses whose
// provider compacts natively (a group's every member) now has enabled and
// v2StreamingEnabled, for an omp that takes them; no other model does, and
// a key the user set in magpie's provider block holds over magpie's.
func TestOmpRemoteCompactionWhereNative(t *testing.T) {
	home := syncHome(t)
	version := "19.8.6"
	was := ompVersion
	ompVersion = func() string { return version }
	t.Cleanup(func() { ompVersion = was })
	for _, p := range []provider.Provider{
		{ID: "oa", Name: "OA", Key: "k", Responses: "http://127.0.0.1:1/v1", Models: []string{"gpt-6.1-sol"}, NativeCompaction: true},
		{ID: "relay", Name: "Relay", Key: "k", Responses: "http://127.0.0.1:2/v1", Models: []string{"gpt-6.1-terra"}},
		{ID: "an", Name: "An", Key: "k", Anthropic: "http://127.0.0.1:3", Models: []string{"claude-sonnet-5"}},
		{ID: "ch", Name: "Ch", Key: "k", Chat: "http://127.0.0.1:4/v1", Models: []string{"glm-5.3"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "native", Name: "Native", Members: []string{"oa/gpt-6.1-sol"}},
		{ID: "mixed", Name: "Mixed", Members: []string{"oa/gpt-6.1-sol", "relay/gpt-6.1-terra"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	a := omp(home)
	if err := a.Field("model").Set("magpie/oa/gpt-6.1-sol"); err != nil {
		t.Fatal(err)
	}
	models := filepath.Join(home, ".omp", "agent", "models.yml")
	read := func() (map[string]any, map[string]map[string]any) {
		t.Helper()
		b, err := os.ReadFile(models)
		if err != nil {
			t.Fatal(err)
		}
		var file map[string]any
		if err := yaml.Unmarshal(b, &file); err != nil {
			t.Fatal(err)
		}
		pm := file["providers"].(map[string]any)["magpie"].(map[string]any)
		ms := map[string]map[string]any{}
		for _, raw := range pm["models"].([]any) {
			m := raw.(map[string]any)
			ms[m["id"].(string)] = m
		}
		return pm, ms
	}
	sync := func() {
		t.Helper()
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
	}
	both := map[string]any{"enabled": true, "v2StreamingEnabled": true}
	// expect is each model's remoteCompaction, nil for none
	expect := func(when string, want map[string]any) {
		t.Helper()
		_, ms := read()
		for _, id := range []string{"oa/gpt-6.1-sol", "relay/gpt-6.1-terra", "an/claude-sonnet-5", "ch/glm-5.3", "group/native", "group/mixed"} {
			m, ok := ms[id]
			if !ok {
				t.Fatalf("%s: no %s in %v", when, id, ms)
			}
			var w any
			if v, ok := want[id]; ok {
				w = v
			}
			if got := m["remoteCompaction"]; !reflect.DeepEqual(got, w) {
				t.Errorf("%s: %s remoteCompaction %v, want %v (api %v)", when, id, got, w, m["api"])
			}
		}
	}

	expect("unpicked", map[string]any{"oa/gpt-6.1-sol": both, "group/native": both})

	// on Responses picked: the same models; on Chat or Messages: none
	f := a.Field("protocol")
	for _, c := range []struct {
		on   string
		want map[string]any
	}{
		{"openai-responses", map[string]any{"oa/gpt-6.1-sol": both, "group/native": both}},
		{"openai-completions", nil},
		{"anthropic-messages", nil},
		{"", map[string]any{"oa/gpt-6.1-sol": both, "group/native": both}},
	} {
		if err := f.Set(c.on); err != nil {
			t.Fatal(err)
		}
		sync()
		expect("picked "+c.on, c.want)
	}

	// an omp before V2's key, or one whose version isn't known: none
	for _, v := range []string{"16.2.12", ""} {
		version = v
		sync()
		expect("omp "+v, nil)
	}
	version = "16.2.13"
	sync()
	expect("omp 16.2.13", map[string]any{"oa/gpt-6.1-sol": both, "group/native": both})

	// the user's keys in magpie's provider block hold: model-level would
	// come before them in omp, so magpie leaves each out
	setTheirs := func(rc map[string]any) {
		t.Helper()
		b, err := os.ReadFile(models)
		if err != nil {
			t.Fatal(err)
		}
		var file map[string]any
		if err := yaml.Unmarshal(b, &file); err != nil {
			t.Fatal(err)
		}
		pm := file["providers"].(map[string]any)["magpie"].(map[string]any)
		pm["remoteCompaction"] = rc
		pm["modelOverrides"] = map[string]any{"oa/gpt-6.1-sol": map[string]any{"contextWindow": 100000}}
		if b, err = yaml.Marshal(file); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(models, b, 0o600); err != nil {
			t.Fatal(err)
		}
		sync()
		pm, _ = read()
		if !reflect.DeepEqual(pm["remoteCompaction"], rc) || pm["modelOverrides"] == nil {
			t.Errorf("the user's provider block lost %v: %v", rc, pm)
		}
	}
	setTheirs(map[string]any{"enabled": false})
	expect("user's enabled false", map[string]any{"oa/gpt-6.1-sol": map[string]any{"v2StreamingEnabled": true}, "group/native": map[string]any{"v2StreamingEnabled": true}})
	setTheirs(map[string]any{"enabled": true, "v2StreamingEnabled": false})
	expect("user's both", nil)

	// native compaction turned off: gone on the next sync
	setTheirs(map[string]any{"endpoint": "http://127.0.0.1:9/v1/responses/compact"})
	expect("user's endpoint only", map[string]any{"oa/gpt-6.1-sol": both, "group/native": both})
	if err := provider.SetNativeCompaction("oa", false); err != nil {
		t.Fatal(err)
	}
	sync()
	expect("native off", nil)
}
