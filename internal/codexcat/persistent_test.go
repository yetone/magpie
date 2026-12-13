package codexcat

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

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
