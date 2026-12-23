package provider

import (
	"net/url"
	"slices"
	"strings"
	"testing"
)

// A provider of the user's own keeps its backup base URLs (acezan on
// Discord) written as its base URL is: https when no scheme is typed, no
// trailing slash, an endpoint pasted whole cut to its base, each once and
// none its base URL. A preset's keep none.
func TestCustomProviderOtherAddressesSaved(t *testing.T) {
	azureHome(t)
	err := Save(Provider{ID: "relay", Name: "Relay", Key: "sk-x", Chat: "https://relay.example.com/v1",
		Addresses: []string{"backup.example.com/v1/", " ", "https://relay.example.com/v1", "HTTPS://BACKUP.example.com/v1",
			"http://10.0.0.5:8080/v1/chat/completions"}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"https://backup.example.com/v1", "http://10.0.0.5:8080/v1"}; !slices.Equal(p.Addresses, want) {
		t.Errorf("saved %q, want %q", p.Addresses, want)
	}
	if !p.TakesAddresses() {
		t.Error("a custom provider takes no other addresses")
	}
	if hosts := p.UncheckedHosts(); !slices.Contains(hosts, "http://10.0.0.5:8080/v1") {
		t.Errorf("its TLS and HTTP/1.1 settings miss a backup's host: %q", hosts)
	}
	for _, bad := range [][]string{{"ftp://10.0.0.5"}, {"http://a b"}, {"https://b.example.com/v1?x=1"}} {
		if err := Save(Provider{ID: "relay", Key: "sk-x", Chat: "https://relay.example.com/v1", Addresses: bad}); err == nil {
			t.Errorf("%q saved", bad)
		}
	}
	for _, q := range []Provider{
		{ID: "openrouter", Preset: "openrouter", Key: "sk-or", Addresses: []string{"https://backup.example.com/api/v1"}},
		{ID: "vertex", Vertex: &Vertex{Project: "p", Location: "global"}, Addresses: []string{"https://backup.example.com"}},
	} {
		if n := normalize(q); n.Addresses != nil || n.TakesAddresses() || n.failoverRoots() != nil {
			t.Errorf("%s kept %q", q.ID, n.Addresses)
		}
	}
}

// The roots a custom provider fails over between put every URL it asks
// at the same place at the backup, whatever paths its APIs have: Chat
// under /v1, Anthropic at the host, Gemini under /v1beta, its images
// API and its model list and balance URLs of its own; however the backup
// was typed (a bare host, the base URL's own path, under a prefix).
func TestCustomRootsMapEveryEndpoint(t *testing.T) {
	p := Provider{ID: "relay", Key: "sk-x", BaseAPI: "chat",
		Chat: "https://a.example.com/v1", Responses: "https://a.example.com/v1", Anthropic: "https://a.example.com",
		Gemini: "https://a.example.com/v1beta", Decide: "https://a.example.com/v1", MediaURL: "https://a.example.com/api/v3",
		Decisions: "https://a.example.com/openai/v1",
		ModelsURL: "https://a.example.com/v1/models?all=1", BalanceURL: "https://a.example.com/user/balance",
		// another host's, not under the roots: it goes where it was set
	}
	asks := []string{
		"https://a.example.com/v1/chat/completions",
		"https://a.example.com/v1/responses",
		"https://a.example.com/v1/messages",
		"https://a.example.com/v1/messages/count_tokens",
		"https://a.example.com/v1beta/models/gemini-2.5-pro:streamGenerateContent",
		"https://a.example.com/v1/systemone",
		"https://a.example.com/openai/v1/decisions",
		"https://a.example.com/v1/embeddings",
		"https://a.example.com/api/v3/images/generations",
		"https://a.example.com/v1/models",
		"https://a.example.com/user/balance",
	}
	for _, c := range []struct{ typed, at string }{
		{"https://b.example.com", "https://b.example.com"},
		{"b.example.com/", "https://b.example.com"},
		{"https://b.example.com/v1", "https://b.example.com"},
		{"https://b.example.com/v1/chat/completions", "https://b.example.com"},
		{"http://10.0.0.5:8080/relay/v1", "http://10.0.0.5:8080/relay"},
		{"https://b.example.com/relay", "https://b.example.com/relay"},
	} {
		q := p
		q.Addresses = []string{c.typed}
		q = normalize(q)
		roots := q.failoverRoots()
		if len(roots) != 2 || roots[0] != "https://a.example.com" {
			t.Fatalf("%s: roots %q", c.typed, roots)
		}
		for _, ask := range asks {
			if got, want := swapped(t, roots, ask), c.at+strings.TrimPrefix(ask, "https://a.example.com"); got != want {
				t.Errorf("%s: %s goes to %s, want %s", c.typed, ask, got, want)
			}
		}
	}

	// one API alone, under a path: the backup's path replaces it, or a
	// bare host keeps it
	one := Provider{ID: "one", Key: "sk-x", Chat: "https://a.example.com/openai/v1"}
	for _, c := range []struct{ typed, want string }{
		{"https://b.example.com", "https://b.example.com/openai/v1/chat/completions"},
		{"https://b.example.com/v2", "https://b.example.com/v2/chat/completions"},
		{"https://b.example.com/x/openai/v1", "https://b.example.com/x/openai/v1/chat/completions"},
	} {
		q := one
		q.Addresses = []string{c.typed}
		q = normalize(q)
		if got := swapped(t, q.failoverRoots(), "https://a.example.com/openai/v1/chat/completions"); got != c.want {
			t.Errorf("%s: sent to %s, want %s", c.typed, got, c.want)
		}
	}

	// the Decisions URL alone under another path of the host: it goes to
	// the backup too, not only what is under Chat's
	dec := Provider{ID: "dec", Key: "sk-x", Chat: "https://a.example.com/v1", Decisions: "https://a.example.com/openai/v1", Addresses: []string{"https://b.example.com/v1"}}
	dec = normalize(dec)
	for ask, want := range map[string]string{
		"https://a.example.com/openai/v1/decisions": "https://b.example.com/openai/v1/decisions",
		"https://a.example.com/v1/chat/completions": "https://b.example.com/v1/chat/completions",
	} {
		if got := swapped(t, dec.failoverRoots(), ask); got != want {
			t.Errorf("with a Decisions URL, %s went to %q, want %s", ask, got, want)
		}
	}

	// an endpoint at another host isn't under the roots: it stays where it is
	q := p
	q.MediaURL, q.Addresses = "https://media.example.org/v1", []string{"https://b.example.com"}
	q = normalize(q)
	if got := swapped(t, q.failoverRoots(), "https://media.example.org/v1/images/generations"); got != "" {
		t.Errorf("another host's URL went to %s", got)
	}

	// an unsaved test's (as typed in the editor) map as the saved ones do
	raw := Provider{ID: "relay", Key: "sk-x", Chat: "a.example.com/v1/chat/completions/", Addresses: []string{"b.example.com/v1"}}
	if roots := raw.failoverRoots(); !slices.Equal(roots, []string{"https://a.example.com/v1", "https://b.example.com/v1"}) {
		t.Errorf("unsaved roots %q", roots)
	}
}

// swapped is where netproxy's failover sends ask at roots' second
// (failover.under, failingOver): its path below the root it is under,
// at the other root; "" when it is under none.
func swapped(t *testing.T, roots []string, ask string) string {
	t.Helper()
	if len(roots) < 2 {
		t.Fatalf("roots %q", roots)
	}
	u, _ := url.Parse(ask)
	r, _ := url.Parse(roots[0])
	if !strings.EqualFold(u.Scheme, r.Scheme) || !strings.EqualFold(hostPort(u), hostPort(r)) {
		return ""
	}
	rest, ok := strings.CutPrefix(u.Path, r.Path)
	if !ok || rest != "" && rest[0] != '/' {
		return ""
	}
	return roots[1] + rest
}
