package provider

// A plan bought with an API key — Zhipu's GLM Coding Plan (and Z.ai's),
// Kimi Code, OpenCode Go, a Command Code plan, MiniMax's Coding (Token)
// Plan, Ollama Cloud's included allowance, a Le Chat plan's month of Mistral
// Vibe, Synthetic's subscription plans, a Fireworks Nexus plan, StepFun's
// Step Plan, Volcengine Ark's
// Coding and Agent Plans, Tencent Cloud's Token Plan 企业版 and Xiaomi
// MiMo's Token Plans — has windows of allowance like a subscription's,
// which the vendor tells to the key (StepFun only to a sign-in,
// stepfun_plan.go, as is the Qwen AI platform's Token Plan,
// qianwen_plan.go; Volcengine and Tencent Cloud only to the
// account's access key, volcengine_usage.go and tencent_usage.go): the
// Usage page shows them beside the subscriptions'.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// planQuotaSource is where a provider's key tells its plan's windows.
type planQuotaSource struct {
	url    string
	bearer bool // Zhipu takes the bare key as the Authorization
	read   func(body []byte) (plan string, ws []QuotaWindow, err error)
	// sure is set when the provider is a plan and not just the vendor: a
	// pay-as-you-go GLM key has no windows to tell, and saying so on a card
	// would only be noise
	sure bool
}

func miniMaxChinaWalletKey(host, key string) bool {
	return (host == "api.minimaxi.com" || host == "api.minimax.cn") && strings.HasPrefix(key, "sk-api-")
}

func planQuotaSourceOf(p Provider) (planQuotaSource, bool) {
	for _, base := range []string{p.Chat, p.Anthropic, p.Responses} {
		coding := strings.Contains(base, "/api/coding/")
		if openCodeGateway(base) == "go" {
			// Go at Zen's gateway or at the inference API, the URL
			// models.dev and Go's docs give since October 2026: the same
			// key, told its windows at the same usage query
			return planQuotaSource{"https://opencode.ai/zen/go/v1/usage", true, readOpenCodeGo, true}, true
		}
		switch hostOf(base) {
		case "open.bigmodel.cn":
			return planQuotaSource{"https://open.bigmodel.cn/api/monitor/usage/quota/limit", false, readZhipuPlan, coding}, true
		case "api.z.ai":
			return planQuotaSource{"https://api.z.ai/api/monitor/usage/quota/limit", false, readZhipuPlan, coding}, true
		case "api.kimi.com", "api.kimi.ai":
			if strings.Contains(base, "/coding") {
				return planQuotaSource{strings.TrimSuffix(kimiCodeBase(base), "/") + "/usages", true, readKimiCode, true}, true
			}
		case "api.commandcode.ai":
			// a plan's key, from Studio or its sign-in, works on the keyed
			// preset too, and is told the plan's 5-hour and weekly windows;
			// a pay-as-you-go key has none, and no card
			return planQuotaSource{"https://api.commandcode.ai/alpha/billing/credits", true, readCommandCodePlan, false}, true
		case "api.minimaxi.com", "api.minimax.cn", "api.minimax.io":
			if miniMaxChinaWalletKey(hostOf(base), p.Key) {
				continue
			}
			// a Coding Plan key (sk-cp-…) is told its windows; a
			// pay-as-you-go key isn't, and gets no card (#387).
			// api.minimax.cn is MiniMax China's host since mmx-cli
			// 8746d48f (2026-09-28), beside api.minimaxi.com, and
			// answers the same query
			return planQuotaSource{"https://" + hostOf(base) + "/v1/token_plan/remains", true, readMiniMaxPlan, false}, true
		case "ollama.com":
			// Ollama Cloud's included allowance (#1888); a key with none
			// gets no card
			return planQuotaSource{ollamaBalanceURL, true, readOllamaPlan, false}, true
		case "token-plan-cn.xiaomimimo.com", "token-plan-sgp.xiaomimimo.com", "token-plan-ams.xiaomimimo.com":
			return planQuotaSource{"https://" + hostOf(base) + "/v1/platform/token_plan", true, readXiaomiTokenPlan, true}, true
		case "api.mistral.ai":
			// a Le Chat plan's Vibe key is told its month of Vibe
			// (mistral_plan.go); a key with no Vibe budget gets no card
			return planQuotaSource{mistralBudgetURL, true, readMistralPlan, false}, true
		case "api.synthetic.new":
			// Synthetic's subscription plans report their windows at /v2/quotas;
			// a usage-based-only key has none and gets no card
			return planQuotaSource{"https://api.synthetic.new/v2/quotas", true, readSyntheticPlan, false}, true
		case "api.fireworks.ai":
			// a Nexus plan's key is told its month and its short window
			// (fireworks_plan.go); a pay-as-you-go key's wallet is its
			// card (fireworksBalance). What the user set to be read for the
			// provider, or typed for this key, is its card instead: a quota
			// group may read this same plan
			if _, typed := p.KeyOwnBalance(keyID(p.Key)); typed || hasQuotaGroups(p) || hasBalanceSource(p) {
				continue
			}
			return planQuotaSource{fireworksAPI, true, nil, false}, true
		}
	}
	return planQuotaSource{}, false
}

