package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// wowbbs on Discord (shamen_xiaohong too): a group of check-in accounts —
// WorkBuddy CN twice, MiniMax, Trae CN, Qoder CN — each given free quota
// that is lost on its own day, beside a paid one. Routed "expiring", the
// group spends the free quota lost soonest first, goes on to the next free
// one once one is used up, and reaches the paid one only when no free one
// has quota left. The Routing page is told which are free and when each
// one's quota is lost.
func TestGroupSpendsFreeQuotaSoonestToExpireFirst(t *testing.T) {
	old := allowances
	defer func() { allowances = old }()
	now := time.Now()
	share := map[string]provider.Allowance{}
	allowances = func(string) map[string]provider.Allowance { return share }
	window := func(used float64, resets time.Duration) provider.Allowance {
		return provider.Allowance{{Name: "Credits", Used: used, Resets: now.Add(resets), Span: 30 * 24 * time.Hour}}
	}
	share["pro"] = window(10, 2*time.Hour) // renews soonest: Smart's first
	share["wb1"] = window(30, 20*24*time.Hour)
	share["wb2"] = window(30, 3*24*time.Hour)
	share["mm"] = provider.Allowance{{Name: "Credits", Used: 20, RunsOut: now.Add(26 * time.Hour)}}
	share["qoder"] = window(50, 9*24*time.Hour)
	acct := func(agent, user, plan string) candidate {
		return candidate{p: provider.Provider{ID: agent, Account: &provider.Account{Agent: agent, User: user, Plan: plan}}, model: "m", rest: agent + "#" + user}
	}
	g := provider.Provider{ID: provider.GroupPrefix + "checkins", Routing: "expiring"}
	order := func() (string, []candidate, weighing) {
		cs := []candidate{acct("paid", "pro", "Pro"), acct("workbuddy", "wb1", "Free plan"), acct("workbuddy", "wb2", "Free plan"),
			acct("minimax-code", "mm", "Free"), acct("qoder-cn", "qoder", "Free")}
		got, wg := weigh(g, cs, "m", provider.Chat)
		var s []string
		for _, c := range got {
			s = append(s, c.p.Account.User)
		}
		return strings.Join(s, ","), got, wg
	}
	got, cs, wg := order()
	if want := "mm,wb2,qoder,wb1,pro"; got != want {
		t.Fatalf("free by expiry: %s, want %s", got, want)
	}
	b, _ := json.Marshal(weighed(cs[0], g, wg, false, provider.Chat))
	var row map[string]any
	_ = json.Unmarshal(b, &row)
	if row["free"] != true || row["expires"] == nil {
		t.Errorf("the Routing page's row for MiniMax: %s", b)
	}
	b, _ = json.Marshal(weighed(cs[4], g, wg, false, provider.Chat))
	row = nil
	_ = json.Unmarshal(b, &row)
	if row["free"] == true || row["expires"] != nil {
		t.Errorf("the paid one's row: %s", b)
	}

	// the soonest used up, the next goes first; every free one used up,
	// the paid one
	share["mm"] = provider.Allowance{{Name: "Credits", Used: 100, RunsOut: now.Add(26 * time.Hour)}}
	if got, _, _ := order(); !strings.HasPrefix(got, "wb2,qoder,wb1,pro,") {
		t.Errorf("MiniMax used up: %s", got)
	}
	for _, u := range []string{"wb1", "wb2", "qoder"} {
		share[u] = window(100, 24*time.Hour)
	}
	if got, _, _ := order(); !strings.HasPrefix(got, "pro,") {
		t.Errorf("every free one used up: %s, want the paid one first", got)
	}
}

