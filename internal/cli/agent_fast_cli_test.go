package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// An agent's fast pick, the bolt beside a model in its model list (#954),
// could be switched only from the window: a user on a headless box had no
// way to send only one agent's requests for a model in its vendor's fast
// mode (magpie model tier sends it so for every agent) (#4860). magpie
// <agent> fast <provider/model> on|off|ultra sets it through the
// window's provider.SetFastTier, under the agent's own lists, and says
// it; with no word after the model it says which, and with no model it
// lists the agent's picks. A model with no fast mode, a word it doesn't
// know and a word too many change nothing.
func TestAgentFastPick(t *testing.T) {
	codexOnAdvanced(t)
	if err := provider.Save(provider.Provider{ID: "oa", Name: "OpenAI", Key: "k", Responses: "https://api.openai.com/v1", Models: []string{"gpt-6.1-sol"}}); err != nil {
		t.Fatal(err)
	}
	const ref = "oa/gpt-6.1-sol"
	picks := func() (fast, ultra bool) {
		return provider.IsFastPick("codex", ref), provider.IsUltraPick("codex", ref)
	}
	for _, c := range []struct {
		args        string
		fast, ultra bool
		said        string
	}{
		{"codex fast oa/gpt-6.1-sol on", true, false, "on"},
		{"codex fast magpie/oa/gpt-6.1-sol ULTRA", true, true, "ultra"},
		{"codex fast oa/gpt-6.1-sol on", true, false, "on"},
		{"codex fast oa/gpt-6.1-sol off", false, false, "off"},
		{"codex fast oa/gpt-6.1-sol ultra", true, true, "ultra"},
	} {
		out, err := printed(t, func() error { return run(strings.Fields(c.args)) })
		if err != nil || !strings.Contains(out, "Codex") || !strings.Contains(out, ref+" "+c.said) {
			t.Fatalf("magpie %s: %v %q, want it said %s", c.args, err, out, c.said)
		}
		if fast, ultra := picks(); fast != c.fast || ultra != c.ultra {
			t.Fatalf("magpie %s: fast %v ultra %v, want %v %v (%v %v)", c.args, fast, ultra, c.fast, c.ultra, settings.Load().FastPicks, settings.Load().UltraPicks)
		}
		// asked with no word after the model, it says the same
		out, err = printed(t, func() error { return run([]string{"codex", "fast", ref}) })
		if err != nil || !strings.HasPrefix(out, ref+": "+c.said) {
			t.Fatalf("magpie codex fast %s: %v %q, want %s", ref, err, out, c.said)
		}
	}
	// the pick is the agent's: another agent's requests go as they did
	if provider.IsFastPick("claude", ref) || provider.IsFastPick("opencode", ref) {
		t.Fatalf("another agent's pick moved: %v", settings.Load().FastPicks)
	}
	out, err := printed(t, func() error { return run([]string{"codex", "fast"}) })
	if err != nil || !strings.Contains(out, ref+": ultra") {
		t.Fatalf("magpie codex fast: %v %q, want its picks", err, out)
	}

	// nothing changes on a model with no fast mode, a word magpie doesn't
	// know, or one too many
	before := homeFiles(t)
	for _, c := range []struct{ args, want string }{
		{"codex fast a/m on", "no fast mode"},
		{"codex fast oa/gpt-6.1-sol fastest", "on|off|ultra"},
		{"codex fast oa/gpt-6.1-sol on now", "on|off|ultra"},
		{"codex fast gpt-6.1-sol on", "provider/model"},
	} {
		if _, err := printed(t, func() error { return run(strings.Fields(c.args)) }); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("magpie %s: %v, want an error saying %q", c.args, err, c.want)
		}
	}
	if d := filesChanged(before, homeFiles(t)); d != "" {
		t.Fatalf("a refused fast pick wrote:\n%s", d)
	}
	if fast, ultra := picks(); !fast || !ultra {
		t.Fatalf("a refused fast pick moved %s: fast %v ultra %v", ref, fast, ultra)
	}

	// help names it
	out, err = printed(t, func() error { return run([]string{"codex", "--help"}) })
	if err != nil || !strings.Contains(out, "magpie codex fast <provider/model> [on|off|ultra]") {
		t.Fatalf("magpie codex --help: %v\n%s", err, out)
	}
	// where the two words alone are Aside's fast field, help asks for
	// the last word
	out, err = printed(t, func() error { return run([]string{"aside", "--help"}) })
	if err != nil || !strings.Contains(out, "magpie aside fast <provider/model> on|off|ultra ") {
		t.Fatalf("magpie aside --help: %v\n%s", err, out)
	}
	// Aside's own field called fast (its fast role's model) is still
	// asked as a field
	out, err = printed(t, func() error { return run([]string{"aside", "fast"}) })
	if err != nil || !strings.HasPrefix(out, "Aside fast ") {
		t.Fatalf("magpie aside fast: %v %q, want the field", err, out)
	}
}
