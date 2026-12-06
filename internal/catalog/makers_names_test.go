package catalog

import (
	"os"
	"path/filepath"
	"testing"
)

// makersCatalog is models.dev as magpie kept it on 12-06, cut to the
// rows of the models shangyuan0818 named on X and their kin: kilo's
// router-style names ("Anthropic: …"), the one place Claude Mythos 5.2
// is listed, under its dotted id; OpenAI's own list; Volcengine's dated
// DeepSeek snapshots; and a host that names o3 with its maker's word
// before it and Claude Sonnet 4.5 as models.dev's alias. The bytes of
// each row are the cache's, cut to id, name and canonical_model_id.
const makersCatalog = `{
  "kilo": {"models": {
    "anthropic/claude-mythos-5.1": {"id": "anthropic/claude-mythos-5.1", "name": "Anthropic: Claude Mythos 5.1", "canonical_model_id": "anthropic/claude-mythos-5-1"},
    "anthropic/claude-mythos-5.2": {"id": "anthropic/claude-mythos-5.2", "name": "Anthropic: Claude Mythos 5.2"},
    "openai/gpt-6.2-sol": {"id": "openai/gpt-6.2-sol", "name": "OpenAI: GPT-6.2 Sol", "canonical_model_id": "openai/gpt-6.2-sol"}
  }},
  "openai": {"models": {
    "gpt-6.2-sol": {"id": "gpt-6.2-sol", "name": "GPT-6.2 Sol"},
    "gpt-5.3-codex": {"id": "gpt-5.3-codex", "name": "GPT-5.3 Codex"}
  }},
  "moonshotai": {"models": {
    "kimi-k3": {"id": "kimi-k3", "name": "Kimi K3"},
    "kimi-k3.1-pro-highspeed": {"id": "kimi-k3.1-pro-highspeed", "name": "Kimi K3.1 Pro Highspeed"}
  }},
  "volcengine": {"models": {
    "deepseek-v4-1-flash-261017": {"id": "deepseek-v4-1-flash-261017", "name": "DeepSeek V4.1 Flash 1017"},
    "deepseek-v4-1-flash-260910": {"id": "deepseek-v4-1-flash-260910", "name": "DeepSeek V4.1 Flash"}
  }},
  "host": {"models": {
    "o3": {"id": "o3", "name": "OpenAI o3"},
    "claude-sonnet-4.5": {"id": "claude-sonnet-4.5", "name": "Claude Sonnet 4.5 (latest)"}
  }}
}`

// makersLabs is models.dev's lab file (models.json) for them, each row as
// the cache has it: the makers' own names.
const makersLabs = `{
  "anthropic/claude-mythos-5-1": {"id": "anthropic/claude-mythos-5-1", "name": "Claude Mythos 5.1"},
  "anthropic/claude-sonnet-4-5": {"id": "anthropic/claude-sonnet-4-5", "name": "Claude Sonnet 4.5 (latest)"},
  "deepseek/deepseek-v4.1-flash": {"id": "deepseek/deepseek-v4.1-flash", "name": "DeepSeek V4.1 Flash"},
  "openai/gpt-6.2-sol": {"id": "openai/gpt-6.2-sol", "name": "GPT-6.2 Sol"},
  "openai/o3": {"id": "openai/o3", "name": "o3"},
  "mistral/mistral-large-latest": {"id": "mistral/mistral-large-latest", "name": "Mistral Large (latest)"}
}`

func useMakersCatalog(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	api, labs := filepath.Join(dir, "api.json"), filepath.Join(dir, "labs.json")
	os.WriteFile(api, []byte(makersCatalog), 0o644)
	os.WriteFile(labs, []byte(makersLabs), 0o644)
	useCatalogs(t, api, labs)
}

// A model is named as its maker names it (shangyuan0818 on X: Usage ›
// Requests showed claude-mythos-5-2 and gpt-6.2-sol by other names): the
// lab's name over a host's, without a router's "Anthropic: ", and found
// under another spelling of the id. A dated snapshot keeps its id
// (TestOtherSpellingLimits).
func TestNameOfIsTheMakers(t *testing.T) {
	useMakersCatalog(t)
	for id, want := range map[string]string{
		"claude-mythos-5-2":           "Claude Mythos 5.2", // Claude Code's spelling of kilo's claude-mythos-5.2
		"claude-mythos-5.2":           "Claude Mythos 5.2", // not "Anthropic: Claude Mythos 5.2"
		"anthropic/claude-mythos-5-2": "Claude Mythos 5.2",
		"claude-mythos-5-1":           "Claude Mythos 5.1", // the lab's, not kilo's "Anthropic: Claude Mythos 5.1"
		"gpt-6.2-sol":                 "GPT-6.2 Sol",
		"claude-sonnet-4.5":           "Claude Sonnet 4.5", // the lab's, without models.dev's "(latest)"
		"mistral-large-latest":        "Mistral Large (latest)",
		"o3":                          "", // OpenAI calls it o3: its id
		"claude-mythos-5-2-20261101":  "",
		// a snapshot is named by those listing it, not as the lab's
		// undated model: the 1017 one stays told apart
		"deepseek-v4-1-flash-261017": "DeepSeek V4.1 Flash 1017",
		"deepseek-v4-1-flash-260910": "DeepSeek V4.1 Flash",
	} {
		if got := NameOf(id); got != want {
			t.Errorf("NameOf(%q) = %q, want %q", id, got, want)
		}
	}
}

