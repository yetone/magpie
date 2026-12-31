package provider

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// agyPoolsReply is the reading agy-tui 0.1.102's usage hook makes of
// chet030714's account (on X): Gemini's week at 8.6% left and its five
// hours at 40%, Claude & GPT untouched, each pool's windows set aside
// beside its models' own.
func agyPoolsReply(w http.ResponseWriter) {
	week := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)
	five := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	body := `{"windows":[` +
		`{"name":"Claude Opus 5.5","model":"claude-opus-5-5","family":"Claude","pool":"Claude & GPT","models":["claude-opus-5-5","claude-opus-5-5-high","claude-opus-5-5-low"],"used":0,"span":604800,"resetsAt":"WEEK"},` +
		`{"name":"Claude Sonnet 5.5","model":"claude-sonnet-5-5","family":"Claude","pool":"Claude & GPT","models":["claude-sonnet-5-5","claude-sonnet-5-5-high"],"used":0,"span":604800,"resetsAt":"WEEK"},` +
		`{"name":"Gemini 3.8 Flash","model":"gemini-3.8-flash","family":"Gemini","pool":"Gemini","models":["gemini-3.8-flash","gemini-3.8-flash-high","gemini-3.8-flash-low"],"used":91.4,"span":604800,"resetsAt":"WEEK"},` +
		`{"name":"Gemini 4 Hydrogen","model":"gemini-4-hydrogen","family":"Gemini","pool":"Gemini","models":["gemini-4-hydrogen","gemini-4-hydrogen-high","gemini-4-hydrogen-low"],"used":91.4,"span":604800,"resetsAt":"WEEK"},` +
		`{"name":"Gemini 4 Neon","model":"gemini-4-neon","family":"Gemini","pool":"Gemini","models":["gemini-4-neon","gemini-4-neon-high"],"used":91.4,"span":604800,"resetsAt":"WEEK"},` +
		`{"name":"GPT-OSS 120B","model":"gpt-oss-120b","family":"GPT-OSS","pool":"Claude & GPT","models":["gpt-oss-120b","gpt-oss-120b-medium"],"used":0,"span":604800,"resetsAt":"WEEK"},` +
		`{"name":"7 days","pool":"Gemini","aside":true,"models":["gemini-3.8-flash","gemini-3.8-flash-high","gemini-3.8-flash-low","gemini-4-hydrogen","gemini-4-hydrogen-high","gemini-4-hydrogen-low","gemini-4-neon","gemini-4-neon-high"],"used":91.4,"span":604800,"resetsAt":"WEEK"},` +
		`{"name":"5 hours","pool":"Gemini","aside":true,"models":["gemini-3.8-flash","gemini-3.8-flash-high","gemini-3.8-flash-low","gemini-4-hydrogen","gemini-4-hydrogen-high","gemini-4-hydrogen-low","gemini-4-neon","gemini-4-neon-high"],"used":60,"span":18000,"resetsAt":"FIVE"},` +
		`{"name":"7 days","pool":"Claude & GPT","aside":true,"models":["claude-opus-5-5","claude-opus-5-5-high","claude-opus-5-5-low","claude-sonnet-5-5","claude-sonnet-5-5-high","gpt-oss-120b","gpt-oss-120b-medium"],"used":0,"span":604800,"resetsAt":"WEEK"},` +
		`{"name":"5 hours","pool":"Claude & GPT","aside":true,"models":["claude-opus-5-5","claude-opus-5-5-high","claude-opus-5-5-low","claude-sonnet-5-5","claude-sonnet-5-5-high","gpt-oss-120b","gpt-oss-120b-medium"],"used":0,"span":18000,"resetsAt":"FIVE"}]}`
	fmt.Fprint(w, strings.NewReplacer(`"WEEK"`, fmt.Sprintf("%q", week), `"FIVE"`, fmt.Sprintf("%q", five)).Replace(body))
}

// allowancesNow is agent's allowances once a reading of them begun now
// is back: one asked for after an account's reading was kept starts the
// read and answers what was known before it.
func allowancesNow(t *testing.T, agent string) map[string]Allowance {
	t.Helper()
	Allowances(agent)
	endReadsOut(t, "reading "+agent+"'s allowances")
	return Allowances(agent)
}

