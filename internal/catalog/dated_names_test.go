package catalog

import (
	"os"
	"path/filepath"
	"testing"
)

// releasesCatalog is models.dev as fetched on 12-15, cut to the rows of the
// DeepSeek V4.1 Flash releases clt00_1 asked about on X and the other
// makers' dated ids below: OpenRouter's and DeepSeek's own, Volcengine's
// snapshots, Mistral's, and the lab file's names.
const releasesCatalog = `{
  "openrouter": {"models": {
    "deepseek/deepseek-v4.1-flash-1017": {"id": "deepseek/deepseek-v4.1-flash-1017", "name": "DeepSeek V4.1 Flash 1017"},
    "deepseek/deepseek-v4.1-flash-1214": {"id": "deepseek/deepseek-v4.1-flash-1214", "name": "DeepSeek V4.1 Flash 1214"},
    "deepseek/deepseek-v4.1-flash": {"id": "deepseek/deepseek-v4.1-flash", "name": "DeepSeek V4.1 Flash"}
  }},
  "deepseek": {"models": {
    "deepseek-flash": {"id": "deepseek-flash", "name": "DeepSeek V4.1 Flash 1214"}
  }},
  "volcengine": {"models": {
    "deepseek-v4-1-flash-261017": {"id": "deepseek-v4-1-flash-261017", "name": "DeepSeek V4.1 Flash 1017"},
    "deepseek-v4-1-flash-260910": {"id": "deepseek-v4-1-flash-260910", "name": "DeepSeek V4.1 Flash"}
  }},
  "mistral": {"models": {
    "mistral-large-2411": {"id": "mistral-large-2411", "name": "Mistral Large 24.11"}
  }},
  "openai": {"models": {
    "gpt-4o-2024-08-06": {"id": "gpt-4o-2024-08-06", "name": "GPT-4o (2024-08-06)"}
  }},
  "opencode-go": {"models": {
    "deepseek-v4.1-flash": {"id": "deepseek-v4.1-flash", "name": "DeepSeek V4.1 Flash 1214"}
  }},
  "lyceum": {"models": {
    "deepseek/deepseek-v4.1-flash": {"id": "deepseek/deepseek-v4.1-flash", "name": "DeepSeek V4.1 Flash 1017"}
  }},
  "opencode": {"models": {
    "deepseek-v4.1-flash-fast": {"id": "deepseek-v4.1-flash-fast", "name": "DeepSeek V4.1 Flash Fast"}
  }},
  "refuseless": {"models": {
    "deepseek-v4.1-flash-fast": {"id": "deepseek-v4.1-flash-fast", "name": "DeepSeek V4.1 Flash 1017"},
    "deepseek-v4.1-flash-abliterated": {"id": "deepseek-v4.1-flash-abliterated", "name": "DeepSeek V4.1 Flash 1017 Abliterated"}
  }},
  "kilo": {"models": {
    "moonshotai/kimi-k2": {"id": "moonshotai/kimi-k2", "name": "Kimi K2 0711"}
  }},
  "moonshotai": {"models": {
    "kimi-k2-0711-preview": {"id": "kimi-k2-0711-preview", "name": "Kimi K2 0711"}
  }},
  "anthropic": {"models": {
    "claude-haiku-4-5-20251001": {"id": "claude-haiku-4-5-20251001", "name": "Claude Haiku 4.5"}
  }},
  "alibaba": {"models": {
    "qwen3.5-plus-02-15": {"id": "qwen3.5-plus-02-15", "name": "Qwen3.5 Plus 2026-02-15"},
    "qwen3-30b-a3b-instruct-2507": {"id": "qwen3-30b-a3b-instruct-2507", "name": "Qwen3 30B-A3B Instruct 2507"}
  }},
  "cohere": {"models": {
    "command-r-plus-08-2024": {"id": "command-r-plus-08-2024", "name": "Command R+ 08-2024"}
  }}
}`

const releasesLabs = `{
  "deepseek/deepseek-v4.1-flash-1017": {"id": "deepseek/deepseek-v4.1-flash-1017", "name": "DeepSeek V4.1 Flash 1017"},
  "deepseek/deepseek-v4.1-flash-1214": {"id": "deepseek/deepseek-v4.1-flash-1214", "name": "DeepSeek V4.1 Flash 1214"},
  "deepseek/deepseek-v4.1-flash": {"id": "deepseek/deepseek-v4.1-flash", "name": "DeepSeek V4.1 Flash"}
}`