// A list's name for a model that is its maker's written another way reads
// as the maker's; one that says more, or a name the catalog doesn't know,
// stays the list's. The names are Codex's display_name (its
// models_cache.json), Kimi Code's, Cursor's and Claude Code's, as they
// came.
func TestNamedTakesTheMakersSpelling(t *testing.T) {
	useMakersCatalog(t)
	in := []Model{
		{ID: "gpt-6.2-sol", Name: "GPT-6.2-Sol"},
		{ID: "gpt-5.3-codex", Name: "GPT-5.3-Codex"},
		{ID: "gpt-reserve", Name: "GPT-Reserve"},
		{ID: "codex-auto-review", Name: "Codex Auto Review"},
		{ID: "kimi-k3", Name: "K3"},
		{ID: "kimi-k3.1-pro-highspeed", Name: "K3.1 Pro Highspeed 2x Usage Cost"},
		{ID: "claude-mythos-5-2", Name: "claude-mythos-5-2"},
		{ID: "claude-opus-5-5@300k", Name: "Claude Opus 5.5 @ 300k"},
		{ID: "claude-fable-5-9", Name: ""},
		{ID: "o3", Name: "o3"},
	}
	want := []string{"GPT-6.2 Sol", "GPT-5.3 Codex", "GPT-Reserve", "Codex Auto Review", "Kimi K3",
		"K3.1 Pro Highspeed 2x Usage Cost", "Claude Mythos 5.2", "Claude Opus 5.5 @ 300k", "Claude Fable 5.9", "o3"}
	out := Named(in)
	if in[0].Name != "GPT-6.2-Sol" {
		t.Error("Named changed its input")
	}
	for i, m := range out {
		if m.Name != want[i] {
			t.Errorf("%s: %q, want %q", m.ID, m.Name, want[i])
		}
	}

	// two ids whose names are one model's respelled keep their own:
	// taking the maker's for both would read them as one
	two := Named([]Model{{ID: "gpt-6.2-sol", Name: "GPT-6.2-Sol"}, {ID: "openai/gpt-6.2-sol", Name: "gpt 6.2 sol"}})
	if two[0].Name != "GPT-6.2-Sol" || two[1].Name != "gpt 6.2 sol" {
		t.Errorf("colliding names: %q %q", two[0].Name, two[1].Name)
	}
}

// An id no catalog names is named by its maker's rule, for the makers
// that name every model by one; any other id has no name made up for it.
func TestNameForGuessesByTheMakersRule(t *testing.T) {
	writeCatalog(t, `{"x": {"models": {"y": {"id": "y", "name": "Y"}}}}`)
	for id, want := range map[string]string{
		"claude-mythos-5-2":           "Claude Mythos 5.2",
		"anthropic/Claude-Mythos-5-2": "Claude Mythos 5.2",
		"claude-opus-5":               "Claude Opus 5",
		"claude-haiku-4-5-20251001":   "Claude Haiku 4.5",
		"claude-sonnet-4-20250514":    "Claude Sonnet 4",
		"gpt-6.2-sol":                 "GPT-6.2 Sol",
		"gpt-6-sol":                   "GPT-6 Sol",
		"gpt-5.3-codex-spark":         "GPT-5.3 Codex Spark",
		"gpt-5.4-mini":                "GPT-5.4 mini",
		"gpt-5.1-codex-mini":          "GPT-5.1 Codex mini",
		"gpt-reserve":                 "",
		"codex-auto-review":           "",
		"claude-3-5-sonnet-20241022":  "",
		"claude-opus-5-5-high-fast":   "",
		"gpt-4o":                      "",
		"glm-5.3":                     "",
	} {
		if got := NameFor(id); got != want {
			t.Errorf("NameFor(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestRespelled(t *testing.T) {
	for _, c := range []struct {
		name, vendor string
		want         bool
	}{
		{"GPT-6.2-Sol", "GPT-6.2 Sol", true},
		{"Deepseek-V4.1-Flash", "DeepSeek V4.1 Flash", true},
		{"K3", "Kimi K3", true},
		{"Mythos 5.2", "Claude Mythos 5.2", true},
		{"GPT-6.2 Sol", "GPT-6.2 Sol", false},
		{"Mythos", "Claude Mythos 5.2", false},
		{"Sol", "GPT-6.2 Sol", false},
		{"5.2", "Claude Mythos 5.2", false},
		{"K3.1 Pro Highspeed 2x Usage Cost", "Kimi K3.1 Pro Highspeed", false},
		{"Claude Opus 5.5 @ 300k", "Claude Opus 5.5", false},
		{"", "Kimi K3", false},
	} {
		if got := respelled(c.name, c.vendor); got != c.want {
			t.Errorf("respelled(%q, %q) = %v", c.name, c.vendor, got)
		}
	}
}
