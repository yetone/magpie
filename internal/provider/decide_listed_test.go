package provider

import (
	"context"
	"slices"
	"testing"
)

// Mahiro on Discord: OpenRouter on Free only and Only through routing
// groups, and another magpie's list had its paid decision models all the
// same. On Free only a decision model is offered as a chat model is: when
// its vendor's list marks it free, or a group names it already. Kept for
// routing groups, the provider's are in no list given out, while a
// group's picker offers them, as a group is where it is used. The gateway
// answers each by its id either way.
func TestDecidersFollowFreeOnlyAndUnlisted(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	fakeOpenRouterDeciding(t, `{"data":[
		{"id":"inception/mercury-decide","context_length":65536,"architecture":{"input_modalities":["text"],"output_modalities":["decisions"]},"pricing":{"prompt":"0.00000002","completion":"0"}},
		{"id":"liquid/d1:free","context_length":65536,"architecture":{"input_modalities":["text"],"output_modalities":["decisions"]},"pricing":{"prompt":"0","completion":"0"}}]}`)

	const paid, free = "openrouter/inception/mercury-decide", "openrouter/liquid/d1:free"
	check := func(what string, got []Entry, want ...string) {
		t.Helper()
		var ids []string
		for _, e := range got {
			ids = append(ids, e.ID)
		}
		if !slices.Equal(ids, want) {
			t.Errorf("%s: %v, want %v", what, ids, want)
		}
	}
	save := func(change func(*Provider)) {
		t.Helper()
		p := Provider{ID: "openrouter", Name: "OpenRouter", Preset: "openrouter", Key: "k",
			Chat: "https://openrouter.ai/api/v1", Decide: "https://openrouter.ai/api/v1"}
		change(&p)
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	save(func(*Provider) {})
	p, err := Find("openrouter")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	check("nothing ticked, offered", OfferedDeciders(nil), paid, free)
	check("nothing ticked, listed", ListedDeciders(), paid, free)

	save(func(p *Provider) { p.FreeOnly = true })
	check("Free only, offered", OfferedDeciders(nil), free)
	check("Free only, listed", ListedDeciders(), free)
	check("Free only, the paid one named by a group", OfferedDeciders(func(id string) bool { return id == paid }), paid, free)

	save(func(p *Provider) { p.Unlisted = true })
	check("kept for groups, offered to a group's picker", OfferedDeciders(nil), paid, free)
	check("kept for groups, listed", ListedDeciders())

	save(func(p *Provider) { p.FreeOnly, p.Unlisted = true, true })
	check("both, offered to a group's picker", OfferedDeciders(nil), free)
	check("both, listed", ListedDeciders())
	check("the gateway's own", Deciders(), paid, free)
	if _, m, err := RouteDecider(paid); err != nil || m != "inception/mercury-decide" {
		t.Errorf("the paid one isn't answered by its id: %s %v", m, err)
	}
}
