package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// GokoShiki on Discord: a group "GPT-6.2 Sol" on Quota first has ChatGPT's
// codex/gpt-6.2-sol, the official API's openai/gpt-6.2-sol with the whole
// OpenAI provider switched off, and OpenRouter's
// openrouter/openai/gpt-6.2-sol switched off in the group. Only ChatGPT is
// to be asked. The second member names OpenAI; with OpenAI off it was read
// again as the bare id "openai/gpt-6.2-sol", which OpenRouter serves, so
// the group sent to the member the user had switched off. A member that
// names its provider is that provider's: off, it is skipped, as the
// group's editor says.
func TestGroupMemberBoundToItsProvider(t *testing.T) {
	for _, routing := range []string{"", provider.Ordered, provider.Drain} {
		for _, codexFails := range []bool{false, true} {
			name := routing
			if codexFails {
				name += "-codex-fails"
			}
			t.Run(name, func(t *testing.T) {
				codexSignedIn(t)
				b := newResetBackend(t)
				if codexFails {
					b.fails["acct-1"] = 500
				}
				official, router := &keyed{}, &keyed{}
				serveOn(t, "openai", "k-openai", []string{"gpt-6.2-sol"}, official)
				serveOn(t, "openrouter", "k-openrouter", []string{"openai/gpt-6.2-sol"}, router)
				if err := provider.SetOff("openai", true); err != nil {
					t.Fatal(err)
				}
				const off = "openrouter/openai/gpt-6.2-sol"
				if err := provider.SaveGroup(provider.Group{ID: "gpt-6-2-sol", Name: "GPT-6.2 Sol", Routing: routing,
					Members: []string{"codex/gpt-6.2-sol", "openai/gpt-6.2-sol", off}, Off: []string{off}}); err != nil {
					t.Fatal(err)
				}
				code, body := postAs(t, New(), "", `{"model":"group/gpt-6-2-sol","messages":[{"role":"user","content":"hi"}]}`)
				tried, _ := b.seen()
				if len(router.tried) != 0 || len(official.tried) != 0 {
					t.Fatalf("%d %s: OpenRouter asked %d, OpenAI %d", code, body, len(router.tried), len(official.tried))
				}
				if !strings.Contains(tried, "acct-1") {
					t.Fatalf("%d %s: ChatGPT not asked (%q)", code, body, tried)
				}
				if !codexFails && code != 200 {
					t.Fatalf("%d %s", code, body)
				}
				_, ms, ok := provider.FindGroup("group/gpt-6-2-sol")
				if !ok || len(ms) != 1 || ms[0].Provider.ID != "codex" {
					var got []string
					for _, m := range ms {
						got = append(got, m.ID+" → "+m.Provider.ID+"/"+m.Model)
					}
					t.Fatalf("members: %v", got)
				}
			})
		}
	}
}

// The same id asked for itself, with no group: a "provider/model" whose
// provider is switched off is refused as that, never sent to another
// vendor that lists the whole id as a model of its own. OpenRouter's own
// id for it, and the bare id with no provider of that name in magpie,
// still reach OpenRouter.
func TestOffProviderModelNotReadAsAnotherVendors(t *testing.T) {
	fresh(t)
	official, router := &keyed{}, &keyed{}
	serveOn(t, "openai", "k-openai", []string{"gpt-6.2-sol"}, official)
	serveOn(t, "openrouter", "k-openrouter", []string{"openai/gpt-6.2-sol", "anthropic/claude-x"}, router)
	if err := provider.SetOff("openai", true); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"openai/gpt-6.2-sol","messages":[{"role":"user","content":"hi"}]}`)
	if code != 404 || !strings.Contains(body, "switched off") || len(router.tried) != 0 || len(official.tried) != 0 {
		t.Fatalf("openai/gpt-6.2-sol with OpenAI off: %d %s, OpenRouter asked %d", code, body, len(router.tried))
	}
	for _, model := range []string{"openrouter/openai/gpt-6.2-sol", "anthropic/claude-x"} {
		router.tried = nil
		if code, body := postAs(t, s, "", `{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`); code != 200 || len(router.tried) != 1 {
			t.Fatalf("%s: %d %s, OpenRouter asked %d", model, code, body, len(router.tried))
		}
	}
}
