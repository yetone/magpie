package provider

// A sub2api key's own limits: its panel lets the owner give a key a
// spending limit per 5 hours, day and 7 days (rate_limit_5h/1d/7d), and
// once it has one, the key's /v1/usage answers in its quota_limited mode
// with each window's spend, limit and reset — and, unless the key has a
// total quota too, no "remaining" at all.

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// sub2APIWindows are the windows a sub2api key's rate_limits name, with
// the names magpie's cards already give a 5-hour, a day's and a week's.
var sub2APIWindows = []struct {
	window, name string
	span         time.Duration
}{
	{"5h", "5 hours", 5 * time.Hour},
	{"1d", "1 day", 24 * time.Hour},
	{"7d", "7 days", 7 * 24 * time.Hour},
}

// readSub2APIKeyLimits is the windows of a sub2api /v1/usage reply's
// rate_limits, in dollars: {"window":"7d","limit":800,"used":12.5,
// "remaining":787.5,"window_start":…,"reset_at":…}. A window with no
// reset_at hasn't started, or has run out since (sub2api says used 0 for
// it then, and gives no window a limit of 0): it starts on the key's next
// request, so it renews within its span. ok is false for a reply without them — a key on the wallet, or not
// sub2api's.
func readSub2APIKeyLimits(body []byte) (ws []QuotaWindow, ok bool) {
	var r struct {
		RateLimits []struct {
			Window  string     `json:"window"`
			Limit   float64    `json:"limit"`
			Used    float64    `json:"used"`
			ResetAt *time.Time `json:"reset_at"`
		} `json:"rate_limits"`
	}
	if json.Unmarshal(body, &r) != nil {
		return nil, false
	}
	for _, s := range sub2APIWindows {
		for _, l := range r.RateLimits {
			if strings.TrimSpace(l.Window) != s.window || l.Limit <= 0 {
				continue
			}
			w := QuotaWindow{Name: s.name, Span: s.span, Amount: max(0, l.Used), Limit: l.Limit, Unit: "USD"}
			w.Used = min(100, max(0, l.Used/l.Limit*100))
			if l.ResetAt != nil && !l.ResetAt.IsZero() {
				t := *l.ResetAt
				w.ResetsAt = &t
			}
			ws = append(ws, w)
			break
		}
	}
	return ws, len(ws) > 0
}

// sub2APIPlan is a sub2api key's subscription plan, as its /v1/usage
// tells it when the key's group is a subscription's and the key has no
// quota or limits of its own (usageUnrestricted's 订阅模式 in sub2api's
// backend/internal/handler/gateway_handler.go): {"mode":"unrestricted",
// "isValid":true,"planName":<the group's name>,"unit":"USD",
// "remaining":…,"subscription":{"daily_usage_usd":…,"weekly_usage_usd":…,
// "monthly_usage_usd":…,"daily_limit_usd":…,"weekly_limit_usd":…,
// "monthly_limit_usd":…,"weekly_window_start":…,"expires_at":…}}. Its
// "remaining" is no balance: the least any window has left, or -1 for a
// plan with no limit at all (calculateSubscriptionRemaining), which the
// card showed as "$-1.00" (JiYiice on X). The wallet's reply is the same
// mode with a "balance" beside it, and is no plan.
type sub2APIPlan struct {
	name  string
	until *time.Time
	ws    []QuotaWindow
}

// readSub2APIPlan is the plan a sub2api /v1/usage reply tells (ok false
// for the wallet's reply, a key's own limits, or not sub2api's): a window
// for each of the group's day, week and month limits, in dollars, or one
// Unlimited window for a group with none. The day renews at midnight in
// the relay's time zone and the month 30 days after its first use, which
// the reply doesn't tell, so their reset is unknown; the week renews 7
// days after weekly_window_start, and once that has passed, /v1/usage
// (which renews no window) still says the old week's spend while the new
// week has none yet. A plan with no subscription running for the key's
// account (sub2api lets /v1/usage through without one, and says no
// "subscription") is an error, never a balance.
func readSub2APIPlan(body []byte, now time.Time) (plan sub2APIPlan, ok bool, err error) {
	var r struct {
		Mode         string          `json:"mode"`
		PlanName     string          `json:"planName"`
		Balance      json.RawMessage `json:"balance"`
		Subscription *struct {
			DailyUsage        float64    `json:"daily_usage_usd"`
			WeeklyUsage       float64    `json:"weekly_usage_usd"`
			MonthlyUsage      float64    `json:"monthly_usage_usd"`
			DailyLimit        *float64   `json:"daily_limit_usd"`
			WeeklyLimit       *float64   `json:"weekly_limit_usd"`
			MonthlyLimit      *float64   `json:"monthly_limit_usd"`
			WeeklyWindowStart *time.Time `json:"weekly_window_start"`
			ExpiresAt         *time.Time `json:"expires_at"`
		} `json:"subscription"`
	}
	if json.Unmarshal(body, &r) != nil || r.Mode != "unrestricted" || r.Balance != nil {
		return sub2APIPlan{}, false, nil
	}
	plan.name = strings.TrimSpace(r.PlanName)
	s := r.Subscription
	if s == nil {
		name := plan.name
		if name == "" {
			name = "its group's"
		}
		return plan, true, fmt.Errorf("sub2api tells no usage of this key's plan %s: the account has no subscription to it running", name)
	}
	if s.ExpiresAt != nil && !s.ExpiresAt.IsZero() {
		t := *s.ExpiresAt
		plan.until = &t
	}
	add := func(name string, span time.Duration, used float64, limit *float64, resets *time.Time) {
		if limit == nil || *limit <= 0 {
			return
		}
		w := QuotaWindow{Name: name, Span: span, Amount: max(0, used), Limit: *limit, Unit: "USD", ResetsAt: resets}
		w.Used = min(100, max(0, used / *limit * 100))
		plan.ws = append(plan.ws, w)
	}
	add("1 day", 24*time.Hour, s.DailyUsage, s.DailyLimit, nil)
	weekUsed, weekEnds := s.WeeklyUsage, (*time.Time)(nil)
	if st := s.WeeklyWindowStart; st != nil && !st.IsZero() {
		if end := st.Add(7 * 24 * time.Hour); now.Before(end) {
			weekEnds = &end
		} else {
			weekUsed = 0
		}
	}
	add("7 days", 7*24*time.Hour, weekUsed, s.WeeklyLimit, weekEnds)
	add("30 days", 30*24*time.Hour, s.MonthlyUsage, s.MonthlyLimit, nil)
	if len(plan.ws) == 0 {
		plan.ws = []QuotaWindow{{Name: "Plan", Unlimited: true}}
	}
	return plan, true, nil
}

// sub2APIPlanField says a Balance field leaves a sub2api key's plan to
// magpie: none written, or "remaining", the one magpie names for the
// query itself (the field's placeholder, and what the editor's Use puts
// there), which for a plan is no balance.
func sub2APIPlanField(field string) bool {
	f := strings.TrimPrefix(strings.TrimSpace(field), "$")
	return f == "" || f == "remaining"
}