func useReleasesCatalog(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	api, labs := filepath.Join(dir, "api.json"), filepath.Join(dir, "labs.json")
	os.WriteFile(api, []byte(releasesCatalog), 0o644)
	os.WriteFile(labs, []byte(releasesLabs), 0o644)
	useCatalogs(t, api, labs)
}

// Two releases of a model that differ only by the date in their ids read
// apart, each by the name that says its date (clt00_1 on X: a list that
// named deepseek-v4.1-flash-1017 and deepseek-v4.1-flash-1214 "DeepSeek
// V4.1 Flash" both showed two models no one could tell apart). A name
// that hides its id's date gives way to the maker's that says it, or to
// the id; a name that says it, or is the maker's own for that very id,
// stays.
func TestNamedSaysTheDateItsIDHas(t *testing.T) {
	useReleasesCatalog(t)
	for _, c := range []struct {
		in   []Model
		want []string
	}{
		// the reporter's two, named alike by a list
		{[]Model{{ID: "deepseek-v4.1-flash-1017", Name: "DeepSeek V4.1 Flash"}, {ID: "deepseek-v4.1-flash-1214", Name: "DeepSeek V4.1 Flash"}},
			[]string{"DeepSeek V4.1 Flash 1017", "DeepSeek V4.1 Flash 1214"}},
		// beside the undated one
		{[]Model{{ID: "deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"}, {ID: "deepseek-v4.1-flash-1214", Name: "DeepSeek V4.1 Flash"}},
			[]string{"DeepSeek V4.1 Flash", "DeepSeek V4.1 Flash 1214"}},
		// alone, or under a router's prefix
		{[]Model{{ID: "deepseek-v4.1-flash-1214", Name: "DeepSeek V4.1 Flash"}},
			[]string{"DeepSeek V4.1 Flash 1214"}},
		{[]Model{{ID: "deepseek/deepseek-v4.1-flash-1017", Name: "DeepSeek V4.1 Flash"}},
			[]string{"DeepSeek V4.1 Flash 1017"}},
		// a release no catalog has yet: its id
		{[]Model{{ID: "deepseek-v4.1-flash-1299", Name: "DeepSeek V4.1 Flash"}},
			[]string{"deepseek-v4.1-flash-1299"}},
		// a list's name that says the date stays the list's
		{[]Model{{ID: "deepseek-v4.1-flash-1017", Name: "DeepSeek V4.1 Flash 1017"}, {ID: "deepseek-v4.1-flash-1017-thinking", Name: "DeepSeek V4.1 Flash 1017 Thinking"}},
			[]string{"DeepSeek V4.1 Flash 1017", "DeepSeek V4.1 Flash 1017 Thinking"}},
		{[]Model{{ID: "deepseek-v4-1-flash-261017", Name: "DeepSeek V4.1 Flash 1017"}},
			[]string{"DeepSeek V4.1 Flash 1017"}},
		{[]Model{{ID: "gpt-4o-2024-08-06", Name: "GPT-4o (2024-08-06)"}, {ID: "mistral-large-2411", Name: "Mistral Large 24.11"}},
			[]string{"GPT-4o (2024-08-06)", "Mistral Large 24.11"}},
		// the maker's own name for that very id, without its date
		{[]Model{{ID: "claude-haiku-4-5-20251001", Name: "Claude Haiku 4.5"}},
			[]string{"Claude Haiku 4.5"}},
		{[]Model{{ID: "deepseek-v4-1-flash-260910", Name: "DeepSeek V4.1 Flash"}},
			[]string{"DeepSeek V4.1 Flash"}},
		// a snapshot's date: the name that says it where the catalog has
		// one, else the list's
		{[]Model{{ID: "deepseek-v4-1-flash-261017", Name: "DeepSeek V4.1 Flash"}, {ID: "gpt-4o-2024-08-06", Name: "GPT-4o"}},
			[]string{"DeepSeek V4.1 Flash 1017", "GPT-4o (2024-08-06)"}},
		{[]Model{{ID: "deepseek-v4-1-flash-261214", Name: "DeepSeek V4.1 Flash"}},
			[]string{"DeepSeek V4.1 Flash"}},
		// ids only: the catalog's names, which say the dates
		{[]Model{{ID: "deepseek-v4.1-flash-1017"}, {ID: "deepseek-v4.1-flash-1214"}, {ID: "deepseek-v4.1-flash"}},
			[]string{"DeepSeek V4.1 Flash 1017", "DeepSeek V4.1 Flash 1214", "DeepSeek V4.1 Flash"}},
		{[]Model{{ID: "deepseek-flash"}}, []string{"DeepSeek V4.1 Flash"}},
		// different models a list names alike, no date in it: the one
		// it is the maker's name for keeps it, the other its id
		{[]Model{{ID: "deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"}, {ID: "deepseek-v4.1-flash-value", Name: "DeepSeek V4.1 Flash"}},
			[]string{"DeepSeek V4.1 Flash", "deepseek-v4.1-flash-value"}},
		{[]Model{{ID: "relay-a", Name: "Relay Model"}, {ID: "relay-b", Name: "Relay Model"}},
			[]string{"relay-a", "relay-b"}},
		// one model under two spellings still shares its name
		{[]Model{{ID: "deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"}, {ID: "deepseek/deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"}},
			[]string{"DeepSeek V4.1 Flash", "DeepSeek V4.1 Flash"}},
	} {
		got := Named(c.in)
		for i, m := range got {
			if m.ID != c.in[i].ID || m.Name != c.want[i] {
				t.Errorf("%v: %s named %q, want %q", c.in, m.ID, m.Name, c.want[i])
			}
		}
	}
}

