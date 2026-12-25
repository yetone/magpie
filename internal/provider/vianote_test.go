package provider

import "testing"

// #8645 (imty42): Muse's and Gemini CLI's lists described each model by
// its name again, "codex/gpt-5.5 via magpie". A description says what the
// label doesn't: the provider, or "routing group", then "via magpie".
func TestViaNote(t *testing.T) {
	relay := &Provider{ID: "relay", Name: "Relay"}
	m := Entry{ID: "relay/glm-5", Name: "GLM-5", Provider: relay}
	g := Entry{ID: "group/mix", Name: "Mix", Group: "mix", Provider: &Provider{ID: "group", Name: "Mix"}}
	noted := g
	noted.Note = "fast, cheap"
	for _, c := range []struct {
		e     Entry
		label string
		want  string
	}{
		{m, "GLM-5", "Relay · via magpie"},
		{m, "GLM-5 · Relay", "via magpie"},
		{m, "relay/glm-5", "via magpie"},
		{m, "Relay", "via magpie"},
		{g, "Mix", "routing group · via magpie"},
		{g, "Mix · routing group", "via magpie"},
		{g, "group/mix", "routing group · via magpie"},
		// the user's note on the group says it in place of "routing
		// group" (asterwyx on X)
		{noted, "Mix", "fast, cheap · via magpie"},
		{noted, "Mix · fast, cheap", "via magpie"},
		// a subscription's display name is for the label; a description
		// may go to a model's vendor (VIDDsys39 on X)
		{Entry{ID: "codex/m", Name: "M", Provider: &Provider{ID: "codex", Name: "Codex", ShownAs: "CX"}}, "M · CX", "Codex · via magpie"},
		{Entry{ID: "x"}, "x", "via magpie"},
	} {
		if got := ViaNote(c.e, c.label); got != c.want {
			t.Errorf("%s as %q: %q, want %q", c.e.ID, c.label, got, c.want)
		}
	}
}
