package gui

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Hide accounts hides the name a user wrote for a provider and the
// addresses they gave it (canlee886 on X), never what a preset or a
// sign-in calls it, nor a preset's own address.
func TestHideWordsAreTheUsersOwn(t *testing.T) {
	cases := []struct {
		name string
		p    provider.Provider
		want []string
	}{
		{"a preset as it came", provider.Provider{ID: "deepseek", Name: "DeepSeek", Preset: "deepseek", Chat: "https://api.deepseek.com/v1"}, nil},
		{"a preset's second, numbered by magpie", provider.Provider{ID: "deepseek-2", Name: "DeepSeek 2", Preset: "deepseek", Chat: "https://api.deepseek.com/v1"}, nil},
		{"a preset the user named", provider.Provider{ID: "deepseek-alice", Name: "DeepSeek · alice 剩200", Preset: "deepseek", Chat: "https://api.deepseek.com/v1"},
			[]string{"DeepSeek · alice 剩200", "deepseek-alice"}},
		{"a custom relay", provider.Provider{ID: "bob-relay", Name: "bob 的中转 Plus", Chat: "https://Relay.Example.com/v1/", Anthropic: "https://relay.example.com"},
			[]string{"bob 的中转 Plus", "bob-relay", "https://Relay.Example.com/v1", "Relay.Example.com", "relay.example.com", "https://relay.example.com"}},
		{"a custom provider named after a preset, at its address", provider.Provider{ID: "openai-2", Name: "OpenAI", Chat: "https://api.openai.com/v1"}, nil},
		{"a local server, nameless", provider.Provider{ID: "custom", Name: "custom", Chat: "http://localhost:11434/v1"}, nil},
		{"a local server by its address", provider.Provider{ID: "custom-2", Name: "Mine", Chat: "http://127.0.0.1:8080/v1"}, []string{"Mine"}},
		{"a preset pointed at the user's own server", provider.Provider{ID: "remote-magpie", Name: "Remote magpie", Preset: provider.RemoteMagpiePreset, Chat: "http://10.0.0.7:3425/v1", Addresses: []string{"http://home.example.net:3425"}},
			[]string{"http://10.0.0.7:3425/v1", "10.0.0.7:3425", "http://home.example.net:3425", "home.example.net:3425"}},
		{"a sign-in's provider", provider.Provider{ID: "codex", Name: "Codex · alice", Account: &provider.Account{}}, nil},
	}
	for _, c := range cases {
		if got := hideWords(c.p); !slices.Equal(got, c.want) {
			t.Errorf("%s: hideWords = %q, want %q", c.name, got, c.want)
		}
	}
}
