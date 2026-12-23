package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// decisions= is where OpenAI's Decisions API is asked with a provider's
// key, apart from its Chat URL: provider add and provider set take it as
// they take the other base URLs, saved as the app's Save keeps it, show
// prints it, and an empty one clears it (gaudimla, #11134).
func TestProviderDecisionsPair(t *testing.T) {
	groupsHome(t)
	// one with none says nothing of it
	out, err := printed(t, func() error { return providerCmd([]string{"provider", "show", "a"}) })
	if err != nil || labelled(out, "decisions") != "" {
		t.Fatalf("show with none set: %v\n%s", err, out)
	}
	for _, c := range []struct{ typed, saved string }{
		{"https://api.openai.com/v1", "https://api.openai.com/v1"},
		{"https://api.openai.com/v1/decisions/", "https://api.openai.com/v1"}, // the endpoint pasted whole
		{"decisions.example.com/v1/", "https://decisions.example.com/v1"},     // no scheme typed
	} {
		if _, err := printed(t, func() error {
			return providerCmd([]string{"provider", "set", "a", "decisions=" + c.typed})
		}); err != nil {
			t.Fatalf("set decisions=%s: %v", c.typed, err)
		}
		p := mustFind(t, "a")
		if p.Decisions != c.saved || p.DecisionsBase() != c.saved {
			t.Errorf("decisions=%s: saved %q, asked at %q, want %q", c.typed, p.Decisions, p.DecisionsBase(), c.saved)
		}
		if p.Chat != "http://127.0.0.1:1/v1" || p.Key != "ka" {
			t.Errorf("decisions=%s changed the rest: chat %q key %q", c.typed, p.Chat, p.Key)
		}
		for _, args := range [][]string{{"provider", "show", "a"}, {"provider", "a"}} {
			out, err := printed(t, func() error { return providerCmd(args) })
			if f := strings.Fields(labelled(out, "decisions")); err != nil || len(f) != 2 || f[1] != c.saved {
				t.Errorf("%v: %v, decisions line %q, want %q\n%s", args, err, f, c.saved, out)
			}
		}
	}
	if _, err := printed(t, func() error { return providerCmd([]string{"provider", "set", "a", "decisions="}) }); err != nil {
		t.Fatal(err)
	}
	if p := mustFind(t, "a"); p.Decisions != "" || p.DecisionsBase() != p.Chat {
		t.Errorf("cleared: %q, asked at %q", p.Decisions, p.DecisionsBase())
	}

	// added with it
	if _, err := printed(t, func() error {
		return providerCmd([]string{"provider", "add", "My Relay", "url=http://127.0.0.1:1/v1", "DECISIONS=https://api.openai.com/v1", "key=sk-1", "models=m"})
	}); err != nil {
		t.Fatal(err)
	}
	if p := mustFind(t, "my-relay"); p.Decisions != "https://api.openai.com/v1" {
		t.Errorf("added with decisions %q", p.Decisions)
	}
	if !strings.Contains(providerUsage, "decide, decisions, key") {
		t.Error("provider's usage doesn't list decisions among add's keys")
	}
}

// A provider that would never be asked there refuses decisions= rather
// than keep or drop it without a word: a sign-in, a plugin's, Azure (its
// url= given in the same command, in either order) and a Remote magpie.
// An empty one is taken by all of them.
func TestProviderDecisionsRefusedWhereNeverAsked(t *testing.T) {
	azure, err := provider.FromPreset(provider.AzurePreset)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := provider.FromPreset(provider.RemoteMagpiePreset)
	if err != nil {
		t.Fatal(err)
	}
	const dec, az = "decisions=https://api.openai.com/v1", "url=https://contoso.openai.azure.com/openai/v1"
	for _, c := range []struct {
		name  string
		p     provider.Provider
		pairs []string
	}{
		{"a sign-in", provider.Provider{ID: "codex", Name: "Codex", Account: &provider.Account{}}, []string{dec}},
		{"a plugin's", provider.PluginForTest("cursor", "cursor"), []string{dec}},
		{"Azure", azure, []string{az, dec}},
		{"Azure, its url last", azure, []string{dec, az}},
		{"a Remote magpie", remote, []string{"url=http://10.0.0.7:3425", dec}},
	} {
		p := c.p
		if err := applyPairs(&p, c.pairs); err == nil || !strings.Contains(err.Error(), "decisions=: ") || !strings.Contains(err.Error(), "at its own address") {
			t.Errorf("%s took decisions=: %v", c.name, err)
		}
		p = c.p
		if err := applyPairs(&p, []string{"decisions="}); err != nil {
			t.Errorf("%s refused an empty decisions=: %v", c.name, err)
		}
	}
}

// Vertex AI is asked only at its project's address, and Save clears every
// other: each pair that gives one is refused, none dropped without a word.
func TestVertexRefusesEveryAddress(t *testing.T) {
	groupsHome(t)
	vertexNotAsked(t)
	if _, err := printed(t, func() error {
		return providerCmd([]string{"provider", "add", "google-vertex", "project=my-project"})
	}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"chat", "openai", "responses", "anthropic", "gemini", "decide", "decisions", "media.url", "address"} {
		err := providerCmd([]string{"provider", "set", "google-vertex", k + "=https://relay.example.com/v1"})
		if err == nil || !strings.Contains(err.Error(), "at its Google Cloud project's own address") {
			t.Errorf("%s= on Vertex AI: %v", k, err)
		}
	}
}
