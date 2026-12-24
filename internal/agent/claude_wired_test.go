package agent

import (
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

// Whether the Claude Code here asks with magpie's key: a visitor's comment
// goes to no other (visitorOffer in the gateway), so a claude.ai sign-in
// kept through magpie, a key of the user's own and another endpoint are
// each a no.
func TestClaudeWired(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	home, path := claudeSettings(t, `{"theme":"dark"}`)
	saveDeepseek(t)
	is := func(what, model string, keyed bool) {
		t.Helper()
		if m, k := claudeWired(); m != model || k != keyed {
			t.Errorf("%s: %q, %v\n%s", what, m, k, readFile(path))
		}
	}
	is("on its own", "", false)
	a := claude(home)
	if err := a.Apply("model", "deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	is("on magpie", "deepseek/pro", true)
	wired := readFile(path)
	for what, kv := range map[string]edit.KV{
		"the user's own key":            {Path: "env.ANTHROPIC_AUTH_TOKEN", Value: "sk-relay"},
		"another folder's key":          {Path: "env.ANTHROPIC_AUTH_TOKEN", Value: gateway.TokenFor("claude#work")},
		"no key":                        {Path: "env.ANTHROPIC_AUTH_TOKEN", Value: ""},
		"an endpoint of the user's":     {Path: "env.ANTHROPIC_BASE_URL", Value: "https://relay.example"},
		"another port on this computer": {Path: "env.ANTHROPIC_BASE_URL", Value: "http://127.0.0.1:1"},
	} {
		writeFile(t, path, wired)
		if err := edit.SetJSON(path, kv); err != nil {
			t.Fatal(err)
		}
		if _, keyed := claudeWired(); keyed {
			t.Errorf("%s is read as magpie's:\n%s", what, readFile(path))
		}
	}
	writeFile(t, path, wired)
	is("on magpie again", "deepseek/pro", true)
	// signed in to claude.ai through magpie: the account goes along
	if err := a.Apply("login", "claudeai"); err != nil {
		t.Fatal(err)
	}
	is("signed in through magpie", "deepseek/pro", false)
}