// readXiaomiTokenPlan reads a MiMo Token Plan's current period:
//
//	{"plan_code":"pro","period":{"start_at":"2026-09-21 23:59:59",
//	  "end_at":"2027-09-21 23:59:59"},"quota":{"total_credits":10000000,
//	  "used_credits":1500000,"remaining_credits":8500000}}
//
// Its times are UTC. The remaining credits are the documented
// max(0, total-used), so the card keeps the counted amounts and their share.
func readXiaomiTokenPlan(b []byte) (string, []QuotaWindow, error) {
	var r struct {
		Plan   string `json:"plan_code"`
		Period struct {
			StartAt string `json:"start_at"`
			EndAt   string `json:"end_at"`
		} `json:"period"`
		Quota struct {
			Total any `json:"total_credits"`
			Used  any `json:"used_credits"`
		} `json:"quota"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", nil, err
	}
	total, tok := number(r.Quota.Total)
	used, uok := number(r.Quota.Used)
	if !tok || !uok || total <= 0 {
		return "", nil, errors.New("no token plan quota in the reply")
	}
	used = max(0, used)
	w := QuotaWindow{
		Name:   "Credits",
		Used:   min(100, used/total*100),
		Amount: used,
		Limit:  total,
		Unit:   "credits",
	}
	const layout = "2006-01-02 15:04:05"
	start, startErr := time.ParseInLocation(layout, strings.TrimSpace(r.Period.StartAt), time.UTC)
	end, endErr := time.ParseInLocation(layout, strings.TrimSpace(r.Period.EndAt), time.UTC)
	if endErr == nil {
		w.ResetsAt = &end
	}
	if startErr == nil && endErr == nil && end.After(start) {
		w.Span = end.Sub(start)
	}
	return r.Plan, []QuotaWindow{w}, nil
}

// readZhipuPlan reads
//
//	{"success":true,"data":{"level":"pro","limits":[
//	  {"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":12,"nextResetTime":1758800000000},
//	  {"type":"TOKENS_LIMIT","unit":6,"number":1,"percentage":40,"nextResetTime":…},
//	  {"type":"TIME_LIMIT","unit":5,"number":1,"percentage":3,"nextResetTime":…}]}}
//
// unit 3 is hours and 6 weeks (number 1 or 7 have both been seen for the
// week); TIME_LIMIT is the month's MCP tool calls, which don't stop the
// models.
func readZhipuPlan(b []byte) (string, []QuotaWindow, error) {
	var r struct {
		Success *bool  `json:"success"`
		Msg     string `json:"msg"`
		Data    *struct {
			Level  string `json:"level"`
			Limits []struct {
				Type          string   `json:"type"`
				Unit          int      `json:"unit"`
				Number        int      `json:"number"`
				Percentage    *float64 `json:"percentage"`
				NextResetTime int64    `json:"nextResetTime"`
			} `json:"limits"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", nil, err
	}
	if code, msg, ok := zhipuEnvelope(b); ok && ZhipuKeyRefused(code) {
		// the key itself refused, which no plan can be read past
		return "", nil, zhipuKeyRefusal{msg}
	} else if ok && code != 1113 && zhipuCodeStatus(code) == http.StatusTooManyRequests {
		// /api/monitor answers its rate limits 200 in the envelope too
		// (1302 "并发数过高", 1303 "频率过高", …), in Chinese words a
		// passing failure isn't recognised by: said as the 429 it is, so
		// the card keeps what was last read (keepLast) instead of losing
		// it to a read that told nothing about the plan
		return "", nil, fmt.Errorf("429 rate limited (%d): %s", code, msg)
	}
	if r.Success != nil && !*r.Success || r.Data == nil {
		if r.Msg != "" {
			return "", nil, fmt.Errorf("%s", r.Msg)
		}
		return "", nil, fmt.Errorf("no plan in the reply")
	}
	out := []QuotaWindow{}
	for _, l := range r.Data.Limits {
		w := QuotaWindow{}
		if l.Percentage != nil {
			w.Used = *l.Percentage
		}
		if l.NextResetTime > 0 {
			t := time.UnixMilli(l.NextResetTime)
			w.ResetsAt = &t
		}
		switch {
		case strings.EqualFold(l.Type, "TIME_LIMIT"):
			w.Name, w.Aside = "MCP · Month", true
		case l.Unit == 3:
			n := max(l.Number, 1)
			if l.Number <= 0 { // a team's five hours come with no number
				n = 5
			}
			w.Name, w.Span = fmt.Sprintf("%d hours", n), time.Duration(n)*time.Hour
		case l.Unit == 6:
			w.Name, w.Span = "7 days", 7*24*time.Hour
		default:
			w.Name = "Allowance"
		}
		out = append(out, w)
	}
	return r.Data.Level, out, nil
}

// zhipuBoosterPath is where bigmodel.cn's usage page reads a GLM Coding
// Plan's booster packs (加油包, its BoostPackCard: /biz/boosterPack/usage/
// remaining under the console's /api). Z.ai's console sells none and asks
// nothing like it, so only open.bigmodel.cn is asked.
const zhipuBoosterPath = "/api/biz/boosterPack/usage/remaining"

// zhipuBooster reads a GLM Coding Plan's booster packs, as the console's
// BoostPackCard does:
//
//	{"code":200,"msg":"操作成功","data":{"remainingPercent":85.5,
//	  "totalMagnitude":30000,"totalBalance":25650,"unusedPackCount":1,
//	  "nearestExpireTime":…},"success":true}
//
// the card's "积分 used / total" being totalMagnitude less totalBalance
// over totalMagnitude, and no remainingPercent meaning no packs ("0个
// 可使用"). Zhipu spends the packs once the plan's five hours or week is
// used up (docs.bigmodel.cn/cn/coding-plan/credits-pack: "套餐的 5 小时额度
// 或周额度耗尽后，将自动使用加油包额度继续提供服务"), counted in the plan's
// credits. ok is false when the key has no packs or they can't be read.
func zhipuBooster(ctx context.Context, root, key string) (QuotaWindow, bool) {
	var d struct {
		Percent any `json:"remainingPercent"`
		Total   any `json:"totalMagnitude"`
		Left    any `json:"totalBalance"`
	}
	if zcodeGet(ctx, root+zhipuBoosterPath, key, &d) != nil {
		return QuotaWindow{}, false
	}
	pct, ok := zcodeNum(d.Percent)
	if !ok {
		return QuotaWindow{}, false
	}
	left, ok := zcodeNum(d.Left)
	if !ok {
		total, has := zcodeNum(d.Total)
		if !has {
			return QuotaWindow{}, false
		}
		left = math.Round(total*pct) / 100
	}
	left = max(0, left)
	return QuotaWindow{Name: "Booster pack", Balance: &left, Unit: "credits", Aside: true, noShare: true}, true
}

// withZhipuBooster is ws, a GLM Coding Plan key's windows at
// open.bigmodel.cn, with its booster packs (zhipuBooster) as a row of
// their own, set aside: while they hold credits Zhipu goes on past a used
// up window on them, so each window that stops the key is on credits
// (QuotaWindow.Credits) and routing doesn't hold the key till it renews
// (larchsis on X: a pack bought after the plan ran out showed nowhere).
func withZhipuBooster(ctx context.Context, quotaURL, key string, ws []QuotaWindow) []QuotaWindow {
	if !strings.EqualFold(hostOf(quotaURL), "open.bigmodel.cn") {
		return ws
	}
	b, ok := zhipuBooster(ctx, zcodeRoot(quotaURL), key)
	if !ok {
		return ws
	}
	if *b.Balance > 0 {
		for i := range ws {
			if !ws[i].Aside {
				ws[i].Credits = true
			}
		}
	}
	return append(ws, b)
}

// readCommandCodePlan reads a Command Code key's /alpha/billing/credits
// (see cmdCredits) for its plan's 5-hour and weekly windows. The key's
// card is cmdKeyWindows, which adds the month's credits once it knows the
// plan.
func readCommandCodePlan(b []byte) (string, []QuotaWindow, error) {
	var c cmdCredits
	if err := json.Unmarshal(b, &c); err != nil {
		return "", nil, err
	}
	return cmdPlanName(c.Credits.PlanID), cmdWindows(c), nil
}

