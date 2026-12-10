package gateway

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// #9706 (bitssly, plugins#2298): the same three 小浣熊 accounts as
// TestDailyCreditsSpentBeforeThoseThatKeep, under Use before expiry and
// Before expiry, one by one. B's purchase, a third left, keeps for 345
// days; A's and C's daily credits end this week. Taken to run a week, B
// had the highest pace and went first under both; it goes by its lapse
// now, behind A and C.
func TestDailyCreditsPaceBeforeThoseThatKeep(t *testing.T) {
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
	for _, routing := range []string{provider.Pace, provider.PaceDrain} {
		p := provider.Provider{ID: "raccoon", Routing: routing, Account: &provider.Account{Agent: agent, User: "b"}}
		got, _ := weigh(p, []candidate{acct("b"), acct("a"), acct("c")}, model, provider.Chat)
		var s []string
		for _, c := range got {
			s = append(s, c.p.Account.User)
		}
		if order := strings.Join(s, ""); order != "cab" {
			t.Errorf("%s went %s, want cab: daily credits ending this week before a purchase that keeps", routing, order)
		}
	}
}
