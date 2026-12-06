package gateway

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A ChatGPT workspace seat held to its spend limit (#8431) is told to a
// CLIProxyAPI reader as ChatGPT tells it, under
// spend_control.individual_limit, never as a rate-limit window: T3 Code
// would read a primary_window with no span as a 5-hour one.
func TestCodexMgmtUsageTellsASpendLimitAsChatGPTDoes(t *testing.T) {
	now := time.Unix(1798675200, 0)
	at := time.Unix(1798761600, 0)
	q := provider.SubscriptionQuota{Provider: "codex", Plan: "ent26", Windows: []provider.QuotaWindow{
		{Name: provider.CodexSpendLimit, Used: 12.34, Amount: 12.34, Limit: 100, Unit: "USD", ResetsAt: &at},
	}}
	got, ok := mgmtUsage("codex", q, now)
	if !ok {
		t.Fatal("not told")
	}
	b, _ := json.Marshal(got)
	type individual struct {
		Unit        string  `json:"unit"`
		Limit       string  `json:"limit"`
		Used        string  `json:"used"`
		Remaining   string  `json:"remaining"`
		UsedPercent float64 `json:"used_percent"`
		ResetAt     int64   `json:"reset_at"`
		ResetAfter  int64   `json:"reset_after_seconds"`
	}
	var u struct {
		Plan         string `json:"plan_type"`
		RateLimit    any    `json:"rate_limit"`
		SpendControl *struct {
			Reached bool        `json:"reached"`
			Limit   *individual `json:"individual_limit"`
		} `json:"spend_control"`
	}
	if err := json.Unmarshal(b, &u); err != nil {
		t.Fatal(err)
	}
	if u.Plan != "ent26" || u.RateLimit != nil {
		t.Errorf("plan %q, rate_limit %v: want ent26 and no rate-limit window (%s)", u.Plan, u.RateLimit, b)
	}
	want := individual{Unit: "usd", Limit: "100", Used: "12.34", Remaining: "87.66", UsedPercent: 12.34, ResetAt: at.Unix(), ResetAfter: 86400}
	if sc := u.SpendControl; sc == nil || sc.Limit == nil || sc.Reached || *sc.Limit != want {
		t.Errorf("spend_control %s, want individual_limit %+v", b, want)
	}

	// a Plus account's two windows are as before, with no spend_control
	plus := provider.SubscriptionQuota{Provider: "codex", Plan: "plus", Windows: []provider.QuotaWindow{
		{Name: "5 hours", Used: 30, Span: 5 * time.Hour, ResetsAt: &at},
		{Name: "7 days", Used: 12, Span: 7 * 24 * time.Hour, ResetsAt: &at},
	}}
	got, _ = mgmtUsage("codex", plus, now)
	rl, _ := got["rate_limit"].(map[string]any)
	if rl == nil || rl["primary_window"].(map[string]any)["used_percent"] != 30.0 || rl["secondary_window"].(map[string]any)["used_percent"] != 12.0 {
		t.Errorf("plus: %v", got)
	}
	if _, ok := got["spend_control"]; ok {
		t.Errorf("plus told a spend_control: %v", got)
	}
}