// A dated release lends its name to no other id (shangyuan0818 on
// Discord: Usage named deepseek-v4.1-flash "DeepSeek V4.1 Flash 1017" as
// a list and models.dev did, and still did when the alias moved on to
// 1214). An id without a date reads as the model, whatever release a list
// or models.dev row says; an id with one says its own; other makers'
// dated names, which say their ids' dates, stay as they were.
func TestNoNameSaysAReleaseItsIDDoesnt(t *testing.T) {
	useReleasesCatalog(t)
	for _, c := range []struct {
		in   []Model
		want []string
	}{
		// the reporter's: the undated id, as lists name it
		{[]Model{{ID: "deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash 1017"}}, []string{"DeepSeek V4.1 Flash"}},
		{[]Model{{ID: "deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash 1214"}}, []string{"DeepSeek V4.1 Flash"}},
		{[]Model{{ID: "deepseek/deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash 1017"}}, []string{"DeepSeek V4.1 Flash"}},
		{[]Model{{ID: "deepseek-ai/DeepSeek-V4.1-Flash", Name: "DeepSeek V4.1 Flash 1017"}}, []string{"DeepSeek V4.1 Flash"}},
		{[]Model{{ID: "deepseek-flash", Name: "DeepSeek V4.1 Flash 1214"}}, []string{"DeepSeek V4.1 Flash"}},
		// a snapshot says its own release, not another's
		{[]Model{{ID: "deepseek-v4.1-flash-1017", Name: "DeepSeek V4.1 Flash 1214"}}, []string{"DeepSeek V4.1 Flash 1017"}},
		{[]Model{{ID: "deepseek-v4.1-flash-1214", Name: "DeepSeek V4.1 Flash 1214"}}, []string{"DeepSeek V4.1 Flash 1214"}},
		{[]Model{{ID: "deepseek-v4-1-flash-261017", Name: "DeepSeek V4.1 Flash 1214"}}, []string{"DeepSeek V4.1 Flash 1017"}},
		{[]Model{{ID: "deepseek-v4-1-flash-260910", Name: "DeepSeek V4.1 Flash 1017"}}, []string{"DeepSeek V4.1 Flash"}},
		// a variant keeps its word, without the release
		{[]Model{{ID: "deepseek-v4.1-flash-fast", Name: "DeepSeek V4.1 Flash 1017"}}, []string{"DeepSeek V4.1 Flash Fast"}},
		{[]Model{{ID: "deepseek-v4.1-flash-fast"}}, []string{"DeepSeek V4.1 Flash Fast"}},
		{[]Model{{ID: "deepseek-v4.1-flash-abliterated", Name: "DeepSeek V4.1 Flash 1017 Abliterated"}}, []string{"DeepSeek V4.1 Flash Abliterated"}},
		{[]Model{{ID: "mistral-small", Name: "Mistral Small (2506)"}}, []string{"Mistral Small"}},
		// beside the model it would read as: that one keeps the name
		{[]Model{{ID: "deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash"}, {ID: "deepseek-flash", Name: "DeepSeek V4.1 Flash 1214"}},
			[]string{"DeepSeek V4.1 Flash", "deepseek-flash"}},
		{[]Model{{ID: "deepseek-flash"}, {ID: "deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash 1214"}},
			[]string{"deepseek-flash", "DeepSeek V4.1 Flash"}},
		{[]Model{{ID: "deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash 1017"}, {ID: "deepseek-v4.1-flash-1017", Name: "DeepSeek V4.1 Flash 1017"}, {ID: "deepseek-v4.1-flash-1214"}},
			[]string{"DeepSeek V4.1 Flash", "DeepSeek V4.1 Flash 1017", "DeepSeek V4.1 Flash 1214"}},
		// other makers' dated names, unchanged
		{[]Model{{ID: "claude-haiku-4-5-20251001", Name: "Claude Haiku 4.5"}, {ID: "gpt-4o-2024-08-06", Name: "GPT-4o (2024-08-06)"}, {ID: "mistral-large-2411", Name: "Mistral Large 24.11"}},
			[]string{"Claude Haiku 4.5", "GPT-4o (2024-08-06)", "Mistral Large 24.11"}},
		{[]Model{{ID: "qwen3-30b-a3b-instruct-2507", Name: "Qwen3 30B-A3B Instruct 2507"}, {ID: "qwen/qwen3.5-plus-02-15", Name: "Qwen3.5 Plus 2026-02-15"}, {ID: "command-r-plus-08-2024", Name: "Command R+ 08-2024"}},
			[]string{"Qwen3 30B-A3B Instruct 2507", "Qwen3.5 Plus 2026-02-15", "Command R+ 08-2024"}},
		{[]Model{{ID: "kimi-k2-0711-preview"}, {ID: "claude-haiku-4-5-20251001"}, {ID: "qwen3.5-plus-02-15"}},
			[]string{"Kimi K2 0711", "Claude Haiku 4.5", "Qwen3.5 Plus 2026-02-15"}},
		// names with no release in them, unchanged
		{[]Model{{ID: "qwen3-235b-a22b", Name: "Qwen3 235B-A22B"}, {ID: "glm-4.5", Name: "GLM-4.5"}, {ID: "gpt-4o", Name: "GPT-4o"}},
			[]string{"Qwen3 235B-A22B", "GLM-4.5", "GPT-4o"}},
	} {
		got := Named(c.in)
		for i, m := range got {
			if m.ID != c.in[i].ID || m.Name != c.want[i] {
				t.Errorf("%s (%q) named %q, want %q", m.ID, c.in[i].Name, m.Name, c.want[i])
			}
		}
	}
	// and models.dev's own names, read for every list: a model no row
	// names without a release (DeepSeek's deepseek-flash, Kilo's
	// kimi-k2), or one a row names with another's beside one that
	// doesn't (deepseek-v4.1-flash-fast)
	for id, want := range map[string]string{
		"deepseek-flash":           "DeepSeek V4.1 Flash",
		"deepseek-v4.1-flash":      "DeepSeek V4.1 Flash",
		"deepseek-v4.1-flash-fast": "DeepSeek V4.1 Flash Fast",
		"kimi-k2":                  "Kimi K2",
		"moonshotai/kimi-k2":       "Kimi K2",
		"kimi-k2-0711-preview":     "Kimi K2 0711",
		"deepseek-v4.1-flash-1017": "DeepSeek V4.1 Flash 1017",
		"deepseek-v4.1-flash-1214": "DeepSeek V4.1 Flash 1214",
		"qwen3.5-plus-02-15":       "Qwen3.5 Plus 2026-02-15",
	} {
		if got := NameFor(id); got != want {
			t.Errorf("NameFor(%q) = %q, want %q", id, got, want)
		}
	}
}

