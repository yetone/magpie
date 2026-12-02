package provider

import (
	"net/http"
	"testing"
)

// CodexRoutingHint says what Codex's build_routing_hint_header would for
// the body that goes, in place of whatever the request carried.
func TestCodexRoutingHint(t *testing.T) {
	for _, c := range []struct {
		body, guardian, had, want string
	}{
		{`{"model":"gpt-6.2-astra","stream":true,"service_tier":"ultrafast","input":[]}`, "", "", "model=gpt-6.2-astra;tier=ultrafast"},
		{`{"model":"gpt-6.2-astra","input":[],"service_tier":"priority"}`, "", "model=gpt-6.2-astra;tier=ultrafast", "model=gpt-6.2-astra;tier=priority"},
		{`{"model":"gpt-6.2-astra","input":[]}`, "", "model=gpt-6.2-astra;tier=ultrafast", "model=gpt-6.2-astra"},
		{`{"model":"gpt-6.2-astra","service_tier":""}`, "", "", "model=gpt-6.2-astra"},
		{`{"model":"gpt-6.2-astra","metadata":{"service_tier":"flex"}}`, "", "", "model=gpt-6.2-astra"},
		{`{"model":"gpt-6.2-astra","service_tier":"priority"}`, "reviewer", "model=gpt-6.2-astra;tier=priority", ""},
		{`{"model":"gpt-6.2-astra","service_tier":"priority"}`, "other", "", "model=gpt-6.2-astra;tier=priority"},
		{`{"input":[]}`, "", "model=x", ""},
		{`{"model":"bad\nmodel"}`, "", "model=x", ""},
		{`not json`, "", "model=x", ""},
	} {
		h := http.Header{}
		if c.had != "" {
			h.Set("x-codex-routing-hint", c.had)
		}
		if c.guardian != "" {
			h.Set("x-codex-guardian", c.guardian)
		}
		CodexRoutingHint(h, []byte(c.body))
		if got := h.Get(CodexRoutingHintHeader); got != c.want || len(h.Values(CodexRoutingHintHeader)) > 1 {
			t.Errorf("%s (guardian %q, had %q): %q, want %q", c.body, c.guardian, c.had, h.Values(CodexRoutingHintHeader), c.want)
		}
	}
}
