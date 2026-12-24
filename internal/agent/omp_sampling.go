package agent

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/yetone/magpie/internal/edit"
	"gopkg.in/yaml.v3"
)

// A model whose server fixes its sampling is written in omp's models.yml
// with compat.supportsSamplingParams: false (heliar126 on X: Kimi K3.2
// Flash's temperature stayed among omp's samplingParameters). omp takes a
// custom model on Chat or Responses for one that takes them all
// (pi-catalog 19.8.14 resolve.ts: supportsSamplingParams true,
// samplingParameters with temperature and top_p), so its temperature
// setting, its titles and its web searches named one the model refuses.
// With false it sends none: 19.4.2 and later on every API, 17.0.1 and later
// on Chat, Responses and Messages, 16.0.11 on Messages alone. Those before,
// back to 13.0.0, load the file and pass the key over (each run against a
// stand-in). There the gateway leaves the temperature out, as it does for
// every agent.
//
// samplingParameters would say it field by field, but only omps of late
// read it, and what fixes a temperature fixes top_p with it.

// ompSamplingKey is compat's word on whether a model takes sampling
// parameters, and ompSamplingListKey the list of those it takes.
const (
	ompSamplingKey     = "supportsSamplingParams"
	ompSamplingListKey = "samplingParameters"
)

func ompNoSampling() map[string]any { return map[string]any{ompSamplingKey: false} }

// ompSamplingWroteKey is where the stash keeps the models magpie wrote
// supportsSamplingParams: false on in the models.yml at path, telling it
// from one the user typed: magpie's goes once the model takes a
// temperature after all, theirs stays.
func ompSamplingWroteKey(path string) string { return "omp.sampling." + path }

// ompSamplingKept is e with what the user typed into the compat of one of
// magpie's models in the models.yml at path kept, and magpie's
// supportsSamplingParams: false only where they said nothing of sampling:
// neither there nor in magpie's provider block, whose compat a model's own
// comes before (mergeCompat in pi-coding-agent). modelOverrides come after
// both and hold on their own.
func ompSamplingKept(path string, e ompProviderEntry) ompProviderEntry {
	provider, byModel, read := ompUsersCompat(path)
	key := ompSamplingWroteKey(path)
	was := unstashPeek(key)
	var wrote, rec []string
	_ = json.Unmarshal([]byte(was), &wrote)
	says := func(c map[string]any) bool {
		_, a := c[ompSamplingKey]
		_, b := c[ompSamplingListKey]
		return a || b
	}
	e.Models = slices.Clone(e.Models)
	for i := range e.Models {
		m := &e.Models[i]
		fixed := m.Compat != nil
		compat := maps.Clone(byModel[m.ID])
		ours := compat[ompSamplingKey] == false && slices.Contains(wrote, m.ID)
		if ours {
			delete(compat, ompSamplingKey)
		}
		wants := fixed && read && !says(provider) && !says(compat)
		if wants {
			if compat == nil {
				compat = map[string]any{}
			}
			compat[ompSamplingKey] = false
		}
		// one in the file stays recorded until a sync has taken it out:
		// this is asked of a file to be compared too, not only written
		if wants || ours {
			rec = append(rec, m.ID)
		}
		if m.Compat = compat; len(compat) == 0 {
			m.Compat = nil
		}
	}
	if !read {
		return e
	}
	now := ""
	if len(rec) > 0 {
		slices.Sort(rec)
		b, _ := json.Marshal(rec)
		now = string(b)
	}
	if now != was {
		stash(map[string]string{key: now})
	}
	return e
}

// ompUsersCompat is the compat in magpie's provider block of the models.yml
// at path, and in each of its models, by id. read is false for a file that
// can't be read or parsed: magpie then says nothing of sampling over what
// it couldn't see.
func ompUsersCompat(path string) (provider map[string]any, byModel map[string]map[string]any, read bool) {
	raw, err := edit.Read(path)
	if err != nil {
		return nil, nil, false
	}
	var doc struct {
		Providers map[string]any `yaml:"providers"`
	}
	if yaml.Unmarshal(raw, &doc) != nil {
		return nil, nil, false
	}
	p, _ := doc.Providers[magpieID].(map[string]any)
	provider, _ = p["compat"].(map[string]any)
	list, _ := p["models"].([]any)
	byModel = map[string]map[string]any{}
	for _, x := range list {
		m, _ := x.(map[string]any)
		id, _ := m["id"].(string)
		if c, _ := m["compat"].(map[string]any); id != "" && len(c) > 0 {
			byModel[id] = c
		}
	}
	return provider, byModel, true
}
