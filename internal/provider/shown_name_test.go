package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// #8645 (imty42): with Model IDs as names on, magpie's own window names
// each model by the provider/model id the agents' lists give it, so the
// 500 names of the form "codex/gpt-5.5": "codex/gpt-5.5" kept for that can
// go. A name the user gave a model is still theirs; a routing group keeps
// its name, which the user gave it; and with the switch off nothing
// changes.
func TestShownName(t *testing.T) {
	on := settings.Settings{IDNames: true, ModelNames: map[string]string{"codex/gpt-5.5": "Five"}}
	for _, c := range []struct {
		s               settings.Settings
		ref, name, want string
	}{
		{on, "deepseek/deepseek-v4.1-flash", "Deepseek-V4.1-Flash", "deepseek/deepseek-v4.1-flash"},
		{on, "copilot/auto", "Auto", "copilot/auto"},
		{on, "office/relay/gpt-6.2-sol", "GPT-6.2-Sol", "office/relay/gpt-6.2-sol"},
		{on, "codex/gpt-5.5", "Five", "Five"},
		{on, "group/fast", "Fast", "Fast"},
		{on, "auto/sol", "Sol", "Sol"},
		{on, "copilot", "Copilot", "Copilot"}, // a provider, not a model
		{settings.Settings{}, "deepseek/deepseek-v4.1-flash", "Deepseek-V4.1-Flash", "Deepseek-V4.1-Flash"},
	} {
		if got := ShownName(&c.s, c.ref, c.name); got != c.want {
			t.Errorf("ShownName(%v, %q, %q) = %q, want %q", c.s.IDNames, c.ref, c.name, got, c.want)
		}
	}
	p := &Provider{ID: "codex", Name: "ChatGPT"}
	for _, c := range []struct {
		e    Entry
		want string
	}{
		{Entry{ID: "codex/gpt-6.2-sol", Name: "GPT-6.2-Sol", Provider: p}, "codex/gpt-6.2-sol"},
		{Entry{ID: "codex/gpt-5.5", Name: "Five", Default: "GPT-5.5", Provider: p}, "Five"},
		{Entry{ID: "group/fast", Name: "Fast", Group: "fast", Provider: p}, "Fast"},
	} {
		if got := c.e.Shown(&on); got != c.want {
			t.Errorf("%s shown %q, want %q", c.e.ID, got, c.want)
		}
		if got := c.e.Shown(&settings.Settings{}); got != c.e.Name {
			t.Errorf("%s shown %q with the switch off, want %q", c.e.ID, got, c.e.Name)
		}
	}
}