// forgetAllowances drops what routing knew of agent's accounts, now and
// when the test ends.
func forgetAllowances(t *testing.T, agent string) {
	t.Helper()
	forget := func() {
		ReadsOutEnded(time.Minute)
		usedCache.Lock()
		delete(usedCache.m, agent)
		delete(usedCache.at, agent)
		delete(usedCache.stale, agent)
		usedCache.Unlock()
	}
	forget()
	t.Cleanup(forget)
}

// agyGeminiWeekAt90 is chet030714's cap: Caps by window, Gemini's week
// at 90%.
var agyGeminiWeekAt90 = WindowCaps{Windows: map[string]int{"gemini · 7 days": 90}}

// checkAgyGeminiWeekHeld fails unless al holds every Gemini model at
// its week's 91.4% past the 90% cap, and no Claude or GPT-OSS model.
func checkAgyGeminiWeekHeld(t *testing.T, who string, al Allowance) {
	t.Helper()
	now := time.Now()
	for _, m := range []string{"gemini-3.8-flash", "gemini-3.8-flash-high", "gemini-4-hydrogen-high", "gemini-4-neon"} {
		if h := al.CapHeld(m, agyGeminiWeekAt90, now); h == nil || h.Used != 91.4 || h.Cap != 90 || !strings.EqualFold(h.Window, "Gemini · 7 days") {
			t.Errorf("%s: %s with Gemini's week 91.4%% used past its 90%% cap: held %+v", who, m, h)
		}
	}
	for _, m := range []string{"claude-opus-5-5-high", "claude-sonnet-5-5", "gpt-oss-120b-medium"} {
		if h := al.CapHeld(m, agyGeminiWeekAt90, now); h != nil {
			t.Errorf("%s: Gemini's week cap held %s, in Claude & GPT: %+v", who, m, h)
		}
	}
}

// chet030714 on X set Antigravity's Gemini week to stop at 90% (Caps by
// window) and saw the account's card at 8.6% left, still taking Gemini
// requests. magpie reads agy-tui's usage only when the user asks, and
// routing took none of what was read: the card said the cap was reached
// while the gateway knew no reading and held nothing. Routing now takes
// each account's kept reading, asking no one: once a refresh has read the
// Gemini week past the cap, every Gemini model is held on that account
// and Claude & GPT are not; an account with nothing read is unknown, as
// before.
func TestAgyTUIKeptReadingHoldsItsWindowCap(t *testing.T) {
	ctx, a, b, reads := agyTUIAskedWorld(t)
	agyFakeReply.Store(agyPoolsReply)
	t.Cleanup(func() { agyFakeReply.Store((func(http.ResponseWriter))(nil)) })
	agent := "plugin:" + agyTUIID
	forgetAllowances(t, agent)

	if al := Allowances(agent); len(al) != 0 {
		t.Fatalf("allowances with nothing read: %+v", al)
	}
	RefreshUsage(ctx, PluginID(agyTUIID), a)
	if got := reads(); len(got) != 1 {
		t.Fatalf("a refresh of %s's card read %q", a, got)
	}
	al := allowancesNow(t, agent)
	if _, ok := al[a]; !ok {
		t.Fatalf("routing doesn't know %s's reading: %+v", a, al)
	}
	checkAgyGeminiWeekHeld(t, a, al[a])
	if _, ok := al[b]; ok {
		t.Fatalf("%s, never read, is known to routing: %+v", b, al[b])
	}
	if got := reads(); len(got) != 1 {
		t.Fatalf("routing's allowances read agy-tui's usage: %q", got)
	}

	// the reading kept from before magpie started again (quotas.json)
	loginUsageCache.Lock()
	loginUsageCache.m, loginUsageCache.pending = nil, nil
	loginUsageCache.Unlock()
	lastQuotas.Lock()
	lastQuotas.m, lastQuotas.loaded = nil, false
	lastQuotas.Unlock()
	allowancesAgain(agent)
	checkAgyGeminiWeekHeld(t, a+" after a restart", allowancesNow(t, agent)[a])
	checkAgyGeminiWeekHeld(t, a+" (lastAllowances)", lastAllowances(agent)[a])
	if got := reads(); len(got) != 1 {
		t.Fatalf("routing read agy-tui's usage after a restart: %q", got)
	}
}