// joeshen2021 (plugins#1498): a group of WorkBuddy accounts, routed
// Free quota by expiry, each account's plan credits renewing 12-01
// 00:00. One has its plan's 500 spent and 966.82 of 4,829 extra credits
// used (1,466.82 of 5,329 in all), its extra credits outlasting the
// reset, the soonest expiring 12-01 23:30. It loses nothing at 00:00, so
// the others, whose plan's credits are lost then, go first. The plugin's
// two counts of what outlasts the reset were a few millionths of a
// credit apart, which kept 00:00 as its renewal and it first, in the
// order given.
func TestGroupPassesAnAccountThatLosesNothingAtTheReset(t *testing.T) {
	old := allowances
	defer func() { allowances = old }()
	now := time.Now()
	reset, runsOut := now.Add(3*time.Hour+25*time.Minute), now.Add(27*time.Hour)
	month := 31*24*time.Hour - time.Second
	credits := func(used, of float64) provider.Limit {
		return provider.Limit{Name: "Total credits", Used: 100 * used / of, Amount: used, Of: of, Unit: "credits", Resets: reset, Span: month}
	}
	spent := credits(1466.82, 5329)
	spent.RunsOut, spent.RunsOutLeft, spent.Outlasts = runsOut, 120.5, 3862.1799965 // the summary says 3,862.18 left
	share := map[string]provider.Allowance{"a": {spent}, "b": {credits(120, 500)}, "c": {credits(300, 500)}}
	allowances = func(string) map[string]provider.Allowance { return share }
	order := func(routing, plan string) string {
		acct := func(user string) candidate {
			return candidate{p: provider.Provider{ID: "workbuddy", Account: &provider.Account{Agent: "workbuddy", User: user, Plan: plan}}, model: "glm-5.1", rest: "workbuddy#" + user}
		}
		g := provider.Provider{ID: provider.GroupPrefix + "wb", Routing: routing}
		got, _ := weigh(g, []candidate{acct("a"), acct("b"), acct("c")}, "glm-5.1", provider.Chat)
		var s []string
		for _, c := range got {
			s = append(s, c.p.Account.User)
		}
		return strings.Join(s, ",")
	}
	if got := order(provider.FreeExpiring, "Free plan"); got != "b,c,a" {
		t.Errorf("free quota by expiry: %s, want b,c,a: a loses nothing at the reset", got)
	}
	if got := order("", "Pro"); got != "b,c,a" {
		t.Errorf("smart: %s, want b,c,a", got)
	}
	// its plan's credits not all spent, it loses them at 00:00 too, and
	// stays first in the order given
	share["a"][0].Outlasts = 3862.18 - 50
	if got := order(provider.FreeExpiring, "Free plan"); got != "a,b,c" {
		t.Errorf("a losing 50 at the reset: %s, want a,b,c", got)
	}
}