// readOpenCodeGo reads
//
//	{"usage":{"rolling":{"status":"ok","percent":37,"resetsAt":"2026-08-26T14:12:03.000Z"},
//	          "weekly":{…},"monthly":{"status":"rate-limited","percent":100,…}}}
//
// A window at 0% gives now plus its length as resetsAt, a time nothing
// happens at, so it is left out. The month runs 30 days, as every
// monthly window here does (cycleStart takes it back to the same day a
// month before its reset): with no span it read as a rate cap to
// Allowance.CapUsed, and a key at 90% of its month renewing in two days
// was kept for last instead of spent first (#8594).
//
// The reply tells no amounts. Go's docs do (opencode.ai/docs/go): "The
// 5-hour limit is 20% of your monthly allowance", "The weekly limit is
// 50%". Without it a month was taken to hold thirty five-hours, not five,
// so a key half through its five hours was taken to have a sixth of what
// it had, and Use before expiry kept it behind one whose month ends later
// (asterwyx on X).
func readOpenCodeGo(b []byte) (string, []QuotaWindow, error) {
	type window struct {
		Percent  *float64 `json:"percent"`
		ResetsAt string   `json:"resetsAt"`
	}
	var r struct {
		Usage map[string]window `json:"usage"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", nil, err
	}
	out := []QuotaWindow{}
	for _, x := range []struct {
		key, name string
		span      time.Duration
		part      float64
	}{{"rolling", "5 hours", 5 * time.Hour, .2}, {"weekly", "7 days", 7 * 24 * time.Hour, .5}, {"monthly", "Month", 30 * 24 * time.Hour, 1}} {
		w, ok := r.Usage[x.key]
		if !ok || w.Percent == nil {
			continue
		}
		q := QuotaWindow{Name: x.name, Used: *w.Percent, Span: x.span, part: x.part}
		if t, err := time.Parse(time.RFC3339, w.ResetsAt); err == nil && *w.Percent > 0 {
			q.ResetsAt = &t
		}
		out = append(out, q)
	}
	if len(out) == 0 {
		return "", nil, fmt.Errorf("OpenCode Go's reply has no rolling, weekly or monthly window: %s", shapeOf(b))
	}
	return "", out, nil
}

// OpenCodeGoAllowanceForTest is the allowance an OpenCode Go key's usage
// reply gives routing, for the gateway's tests.
func OpenCodeGoAllowanceForTest(reply []byte, now time.Time) Allowance {
	_, ws, err := readOpenCodeGo(reply)
	if err != nil {
		return nil
	}
	return allowanceOf(ws, now)
}

// readSyntheticPlan reads Synthetic's GET /v2/quotas
// (dev.synthetic.new/docs/synthetic/quotas and octofriend's utils/quota.ts):
//
//	{"planWeeklyLimit":{"nextRegenAt":"…","percentRemaining":82.5,"nextRegenPercent":12.5}}
//	{"rollingFiveHourLimit":{"remaining":40,"max":135,"nextTickAt":"…","tickPercent":0.1},
//	 "weeklyTokenLimit":{"nextRegenAt":"…","percentRemaining":75,…}}
//	{"subscription":{"limit":135,"requests":0,"renewsAt":"2025-09-21T14:36:14.288Z"},
//	 "search":{"hourly":{"limit":250,"requests":10,"renewsAt":"…"}}}
//
// Current plans report planWeeklyLimit alone (percentRemaining is in
// percentage points, 0–100) and any retired subscription counter beside it
// is ignored. Previous-generation plans report rollingFiveHourLimit and/or
// weeklyTokenLimit. Legacy or documented responses fall back to
// subscription. search.hourly, when present beside a plan window, is shown
// aside so it does not gate model routing. A usage-based-only key has no
// active limit and returns no windows (no card).
//
// The plan's own windows come back bit by bit ("nextRegenPercent",
// "tickPercent"): nextRegenAt and nextTickAt are the next bit, not a reset
// of the whole, so they are marked Rolls and no pace is told of them.
func readSyntheticPlan(b []byte) (string, []QuotaWindow, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return "", nil, err
	}
	if raw == nil {
		return "", nil, fmt.Errorf("no quota object in the reply")
	}
	if errRaw, ok := raw["error"]; ok && strings.TrimSpace(string(errRaw)) != "null" && strings.TrimSpace(string(errRaw)) != `""` {
		return "", nil, fmt.Errorf("%s", vendorSaid(b, "error"))
	}
	type counter struct {
		Limit    *float64 `json:"limit"`
		Requests *float64 `json:"requests"`
		RenewsAt string   `json:"renewsAt"`
	}
	var r struct {
		PlanWeeklyLimit *struct {
			PercentRemaining *float64 `json:"percentRemaining"`
			NextRegenAt      string   `json:"nextRegenAt"`
		} `json:"planWeeklyLimit"`
		RollingFiveHourLimit *struct {
			Remaining  *float64 `json:"remaining"`
			Max        *float64 `json:"max"`
			NextTickAt string   `json:"nextTickAt"`
			Limited    bool     `json:"limited"`
		} `json:"rollingFiveHourLimit"`
		WeeklyTokenLimit *struct {
			PercentRemaining *float64 `json:"percentRemaining"`
			NextRegenAt      string   `json:"nextRegenAt"`
		} `json:"weeklyTokenLimit"`
		Subscription *counter `json:"subscription"`
		Search       *struct {
			Hourly *counter `json:"hourly"`
		} `json:"search"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", nil, err
	}
	parseTime := func(s string) *time.Time {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s)); err == nil {
			return &t
		}
		return nil
	}
	clampPct := func(v float64) float64 { return max(0, min(100, v)) }

	var out []QuotaWindow
	switch {
	case r.PlanWeeklyLimit != nil && r.PlanWeeklyLimit.PercentRemaining != nil:
		used := clampPct(100 - *r.PlanWeeklyLimit.PercentRemaining)
		w := QuotaWindow{Name: "7 days", Span: 7 * 24 * time.Hour, Used: used, Rolls: true}
		if used > 0 {
			w.ResetsAt = parseTime(r.PlanWeeklyLimit.NextRegenAt)
		}
		out = append(out, w)
	case r.RollingFiveHourLimit != nil || r.WeeklyTokenLimit != nil:
		if l := r.RollingFiveHourLimit; l != nil && l.Max != nil && *l.Max > 0 && (l.Remaining != nil || l.Limited) {
			used := 100.0
			if !l.Limited {
				used = clampPct((*l.Max - *l.Remaining) / *l.Max * 100)
			}
			w := QuotaWindow{Name: "5 hours", Span: 5 * time.Hour, Used: used, Rolls: true}
			if used > 0 {
				w.ResetsAt = parseTime(l.NextTickAt)
			}
			out = append(out, w)
		}
		if l := r.WeeklyTokenLimit; l != nil && l.PercentRemaining != nil {
			used := clampPct(100 - *l.PercentRemaining)
			w := QuotaWindow{Name: "7 days", Span: 7 * 24 * time.Hour, Used: used, Rolls: true}
			if used > 0 {
				w.ResetsAt = parseTime(l.NextRegenAt)
			}
			out = append(out, w)
		}
	}
	if len(out) == 0 && r.Subscription != nil && r.Subscription.Limit != nil && *r.Subscription.Limit > 0 {
		req := 0.0
		if r.Subscription.Requests != nil {
			req = max(0, *r.Subscription.Requests)
		}
		lim := *r.Subscription.Limit
		out = append(out, QuotaWindow{
			Name:     "5 hours",
			Span:     5 * time.Hour,
			Used:     clampPct(req / lim * 100),
			Amount:   req,
			Limit:    lim,
			Unit:     "requests",
			ResetsAt: parseTime(r.Subscription.RenewsAt),
		})
	}
	if len(out) > 0 && r.Search != nil && r.Search.Hourly != nil && r.Search.Hourly.Limit != nil && *r.Search.Hourly.Limit > 0 {
		req := 0.0
		if r.Search.Hourly.Requests != nil {
			req = max(0, *r.Search.Hourly.Requests)
		}
		lim := *r.Search.Hourly.Limit
		w := QuotaWindow{
			Name:   "Search · 1 hour",
			Span:   time.Hour,
			Used:   clampPct(req / lim * 100),
			Amount: req,
			Limit:  lim,
			Unit:   "searches",
			Aside:  true,
		}
		if req > 0 {
			w.ResetsAt = parseTime(r.Search.Hourly.RenewsAt)
		}
		out = append(out, w)
	}
	return "", out, nil
}