// The same for agy-cli: its refresh of the account agy is on is kept,
// and routing holds that account's Gemini models at their week's cap.
func TestAgyCLIKeptReadingHoldsItsWindowCap(t *testing.T) {
	ctx, on, other, reads := agyAskedWorld(t)
	agyFakeReply.Store(agyPoolsReply)
	t.Cleanup(func() { agyFakeReply.Store((func(http.ResponseWriter))(nil)) })
	agent := "plugin:" + agyCLIID
	forgetAllowances(t, agent)

	RefreshUsage(ctx, PluginID(agyCLIID), "")
	if got := reads(); len(got) != 1 {
		t.Fatalf("a refresh of agy-cli's card read %q", got)
	}
	al := allowancesNow(t, agent)
	if _, ok := al[on]; !ok {
		t.Fatalf("routing doesn't know %s's reading: %+v", on, al)
	}
	checkAgyGeminiWeekHeld(t, on, al[on])
	if _, ok := al[other]; ok {
		t.Fatalf("%s, never read, is known to routing: %+v", other, al[other])
	}
	if got := reads(); len(got) != 1 {
		t.Fatalf("routing's allowances read agy-cli's usage: %q", got)
	}
}

// chet030714's own case: agy-cli with agy's `agy usage`, no refresh at
// all. magpie's own read of the account agy is on (agy_auto_read.go,
// every ten minutes) is kept, and routing holds the account by it.
func TestAgyCLIAutoReadingHoldsItsWindowCap(t *testing.T) {
	ctx, on, other, reads, _ := agyAutoWorld(t)
	agyFakeReply.Store(agyPoolsReply)
	t.Cleanup(func() { agyFakeReply.Store((func(http.ResponseWriter))(nil)) })
	agent := "plugin:" + agyCLIID
	forgetAllowances(t, agent)

	agyCardOf(t, ctx, on)
	if got := reads(); len(got) != 1 {
		t.Fatalf("magpie's own read of %s: %q", on, got)
	}
	al := allowancesNow(t, agent)
	if _, ok := al[on]; !ok {
		t.Fatalf("routing doesn't know %s's own reading: %+v", on, al)
	}
	checkAgyGeminiWeekHeld(t, on, al[on])
	if _, ok := al[other]; ok {
		t.Fatalf("%s, never read, is known to routing: %+v", other, al[other])
	}
	if got := reads(); len(got) != 1 {
		t.Fatalf("routing's allowances read agy-cli's usage: %q", got)
	}
}

