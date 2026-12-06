package provider

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// A Kiro account whose month is used up while a bonus (a promotion's
// re:Invent credits) has credits left goes on answering: Kiro spends the
// bonus. magpie quota --json and /v1/magpie/quotas say so on the month
// (credits), magpie quota wait doesn't wait for the month's reset, and
// a Codex account set not to spend credits under the same e-mail doesn't
// make the card read the account as stopped.
func TestPluginMonthOnBonusCredits(t *testing.T) {
	signIn(t)
	now := time.Unix(1_796_400_000, 0) // 2026-12-04
	reset := now.Add(28 * 24 * time.Hour).UTC().Format(time.RFC3339)
	lapse := now.Add(59 * 24 * time.Hour).UTC().Format(time.RFC3339)
	card := func(month string) SubscriptionQuota {
		q := quotaOfPlugin(SubscriptionQuota{Provider: "kiro", User: "me@example.com"}, usageOfJSON(t, `{"windows":[`+month+`,
			{"name":"Kiro re:Invent bonus credits","used":3.2,"amount":320,"limit":10000,"unit":"credits","runsOutAt":"`+lapse+`","runsOut":9680,"aside":true}]}`))
		return q
	}
	at := func(t time.Time) *time.Time { return &t }
	onBonus := card(`{"name":"Credits","used":100,"amount":1000,"limit":1000,"unit":"credits","span":2592000,"resetsAt":"` + reset + `","aside":true,"credits":true}`)
	spent := card(`{"name":"Credits","used":100,"amount":1000,"limit":1000,"unit":"credits","span":2592000,"resetsAt":"` + reset + `"}`)

	r := quotaReport([]SubscriptionQuota{onBonus, spent}, nil, nil, now)
	if !r[0].Windows[0].Credits || r[0].Windows[0].Aside {
		t.Errorf("the month on bonus credits reads %+v, want credits and not aside", r[0].Windows[0])
	}
	if b, _ := json.Marshal(r[0].Windows[0]); !strings.Contains(string(b), `"credits":true`) {
		t.Errorf("the JSON doesn't say credits: %s", b)
	}
	if r[1].Windows[0].Credits {
		t.Error("a month used up with nothing left says credits")
	}
	if b, _ := json.Marshal(r[1].Windows[0]); strings.Contains(string(b), `"credits":`) {
		t.Errorf("a window not on credits names them: %s", b)
	}

	if UsedUp(onBonus, now) || !BackAt(onBonus, now).IsZero() {
		t.Errorf("quota wait waits for the month though Kiro spends the bonus: back %v", BackAt(onBonus, now))
	}
	if !UsedUp(spent, now) || BackAt(spent, now).Format(time.RFC3339) != reset {
		t.Errorf("an account with nothing left isn't waited for till its reset: back %v", BackAt(spent, now))
	}

	// a Codex account under the same e-mail set not to spend its credits
	if err := SetCodexCredits("me@example.com", false); err != nil {
		t.Fatal(err)
	}
	five := QuotaWindow{Name: "Daily", Used: 10, ResetsAt: at(now.Add(time.Hour)), Span: 24 * time.Hour}
	held := onBonus
	held.Windows = append([]QuotaWindow{five}, held.Windows...)
	if got := WithHeldWindows([]SubscriptionQuota{held}, now)[0].Windows[0].HeldBy; got != "" {
		t.Errorf("a Kiro window held by %q under a Codex account's credits switch", got)
	}
	if UsedUp(onBonus, now) {
		t.Error("a Codex account's credits switch stops the Kiro account")
	}
	codex := SubscriptionQuota{Provider: "codex", User: "me@example.com", Windows: []QuotaWindow{{Name: "7 days", Used: 100, Credits: true, ResetsAt: at(now.Add(48 * time.Hour))}}}
	if !UsedUp(codex, now) {
		t.Error("a Codex account set not to spend its credits isn't waited for")
	}
}

// usageOfJSON is a plugin's usage answer as the host passes it on.
func usageOfJSON(t *testing.T, s string) plugin.Usage {
	t.Helper()
	var u plugin.Usage
	if err := json.Unmarshal([]byte(s), &u); err != nil {
		t.Fatal(err)
	}
	return u
}