// shapeOf names the fields of a JSON reply magpie couldn't read, two
// levels down, without their values: enough to see what the vendor sends
// now, with nothing of the account in it.
func shapeOf(b []byte) string {
	var top map[string]json.RawMessage
	if json.Unmarshal(b, &top) != nil {
		if len(b) == 0 {
			return "an empty reply"
		}
		return "a reply that isn't a JSON object"
	}
	var names []string
	for k, v := range top {
		var in map[string]json.RawMessage
		if json.Unmarshal(v, &in) == nil && len(in) > 0 {
			for k2 := range in {
				names = append(names, k+"."+k2)
			}
			continue
		}
		names = append(names, k)
	}
	if len(names) == 0 {
		return "an empty object"
	}
	slices.Sort(names)
	if len(names) > 12 {
		names = append(names[:12], "…")
	}
	return "fields " + strings.Join(names, ", ")
}

// readMiniMaxPlan reads MiniMax's /v1/token_plan/remains (#387):
//
//	{"model_remains":[{"model_name":"general",
//	   "start_time":…,"end_time":…,"current_interval_remaining_percent":100,
//	   "current_interval_status":1,"current_interval_total_count":0,
//	   "weekly_start_time":…,"weekly_end_time":…,"current_weekly_remaining_percent":100,
//	   "current_weekly_status":1,"current_weekly_total_count":0},
//	  {"model_name":"video",…}],
//	 "base_resp":{"status_code":0,"status_msg":"success"}}
//
// Each bucket is a quota with a rolling interval and a week, told as what
// remains. "general" is what the models draw on; another (video, image…)
// is metered apart and doesn't stop them. A bucket the plan doesn't have
// comes as both windows unlimited (status 3) with no totals, and is left
// out; status 2 is used up, whatever the percentage says. MiniMax answers
// 200 to a key it refuses, with the reason in base_resp.
//
// A bucket counted in items (video's 5 a day, 35 a week) also tells
// current_interval_usage_count and current_weekly_usage_count beside the
// totals, and the window carries them as a count, as MiniMax's own CLI
// (mmx quota show) shows "4 / 5" (#1366); see miniMaxCount.
func readMiniMaxPlan(b []byte) (string, []QuotaWindow, error) {
	type bucket struct {
		Model      string   `json:"model_name"`
		Start      int64    `json:"start_time"`
		End        int64    `json:"end_time"`
		Left       *float64 `json:"current_interval_remaining_percent"`
		Status     int      `json:"current_interval_status"`
		Total      *float64 `json:"current_interval_total_count"`
		Count      *float64 `json:"current_interval_usage_count"`
		WeekStart  int64    `json:"weekly_start_time"`
		WeekEnd    int64    `json:"weekly_end_time"`
		WeekLeft   *float64 `json:"current_weekly_remaining_percent"`
		WeekStatus int      `json:"current_weekly_status"`
		WeekTotal  *float64 `json:"current_weekly_total_count"`
		WeekCount  *float64 `json:"current_weekly_usage_count"`
	}
	var r struct {
		Remains []bucket `json:"model_remains"`
		Base    *struct {
			Code int    `json:"status_code"`
			Msg  string `json:"status_msg"`
		} `json:"base_resp"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", nil, err
	}
	if r.Base == nil {
		return "", nil, fmt.Errorf("no plan in the reply")
	}
	if r.Base.Code != 0 {
		if r.Base.Msg != "" {
			return "", nil, fmt.Errorf("%s", r.Base.Msg)
		}
		return "", nil, fmt.Errorf("MiniMax said %d", r.Base.Code)
	}
	at := func(n int64) time.Time {
		if n < 1e12 { // seconds
			return time.Unix(n, 0)
		}
		return time.UnixMilli(n)
	}
	zero := func(f *float64) bool { return f != nil && *f == 0 }
	out := []QuotaWindow{}
	for _, k := range r.Remains {
		name := strings.TrimSpace(k.Model)
		if name == "" || k.Status == 3 && k.WeekStatus == 3 && zero(k.Total) && zero(k.WeekTotal) {
			continue // not in the plan
		}
		general := strings.EqualFold(name, "general")
		for _, x := range []struct {
			left         *float64
			status       int
			start, end   int64
			week         bool
			count, total *float64
		}{{k.Left, k.Status, k.Start, k.End, false, k.Count, k.Total}, {k.WeekLeft, k.WeekStatus, k.WeekStart, k.WeekEnd, true, k.WeekCount, k.WeekTotal}} {
			if x.status == 3 || x.left == nil && x.status != 2 {
				continue // unlimited, or nothing told
			}
			w := QuotaWindow{Used: 100}
			if x.status != 2 {
				w.Used = max(0, min(100, 100-*x.left))
			}
			if x.start > 0 && x.end > x.start {
				w.Span = at(x.end).Sub(at(x.start))
			} else if x.week {
				w.Span = 7 * 24 * time.Hour
			}
			if x.end > 0 {
				t := at(x.end)
				w.ResetsAt = &t
			}
			switch span := w.Span; {
			case x.week:
				w.Name = "7 days"
			case span > 24*time.Hour && span%(24*time.Hour) == 0:
				w.Name = fmt.Sprintf("%d days", span/(24*time.Hour))
			case span >= time.Hour && span%time.Hour == 0:
				w.Name = fmt.Sprintf("%d hours", span/time.Hour)
			case span > 0:
				w.Name = fmt.Sprintf("%d minutes", span/time.Minute)
			default:
				w.Name = "Allowance"
			}
			if used, total, ok := miniMaxCount(x.count, x.total, x.left); ok {
				w.Amount, w.Limit = used, total
				if x.status == 2 {
					w.Amount = total
				}
				if strings.EqualFold(name, "video") {
					w.Unit = "videos"
				}
			}
			if !general {
				w.Name = strings.ToUpper(name[:1]) + name[1:] + " · " + w.Name
				w.Aside = true
			}
			out = append(out, w)
		}
	}
	return "", out, nil
}

// miniMaxCount is a MiniMax window's count, used of total, as mmx-cli's
// quota panel reads it (1.0.27, dist/mmx.mjs): the usage_count field has
// been seen to hold what remains rather than what is used, so it is
// taken as whichever of the two the remaining percentage agrees with,
// within a point, and as no count when neither does. A total of 0 (the
// general bucket, metered in tokens) or a count outside it is no count.
func miniMaxCount(count, total, left *float64) (used, of float64, ok bool) {
	if count == nil || total == nil || left == nil || *total <= 0 || *count < 0 || *count > *total {
		return 0, 0, false
	}
	c, t := *count, *total
	asUsed := math.Abs((t-c)/t*100 - *left) // c is what is used: t-c remains
	asLeft := math.Abs(c/t*100 - *left)     // c is what remains
	switch {
	case min(asUsed, asLeft) > 1:
		return 0, 0, false
	case asUsed < asLeft:
		return c, t, true
	default:
		return t - c, t, true
	}
}

// kimiCodeBase is Kimi Code's OpenAI endpoint, /coding/v1, for either of
// the provider's (its Anthropic one is /coding).
func kimiCodeBase(base string) string {
	u := strings.TrimSuffix(base, "/")
	if strings.HasSuffix(u, "/coding") {
		return u + "/v1"
	}
	return u
}

// KimiCodeSearch is where a Kimi Code plan's key searches the web, as
// kimi-cli's SearchWeb does (auth/platforms.py: the plan's search_url is
// its base_url, /coding/v1, with /search), "" for a provider that isn't a
// Kimi Code plan with a key.
func KimiCodeSearch(p Provider) string {
	if p.Account != nil || p.Key == "" {
		return ""
	}
	for _, base := range []string{p.Chat, p.Anthropic} {
		h := hostOf(base)
		if base != "" && ((h == "api.kimi.com" || h == "api.kimi.ai") && strings.Contains(base, "/coding") || strings.HasPrefix(p.Preset, "kimi-code")) {
			return strings.TrimSuffix(kimiCodeBase(base), "/") + "/search"
		}
	}
	return ""
}

// readKimiCode reads Kimi Code's /usages, as kimi-cli's /usage does:
//
//	{"usage":{"limit":"100","used":"12","resetTime":"2026-09-30T05:24:18.44Z"},
//	 "limits":[{"window":{"duration":300,"timeUnit":"TIME_UNIT_MINUTE"},
//	   "detail":{"limit":"100","remaining":"88","resetTime":"…"}}]}
//
// usage is the week's allowance, each of limits a shorter window; the
// numbers come as strings or numbers, used or what remains.
//
// A plan on Kimi's monthly allowance (lidazi2016 on Discord) is also, or
// only, told as shares in usages, as kimi-code reads them
// (packages/account/src/managed-usage.ts):
//
//	"usages":{"limit_5h":{"used_ratio":0.4372,"reset_time":"…"},
//	  "limit_7d":{…},"limit_month_total":{…},"limit_month_code":{…}}
//
// limit_month_total is the month's allowance. limit_month_code is code's
// share of it (kimi-code) or, on the membership of 2026-09, the coding
// allowance itself with no total beside it (GCMP's kimiUsage.ts), so it
// is the month only when limit_month_total isn't there. A window told
// both ways is taken from usages, as kimi-code does, but for a share
// stuck at 0: Kimi counts some accounts right and tells their shares as 0
// all the while, a spent window too (MoonshotAI/kimi-code#3908, #3951), so
// a 0 beside a count of the same window that isn't 0 is the count's. Some
// plans have no weekly limit any more (Jiabubu on Discord): usages that
// name no limit_7d have no week, whatever usage says, as kimi-code, which
// doesn't read usage at all, shows them. Each share is read
// under its camelCase name too, a reset as text or epoch seconds or
// milliseconds (EchoBird's fixture), and a limits[] window counted in
// weeks or months by its length. A booster wallet (加油包) is its
// balance, beside the windows (kimiBooster).
func readKimiCode(b []byte) (string, []QuotaWindow, error) {
	type row map[string]any
	var r struct {
		Usage   row            `json:"usage"`
		Usages  map[string]row `json:"usages"`
		Booster row            `json:"booster_wallet"`
		Camel   row            `json:"boosterWallet"`
		Limits  []struct {
			Window row `json:"window"`
			Detail row `json:"detail"`
		} `json:"limits"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", nil, err
	}
	num := func(v any) (float64, bool) {
		switch x := v.(type) {
		case float64:
			return x, isAmount(x)
		case string:
			return parseAmount(x)
		}
		return 0, false
	}
	// a reset as RFC 3339 text or as epoch seconds or milliseconds, under
	// either spelling of its name
	resetOf := func(d row) *time.Time {
		for _, k := range []string{"resetTime", "resetAt", "reset_at", "reset_time"} {
			if s, _ := d[k].(string); s != "" {
				if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
					return &t
				}
			}
			if n, ok := num(d[k]); ok && n > 0 {
				t := time.Unix(int64(n), 0)
				if n > 1e11 {
					t = time.UnixMilli(int64(n))
				}
				return &t
			}
		}
		return nil
	}
	window := func(d row, name string, span time.Duration) (QuotaWindow, bool) {
		limit, ok := num(d["limit"])
		if !ok || limit <= 0 {
			return QuotaWindow{}, false
		}
		used, ok := num(d["used"])
		if !ok {
			left, ok := num(d["remaining"])
			if !ok {
				return QuotaWindow{}, false
			}
			used = limit - left
		}
		w := QuotaWindow{Name: name, Span: span, Used: max(0, min(100, used/limit*100))}
		w.ResetsAt = resetOf(d)
		return w, true
	}
	out := []QuotaWindow{}
	for _, l := range r.Limits {
		d := l.Detail
		if d == nil {
			d = l.Window
		}
		n, _ := num(l.Window["duration"])
		unit, _ := l.Window["timeUnit"].(string)
		var span time.Duration
		switch {
		case strings.Contains(unit, "MINUTE"):
			span = time.Duration(n) * time.Minute
		case strings.Contains(unit, "HOUR"):
			span = time.Duration(n) * time.Hour
		case strings.Contains(unit, "DAY"):
			span = time.Duration(n) * 24 * time.Hour
		case strings.Contains(unit, "WEEK"):
			span = time.Duration(n) * 7 * 24 * time.Hour
		case strings.Contains(unit, "MONTH"):
			span = time.Duration(n) * 30 * 24 * time.Hour
		}
		name := "Allowance"
		switch {
		case span == 30*24*time.Hour:
			name = "Month"
		case span > 24*time.Hour && span%(24*time.Hour) == 0:
			name = fmt.Sprintf("%d days", span/(24*time.Hour))
		case span >= time.Hour && span%time.Hour == 0:
			name = fmt.Sprintf("%d hours", span/time.Hour)
		case span > 0:
			name = fmt.Sprintf("%d minutes", span/time.Minute)
		}
		if w, ok := window(d, name, span); ok {
			out = append(out, w)
		}
	}
	share := func(key string) row {
		if d := r.Usages[key]; d != nil {
			return d
		}
		return r.Usages[camel(key)]
	}
	shares := []QuotaWindow{}
	for _, k := range []struct {
		key, name string
		span      time.Duration
	}{{"limit_5h", "5 hours", 5 * time.Hour}, {"limit_7d", "7 days", 7 * 24 * time.Hour},
		{"limit_month_total", "Month", 30 * 24 * time.Hour}, {"limit_month_code", "Month", 30 * 24 * time.Hour}} {
		d := share(k.key)
		ratio, ok := num(d["used_ratio"])
		if !ok {
			ratio, ok = num(d["usedRatio"])
		}
		if d == nil || !ok || math.IsNaN(ratio) || math.IsInf(ratio, 0) ||
			slices.ContainsFunc(shares, func(s QuotaWindow) bool { return s.Span == k.span }) {
			continue
		}
		shares = append(shares, QuotaWindow{Name: k.name, Span: k.span, Used: max(0, min(100, ratio*100)), ResetsAt: resetOf(d)})
	}
	if w, ok := window(r.Usage, "7 days", 7*24*time.Hour); ok && (len(shares) == 0 || share("limit_7d") != nil) {
		out = append(out, w)
	}
	for i, s := range shares {
		if s.Used > 0 {
			continue
		}
		// the count's reset is the same moment to a second or two; another
		// is a window that has begun anew, where 0 is right
		if j := slices.IndexFunc(out, func(w QuotaWindow) bool {
			return w.Span == s.Span &&
				(s.ResetsAt == nil || w.ResetsAt == nil || s.ResetsAt.Sub(*w.ResetsAt).Abs() <= time.Minute)
		}); j >= 0 {
			shares[i].Used, shares[i].ResetsAt = out[j].Used, out[j].ResetsAt
		}
	}
	if len(shares) > 0 {
		out = slices.DeleteFunc(out, func(w QuotaWindow) bool {
			return slices.ContainsFunc(shares, func(s QuotaWindow) bool { return s.Span == w.Span })
		})
		out = append(out, shares...)
		// shortest first, as the counted windows come; one of no known
		// length last
		span := func(w QuotaWindow) time.Duration {
			if w.Span == 0 {
				return math.MaxInt64
			}
			return w.Span
		}
		slices.SortStableFunc(out, func(a, b QuotaWindow) int {
			switch sa, sb := span(a), span(b); {
			case sa < sb:
				return -1
			case sa > sb:
				return 1
			}
			return 0
		})
	}
	if len(out) == 0 {
		return "", nil, fmt.Errorf("no usage in the reply")
	}
	wallet := r.Booster
	if len(wallet) == 0 {
		wallet = r.Camel
	}
	if left, unit, ok := kimiBooster(wallet, num); ok {
		if left > 0 {
			// Kimi goes on past the plan's windows on the booster (#5721):
			// one used up doesn't stop the key while it holds money
			for i := range out {
				out[i].Credits = true
			}
		}
		out = append(out, QuotaWindow{Name: "Extra usage", Balance: &left, Unit: unit, Aside: true, noShare: true})
	}
	return "", out, nil
}

