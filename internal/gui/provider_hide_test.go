package gui

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Hide accounts hides the addresses a user gave a provider (canlee886 on
// X), never a preset's own address, and never a provider's name, the one
// the user wrote included: chen in #help (v0.1.5692) couldn't tell whose
// plan Routing's group card showed with "Opencode" blurred.
func TestHideWordsAreTheUsersOwn(t *testing.T) {
	cases := []struct {
		name string
		p    provider.Provider
		want []string
	}{
		{"a preset as it came", provider.Provider{ID: "deepseek", Name: "DeepSeek", Preset: "deepseek", Chat: "https://api.deepseek.com/v1"}, nil},
		{"a preset's second, numbered by magpie", provider.Provider{ID: "deepseek-2", Name: "DeepSeek 2", Preset: "deepseek", Chat: "https://api.deepseek.com/v1"}, nil},
		{"a preset the user named", provider.Provider{ID: "deepseek-alice", Name: "DeepSeek · alice 剩200", Preset: "deepseek", Chat: "https://api.deepseek.com/v1"},
			nil},
		{"OpenCode Go, named by the user", provider.Provider{ID: "opencode", Name: "Opencode", Preset: "opencode-go", Chat: "https://opencode.ai/zen/go/v1"}, nil},
		{"a custom relay", provider.Provider{ID: "bob-relay", Name: "bob 的中转 Plus", Chat: "https://Relay.Example.com/v1/", Anthropic: "https://relay.example.com"},
			[]string{"https://Relay.Example.com/v1", "Relay.Example.com", "relay.example.com", "https://relay.example.com"}},
		{"a custom provider named after a preset, at its address", provider.Provider{ID: "openai-2", Name: "OpenAI", Chat: "https://api.openai.com/v1"}, nil},
		{"a local server, nameless", provider.Provider{ID: "custom", Name: "custom", Chat: "http://localhost:11434/v1"}, nil},
		{"a local server by its address", provider.Provider{ID: "custom-2", Name: "Mine", Chat: "http://127.0.0.1:8080/v1"}, nil},
		{"a preset pointed at the user's own server", provider.Provider{ID: "remote-magpie", Name: "Remote magpie", Preset: provider.RemoteMagpiePreset, Chat: "http://10.0.0.7:3425/v1", Addresses: []string{"http://home.example.net:3425"}},
			[]string{"http://10.0.0.7:3425/v1", "10.0.0.7:3425", "http://home.example.net:3425", "home.example.net:3425"}},
		// a Docker service's name is a word, not an address (chen in #help)
		{"a server by its Docker service name", provider.Provider{ID: "oc", Name: "OC", Chat: "http://opencode:4000/v1", Anthropic: "http://new-api/v1"},
			[]string{"http://opencode:4000/v1", "opencode:4000", "http://new-api/v1"}},
		{"a sign-in's provider", provider.Provider{ID: "codex", Name: "Codex · alice", Account: &provider.Account{}}, nil},
	}
	for _, c := range cases {
		if got := hideWords(c.p); !slices.Equal(got, c.want) {
			t.Errorf("%s: hideWords = %q, want %q", c.name, got, c.want)
		}
	}
	// a name is never among them, whatever the provider
	for _, c := range cases {
		for _, w := range hideWords(c.p) {
			if w == c.p.Name || strings.EqualFold(w, c.p.ID) {
				t.Errorf("%s: hideWords hides its name or id %q", c.name, w)
			}
		}
	}
}
