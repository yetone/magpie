package agentplug

import (
	"strings"
	"testing"
)

// agent.settings as a plugin author writes it: words as text, and by
// language as a provider option's are, each type's default filled in, an
// option's label its value when not said, the file and path defaulted.
func TestSettingsSaid(t *testing.T) {
	a, err := compileSrc(t, `export const agent = { id: "split", config: "~/.split.json", model: "model",
  settings: [
    { key: "list-models", type: "toggle", label: "List models", labels: { zh: "列出模型" }, hint: "In the prompt.", hints: { zh: "在提示词里。" }, path: "split.listModels" },
    { key: "unlisted", type: "choice", label: "Unlisted go to", options: [{ value: "magpie" }, { value: "upstream", label: "Upstream", labels: { zh: "上游" } }] },
    { key: "note", type: "text", label: " Note ", advanced: true },
  ] };`)
	if err != nil {
		t.Fatal(err)
	}
	s := a.Desc.Settings
	if len(s) != 3 {
		t.Fatalf("settings: %+v", s)
	}
	if s[0].Labels["zh"] != "列出模型" || s[0].Label != "List models" || s[0].Hint != "In the prompt." || s[0].Hints["zh"] != "在提示词里。" ||
		s[0].Default != false || s[0].DefaultText() != "false" || s[0].File != "~/.split.json" || s[0].Format != "json" || s[0].Path != "split.listModels" {
		t.Fatalf("toggle: %+v", s[0])
	}
	if s[1].Default != "magpie" || s[1].Path != "unlisted" || s[1].Options[0].Label != "magpie" || s[1].Options[1].Labels["zh"] != "上游" {
		t.Fatalf("choice: %+v", s[1])
	}
	if s[2].Default != "" || !s[2].Advanced || s[2].Label != "Note" {
		t.Fatalf("text: %+v", s[2])
	}
	// with a base, the user's settings are in it, not magpie's own file
	b, err := compileSrc(t, `export const agent = { id: "lx", bin: "lx", config: "~/.lx/magpie.json", base: "~/.lx/settings.json", model: "model",
  launch: { model: "-m", args: { "--settings": "{config}" } },
  settings: [{ key: "fast", label: "Fast", type: "toggle" }] };`)
	if err != nil || b.Desc.Settings[0].File != "~/.lx/settings.json" {
		t.Fatalf("base: %v %+v", err, b)
	}
}

// What a module can't say of a setting: each refused with why, so no
// setting writes where magpie writes, or outside the agent's own files.
func TestSettingsRefused(t *testing.T) {
	src := func(extra, setting string) string {
		return `export const agent = { id: "lx", config: "~/.lx.json", model: "llm.model"` + extra + `, settings: [` + setting + `] };`
	}
	bad := map[string]string{
		src("", `{ key: "Bad Key", label: "x", type: "toggle" }`):                                                    "a key of lower-case",
		src("", `{ key: "model", label: "x", type: "toggle" }`):                                                      "a key of magpie's own",
		src("", `{ key: "a", label: "x", type: "toggle" }, { key: "a", label: "y", type: "toggle", path: "b" }`):     "two settings have this key",
		src("", `{ key: "a", type: "toggle" }`):                                                                      "say its label",
		src("", `{ key: "a", label: "x", type: "toggle", file: "~/.ssh/config" }`):                                   "none of the agent's files",
		src("", `{ key: "a", label: "x", type: "toggle", path: "llm.model" }`):                                       "where magpie writes",
		src("", `{ key: "a", label: "x", type: "toggle", path: "llm" }`):                                             "where magpie writes",
		src(`, merge: ["mods"]`, `{ key: "a", label: "x", type: "toggle", path: "mods.x" }`):                         "where magpie writes",
		src("", `{ key: "a", label: "x", type: "toggle" }, { key: "b", label: "y", type: "toggle", path: "a" }`):     `is "a"'s`,
		src("", `{ key: "a", label: "x", type: "toggle", default: "yes" }`):                                          "true or false",
		src("", `{ key: "a", label: "x", type: "choice", options: [{ value: "one" }] }`):                             "2 to 24 options",
		src("", `{ key: "a", label: "x", type: "choice", options: [{ value: "one" }, { value: "one" }] }`):           "a value of its own",
		src("", `{ key: "a", label: "x", type: "choice", options: [{ value: "1" }, { value: "2" }], default: "3" }`): "one of its options",
		src("", `{ key: "a", label: "x", type: "text", default: "a\nb" }`):                                           "one line",
		src("", `{ key: "a", label: "x", type: "number" }`):                                                          "toggle, choice or text",
		src("", `{ key: "a", label: { zh: "x" }, type: "toggle" }`):                                                  "label of type string",
		`export const agent = { id: "lx", bin: "lx", config: "~/.lx/magpie.json", base: "~/.lx/settings.json", model: "model",
  launch: { model: "-m", args: { "--settings": "{config}" } },
  settings: [{ key: "fast", label: "Fast", type: "toggle", file: "~/.lx/magpie.json" }] };`: "magpie's own file",
	}
	for s, want := range bad {
		if _, err := compileSrc(t, s); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", s, err, want)
		}
	}
}