// Jiabubu on Discord: a group routed Free quota by expiry, with Trae CN,
// Qoder CN and MiniMax accounts on paid plans whose daily check-in or
// monthly free credits are lost on their own day, beside a WorkBuddy free
// account. The free credits weren't counted: only a plan named free was,
// so those accounts went with the paid one. A plugin marks a window whose
// credits were given for nothing (free), set aside or not, and an account
// with any of it left is spent with the free ones; once it is used up the
// account is paid again.
func TestGroupCountsFreeCreditsOnAPaidPlan(t *testing.T) {
	old := allowances
	defer func() { allowances = old }()
	now := time.Now()
	at := func(d time.Duration) string { return now.Add(d).UTC().Format(time.RFC3339) }
	usage := func(windows string) provider.Allowance {
		a := provider.PluginAllowanceForTest([]byte(`{"windows":[`+windows+`]}`), now)
		if a == nil {
			t.Fatalf("no allowance from %s", windows)
		}
		return a
	}
	share := map[string]provider.Allowance{
		// paid, its plan renewing soonest: Smart's first
		"pro": usage(`{"name":"Credits","used":10,"resetsAt":"` + at(2*time.Hour) + `"}`),
		// Trae CN Pro: its packs charged 0 (the monthly grant, check-in
		// rewards) counted in its one window
		"trae": usage(`{"name":"Credits","used":40,"amount":400,"limit":1000,"unit":"credits","free":true,"runsOutAt":"` + at(30*time.Hour) + `","runsOut":60}`),
		// MiniMax M Plan: the plan spent first, its check-in credits aside
		"mm": usage(`{"name":"5 hours","used":10,"resetsAt":"` + at(4*time.Hour) + `"},{"name":"Credits","used":20,"aside":true,"free":true,"runsOutAt":"` + at(72*time.Hour) + `","runsOut":30}`),
		// Qoder CN Pro: its daily credits in the add-on pool, aside beside
		// the total
		"qoder": usage(`{"name":"Total credits","used":30,"resetsAt":"` + at(20*24*time.Hour) + `"},{"name":"Credits","used":30,"aside":true},{"name":"Add-on credits","used":30,"aside":true,"free":true}`),
		"wb":    usage(`{"name":"Credits","used":30,"resetsAt":"` + at(10*24*time.Hour) + `"}`),
	}
	allowances = func(string) map[string]provider.Allowance { return share }
	acct := func(agent, user, plan string) candidate {
		return candidate{p: provider.Provider{ID: agent, Account: &provider.Account{Agent: agent, User: user, Plan: plan}}, model: "m", rest: agent + "#" + user}
	}
	g := provider.Provider{ID: provider.GroupPrefix + "checkins", Routing: provider.FreeExpiring}
	order := func() ([]string, []candidate, weighing) {
		cs := []candidate{acct("paid", "pro", "Pro"), acct("trae-cn", "trae", "Pro"), acct("minimax-code", "mm", "M Plan Plus"),
			acct("qoder-cn", "qoder", "personal_professional"), acct("workbuddy", "wb", "Free plan")}
		got, wg := weigh(g, cs, "m", provider.Chat)
		var s []string
		for _, c := range got {
			s = append(s, c.p.Account.User)
		}
		return s, got, wg
	}
	got, cs, wg := order()
	// MiniMax's plan renews in 4 hours, Trae's credits are lost in 30,
	// WorkBuddy's renew in 10 days, Qoder's in 20; the paid one last
	if s := strings.Join(got, ","); s != "mm,trae,wb,qoder,pro" {
		t.Fatalf("free credits by expiry: %s, want mm,trae,wb,qoder,pro", s)
	}
	for i, c := range cs[:4] {
		b, _ := json.Marshal(weighed(c, g, wg, false, provider.Chat))
		var row map[string]any
		_ = json.Unmarshal(b, &row)
		if row["free"] != true {
			t.Errorf("row %d (%s) not told free: %s", i, got[i], b)
		}
	}

	// their free credits used up, they are paid accounts again: the
	// free one first
	share["trae"] = usage(`{"name":"Credits","used":100,"free":true}`)
	share["mm"] = usage(`{"name":"5 hours","used":10,"resetsAt":"` + at(4*time.Hour) + `"},{"name":"Credits","used":100,"aside":true,"free":true}`)
	share["qoder"] = usage(`{"name":"Total credits","used":30,"resetsAt":"` + at(20*24*time.Hour) + `"},{"name":"Credits","used":30,"aside":true},{"name":"Add-on credits","used":100,"aside":true,"free":true}`)
	if got, _, _ := order(); got[0] != "wb" {
		t.Errorf("free credits used up: %v, want the free plan alone first", got)
	}
}