// kimiBooster reads Kimi Code's booster wallet (加油包, "Extra usage"),
// as kimi-code's parseBoosterWallet does (packages/account/src/
// managed-usage.ts): a balance of type BOOSTER whose amount and
// amountLeft are cents times 10^6, amountLeft missing meaning none is
// left; the currency is the monthly limit's or used figure's, else USD.
// left is in the currency's units (yuan); ok is false when there is no
// booster.
func kimiBooster(wallet map[string]any, num func(any) (float64, bool)) (left float64, unit string, ok bool) {
	bal, _ := wallet["balance"].(map[string]any)
	if bal == nil || bal["type"] != "BOOSTER" {
		return 0, "", false
	}
	if amount, ok := num(bal["amount"]); !ok || amount <= 0 {
		return 0, "", false
	}
	if l, ok := num(bal["amountLeft"]); ok && l > 0 {
		left = math.Round(l/1e6) / 100
	}
	unit = "USD"
	for _, k := range []string{"monthlyChargeLimit", "monthlyUsed"} {
		if m, _ := wallet[k].(map[string]any); m != nil {
			if c, _ := m["currency"].(string); c != "" {
				unit = c
				break
			}
		}
	}
	return left, unit, true
}

// planWindows asks the vendor for the plan key is on and its windows.
func planWindows(ctx context.Context, src planQuotaSource, key string) (plan string, ws []QuotaWindow, err error) {
	b, err := planBody(ctx, src, key)
	if err != nil {
		return "", nil, err
	}
	plan, ws, err = src.read(b)
	if r, ok := err.(zhipuKeyRefusal); ok {
		err = zhipuRefused(src.url, r)
	}
	return plan, ws, err
}

