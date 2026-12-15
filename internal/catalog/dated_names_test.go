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
		{[]Model{{ID: "deepseek-flash"}}, []string{"DeepSeek V4.1 Flash 1214"}},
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
