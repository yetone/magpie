package gateway

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// The two plans asterwyx on X named, by the windows each really reports:
// OpenCode Go's 5 hours, week and month in percents only, and the
// SenseNova Token Plan plugin's 5 hours and 7 days in credits, one pair a
// pool. Hours are until each window's reset, 0 for one that hasn't
// started; left is in percent.

type fiveHourWindow struct{ left, in float64 }

// goKey is OpenCode Go's reply (GET /zen/go/v1/usage) for one key, read as
// magpie reads it. A window not given is left out of the reply.
func goKey(t *testing.T, now time.Time, five, week, month fiveHourWindow) provider.Allowance {
	t.Helper()
	var ws []string
	for _, w := range []struct {
		key string
		fiveHourWindow
	}{{"rolling", five}, {"weekly", week}, {"monthly", month}} {
		if w.fiveHourWindow == (fiveHourWindow{}) {
			continue
		}
		at := now.Add(time.Duration(w.in * float64(time.Hour))).UTC().Format("2006-01-02T15:04:05.000Z")
		ws = append(ws, fmt.Sprintf(`%q:{"status":"ok","percent":%v,"resetsAt":%q}`, w.key, 100-w.left, at))
	}
	a := provider.OpenCodeGoAllowanceForTest([]byte(`{"usage":{`+strings.Join(ws, ",")+`}}`), now)
	if len(a) != len(ws) {
		t.Fatalf("%d windows read from %v", len(a), ws)
	}
	return a
}

// senseNovaPlan is what the plugin's usage tells of one account (its
// lib/quota.mjs over testdata/pool-usage.json): the general pool's two
// windows, Flash-Lite counted apart, and Flash-Lite's own pool, untouched.
func senseNovaPlan(t *testing.T, now time.Time, five, week fiveHourWindow) provider.Allowance {
	t.Helper()
	const flash = `["sensenova-6.8-flash-lite"]`
	general := `"models":["deepseek-flash","glm-5.3","kimi-k3","sensenova-6.8-flash","sensenova-6.8-flash-lite"],"notModels":` + flash
	var ws []string
	win := func(name string, w fiveHourWindow, limit float64, span int, scope string) {
		if w == (fiveHourWindow{}) {
			return
		}
		at := ""
		if w.in > 0 {
			at = `"resetsAt":"` + now.Add(time.Duration(w.in*float64(time.Hour))).UTC().Format("2006-01-02T15:04:05.000Z") + `",`
		}
		ws = append(ws, fmt.Sprintf(`{"name":%q,"used":%v,%s"amount":%v,"limit":%v,"unit":"credits","span":%d,%s}`,
			name, 100-w.left, at, limit*(100-w.left)/100, limit, span, scope))
	}
	win("通用积分池 · 5 hours", five, 120000, 5*3600, general)
	win("通用积分池 · 7 days", week, 1200000, 7*24*3600, general)
	win("Flash-Lite积分池 · 5 hours", fiveHourWindow{97, .25}, 120000, 5*3600, `"models":`+flash)
	win("Flash-Lite积分池 · 7 days", fiveHourWindow{99, .5}, 1200000, 7*24*3600, `"models":`+flash)
	a := provider.PluginAllowanceForTest([]byte(`{"plan":"Free Plan","windows":[`+strings.Join(ws, ",")+`]}`), now)
	if len(a) != len(ws) {
		t.Fatalf("%d windows read from %v", len(a), ws)
	}
	return a
}

