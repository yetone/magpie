package gateway

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/provider"
)

// yuushabu_buyinn on X: Copilot's GPT-6.3 Astra had no Persistent in Codex
// while DeepSeek had it. Codex's list offers it there, not on Copilot's
// Sol, which has none at OpenAI either; and Codex's "disabled", which
// Copilot has no word for, goes to it as the model's strongest level,
// relayed as it came or made again (Codex's web_search on).
func TestPersistentOnCopilotsAstra(t *testing.T) {
	c := copilotSol(t)
	s := New()

	var cat struct {
		Models []struct {
			Slug   string `json:"slug"`
			Levels []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	json.Unmarshal(codexcat.Catalog(provider.CodexListed()), &cat)
	found := 0
	for _, m := range cat.Models {
		want, ok := map[string]bool{"copilot/gpt-6.3-astra": true, "copilot/gpt-6.1-sol": false, "copilot/gpt-6-luna": false}[m.Slug]
		if !ok {
			continue
		}
		found++
		var levels []string
		for _, l := range m.Levels {
			levels = append(levels, l.Effort)
		}
		if slices.Contains(levels, "persistent") != want || !slices.Contains(levels, "max") {
			t.Errorf("Codex's %s: %v, Persistent wanted %v", m.Slug, levels, want)
		}
	}
	if found != 3 {
		t.Fatalf("Codex's list has %d of Copilot's three: %+v", found, cat.Models)
	}

	for _, tools := range []string{``, `,"tools":[{"type":"web_search"}]`} {
		code, out := postTo(t, s, "/v1/responses", `{"model":"copilot/gpt-6.3-astra","stream":true,"reasoning":{"effort":"disabled"},"input":"hi"`+tools+`}`)
		if code != 200 {
			t.Fatalf("%s: %d %s", tools, code, out)
		}
		if r, _ := c.last(t)["reasoning"].(map[string]any); r["effort"] != "max" {
			t.Errorf("%s: Copilot was sent effort %v, want max", tools, r["effort"])
		}
	}
}
