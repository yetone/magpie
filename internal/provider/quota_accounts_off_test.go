package provider

import (
	"encoding/json"
	"testing"
)

// 蛋仔 on Discord: a ChatGPT Plus account in use and three Free ones
// turned off, and the tray panel listed the Free ones and summed all four
// as "All 4 accounts · 30 days · free". The cards of accounts turned off
// are marked Off, read from the accounts saved as the provider's list has
// them; the one in use, and the cached cards, are left as they were.
func TestWithAccountsOffMarksTheAccountsTurnedOff(t *testing.T) {
	azureHome(t)
	auth := json.RawMessage(`{"tokens":{"access_token":"a","refresh_token":"r"}}`)
	saveLogins(t,
		savedLogin{Agent: "codex", User: "plus@example.com", Plan: "plus", On: true, Auth: auth},
		savedLogin{Agent: "codex", User: "free1@example.com", Plan: "free", Auth: auth},
		savedLogin{Agent: "codex", User: "FREE2@example.com", Plan: "free", Auth: auth},
	)
	month := []QuotaWindow{{Name: "30 days", Used: 37}}
	qs := []SubscriptionQuota{
		{Provider: "codex", Name: "ChatGPT", User: "plus@example.com", Plan: "plus", Windows: []QuotaWindow{{Name: "5 hours", Used: 10}, {Name: "7 days", Used: 20}}},
		{Provider: "codex", Name: "ChatGPT", User: "free1@example.com", Plan: "free", Windows: month},
		{Provider: "codex", Name: "ChatGPT", User: "free2@example.com", Plan: "free", Windows: month},
		{Provider: "codex", Name: "ChatGPT", User: "free1@example.com", From: "office", Windows: month},
	}
	out := WithAccountsOff(qs)
	for i, want := range []bool{false, true, true, false} {
		if out[i].Off != want {
			t.Errorf("card %d (%s %q from %q): off %v, want %v", i, out[i].Provider, out[i].User, out[i].From, out[i].Off, want)
		}
	}
	for _, q := range qs {
		if q.Off {
			t.Fatalf("the cached cards were written: %q", q.User)
		}
	}
}

// What counts as off is what the provider's editor greys: neither signed
// in to nor turned on, or paused. An account listed twice is off only
// when every one of it is; a card with no login (a key's) is not known to
// be off. A provider whose every card would be off is drawn whole, as
// keepEachProvider keeps a provider's windows.
func TestAccountsOffRule(t *testing.T) {
	ls := []Login{
		{Agent: "codex", User: "active@example.com", Active: true},
		{Agent: "codex", User: "on@example.com", On: true},
		{Agent: "codex", User: "off@example.com"},
		{Agent: "codex", User: "paused@example.com", Active: true, Paused: true},
		{Agent: "codex", User: "twice@example.com"},
		{Agent: "codex", User: "Twice@example.com", On: true},
		{Agent: "claude", User: "lone@example.com"},
		{Agent: "plugin:kiro", User: "k-off@example.com"},
		{Agent: "plugin:kiro", User: "k-on@example.com", On: true},
	}
	qs := []SubscriptionQuota{
		{Provider: "codex", User: "active@example.com"},
		{Provider: "codex", User: "on@example.com"},
		{Provider: "codex", User: "OFF@example.com"},
		{Provider: "codex", User: "paused@example.com"},
		{Provider: "codex", User: "twice@example.com"},
		{Provider: "codex", User: "unknown@example.com"},
		{Provider: "claude", User: "lone@example.com"},
		{Provider: PluginID("kiro"), User: "k-off@example.com"},
		{Provider: PluginID("kiro"), User: "k-on@example.com"},
		{Provider: "relay", User: "key one"},
	}
	out := accountsOff(qs, ls)
	for i, want := range []bool{false, false, true, true, false, false, false, true, false, false} {
		if out[i].Off != want {
			t.Errorf("card %d (%s %q): off %v, want %v", i, out[i].Provider, out[i].User, out[i].Off, want)
		}
	}
	// nothing off: the very same cards back
	if got := accountsOff(qs[:2], ls); &got[0] != &qs[0] {
		t.Error("cards with none off were copied")
	}
}
