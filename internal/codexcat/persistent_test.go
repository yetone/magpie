package codexcat

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// persistentBudgetFile is model_messages.persistent_turn_budget from
// gpt-6.3-astra's entry in openai/codex's rust-v0.177.4 models.json, as it
// is there.
const persistentBudgetFile = "testdata/codex-rust-v0.177.4/gpt-6.3-astra-persistent.json"

// lmio07426558 on X: GPT-6.3 Astra's Persistent. Where magpie offers it
// (OpenAI's API, provider.OffersPersistent), its entry says it as Codex's
// own does: last, "Keep working on long-running tasks", with the clock tool
// the model keeps to its deadline by. An entry without it gets no clock.
func TestPersistentEntry(t *testing.T) {
	v1Home(t, `{"etag":"W/\"a\"","models":[]}`)
	levels := []string{"low", "medium", "high", "xhigh", "max", "ultra"}
	ms := []catalog.Model{
		{ID: "openai/gpt-6.3-astra", Name: "GPT-6.3 Astra", Efforts: append(slices.Clone(levels), "persistent"), AgentsV2: true},
		{ID: "openai/gpt-6.3-sol", Name: "GPT-6.3 Sol", Efforts: levels, AgentsV2: true},
	}
	var got struct {
		Models []struct {
			Slug   string   `json:"slug"`
			Tools  []string `json:"experimental_supported_tools"`
			Levels []struct {
				Effort      string `json:"effort"`
				Description string `json:"description"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(Catalog(ms), &got); err != nil || len(got.Models) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	for _, m := range got.Models {
		astra := m.Slug == "openai/gpt-6.3-astra"
		last := m.Levels[len(m.Levels)-1]
		if astra && (last.Effort != "persistent" || last.Description != "Keep working on long-running tasks") {
			t.Errorf("%s: levels %+v", m.Slug, m.Levels)
		}
		if !astra && slices.ContainsFunc(m.Levels, func(l struct {
			Effort      string `json:"effort"`
			Description string `json:"description"`
		}) bool {
			return l.Effort == "persistent"
		}) {
			t.Errorf("%s: levels %+v", m.Slug, m.Levels)
		}
		if slices.Contains(m.Tools, "clock") != astra {
			t.Errorf("%s: tools %v", m.Slug, m.Tools)
		}
	}
	if effortLabel("persistent") != "Persistent" {
		t.Errorf("label %q", effortLabel("persistent"))
	}
}

// A relay's GPT-6.3 Astra is the model whose Persistent upstream Codex
// defines (model_messages.persistent_turn_budget), but a relay has no entry
// in Codex's cache and the bundled catalog carries instructions alone. Its
// generated entry must still keep the upstream budget, and an entry without
// Persistent must not gain the field.
func TestPersistentRelayCatalogKeepsTurnBudget(t *testing.T) {
	v1Home(t, `{"etag":"W/\"a\"","models":[]}`)
	fixture, err := os.ReadFile(persistentBudgetFile)
	if err != nil {
		t.Fatal(err)
	}
	var wantBudget map[string]any
	if err := json.Unmarshal(fixture, &wantBudget); err != nil {
		t.Fatal(err)
	}
	levels := []string{"low", "medium", "high", "xhigh", "max", "ultra", "persistent"}
	type gotLevel struct {
		Effort string `json:"effort"`
	}
	type gotModel struct {
		Slug     string         `json:"slug"`
		Messages map[string]any `json:"model_messages"`
		Levels   []gotLevel     `json:"supported_reasoning_levels"`
	}
	var got struct {
		Models []gotModel `json:"models"`
	}
	err = json.Unmarshal(Catalog([]catalog.Model{
		{ID: "relay/gpt-6.3-astra", Name: "GPT-6.3 Astra", Efforts: levels, Context: 272000},
		{ID: "relay/gpt-6.2-astra", Name: "GPT-6.2 Astra", Efforts: levels[:len(levels)-1], Context: 272000},
	}), &got)
	if err != nil || len(got.Models) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	bySlug := map[string]gotModel{}
	for _, m := range got.Models {
		bySlug[m.Slug] = m
	}
	astra := bySlug["relay/gpt-6.3-astra"]
	budget, ok := astra.Messages["persistent_turn_budget"].(map[string]any)
	if !ok || !reflect.DeepEqual(budget, wantBudget) {
		t.Errorf("relay/gpt-6.3-astra persistent_turn_budget = %#v, want %#v", astra.Messages["persistent_turn_budget"], wantBudget)
	}
	before := bySlug["relay/gpt-6.2-astra"]
	if _, ok := before.Messages["persistent_turn_budget"]; ok {
		t.Errorf("relay/gpt-6.2-astra, without Persistent, gained persistent_turn_budget: %#v", before.Messages)
	}
	if slices.ContainsFunc(before.Levels, func(l gotLevel) bool { return l.Effort == "persistent" }) {
		t.Errorf("relay/gpt-6.2-astra's levels gained Persistent: %+v", before.Levels)
	}
}

// A relay-renamed Astra (tagged or mapped via catalog.UserSame) that
// provider.OffersPersistent accepts must keep persistent_turn_budget too.
func TestPersistentRelayRenameKeepsTurnBudget(t *testing.T) {
	v1Home(t, `{"etag":"W/\"a\"","models":[]}`)
	prevSame := catalog.UserSame
	catalog.UserSame = func(bare string) (string, bool) {
		if bare == "custom-astra-alias" {
			return "gpt-6.3-astra", true
		}
		return "", false
	}
	t.Cleanup(func() { catalog.UserSame = prevSame })

	fixture, err := os.ReadFile(persistentBudgetFile)
	if err != nil {
		t.Fatal(err)
	}
	var wantBudget map[string]any
	if err := json.Unmarshal(fixture, &wantBudget); err != nil {
		t.Fatal(err)
	}
	levels := []string{"low", "medium", "high", "xhigh", "max", "ultra", "persistent"}
	var got struct {
		Models []struct {
			Slug     string         `json:"slug"`
			Messages map[string]any `json:"model_messages"`
		} `json:"models"`
	}
	err = json.Unmarshal(Catalog([]catalog.Model{
		{ID: "relay/gpt-6.3-astra:nitro", Name: "GPT-6.3 Astra", Efforts: levels, Context: 272000},
		{ID: "relay/custom-astra-alias", Name: "Custom Astra", Efforts: levels, Context: 272000},
	}), &got)
	if err != nil || len(got.Models) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	for _, m := range got.Models {
		budget, ok := m.Messages["persistent_turn_budget"].(map[string]any)
		if !ok || !reflect.DeepEqual(budget, wantBudget) {
			t.Errorf("%s persistent_turn_budget = %#v, want %#v", m.Slug, m.Messages["persistent_turn_budget"], wantBudget)
		}
	}
}
