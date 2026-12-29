package gateway

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// issenn on Discord: a group routed Free quota by expiry, with one
// WorkBuddy AI account twice: by the model that is free there, whose
// tokens are given again every 24 hours, and by the same model under its
// paid id, which spends the plan's credits. The credits window leaves the
// free model out (notModels) and the free tokens' window is the plugin's
// own estimate, shown and set aside, so the free model told no time at all
// and went after the credits, which are lost days later. Its estimate
// says when the free tokens are lost: in the order only, never as used up.
func TestFreeModelIsOrderedByItsOwnWindow(t *testing.T) {
	old := allowances
	defer func() { allowances = old }()
	now := time.Now()
	at := func(d time.Duration) string { return now.Add(d).UTC().Format(time.RFC3339) }
	const free, paid = "deepseek-v4.1-flash", "deepseek-v4.1-flash-sg"
	credits := `{"name":"Credits","used":30,"resetsAt":"` + at(10*24*time.Hour) + `","notModels":["` + free + `"]}`
	est := func(used, end string) string {
		return `{"name":"deepseek-v4.1-flash tokens (est.)","used":` + used + end + `,"span":86400,"aside":true,"models":["` + free + `","` + paid + `"]}`
	}
	cases := []struct {
		name, windows, first string
		in                   time.Duration // when the free model's tokens are lost, 0: not told
	}{
		{"the free tokens end in 6 hours", credits + "," + est("40", `,"resetsAt":"`+at(6*time.Hour)+`"`), free, 6 * time.Hour},
		{"over the estimate, not refused", credits + "," + est("100", `,"resetsAt":"`+at(6*time.Hour)+`"`), free, 6 * time.Hour},
		{"not begun: a day from its first request", credits + "," + est("0", ""), free, 24 * time.Hour},
		{"the credits are lost sooner", strings.Replace(credits, at(10*24*time.Hour), at(2*time.Hour), 1) + "," + est("40", `,"resetsAt":"`+at(6*time.Hour)+`"`), paid, 6 * time.Hour},
		{"no window told: the credits are known to be lost", credits, paid, 0},
	}
	for _, c := range cases {
		a := provider.PluginAllowanceForTest([]byte(`{"windows":[`+c.windows+`]}`), now)
		if a == nil {
			t.Fatalf("%s: no allowance", c.name)
		}
		allowances = func(string) map[string]provider.Allowance { return map[string]provider.Allowance{"u": a} }
		for _, r := range []string{provider.FreeExpiring, provider.FreeCheapest} {
			for _, models := range [][]string{{free, paid}, {paid, free}} {
				var cs []candidate
				for _, m := range models {
					p := provider.Provider{ID: "workbuddy-ai", Account: &provider.Account{Agent: "workbuddy-ai", User: "u", Plan: "Free plan"}}
					p.CountFree = m == free // the vendor's list has it at x0.00
					cs = append(cs, candidate{p: p, model: m, rest: "workbuddy-ai#u#" + m})
				}
				g := provider.Provider{ID: provider.GroupPrefix + "issenn", Routing: r}
				got, wg := weigh(g, cs, free, provider.Chat)
				if got[0].model != c.first {
					t.Errorf("%s, %s, listed %v: %s went first, want %s", c.name, r, models, got[0].model, c.first)
				}
				for _, x := range got {
					w := weighed(x, g, wg, false, provider.Chat)
					if x.model != free {
						continue
					}
					switch {
					case c.in == 0 && w.Expires != nil:
						t.Errorf("%s, %s: the page says the free model loses quota in %v, want no time", c.name, r, w.Expires.Sub(now))
					case c.in > 0 && (w.Expires == nil || w.Expires.Sub(now.Add(c.in)).Abs() > time.Minute):
						t.Errorf("%s, %s: the page says the free model loses quota at %v, want in %v", c.name, r, w.Expires, c.in)
					}
				}
			}
		}
	}
}