// planBody is the vendor's reply to a key asking for its plan's windows,
// or what it said when it refused.
func planBody(ctx context.Context, src planQuotaSource, key string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.url, nil)
	if err != nil {
		return nil, err
	}
	if src.bearer {
		req.Header.Set("Authorization", "Bearer "+key)
	} else {
		req.Header.Set("Authorization", key)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "en-US,en")
	// Go's usage is asked at its gateway, which routes nothing that names
	// no session
	OpenCodeSession(req.Header, src.url)
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	openCode := strings.Contains(src.url, "opencode.ai")
	switch {
	case res.StatusCode == http.StatusForbidden && openCode:
		// OpenCode keeps Go on the member who subscribed, in the workspace
		// they subscribed in, and asks for it by the key's own member and
		// workspace (zen/go/v1/usage.ts in sst/opencode): a key another
		// member made, or one from another workspace, has none
		return nil, fmt.Errorf("this key has no OpenCode Go subscription: Go belongs to the member who subscribed, in that workspace, so use a key that member made there (opencode.ai, the workspace's API Keys)")
	case res.StatusCode == http.StatusUnauthorized && openCode:
		return nil, fmt.Errorf("OpenCode didn't take this key (%s): it was deleted, or is mistyped", vendorSaid(b, res.Status))
	case res.StatusCode == http.StatusUnauthorized && zhipuHost(hostOf(src.url)):
		return nil, zhipuRefused(src.url, zhipuKeyRefusal{vendorSaid(b, res.Status)})
	case res.StatusCode >= 300:
		return nil, fmt.Errorf("%s", vendorSaid(b, res.Status))
	}
	return b, nil
}

// zhipuKeyRefusal is Zhipu or Z.ai refusing a key itself (codes
// 1000–1005: not taken, expired), in their words.
type zhipuKeyRefusal struct{ said string }

func (e zhipuKeyRefusal) Error() string { return e.said }

// zhipuRefused says a refused key's card in words that name the key and
// what to do (@xanahopper on X: a GLM Coding Plan key Zhipu refused showed
// only "Allowance unavailable"), keeping the vendor's own words.
func zhipuRefused(quotaURL string, r zhipuKeyRefusal) error {
	vendor, keys := "Zhipu", "https://open.bigmodel.cn/usercenter/proj-mgmt/apikeys"
	if hostOf(quotaURL) == "api.z.ai" {
		vendor, keys = "Z.ai", "https://z.ai/manage-apikey/apikey-list"
	}
	said := strings.TrimSpace(r.said)
	if said == "" {
		said = "key refused"
	}
	return refusedKeyErr{fmt.Sprintf("%s didn't take this key (%s): it has expired, was deleted, or is mistyped; paste a current one from %s in the provider's settings", vendor, said, keys)}
}

