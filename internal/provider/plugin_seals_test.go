package provider

import "testing"

// #10456: a plugin's provider seals Codex's subagent tasks only when its
// config hook says so, and only on Responses.
func TestPluginSealsCapability(t *testing.T) {
	p := PluginForTest("relay", "relay")
	p.Responses = "https://relay.example/v1"
	if CodexMaySeal(p) {
		t.Fatal("undeclared plugin seals")
	}
	p.Account.plugin.Seals = true
	if !CodexMaySeal(p) {
		t.Fatal("declared plugin does not seal")
	}
	p.Responses = ""
	if CodexMaySeal(p) {
		t.Fatal("declared plugin with no Responses API seals")
	}
}
