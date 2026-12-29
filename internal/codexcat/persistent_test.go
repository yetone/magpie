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

// AGI_on_the_way on X: Codex's Persistent mode for magpie's other models.
// Codex offers it on any model whose entry lists "persistent" and does
// the mode itself (instructions, a day's deadline, the clock), so
// magpie's entry for another vendor's model that reasons at levels, with
// a window of at least 128K, lists it last with Codex's description, the
// clock and the turn budget. Never the default level. Not a model with no
// levels, a small or unknown window, an OpenAI model (OpenAI's own list
// says which have it) but one that has it there and is served by another
// account, or a ChatGPT account's.
func TestPersistentOnOtherVendorsModels(t *testing.T) {
	v1Home(t, `{"etag":"W/\"a\"","models":[]}`)
	fixture, err := os.ReadFile(persistentBudgetFile)
	if err != nil {
		t.Fatal(err)
	}
	var wantBudget map[string]any
	if err := json.Unmarshal(fixture, &wantBudget); err != nil {
		t.Fatal(err)
	}
	upToMax := []string{"low", "medium", "high", "xhigh", "max"}
	ms := []catalog.Model{
		{ID: "anthropic/claude-opus-4-8", Name: "Claude Opus", Efforts: upToMax, Context: 1_000_000},
		{ID: "zhipu/glm-5.3", Name: "GLM-5.3", Efforts: []string{"low", "high", "max"}, Context: 200_000},
		{ID: "deepseek/deepseek-v4-pro", Name: "DeepSeek V4 Pro", Efforts: []string{"high", "max"}, Context: 128_000},
		{ID: "group/mixed", Name: "mixed", Efforts: []string{"low", "medium", "high"}, Context: 200_000},
		{ID: "kimi/kimi-k3", Name: "Kimi K3", Context: 256_000},
		{ID: "small/qwen-9b", Name: "Qwen 9B", Efforts: upToMax, Context: 32_768},
		{ID: "relay/unknown", Name: "unknown", Efforts: upToMax},
		{ID: "openai/gpt-6.3-sol", Name: "GPT-6.3 Sol", Efforts: upToMax, Context: 272_000},
		{ID: "copilot/gpt-6.3-astra", Name: "GPT-6.3 Astra", Efforts: upToMax, Context: 272_000},
		// GPT-6.3 Astra at an account whose list leaves the level out
		// (provider.persistentStandIn; yuushabu_buyinn on X), and an auto
		// group of such; not one with no levels, nor a group with levels
		// the user named
		{ID: "devin/gpt-6.3-astra", Name: "GPT-6.3 Astra", Efforts: upToMax, Context: 272_000, PersistentToo: true},
		{ID: "group/gpt-6.3-astra", Name: "GPT-6.3 Astra", Provider: "openai", Efforts: upToMax, Context: 272_000, PersistentToo: true},
		{ID: "bare/gpt-6.3-astra", Name: "GPT-6.3 Astra", Context: 272_000, PersistentToo: true},
		{ID: "group/named", Name: "named", Efforts: upToMax, Context: 272_000, PersistentToo: true, LevelsNamed: true},
		{ID: "codex/some-model", Name: "a ChatGPT account's", Efforts: upToMax, Context: 272_000},
		// a relay's rename the user said is gpt-6.1-sol
		{ID: "relay/sol-of-mine", Name: "sol-of-mine", Provider: "openai", Efforts: upToMax, Context: 272_000},
	}
	offered := map[string]bool{"anthropic/claude-opus-4-8": true, "zhipu/glm-5.3": true, "deepseek/deepseek-v4-pro": true, "group/mixed": true,
		"devin/gpt-6.3-astra": true, "group/gpt-6.3-astra": true}
	type gotLevel struct {
		Effort      string `json:"effort"`
		Description string `json:"description"`
	}
	var got struct {
		Models []struct {
			Slug     string         `json:"slug"`
			Tools    []string       `json:"experimental_supported_tools"`
			Messages map[string]any `json:"model_messages"`
			Default  string         `json:"default_reasoning_level"`
			Levels   []gotLevel     `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(Catalog(ms), &got); err != nil || len(got.Models) != len(ms) {
		t.Fatalf("%v %d models", err, len(got.Models))
	}
	for _, m := range got.Models {
		has := slices.ContainsFunc(m.Levels, func(l gotLevel) bool { return l.Effort == "persistent" })
		if has != offered[m.Slug] {
			t.Errorf("%s: levels %+v, Persistent wanted %v", m.Slug, m.Levels, offered[m.Slug])
			continue
		}
		if !has {
			continue
		}
		if last := m.Levels[len(m.Levels)-1]; last.Effort != "persistent" || last.Description != "Keep working on long-running tasks" {
			t.Errorf("%s: last level %+v", m.Slug, last)
		}
		if !slices.Contains(m.Tools, "clock") {
			t.Errorf("%s: tools %v, no clock", m.Slug, m.Tools)
		}
		if budget, _ := m.Messages["persistent_turn_budget"].(map[string]any); !reflect.DeepEqual(budget, wantBudget) {
			t.Errorf("%s: persistent_turn_budget %#v", m.Slug, m.Messages["persistent_turn_budget"])
		}
		if m.Default == "persistent" {
			t.Errorf("%s: default level persistent", m.Slug)
		}
	}
	// the levels the agents' effort controls and Settings offer, the same
	if got := Levels(ms[0]); !slices.Equal(got, []string{"low", "medium", "high", "xhigh", "max", "ultra", "persistent"}) {
		t.Errorf("Levels(%s) = %v", ms[0].ID, got)
	}
}