// refusedKeyErr is a card's error for a key Zhipu or Z.ai refused.
type refusedKeyErr struct{ msg string }

func (e refusedKeyErr) Error() string { return e.msg }

func zhipuKeyRefusedErr(err error) bool {
	_, ok := err.(refusedKeyErr)
	return ok
}

// vendorSaid is the status, and the reason in a vendor's error body
// ({"error":{"message":…}} or {"message":…}) when it gives one, so a card
// that can't be read says why, not only a number.
func vendorSaid(b []byte, status string) string {
	var e struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(b, &e) != nil {
		if said, ok := Unsaid(b); ok {
			return status + ": " + said
		}
		return status
	}
	msg := e.Message
	var inner struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(e.Error, &inner) == nil && inner.Message != "" {
		msg = inner.Message
	} else if s := ""; json.Unmarshal(e.Error, &s) == nil && s != "" {
		msg = s
	}
	if msg = strings.TrimSpace(msg); msg == "" {
		return status
	}
	if len(msg) > 200 {
		msg = msg[:200] + "…"
	}
	return status + ": " + msg
}

// planKeyWindows asks the vendor for the plan key is on and its windows:
// a Zhipu or Z.ai key with no plan of its own is a team's, whose windows
// are asked with type=2 (zcode_team.go), and team says so.
func planKeyWindows(ctx context.Context, p Provider, src planQuotaSource, key string) (plan string, ws []QuotaWindow, team bool, err error) {
	if hostOf(src.url) == "api.commandcode.ai" {
		plan, ws, err = cmdKeyWindows(ctx, src, key)
		return plan, ws, false, err
	}
	if src.url == mistralBudgetURL {
		plan, ws, err = mistralKeyWindows(ctx, src, key)
		return plan, ws, false, err
	}
	if src.url == fireworksAPI {
		plan, ws, err = nexusKeyWindows(ctx, key)
		return plan, ws, false, err
	}
	plan, ws, err = planWindows(ctx, src, key)
	// a key refused is refused as a team's too
	if zhipu := strings.HasSuffix(src.url, "/api/monitor/usage/quota/limit"); zhipu && (err != nil || len(ws) == 0) && !zhipuKeyRefusedErr(err) {
		tplan, tws, terr := zhipuKeyTeamWindows(ctx, src.url, key, p.ZhipuTeam)
		if terr == nil && len(tws) > 0 {
			return tplan, tws, true, nil
		}
		if u, ok := terr.(zhipuTeamUnknown); ok {
			// no plan of its own, and whether it is on a team's couldn't
			// be told: unknown, not "no plan" (#10141)
			err = u.after(err)
		}
	} else if zhipu && err == nil {
		// a person's plan's booster packs; a team's plan has none
		// (credits-pack: "团队套餐暂不支持购买加油包")
		ws = withZhipuBooster(ctx, src.url, key, ws)
	}
	return plan, ws, false, err
}

var planQuotaCache struct {
	sync.Mutex
	at   time.Time
	data []SubscriptionQuota
}

// ForgetPlanQuotas has the next PlanQuotas ask again, after what a plan's
// windows are read with changed (a Volcengine or Tencent Cloud access key).
func ForgetPlanQuotas() { forgetPlanQuotas() }

// PlanQuotas is the windows of every plan magpie has a key for, each key
// on a card of its own when a provider has several. What was asked less
// than a minute ago is not asked again.
func PlanQuotas(ctx context.Context) []SubscriptionQuota {
	c := &planQuotaCache
	_, again := refreshing(ctx) // one card read again (RefreshUsage)
	c.Lock()
	// with allowances read only when asked, the cards stand as they were
	// last read till the user asks (#1518)
	if !again && c.data != nil && (time.Since(c.at) < time.Minute || servedKept(ctx)) {
		defer c.Unlock()
		return c.data
	}
	c.Unlock()
	ctx, seq := quotaReading(ctx)
	type job struct {
		p    Provider
		src  planQuotaSource
		key  string
		user string
	}
	var jobs []job
	for _, p := range All() {
		if p.Hidden || p.Off || p.Account != nil || p.Key == "" {
			continue
		}
		keys := []KeyAccount{p.first()}
		for _, k := range p.Keys {
			if !k.Off && k.Key != "" && k.Key != p.Key {
				keys = append(keys, k)
			}
		}
		for _, k := range keys {
			// each key told at its own plan's source: a GLM Coding Plan
			// key beside a pay-as-you-go one (KeyAccount.Plan)
			q := p.atKeyPlan(k.Plan)
			q.Key = k.Key
			src, ok := planQuotaSourceOf(q)
			if !ok {
				continue
			}
			user := ""
			if len(keys) > 1 {
				user = KeyShown(k.Name, k.Key)
			}
			if wantsCard(ctx, p.ID, user) {
				jobs = append(jobs, job{q, src, k.Key, user})
			}
		}
	}
	got := make([]*SubscriptionQuota, len(jobs))
	var wg sync.WaitGroup
	var slots keySlots
	for i, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer slots.take(ctx, j.p.ID)()
			q := SubscriptionQuota{Provider: j.p.ID, Name: j.p.Name, Icon: j.p.Icon, User: j.user, Windows: []QuotaWindow{}}
			plan, ws, team, err := planKeyWindows(j.p.Via(ctx), j.p, j.src, j.key)
			// a vendor failing a while (Command Code answers billing/credits
			// 503 at times) shows what was last read, as a subscription's
			// card does, rather than no card or "Usage unavailable"
			tag := keyTag("plan", j.key)
			switch {
			case err == nil && len(ws) == 0:
				return // a key with no plan
			case err != nil && !j.src.sure:
				// no plan, unless one was read before: a key whose windows
				// were read is a plan's, and a read of it that fails is
				// unknown, not "no plan" — its card stays, with what was
				// last read when the failure passes, else with why
				// (larchsis on X: the second of two GLM Coding Plan keys
				// lost its card on each refresh)
				q.Error = err.Error()
				known := hadReading(q.Provider, tag)
				if q = keepReading(ctx, q, tag); q.AsOf != nil || known {
					got[i] = &q
				}
				return
			case err != nil:
				q.Error = err.Error()
			default:
				q.Plan, q.Windows = plan, ws
				// what routing goes by, read just now (KeyAllowance)
				k := j.p
				k.Key = j.key
				noteKeyAllowance(k, ws, time.Now())
				if strings.HasSuffix(j.src.url, "/api/monitor/usage/quota/limit") && !team { // Zhipu, Z.ai
					// the plan's term and its resets (#1191), asked together
					// asked through the key's proxy, as its windows were
					root, via := zcodeRoot(j.src.url), j.p.Via(ctx)
					resets := make(chan *ResetCredits, 1)
					go func() { resets <- zhipuPersonalResets(via, root, j.key) }()
					q.Until, q.Renew = zhipuTerm(via, root, j.key)
					q.Resets = <-resets
				}
			}
			// read just now: the card says when (jiabubu: Kimi Code's
			// said nothing while every other card did)
			q = keepReading(ctx, readNow(q), tag)
			got[i] = &q
		}()
	}
	stepfun := make(chan []SubscriptionQuota, 1)
	go func() { stepfun <- stepPlanQuotas(ctx) }()
	volc := make(chan []SubscriptionQuota, 1)
	go func() { volc <- volcPlanQuotas(ctx) }()
	tencent := make(chan []SubscriptionQuota, 1)
	go func() { tencent <- tencentPlanQuotas(ctx) }()
	ali := make(chan []SubscriptionQuota, 1)
	go func() { ali <- aliPlanQuotas(ctx) }()
	qianwen := make(chan []SubscriptionQuota, 1)
	go func() { qianwen <- qianwenPlanQuotas(ctx) }()
	qianfan := make(chan []SubscriptionQuota, 1)
	go func() { qianfan <- qianfanPlanQuotas(ctx) }()
	wg.Wait()
	out := []SubscriptionQuota{}
	for i, q := range got {
		if q != nil {
			// Set this after keepReading, which can restore a card from disk.
			q.glmPlan = strings.HasSuffix(jobs[i].src.url, "/api/monitor/usage/quota/limit")
			if jobs[i].user != "" {
				q.Key = keyID(jobs[i].key) // the key the card names (SubscriptionQuota.Key)
			}
			out = append(out, *q)
		}
	}
	// StepFun's, Volcengine's, Tencent's, Alibaba's, the Qwen AI
	// platform's and Baidu Qianfan's, read just now too
	for _, qs := range [][]SubscriptionQuota{<-stepfun, <-volc, <-tencent, <-ali, <-qianwen, <-qianfan} {
		for _, q := range qs {
			out = append(out, readNow(q))
		}
	}
	if ctx.Err() == nil && !leftUnread(ctx) { // that one read nothing
		noteQuotaHistory(out, time.Now())
		c.Lock()
		c.data = cacheCards(c.data, out, seq, again)
		if !again {
			c.at, out = time.Now(), c.data
		}
		c.Unlock()
	}
	return out
}