// fiveHourOrder is what routing puts first of a and b, listed either way
// round, and each one's row for the Routing page. Go's two are keys of one
// provider, counted free by the user when free is set; SenseNova's are two
// accounts on its free plan, or on a paid one.
func fiveHourOrder(t *testing.T, name, routing string, free, plugin bool, a, b provider.Allowance) (string, map[string]Weighed) {
	t.Helper()
	old := allowances
	defer func() { allowances = old }()
	share := map[string]provider.Allowance{"a": a, "b": b}
	allowances = func(string) map[string]provider.Allowance { return share }
	keyWindows(t, share)
	first, rows := "", map[string]Weighed{}
	for _, order := range [][]string{{"a", "b"}, {"b", "a"}} {
		id := "opencode-go"
		if plugin {
			id = "sensenova-token-plan"
		}
		// a group of its own: Before expiry, one by one stays on its pick
		p := provider.Provider{ID: provider.GroupPrefix + name + order[0] + routing, Routing: routing}
		var cs []candidate
		for _, u := range order {
			c := provider.Provider{ID: id, Key: u, CountFree: free}
			if plugin {
				plan := "Pro Plan"
				if free {
					plan = "Free Plan"
				}
				c = provider.Provider{ID: id, Account: &provider.Account{Agent: "plugin:" + id, User: u, Plan: plan}}
			}
			cs = append(cs, candidate{p: c, model: "deepseek-flash", rest: p.ID + id + "#" + u})
		}
		got, wg := weigh(p, cs, "deepseek-flash", provider.Chat)
		who := func(c candidate) string {
			if c.p.Account != nil {
				return c.p.Account.User
			}
			return c.p.Key
		}
		if first != "" && first != who(got[0]) {
			t.Errorf("%s: %s first listed one way, %s the other", name, first, who(got[0]))
		}
		first = who(got[0])
		for _, c := range got {
			rows[who(c)] = weighed(c, p, wg, false, provider.Chat)
		}
	}
	return first, rows
}

// Free quota by expiry: an account whose five hours start again in half an
// hour loses nothing then, so the one whose week ends sooner is asked
// first, and the page says that week's end. A plan of five hours alone
// goes by them, as before. (Not counted free, Go's keys are paid ones,
// which Quota first's order already sent by the longer windows.)
func TestFreeQuotaByExpiryOnGoAndSenseNova(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		name         string
		free, plugin bool
		a, b         provider.Allowance
		lostA, lostB float64 // what the page says, in hours; 0: not free, no time
	}{
		{"Go counted free", true, false,
			goKey(t, now, fiveHourWindow{60, .5}, fiveHourWindow{70, 100}, fiveHourWindow{40, 360}),
			goKey(t, now, fiveHourWindow{90, 4}, fiveHourWindow{80, 30}, fiveHourWindow{40, 200}), 100, 30},
		{"Go counted free, the month ending before the week", true, false,
			goKey(t, now, fiveHourWindow{60, .5}, fiveHourWindow{70, 100}, fiveHourWindow{40, 360}),
			goKey(t, now, fiveHourWindow{90, 4}, fiveHourWindow{80, 120}, fiveHourWindow{40, 20}), 100, 20},
		{"Go, paid", false, false,
			goKey(t, now, fiveHourWindow{60, .5}, fiveHourWindow{70, 100}, fiveHourWindow{40, 360}),
			goKey(t, now, fiveHourWindow{90, 4}, fiveHourWindow{80, 30}, fiveHourWindow{40, 200}), 0, 0},
		{"SenseNova's free plan", true, true,
			senseNovaPlan(t, now, fiveHourWindow{60, .5}, fiveHourWindow{70, 100}),
			senseNovaPlan(t, now, fiveHourWindow{90, 4}, fiveHourWindow{80, 30}), 100, 30},
		{"five hours alone, Go", true, false,
			goKey(t, now, fiveHourWindow{60, 4}, fiveHourWindow{}, fiveHourWindow{}),
			goKey(t, now, fiveHourWindow{60, 2}, fiveHourWindow{}, fiveHourWindow{}), 4, 2},
		{"five hours alone, SenseNova", true, true,
			senseNovaPlan(t, now, fiveHourWindow{60, 4}, fiveHourWindow{}),
			senseNovaPlan(t, now, fiveHourWindow{60, 2}, fiveHourWindow{}), 4, 2},
	} {
		first, rows := fiveHourOrder(t, c.name, provider.FreeExpiring, c.free, c.plugin, c.a, c.b)
		if first != "b" {
			t.Errorf("%s: %s first, want b", c.name, first)
		}
		for u, want := range map[string]float64{"a": c.lostA, "b": c.lostB} {
			w := rows[u]
			if w.Free != c.free {
				t.Errorf("%s: %s told free %v", c.name, u, w.Free)
			}
			if want == 0 {
				if w.Expires != nil {
					t.Errorf("%s: the page says %s loses quota at %v, want no time", c.name, u, w.Expires)
				}
				continue
			}
			if w.Expires == nil || w.Expires.Sub(now.Add(time.Duration(want*float64(time.Hour)))).Abs() > time.Minute {
				t.Errorf("%s: the page says %s loses quota at %v, want in %vh", c.name, u, w.Expires, want)
			}
		}
	}
}

