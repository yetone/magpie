package gateway

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// bitssly, plugins#2298: three 小浣熊 (SenseTime) accounts under Quota
// first (Smart). A has 1,617 of 25,500 credits left (93.7% used), nearly
// all of it its daily pool, whose grants end within the week; C, a Free
// account, 1,035 of 12,100 (91.4%), all of it daily; B 12,037 of 36,500
// (67%), a purchase that keeps for a year. The plugin reports each as a
// Credits window with no reset and no span, carrying when the soonest
// credits still held expire. Taken for a rate cap at 90%, A and C were kept
// for last and every request went to B while their daily credits lapsed.
// Credits that expire are a budget: A and C keep their place, by when
// their credits expire, ahead of B; WeekLow tells the trace so. All but
// used up (98%) still goes last.
func TestDailyCreditsSpentBeforeThoseThatKeep(t *testing.T) {
	old := allowances
	defer func() { allowances = old }()
	now := time.Now()
	share := map[string]provider.Allowance{}
	allowances = func(string) map[string]provider.Allowance { return share }
	const model = "sensenova-v6.5-pro"
	agent := "plugin:raccoon"
	acct := func(user string) candidate {
		return candidate{p: provider.Provider{ID: "raccoon", Account: &provider.Account{Agent: agent, User: user}}, model: model, rest: "raccoon#" + user}
	}
	credits := func(left, of float64, runsOut time.Duration, runsOutLeft float64) provider.Allowance {
		used := of - left
		return provider.Allowance{{Name: "Credits", Used: 100 * used / of, Amount: used, Of: of, Unit: "credits",
			RunsOut: now.Add(runsOut), RunsOutLeft: runsOutLeft}}
	}
	share["a"] = credits(1617, 25500, 92*time.Hour, 26)
	share["b"] = credits(12037, 36500, 345*24*time.Hour, 12037)
	share["c"] = credits(1035, 12100, 95*time.Hour, 135)
	p := provider.Provider{ID: "raccoon", Account: &provider.Account{Agent: agent, User: "b"}}
	order := func() (string, []Weighed) {
		got, wg := weigh(p, []candidate{acct("b"), acct("a"), acct("c")}, model, provider.Chat)
		var s []string
		var ws []Weighed
		for _, c := range got {
			s = append(s, c.p.Account.User)
			ws = append(ws, weighed(c, p, wg, false, provider.Chat))
		}
		return strings.Join(s, ""), ws
	}
	got, ws := order()
	if got != "acb" {
		t.Fatalf("Quota first went %s, want acb: daily credits ending this week before a purchase that keeps", got)
	}
	if !ws[0].WeekLow || !ws[1].WeekLow || ws[2].WeekLow {
		t.Fatalf("weekLow %v %v %v, want A and C", ws[0].WeekLow, ws[1].WeekLow, ws[2].WeekLow)
	}
	// all but used up: last, whatever its credits' expiry
	share["a"] = credits(400, 25500, 92*time.Hour, 26)
	if got, _ = order(); got != "cba" {
		t.Fatalf("A at 98%%: %s, want cba", got)
	}
}