// asterwyx on X: a token plan's five hours only limit how fast its month
// is spent, so their reset loses nothing. Free quota by expiry and Free,
// then cheapest go by when the month (or the week) ends, the Routing page
// says that same time, and a five-hour window with nothing longer beside
// it is still lost at its own reset. Each pair is asked listed either way
// round.
func TestFreeQuotaIsNotLostAtAFiveHourCapsReset(t *testing.T) {
	old := allowances
	defer func() { allowances = old }()
	share := map[string]provider.Allowance{}
	allowances = func(string) map[string]provider.Allowance { return share }
	const model = "gpt-5.6-sol"
	now := time.Now()
	five, week, month := 5*time.Hour, 7*24*time.Hour, 30*24*time.Hour
	win := func(span time.Duration, left, in float64) provider.Limit {
		l := provider.Limit{Used: 100 - left, Span: span}
		if in > 0 {
			l.Resets = now.Add(time.Duration(in * float64(time.Hour)))
		}
		return l
	}
	spark := win(week, 90, 1)
	spark.Model = "spark"
	cases := []struct {
		name         string
		a, b         provider.Allowance
		first        string  // the one asked first
		lostA, lostB float64 // hours until each loses something, 0: not said
	}{
		{"five hours nearly over, the month far: the one whose month ends sooner",
			provider.Allowance{win(five, 90, .5), win(month, 40, 360)},
			provider.Allowance{win(five, 100, 0), win(month, 40, 120)}, "b", 360, 120},
		{"the month's last ten hours",
			provider.Allowance{win(five, 100, 0), win(month, 30, 480)},
			provider.Allowance{win(five, 100, 0), win(month, 30, 10)}, "b", 480, 10},
		{"five hours and month beside a week",
			provider.Allowance{win(five, 50, 2), win(month, 90, 480)},
			provider.Allowance{win(week, 50, 48)}, "b", 480, 48},
		{"five hours alone are lost at their reset",
			provider.Allowance{win(week, 50, 48)},
			provider.Allowance{win(five, 50, 3)}, "b", 48, 3},
		{"five hours and week",
			provider.Allowance{win(five, 50, 1), win(week, 50, 100)},
			provider.Allowance{win(five, 50, 4), win(week, 50, 30)}, "b", 100, 30},
		{"the month tells no reset: nothing is known to be lost",
			provider.Allowance{win(five, 50, 1), win(month, 50, 0)},
			provider.Allowance{win(five, 50, 4), win(month, 50, 700)}, "b", 0, 700},
		{"the other's week counts another model only",
			provider.Allowance{win(five, 50, 4), win(week, 50, 30)},
			provider.Allowance{win(five, 50, 3), spark}, "b", 30, 3},
	}
	for ci, c := range cases {
		share = map[string]provider.Allowance{"a": c.a, "b": c.b}
		for _, r := range []string{provider.FreeExpiring, provider.FreeCheapest} {
			for _, users := range [][]string{{"a", "b"}, {"b", "a"}} {
				id := fmt.Sprintf("cap%d%s%s", ci, users[0], r)
				var cs []candidate
				for _, u := range users {
					cs = append(cs, candidate{p: provider.Provider{ID: id, Account: &provider.Account{Agent: "codex", User: u, Plan: "Free"}}, model: model, rest: id + "#" + u})
				}
				p := provider.Provider{ID: provider.GroupPrefix + id, Routing: r}
				got, wg := weigh(p, cs, model, provider.Chat)
				if got[0].p.Account.User != c.first {
					t.Errorf("%s, %s, listed %v: %s went first, want %s", c.name, r, users, got[0].p.Account.User, c.first)
				}
				// the page's times, and the order they were sorted by
				said := map[string]time.Time{}
				for _, x := range got {
					w := weighed(x, p, wg, false, provider.Chat)
					want := map[string]float64{"a": c.lostA, "b": c.lostB}[x.p.Account.User]
					switch {
					case want == 0 && w.Expires != nil:
						t.Errorf("%s, %s: the page says %s loses quota in %v, want no time", c.name, r, x.p.Account.User, w.Expires.Sub(now))
					case want > 0 && (w.Expires == nil || w.Expires.Sub(now.Add(time.Duration(want*float64(time.Hour)))).Abs() > time.Minute):
						t.Errorf("%s, %s: the page says %s loses quota at %v, want in %vh", c.name, r, x.p.Account.User, w.Expires, want)
					}
					if w.Expires != nil {
						said[x.p.Account.User] = *w.Expires
					}
				}
				if f, s := said[got[0].p.Account.User], said[got[1].p.Account.User]; f.IsZero() || !s.IsZero() && s.Before(f) {
					t.Errorf("%s, %s: the page's times %v don't tell the order", c.name, r, said)
				}
			}
		}
	}
}
