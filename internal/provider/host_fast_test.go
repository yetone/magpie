package provider

import (
	"math/rand/v2"
	"testing"
)

// walkedHost is Host as it was: each protocol's base built, the first
// one set taken.
func walkedHost(p Provider) string {
	if p.Account != nil && p.Account.moved {
		return p.Account.wasHost
	}
	for pr := range p.speaking {
		if h, ok := p.baseHost(pr); ok {
			return h
		}
	}
	if p.Decide != "" {
		return HostOf(p.Decide)
	}
	return ""
}

// A provider's host read off its saved URLs is the one the walk over its
// bases found, whatever the URLs are: cut at an endpoint, a trailing
// slash, spaces, no scheme, no host, odd case; for every preset that
// changes a base (Vertex AI, Mistral) and for an account.
func TestHostOffTheURLIsTheWalks(t *testing.T) {
	urls := []string{
		"", " ", "/", "https://h/v1", "https://H.Example.com/v1/chat/completions", "https://h/v1/chat/completions/",
		"https:///chat/completions", "//chat/completions", "/chat/completions", "host/responses", "https://h/responses",
		"https://bedrock-runtime.us-east-1.amazonaws.com/v1", "https://bedrock-mantle.us-east-1.api.aws/v1/chat/completions",
		"https://h/v1/messages", "https://h/V1/Messages/", "https:/", "https://", "http://u:p@h:8080/x?y#z",
		"https://h?x/chat/completions", " https://h/responses ", "https://h:/v1", "HTTPS://OPENCODE.AI/zen/v1/responses",
		"https://h//v1/messages//", "x:", "x:/chat/completions", "x://", "x:///v1", "https://h#/v1/messages", "\thttps://t/v1\n",
	}
	presets := []string{"", "mistral", VertexPreset, "bedrock", "bedrock-mantle", RemoteMagpiePreset, "openai"}
	r := rand.New(rand.NewPCG(7, 11))
	pick := func() string { return urls[r.IntN(len(urls))] }
	for i := range 40000 {
		p := Provider{
			ID: "p", Preset: presets[r.IntN(len(presets))],
			Chat: pick(), Responses: pick(), Anthropic: pick(), Gemini: pick(), Decide: pick(),
		}
		if r.IntN(3) == 0 {
			p.Chat = ""
			if r.IntN(2) == 0 {
				p.Responses = ""
			}
		}
		if r.IntN(2) == 0 {
			p.Key = "k"
		}
		if r.IntN(4) == 0 {
			p.Vertex = &Vertex{Project: "proj", Location: "us-central1"}
		}
		if r.IntN(10) == 0 {
			p.Account = &Account{Agent: "codex"}
		}
		if got, want := p.Host(), walkedHost(p); got != want {
			t.Fatalf("%d: %+v: Host %q, the walk %q", i, p, got, want)
		}
	}
}
