package provider

import "testing"

// The editor offers "Set it aside when out of quota or rate limited" to a
// provider the user added and to a plugin's provider (SenseNova's plugin,
// whose 429s pass in a moment: a user on X), a moved built-in's among
// them, which is a plugin's provider too; never to a preset vendor's or a
// signed-in subscription's.
func TestTakesLimitRestOff(t *testing.T) {
	moved := PluginForTest("cursor", "cursor")
	moved.Account.moved = true
	for _, c := range []struct {
		name string
		p    Provider
		want bool
	}{
		{"a relay of the user's", Provider{ID: "agg", Key: "k", Chat: "http://127.0.0.1:8317/v1"}, true},
		{"a plugin's", PluginAccountForTest("sensenova", "sensenova", "sensenova"), true},
		{"a moved built-in's", moved, true},
		{"a preset's", Provider{ID: "openai", Preset: "openai", Key: "k", Chat: "https://api.openai.com/v1"}, false},
		{"a signed-in subscription's", Provider{ID: "codex", Account: &Account{Agent: "codex", User: "me@example.com"}}, false},
	} {
		if got := c.p.TakesLimitRestOff(); got != c.want {
			t.Errorf("%s: takes it %v, want %v", c.name, got, c.want)
		}
	}
}