// ZhipuTeam is the team a Zhipu or Z.ai key's GLM Coding Plan belongs to:
// its organization and project IDs, as the BigModel console shows them.
type ZhipuTeam struct {
	Org     string `json:"org,omitempty"`
	Project string `json:"project,omitempty"`
}

// normal is t as it is kept: trimmed, nil when neither is given.
func (t *ZhipuTeam) normal() *ZhipuTeam {
	if t == nil {
		return nil
	}
	n := ZhipuTeam{strings.TrimSpace(t.Org), strings.TrimSpace(t.Project)}
	if n.Org == "" && n.Project == "" {
		return nil
	}
	return &n
}

// TakesZhipuTeam says p is a key of Zhipu's or Z.ai's, whose editor then
// offers the team's organization and project (#236).
func TakesZhipuTeam(p Provider) bool {
	if p.Account != nil {
		return false
	}
	src, ok := planQuotaSourceOf(p)
	return ok && strings.HasSuffix(src.url, "/api/monitor/usage/quota/limit")
}

// zhipuKeyTeamWindows is a GLM key's windows on a team's GLM Coding Plan:
// the quota asked with type=2 where ZCode asks it (bigmodel.cn, api.z.ai),
// with the team's organization and project in the headers: those the user
// gave the provider, else those of a ZCode account's team key magpie holds,
// else the team projects the key's own account lists (zhipuFoundTeam,
// #10141). Last, a key is asked without them, which is a guess: ZCode
// always sends them. err is a zhipuTeamUnknown when whether the key is on
// a team's plan couldn't be told.
func zhipuKeyTeamWindows(ctx context.Context, quotaURL, key string, team *ZhipuTeam) (plan string, ws []QuotaWindow, err error) {
	roots := zhipuTeamRoots(quotaURL)
	org, project := zhipuTeamOf(key)
	if team != nil && team.Org != "" && team.Project != "" {
		org, project = team.Org, team.Project
	}
	if org != "" && project != "" {
		return zhipuTeamAsk(ctx, roots, quotaURL, key, &ZhipuTeam{org, project})
	}
	// one of the two typed in narrows what is looked up to it
	plan, ws, err = zhipuFoundTeamWindows(ctx, roots, quotaURL, key, team)
	if len(ws) > 0 {
		return plan, ws, nil
	}
	if gplan, gws, gerr := zhipuTeamAsk(ctx, roots, quotaURL, key, nil); gerr == nil && len(gws) > 0 {
		return gplan, gws, nil
	}
	return "", nil, err
}

// zhipuTeamAsk asks a team's quota at each of roots in turn: the key's own
// host first (open.bigmodel.cn, as CC Switch asks it), then where ZCode
// asks it. team nil asks with no team headers.
func zhipuTeamAsk(ctx context.Context, roots []string, quotaURL, key string, team *ZhipuTeam) (plan string, ws []QuotaWindow, err error) {
	for _, root := range roots {
		if plan, ws, err = zhipuKeyTeamAt(ctx, root, quotaURL, key, team); err == nil && len(ws) > 0 {
			return
		}
	}
	return
}

// zhipuTeamRoots are the hosts a team's quota is asked at, each once.
func zhipuTeamRoots(quotaURL string) []string {
	own := strings.TrimSuffix(quotaURL, "/api/monitor/usage/quota/limit")
	if biz := zcodeBizRoot(quotaURL); biz != own {
		return []string{own, biz}
	}
	return []string{own}
}

// zhipuKeyTeamAt asks a team's quota at root, with the team's headers when
// team names both. An error that tells nothing of the plan (the network,
// a 429 or 5xx, a reply that isn't JSON) is a zhipuPassing.
func zhipuKeyTeamAt(ctx context.Context, root, quotaURL, key string, team *ZhipuTeam) (string, []QuotaWindow, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/api/monitor/usage/quota/limit?type=2", nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Authorization", key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "en-US,en")
	if team != nil && team.Org != "" && team.Project != "" {
		for k, v := range zcodeTeamHeaders(quotaURL, team.Org, team.Project) {
			req.Header.Set(k, v)
		}
	}
	res, err := Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return "", nil, zhipuPassing{err}
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500 {
		return "", nil, zhipuPassing{fmt.Errorf("%s", res.Status)}
	}
	if res.StatusCode >= 300 {
		return "", nil, fmt.Errorf("%s", res.Status)
	}
	if !json.Valid(b) {
		return "", nil, zhipuPassing{fmt.Errorf("%s: the reply isn't JSON", res.Status)}
	}
	_, ws, err := readZhipuPlan(b)
	if code, _, ok := zhipuEnvelope(b); err != nil && ok && code != 1113 && zhipuCodeStatus(code) == http.StatusTooManyRequests {
		err = zhipuPassing{err}
	}
	return "GLM Coding Team", ws, err
}

// camel spells a snake_case name in camelCase: limit_month_total is
// limitMonthTotal.
func camel(s string) string {
	parts := strings.Split(s, "_")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}