// What overdated cuts from a name: only a release the id doesn't say.
func TestOverdated(t *testing.T) {
	for _, c := range []struct{ id, name, want string }{
		{"mode-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "Flash 1214", ""},
		{"mode-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "Flash 1214", "Flash"},
		{"mode-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaag", "Flash 1214", "Flash"},
		{"mode-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "Flash 1214", "Flash"},
		{"deepseek-v4.1-flash", "DeepSeek V4.1 Flash 1017", "DeepSeek V4.1 Flash"},
		{"deepseek-v4.1-flash-fast", "DeepSeek V4.1 Flash 1017 Fast", "DeepSeek V4.1 Flash Fast"},
		{"deepseek-v4.1-flash-1017", "DeepSeek V4.1 Flash 1214", "DeepSeek V4.1 Flash"},
		{"mistral-small", "Mistral Small (2506)", "Mistral Small"},
		{"glm-4.5", "GLM-4.5-0414", "GLM-4.5"},
		{"claude-3-5-sonnet-latest", "Claude 3.5 Sonnet (2024-10-22)", "Claude 3.5 Sonnet"},
		{"deepseek-chat", "DeepSeek V3 0324", "DeepSeek V3"},
		// a release the id says, in any form, or none: ""
		{"deepseek-v4.1-flash-1017", "DeepSeek V4.1 Flash 1017", ""},
		{"deepseek-v4-1-flash-261017", "DeepSeek V4.1 Flash 1017", ""},
		{"gpt-4o-2024-08-06", "GPT-4o (2024-08-06)", ""},
		{"qwen/qwen3.5-plus-02-15", "Qwen3.5 Plus 2026-02-15", ""},
		{"command-r-plus-08-2024", "Command R+ 08-2024", ""},
		{"qwen3-30b-a3b-instruct-2507", "Qwen3 30B-A3B Instruct 2507", ""},
		{"mistral-large-2411", "Mistral Large 24.11", ""},
		{"qwen3-235b-a22b", "Qwen3 235B-A22B", ""},
		{"llama-3.1-405b", "Llama 3.1 405B", ""},
		{"model-x", "2048", ""},
		{"text-embedding-3", "Text Embedding 3 1024B", ""},
		{"deepseek-v4.1-flash", "DeepSeek V4.1 Flash", ""},
	} {
		got, ok := overdated(c.id, c.name)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("overdated(%q, %q) = %q, %v, want %q", c.id, c.name, got, ok, c.want)
		}
	}
}

// The dates and releases an id carries, and the names that say them.
func TestStampsAndCarries(t *testing.T) {
	for id, want := range map[string]string{
		"deepseek-v4.1-flash-1214":                "1214",
		"deepseek/deepseek-v4.1-flash-1017":       "1017",
		"deepseek-v4-1-flash-261017":              "261017",
		"claude-haiku-4-5-20251001":               "20251001",
		"gpt-4o-2024-08-06":                       "20240806",
		"qwen3-30b-a3b-instruct-2507":             "2507",
		"deepseek-v4.1-flash":                     "",
		"qwen3-30b-a3b":                           "",
		"claude-opus-5-5[1m]":                     "",
		"deepseek-v4.1-flash:1017":                "1017",
		"2048-model":                              "",
		"deepseek-v4.1-flash-1017-ultrafast":      "1017",
		"anthropic.claude-sonnet-4-20250514-v1:0": "20250514",
	} {
		st := stamps(id)
		got := ""
		if len(st) > 0 {
			got = st[0]
		}
		if got != want || len(st) > 1 {
			t.Errorf("stamps(%q) = %q, want [%s]", id, st, want)
		}
	}
	for _, c := range []struct {
		name, stamp string
		want        bool
	}{
		{"DeepSeek V4.1 Flash 1214", "1214", true},
		{"DeepSeek V4.1 Flash", "1214", false},
		{"DeepSeek-V4.1-Flash-1017", "1017", true},
		{"GPT-4o (2024-08-06)", "20240806", true},
		{"Mistral Large 24.11", "2411", true},
		{"DeepSeek V4.1 Flash 1017", "261017", true},
		{"DeepSeek V4.1 Flash 1214", "261017", false},
		{"Claude Haiku 4.5", "20251001", false},
	} {
		if got := carries(c.name, []string{c.stamp}); got != c.want {
			t.Errorf("carries(%q, %s) = %v, want %v", c.name, c.stamp, got, c.want)
		}
	}
}

func TestNamedKeepsQoderReleases(t *testing.T) {
	useReleasesCatalog(t)
	a := Model{ID: "mode-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Name: "Deepseek-V4.1-Flash-1214"}
	b := Model{ID: "mode-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Name: "Deepseek-V4.1-Flash-1017"}
	for _, in := range [][]Model{
		{a}, {b}, {a, b}, {b, a},
		{{ID: "mode-1a2b1c4deeeeeeeeeeeeeeeeeeeeeeee", Name: a.Name}},
		{{ID: "mode-12345678901234567890123456789012", Name: a.Name}},
	} {
		got := Named(in)
		for i, m := range in {
			if got[i].ID != m.ID || got[i].Name != m.Name {
				t.Errorf("Named(%d models)[%d] = %q %q, want %q %q", len(in), i, got[i].ID, got[i].Name, m.ID, m.Name)
			}
		}
	}
	got := Named([]Model{a, {ID: b.ID, Name: a.Name}})
	if got[0].Name != a.ID || got[1].Name != b.ID {
		t.Errorf("shared name: got %q and %q, want both ids", got[0].Name, got[1].Name)
	}
}
