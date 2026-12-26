package provider

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// Who says an account is suspended, each in the vendor's own words from
// that vendor's accounts alone.
func TestSuspendedBy(t *testing.T) {
	sub := func(id string) Provider {
		return Provider{ID: id, Name: id, Account: &Account{Agent: "plugin", plugin: &plugin.Provider{ID: id}}}
	}
	const (
		xai       = `{"code":"personal-team-blocked:suspended","error":"Your team is suspended."}`
		xaiMoney  = `{"code":"personal-team-blocked:spending-limit","error":"You have run out of credits or need a Grok subscription."}`
		xaiDenies = `{"code":"permission-denied","error":"Access to the chat endpoint is denied. Please ensure you're using the correct credentials."}`
		kiro      = `{"type":"error","error":{"type":"permission_error","message":"Your User ID (x) temporarily is suspended. We detected unusual user activity and locked it as a security precaution. (TEMPORARILY_SUSPENDED)"}}`
		kiroOld   = `{"message":"Your User ID (x) temporarily is suspended. We've locked your account as a security precaution."}`
		autoclaw  = `{"error":{"message":"AutoClaw: The account has been banned","type":"permission_error","code":410004}}`
	)
	apiKey := Provider{ID: "xai", Name: "xAI", Key: "k", Chat: "https://api.x.ai/v1"}
	relay := Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "https://relay.example.com/v1"}
	remote := Provider{ID: "office", Name: "Office", Key: "k", Chat: "http://office.local:3425/v1", Preset: RemoteMagpiePreset}
	for _, c := range []struct {
		what   string
		p      Provider
		status int
		body   string
		want   string
	}{
		{"Grok", sub("grok"), 403, xai, "xAI"},
		{"Grok's plugin beside the built-in", sub("grok-plugin"), 403, xai, "xAI"},
		{"Grok, the code in its sentence", sub("grok"), 403, `{"error":"Your team is suspended. [WKE=personal-team-blocked:suspended]"}`, "xAI"},
		{"an xAI key", apiKey, 403, xai, "xAI"},
		{"Grok out of credit", sub("grok"), 403, xaiMoney, ""},
		{"Grok turned away", sub("grok"), 403, xaiDenies, ""},
		{"a word in what was asked", sub("grok"), 403, `{"code":"permission-denied","error":"This account is suspended in the story."}`, ""},
		{"a good answer", sub("grok"), 200, xai, ""},
		{"a relay", relay, 403, xai, ""},
		{"another magpie", remote, 403, xai, ""},
		{"Kiro", sub("kiro"), 403, kiro, "Kiro"},
		{"Kiro, no reason", sub("kiro"), 403, kiroOld, "Kiro"},
		{"Kiro, as a 429", sub("kiro"), 429, kiro, "Kiro"},
		{"Kiro out of requests", sub("kiro"), 402, `{"message":"You have reached the limit.","reason":"MONTHLY_REQUEST_COUNT"}`, ""},
		{"AutoClaw", sub("autoclaw"), 403, autoclaw, "AutoClaw"},
		{"AutoClaw's words of another", sub("kiro"), 403, autoclaw, ""},
		{"Kiro's words of another", sub("cursor"), 403, kiro, ""},
	} {
		got := c.p.SuspendedBy(c.status, []byte(c.body))
		if got != c.want {
			t.Errorf("%s: suspended by %q, want %q", c.what, got, c.want)
		}
		hint := c.p.RefusalHint(c.status, []byte(c.body))
		if got == "" {
			if strings.Contains(hint, suspendedSaid) {
				t.Errorf("%s: told %q", c.what, hint)
			}
			continue
		}
		if hint != SuspendedHint(c.want) {
			t.Errorf("%s: told %q", c.what, hint)
		}
		// told on, its code left out: read the same, and hinted once
		told := []byte(`{"error":{"message":"403: no more — ` + hint + `"}}`)
		if by := c.p.SuspendedBy(c.status, told); by != c.want || !SaysSuspended(told) || c.p.RefusalHint(c.status, told) != "" {
			t.Errorf("%s, told on: by %q, hint %q", c.what, by, c.p.RefusalHint(c.status, told))
		}
	}
	if !ptrTo(sub("grok")).TurnedAway(403, []byte(xaiDenies)) || ptrTo(sub("grok")).RefusalHint(403, []byte(xaiDenies)) != XAIDeniedHint {
		t.Error("xAI's chat endpoint denied isn't the account's")
	}
	if relay.TurnedAway(403, []byte(xaiDenies)) {
		t.Error("a relay's denial is read as xAI's of an account")
	}
}