// #11851: agy-tui/agy-cli emit a single synthetic non-aside model window
// copied from tightest = max(5h, 7d), while the real 7d and 5h pool
// windows sit aside (PoolWindow). When 5h > 7d, Pace/LostAt/Renewal/For
// must still weigh the 7d budget alongside the 5h cap; when 7d > 5h and
// both are >= 90%, CapUsed must still see the 5h rate cap.
func TestAgyPoolWindowsRouteByRealBudgetAndCap(t *testing.T) {
	now := time.Date(2026, 12, 29, 16, 14, 0, 0, time.UTC)
	makeAgy := func(used7d float64, reset7d time.Time, used5h float64, reset5h time.Time) Allowance {
		tightUsed, tightSpan, tightReset := used7d, 7*24*time.Hour, reset7d
		if used5h > used7d {
			tightUsed, tightSpan, tightReset = used5h, 5*time.Hour, reset5h
		}
		models := []string{"gemini-4-neon", "gemini-4-neon-high"}
		rTight, r7d, r5h := tightReset, reset7d, reset5h
		ws := []QuotaWindow{
			{Name: "Gemini 4 Neon", Model: "gemini-4-neon", Family: "Gemini", Pool: "Gemini", models: models, Used: tightUsed, Span: tightSpan, ResetsAt: &rTight},
			{Name: "7 days", Pool: "Gemini", Aside: true, models: models, Used: used7d, Span: 7 * 24 * time.Hour, ResetsAt: &r7d},
			{Name: "5 hours", Pool: "Gemini", Aside: true, models: models, Used: used5h, Span: 5 * time.Hour, ResetsAt: &r5h},
		}
		return allowanceOf(ws, now)
	}

	weekA := now.Add(166 * time.Hour)
	fiveA := now.Add(155 * time.Minute)
	accA := makeAgy(6.61, weekA, 13.92, fiveA)

	weekB := now.Add(196 * time.Minute)
	fiveB := now.Add(149 * time.Minute)
	accB := makeAgy(16.94, weekB, 13.41, fiveB)

	paceA, dueA := accA.Pace("gemini-4-neon", now)
	paceB, dueB := accB.Pace("gemini-4-neon", now)
	if paceA >= 2 || paceA >= paceB {
		t.Errorf("5h > 7d pace: accA=%.2f%%/h (due %v), accB=%.2f%%/h (due %v); want accA << accB (~0.56 vs ~25.4)", paceA, dueA, paceB, dueB)
	}
	if !dueA.Equal(weekA) {
		t.Errorf("accA Pace due = %v, want 7d reset %v", dueA, weekA)
	}
	if got := accA.LostAt("gemini-4-neon", now); !got.Equal(weekA) {
		t.Errorf("accA LostAt = %v, want 7d reset %v", got, weekA)
	}
	if renews := accA.Renewal("gemini-4-neon", now); len(renews) != 2 || !renews[0].Equal(weekA) || !renews[1].Equal(fiveA) {
		t.Errorf("accA Renewal = %v, want [%v, %v]", renews, weekA, fiveA)
	}
	if used, _ := accA.For("gemini-4-neon", now); used != 13.92 {
		t.Errorf("accA For used = %.2f, want 13.92", used)
	}

	// Inverse case: 7d (95%) > 5h (92%), synthetic window carries 7d, but
	// CapUsed must still observe the 92% 5h rate cap.
	accHigh := makeAgy(95, now.Add(48*time.Hour), 92, now.Add(2*time.Hour))
	if got := accHigh.CapUsed("gemini-4-neon", now); got != 92 {
		t.Errorf("7d=95%% 5h=92%% CapUsed = %.2f, want 92", got)
	}

	// ShortRatio clamp: 7d has high pace, but 5h is nearly full (98% used).
	accCapped := makeAgy(10, now.Add(10*time.Hour), 98, now.Add(2*time.Hour))
	if left, short := accCapped.PaceShort("gemini-4-neon", now); !short || left != 2 {
		t.Errorf("near-full 5h PaceShort = (%.2f, %v), want (2, true)", left, short)
	}
}

// A pool read with only its 7 days, as an Antigravity Starter plan's,
// leaves its models' own 5 hours counting: that window copies none of the
// pool's, and nearly full it is still the rate cap that holds the model.
func TestAgyOwnFiveHoursCountsBesideAPoolOfDays(t *testing.T) {
	now := time.Date(2026, 12, 29, 16, 14, 0, 0, time.UTC)
	week, five := now.Add(100*time.Hour), now.Add(2*time.Hour)
	a := allowanceOf([]QuotaWindow{
		{Name: "Gemini 4 Neon", Model: "gemini-4-neon", Family: "gemini", Used: 92, Span: 5 * time.Hour, ResetsAt: &five},
		{Name: "7 days", Pool: "Gemini", Aside: true, Used: 20, Span: 7 * 24 * time.Hour, ResetsAt: &week},
	}, now)
	if len(a) != 1 || len(a[0].pool) != 1 {
		t.Fatalf("the model isn't in the pool: %+v", a)
	}
	if got := a.CapUsed("gemini-4-neon", now); got != 92 {
		t.Errorf("CapUsed = %.2f, want the model's own 5 hours, 92", got)
	}
	if renews := a.Renewal("gemini-4-neon", now); len(renews) != 2 || !renews[0].Equal(week) || !renews[1].Equal(five) {
		t.Errorf("Renewal = %v, want [%v, %v]", renews, week, five)
	}
	if got := a.LostAt("gemini-4-neon", now); !got.Equal(week) {
		t.Errorf("LostAt = %v, want the 7 days' reset %v", got, week)
	}
}
