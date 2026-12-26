package provider

import (
	"cmp"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// A plan's peak hours (kaising00 on X): some plans count a call made in
// certain hours against their allowance at a higher rate than the same
// call made outside them, so the allowance lasts fewer calls then. A
// routing group whose members serve the same model on other plans tries
// those first in such hours (gateway's peak.go). Each rule is its
// vendor's own, as its docs give it, and holds only for that vendor's
// plan: a pay-as-you-go key billed more in some hours is priced so
// (PeakOf, catalog.Peak), which Cheapest weighs, and is not one of these.
//
// Checked 2026-12-11:
//
//   - The GLM Coding Plan, Z.ai's and Zhipu's (bigmodel.cn), every model
//     on it: peak hours are 14:00 to 18:00 UTC+8, Monday to Friday, with
//     weekends off-peak all day; off-peak a call is charged at 50% of the
//     standard credit rate, and on the plans sold before (Lite, Pro, Max)
//     GLM-5.3 counts 1x off-peak and 3x in peak hours, GLM-5.4 0.67x and
//     2x, GLM-5.3-Flash 0.2x and 0.6x. No holiday is named.
//     https://docs.z.ai/devpack/overview,
//     https://docs.z.ai/devpack/notice/usage-revision,
//     https://docs.bigmodel.cn/cn/coding-plan/overview,
//     https://docs.bigmodel.cn/cn/coding-plan/notice/usage-revision
//   - Command Code's plan, its DeepSeek V4 models (peakBills): its usage
//     credits are an amount of money, and in DeepSeek's peak hours (01:00
//     to 04:00 and 06:00 to 10:00 UTC, Monday to Friday) the same credits
//     buy about half as many requests.
//     https://commandcode.ai/docs/resources/pricing-limits
//   - WorkBuddy (China build, copilot.tencent.com, not WorkBuddy AI), its
//     DeepSeek-V4.1-Flash (0.11x) and DeepSeek-V4-Pro (0.51x) models
//     (yapechan on Discord, checked 2026-12-20): peak hours are 09:00 to
//     12:00 and 14:00 to 18:00 UTC+8, Monday to Friday (catalog.PeakWeekdays,
//     no holiday named), at full credits; off-peak credits are halved (50%,
//     0.055x and 0.255x).
//
// Not rules: MiniMax's off-peak offer (23:00 to 09:00 UTC+8, a call
// counted at 0.5x) holds only in its own MiniMax Code app
// (https://platform.minimax.io/docs/m-plan/off-peak-offer); Kimi Code's,
// Volcengine Ark's and Alibaba Cloud's plans name no hours.

// planPeakTime is the clock the GLM Coding Plan's hours are told in:
// Singapore and China's time, UTC+8 all year.
var planPeakTime = time.FixedZone("UTC+8", 8*60*60)

// glmPeakAt is whether t is in the GLM Coding Plan's peak hours.
func glmPeakAt(t time.Time) bool {
	l := t.In(planPeakTime)
	if wd := l.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return false
	}
	return l.Hour() >= 14 && l.Hour() < 18
}

// glmCodingPlan is whether p is on a GLM Coding Plan: asked at the
// plan's own endpoints at Z.ai or Zhipu (/api/coding/…, and the
// Responses API at /api/v1, which only the plan serves), or a key of
// either preset said to be for it. The plan's Anthropic endpoint is the
// pay-as-you-go one too, so a key made for that protocol alone on a
// provider at the plan's region isn't told.
func glmCodingPlan(p Provider) bool {
	if id := cmp.Or(p.Preset, p.ID); (id == "zai" || id == "zhipu") && p.KeyPlan == "coding" {
		return true
	}
	for _, u := range [...]string{p.Chat, p.Responses, p.Anthropic} {
		// asked of every candidate of every request a group plans: the
		// host parsed only for a URL that could be one of them
		if !strings.Contains(u, "/api/") {
			continue
		}
		switch HostOf(u) {
		case "api.z.ai", "open.bigmodel.cn":
		default:
			continue
		}
		if strings.Contains(u, "/api/coding/") || u == p.Responses && strings.TrimSuffix(basePath(u), "/") == "/api/v1" {
			return true
		}
	}
	return false
}

// workBuddyDeepSeekPeak is whether p is WorkBuddy's China build
// (copilot.tencent.com, not WorkBuddy AI) serving one of the DeepSeek
// models WorkBuddy discounts to half credits off-peak.
func (p *Provider) workBuddyDeepSeekPeak(model string) bool {
	switch cmp.Or(p.Preset, p.ID) {
	case "workbuddy", "workbuddy-plugin":
	default:
		return false
	}
	m := strings.TrimSpace(p.OwnModelID(model))
	if i := strings.LastIndexByte(m, '/'); i >= 0 {
		m = m[i+1:]
	}
	if !strings.EqualFold(m, "deepseek-v4.1-flash") && !strings.EqualFold(m, "deepseek-v4-pro") {
		return false
	}
	for _, u := range [...]string{p.Chat, p.Responses, p.Anthropic} {
		u = strings.TrimSpace(u)
		if u != "" && !strings.HasPrefix(u, pluginBase) && HostOf(u) != "copilot.tencent.com" {
			return false
		}
	}
	return true
}

// CreditPeakOf is the peak hours of a plan that discounts a model's credits
// to half off-peak (listed credits in peak hours, 0.5x off-peak), separate
// from PeakOf (USD list prices doubled at peak). Empty for any other
// provider or model.
func (p *Provider) CreditPeakOf(model string) catalog.Peak {
	if p.workBuddyDeepSeekPeak(model) {
		return catalog.PeakWeekdays
	}
	return ""
}

// PlanPeakUntil is when the peak hours of p's plan that t is in end, for
// a call to model: hours in which the plan counts the call against its
// allowance at a higher rate than at other hours. Zero when t is in none,
// or p is on no plan with such hours.
func (p *Provider) PlanPeakUntil(model string, t time.Time) time.Time {
	var in func(time.Time) bool
	switch {
	case glmCodingPlan(*p):
		in = glmPeakAt
	case cmp.Or(p.Preset, p.ID) == CommandCodePlanID:
		k := p.PeakOf(model)
		if k == "" {
			return time.Time{}
		}
		in = k.At
	default:
		k := p.CreditPeakOf(model)
		if k == "" {
			return time.Time{}
		}
		in = k.At
	}
	if t.IsZero() || !in(t) {
		return time.Time{}
	}
	// every rule's hours start and end on the hour, in UTC and in UTC+8
	// alike; none runs longer than a few hours
	end := t.Truncate(time.Hour).Add(time.Hour)
	for i := 0; i < 24 && in(end); i++ {
		end = end.Add(time.Hour)
	}
	return end
}