// Use before expiry: a is to spend 60% in 48 hours (1.25 an hour), b 40%
// in 40 (1). Half of a's five hours, two hours from their reset, is a
// tenth of Go's month (its docs: five hours are 20% of it), five an hour,
// so a goes first. Taken for a thirtieth of the month they came to 0.83 an
// hour, and a waited behind b. An account nearly out of its five hours
// still waits, and a plan of five hours alone goes by them, as before.
func TestUseBeforeExpiryOnGoAndSenseNova(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		name   string
		plugin bool
		a, b   provider.Allowance
		first  string
		dueA   float64 // when a's quota is due, in hours
		short  bool    // by its five hours
	}{
		{"Go", false,
			goKey(t, now, fiveHourWindow{50, 2}, fiveHourWindow{90, 60}, fiveHourWindow{60, 48}),
			goKey(t, now, fiveHourWindow{90, 1}, fiveHourWindow{90, 60}, fiveHourWindow{40, 40}), "a", 48, false},
		{"Go, by its week", false,
			goKey(t, now, fiveHourWindow{30, 2}, fiveHourWindow{60, 48}, fiveHourWindow{90, 60}),
			goKey(t, now, fiveHourWindow{90, 1}, fiveHourWindow{40, 40}, fiveHourWindow{90, 60}), "a", 48, false},
		{"Go, nearly out of its five hours", false,
			goKey(t, now, fiveHourWindow{8, 2}, fiveHourWindow{90, 60}, fiveHourWindow{60, 48}),
			goKey(t, now, fiveHourWindow{90, 1}, fiveHourWindow{90, 60}, fiveHourWindow{40, 40}), "b", 2, true},
		{"SenseNova", true,
			senseNovaPlan(t, now, fiveHourWindow{50, 2}, fiveHourWindow{60, 48}),
			senseNovaPlan(t, now, fiveHourWindow{90, 1}, fiveHourWindow{40, 40}), "a", 48, false},
		{"SenseNova, nearly out of its five hours", true,
			senseNovaPlan(t, now, fiveHourWindow{14, 2}, fiveHourWindow{60, 48}),
			senseNovaPlan(t, now, fiveHourWindow{90, 1}, fiveHourWindow{40, 40}), "b", 2, true},
		{"five hours alone, Go", false,
			goKey(t, now, fiveHourWindow{60, 2}, fiveHourWindow{}, fiveHourWindow{}),
			goKey(t, now, fiveHourWindow{60, 4}, fiveHourWindow{}, fiveHourWindow{}), "a", 2, false},
		{"five hours alone, SenseNova", true,
			senseNovaPlan(t, now, fiveHourWindow{60, 2}, fiveHourWindow{}),
			senseNovaPlan(t, now, fiveHourWindow{60, 4}, fiveHourWindow{}), "a", 2, false},
	} {
		for _, r := range []string{provider.Pace, provider.PaceDrain} {
			first, rows := fiveHourOrder(t, c.name, r, false, c.plugin, c.a, c.b)
			if first != c.first {
				t.Errorf("%s, %s: %s first, want %s", c.name, r, first, c.first)
			}
			a := rows["a"]
			if a.Due == nil || a.Due.Sub(now.Add(time.Duration(c.dueA*float64(time.Hour)))).Abs() > time.Minute || (a.DueBy == "short") != c.short {
				t.Errorf("%s, %s: a due %v by %q, want in %vh, short %v", c.name, r, a.Due, a.DueBy, c.dueA, c.short)
			}
		}
	}
}
