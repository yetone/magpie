package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// The Usage page lists the accounts' windows and balances as the app's
// cards do, a window reading as used or left, and the vendor's own count
// beside the percentage, and when each window starts again.
func TestQuotaLines(t *testing.T) {
	now := time.Date(2026, 9, 26, 12, 0, 0, 0, time.UTC)
	reset, soon := now.Add(3*time.Hour), now.Add(40*time.Minute)
	qs := []provider.SubscriptionQuota{
		{Name: "Codex", Plan: "Plus", User: "me@example.com", Windows: []provider.QuotaWindow{
			{Name: "5 hours", Used: 64, ResetsAt: &soon},
			{Name: "7 days", Used: 99, ResetsAt: &reset},
		}},
		{Name: "ZCode", Windows: []provider.QuotaWindow{{Name: "Month", Used: 1.2, Display: "345 / 28000"}}},
		{Name: "DeepSeek", Balance: "¥12.30"},
		{Name: "Gemini", Error: "sign-in has expired"},
	}
	plain := func(ls []string) string { return strings.Join(ls, "\n") } // no terminal here, so no colour

	used := plain(quotaLines(qs, true, false, 200, now))
	for _, want := range []string{"Codex · Plus · me@example.com", "64% used ↻ " + provider.ResetClock(soon, now) + " (40m)", "99% used ↻ " + provider.ResetClock(reset, now) + " (3h)", "345 / 28000 · 1% used", "¥12.30 left", "sign-in has expired"} {
		if !strings.Contains(used, want) {
			t.Errorf("used: missing %q in\n%s", want, used)
		}
	}
	left := plain(quotaLines(qs, true, true, 200, now))
	for _, want := range []string{"36% left", "1% left", "345 / 28000 · 99% left", "% is how much is left"} {
		if !strings.Contains(left, want) {
			t.Errorf("left: missing %q in\n%s", want, left)
		}
	}
	// a narrow terminal puts the windows that don't fit on lines of their own
	if n := len(quotaLines(qs[:1], true, false, 60, now)); n != 3 {
		t.Errorf("narrow: %d lines, want 3 (head, and a window a line)", n)
	}
	// a Codex account's rate-limit resets follow its windows, until when
	// only when they run out
	expires := now.Add(7 * 24 * time.Hour)
	held := []provider.SubscriptionQuota{qs[0], qs[0]}
	held[0].Resets = &provider.ResetCredits{Count: 2, Until: &expires}
	held[1].Resets = &provider.ResetCredits{Count: 1}
	got := quotaLines(held, true, false, 200, now)
	if !strings.HasSuffix(got[1], "↺ 2 resets until "+provider.ResetClock(expires, now)) || !strings.HasSuffix(got[2], "↺ 1 reset") {
		t.Errorf("resets:\n%s", plain(got))
	}
	// a ChatGPT account's credits are told beside its windows, not in
	// their place
	credits := []provider.SubscriptionQuota{qs[0]}
	credits[0].Balance = "1.2K credits"
	if got := plain(quotaLines(credits, true, false, 200, now)); !strings.Contains(got, "64% used") || !strings.Contains(got, "99% used") || !strings.Contains(got, "1.2K credits left") {
		t.Errorf("credits:\n%s", got)
	}
	if quotaLines(nil, false, false, 80, now) != nil {
		t.Error("not asked yet: want nothing")
	}
	if got := plain(quotaLines(nil, true, false, 80, now)); !strings.Contains(got, "asking the vendors") {
		t.Errorf("asking: %q", got)
	}
}

// fmtCost shows a computed cost at Settings' currency choice — $ (its own,
// unconverted) by default, ¥ at the cached exchange rate once cny is chosen
// — never touching a vendor's own balance string (that's quotaLines above).
// A balance its quota group already tells as left is said once, by the
// group (FrankYa25198244 on X); one apart from the windows stays.
func TestQuotaLinesBalanceOnce(t *testing.T) {
	now := time.Date(2026, 9, 26, 12, 0, 0, 0, time.UTC)
	month := provider.QuotaWindow{Name: "Month", Group: true, Amount: 12.5, Limit: 100, Unit: "USD", Used: 12.5}
	qs := []provider.SubscriptionQuota{
		{Name: "Relay", Balance: "$87.50", Windows: []provider.QuotaWindow{month}},
		{Name: "Wallet", Balance: "$20.00", Windows: []provider.QuotaWindow{month}},
	}
	got := strings.Join(quotaLines(qs, true, false, 200, now), "\n")
	if strings.Contains(got, "$87.50 left") {
		t.Errorf("the group's left told again as a balance:\n%s", got)
	}
	if !strings.Contains(got, "$20.00 left") {
		t.Errorf("a balance apart from the group is gone:\n%s", got)
	}
}

func TestFmtCostShowsChosenCurrency(t *testing.T) {
	home(t)
	// a currency read in the last second (an earlier run's ¥, -count) is
	// kept; read this home's
	costAt = time.Time{}

	if got := fmtCost(usage.Totals{Cost: 1.23}); got != "≈$1.23" {
		t.Fatalf("default currency: %q", got)
	}

	if err := settings.Save(settings.Settings{Currency: "cny"}); err != nil {
		t.Fatal(err)
	}
	// pre-seed the fx cache so fmtCost's rate lookup hits no network
	if err := os.MkdirAll(filepath.Dir(fx.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(fx.Rate{CNYPerUSD: 7.2, At: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fx.CachePath(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	fx.Reset()
	// costCurrency() only rereads settings once a second; force it stale
	costAt = time.Time{}

	if got := fmtCost(usage.Totals{Cost: 1.23}); got != "≈¥8.86" {
		t.Fatalf("cny: %q", got)
	}
	if got := fmtCost(usage.Totals{Cost: 0, Unpriced: 1}); got != "no price" {
		t.Fatalf("unpriced: %q", got)
	}

	// By provider (onkashiko on X): DeepSeek's row in yuan, OpenAI's in
	// dollars, a total in the currency picked for totals
	for _, p := range []provider.Provider{
		{ID: "deepseek", Name: "DeepSeek", Preset: "deepseek", Key: "k", Chat: "https://api.deepseek.com/v1"},
		{ID: "openai", Name: "OpenAI", Preset: "openai", Key: "k", Chat: "https://api.openai.com/v1"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := settings.Save(settings.Settings{Currency: settings.CurrencyByProvider, TotalCurrency: "usd"}); err != nil {
		t.Fatal(err)
	}
	costAt = time.Time{}
	for _, c := range []struct{ id, want string }{{"deepseek", "≈¥8.86"}, {"openai", "≈$1.23"}, {"", "≈$1.23"}, {usage.UnknownProvider, "≈$1.23"}} {
		if got := fmtCostOf(usage.Totals{Cost: 1.23}, c.id); got != c.want {
			t.Errorf("by provider, %q: %q, want %q", c.id, got, c.want)
		}
	}
	if err := settings.Save(settings.Settings{Currency: settings.CurrencyByProvider, TotalCurrency: "cny"}); err != nil {
		t.Fatal(err)
	}
	costAt = time.Time{}
	if got := fmtCost(usage.Totals{Cost: 1.23}); got != "≈¥8.86" {
		t.Errorf("by provider, the total in cny: %q", got)
	}
	if got := fmtCostOf(usage.Totals{Cost: 1.23}, "openai"); got != "≈$1.23" {
		t.Errorf("by provider, openai with totals in cny: %q", got)
	}
}

func TestUnlimitedQuotaCell(t *testing.T) {
	for _, left := range []bool{false, true} {
		got := quotaCell(provider.QuotaWindow{Name: "Chat", Unlimited: true}, left, time.Now())
		if !strings.Contains(got, "Unlimited") || strings.Contains(got, "%") || strings.Contains(got, "░") {
			t.Fatalf("unlimited: %q", got)
		}
	}
}

// A plugin's row of text alone (AutoClaw's 积分余额) reads as its text: no
// meter and no share after it, where its used 0 read "100% left".
func TestTextQuotaCell(t *testing.T) {
	for _, left := range []bool{false, true} {
		got := quotaCell(provider.QuotaWindow{Name: "积分余额", Display: "1,234 积分", Text: true}, left, time.Now())
		if !strings.Contains(got, "1,234 积分") || strings.Contains(got, "%") || strings.Contains(got, "░") {
			t.Fatalf("text: %q", got)
		}
	}
}

// #9605: a wallet window (a balance, no share) reads as its balance, or
// the plugin's own words for it, with no meter and no share, where its
// used 0 read "0% used" and "100% left"
func TestWalletQuotaCell(t *testing.T) {
	bal := 6291.0
	for _, left := range []bool{false, true} {
		for _, w := range []struct{ said, want string }{{"", "6,291 积分 left"}, {"6,291 points", "6,291 points"}} {
			got := quotaCell(provider.QuotaWindow{Name: "积分", Balance: &bal, Unit: "积分", BalanceText: w.said}, left, time.Now())
			if !strings.Contains(got, w.want) || strings.Contains(got, "%") || strings.Contains(got, "░") || strings.Contains(got, "█") {
				t.Fatalf("wallet (left %v, balanceText %q): %q", left, w.said, got)
			}
		}
	}
}

// plugins#1923: a kept window that has reset since its reading reads as
// not read since, with no meter and no share, where its used 0 read
// "100% left"
func TestNotReadSinceQuotaCell(t *testing.T) {
	now := time.Now()
	reset := now.Add(-30 * time.Minute)
	for _, left := range []bool{false, true} {
		got := quotaCell(provider.QuotaWindow{Name: "5 hours", NotReadSince: &reset}, left, now)
		if !strings.Contains(got, "not read since") || !strings.Contains(got, provider.ResetClock(reset, now)) || strings.Contains(got, "%") || strings.Contains(got, "░") {
			t.Fatalf("not read since: %q", got)
		}
	}
}

// The Usage page shows, under the gateway's calls, those the agents made
// on their own, read from their session files, as the app's Usage page
// counts them (Kumo31 on Discord: Codex used outside magpie wasn't in the
// TUI).
func TestUsagePageShowsCallsNotThroughMagpie(t *testing.T) {
	home(t)
	// the usage clock held at noon, so that the calls a minute or two
	// before it are today's whenever the test runs
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)
	oldClock := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = oldClock })
	usage.Append(usage.Record{Time: now.Add(-time.Minute), Agent: "claude", Provider: "relay", Model: "m", Input: 5, Status: 200})
	old := usage.LogCalls
	usage.LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{{Time: now.Add(-2 * time.Minute), Agent: "codex", Session: "c1", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 1200, Output: 300}}}
	}
	t.Cleanup(func() { usage.LogCalls = old })
	m := press(t, model{w: 160, h: 60, page: pageUsage}, "t")
	v := m.viewUsage()
	gw, own, ok := strings.Cut(v, "not through magpie")
	if !ok || !strings.Contains(gw, "relay/m") || strings.Contains(gw, "gpt-6-luna") || !strings.Contains(own, "gpt-6-luna") {
		t.Fatal(v)
	}
	if strings.Contains(own, usage.UnknownProvider) {
		t.Fatalf("the unknown provider's id is shown:\n%s", own)
	}
}

// The Usage page asked for as midnight falls shows the calls through magpie
// and those not through it of one day, the day it was asked on, when a
// period is picked and when the page is read again.
func TestUsagePageAtMidnight(t *testing.T) {
	home(t)
	midnight := time.Date(2026, 10, 1, 0, 0, 0, 0, time.Local)
	usage.Append(usage.Record{Time: midnight.Add(-time.Minute), Agent: "claude", Provider: "relay", Model: "m", Input: 5, Status: 200})
	old := usage.LogCalls
	usage.LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{{Time: midnight.Add(-2 * time.Minute), Agent: "codex", Session: "c1", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 1200, Output: 300}}}
	}
	t.Cleanup(func() { usage.LogCalls = old })
	// the usage clock reads a tenth of a second before midnight the first
	// time and a tenth of a second after it from then on, as when midnight
	// falls while the page is worked out
	var read atomic.Bool
	oldClock := usage.Clock
	usage.Clock = func() time.Time {
		if read.Swap(true) {
			return midnight.Add(100 * time.Millisecond)
		}
		return midnight.Add(-100 * time.Millisecond)
	}
	t.Cleanup(func() { usage.Clock = oldClock })
	both := func(how string, m model) {
		t.Helper()
		v := m.viewUsage()
		gw, own, ok := strings.Cut(v, "not through magpie")
		if !ok || !strings.Contains(gw, "relay/m") || !strings.Contains(own, "gpt-6-luna") {
			t.Errorf("%s:\n%s", how, v)
		}
	}
	m := press(t, model{w: 160, h: 60, page: pageUsage}, "t")
	both("today picked", m)
	read.Store(false)
	m.reload()
	both("read again", m)
}

// A Codex account set not to spend its credits says so beside them.
func TestQuotaLinesCreditsNotSpent(t *testing.T) {
	home(t)
	now := time.Date(2026, 9, 26, 12, 0, 0, 0, time.UTC)
	qs := []provider.SubscriptionQuota{{Provider: "codex", Name: "Codex", User: "me@example.com", Balance: "1.2K credits",
		Windows: []provider.QuotaWindow{{Name: "5 hours", Used: 100}}}}
	if got := strings.Join(quotaLines(qs, true, false, 200, now), "\n"); strings.Contains(got, "not spent") {
		t.Errorf("spends them by default:\n%s", got)
	}
	if err := provider.SetCodexCredits("Me@example.com", false); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(quotaLines(qs, true, false, 200, now), "\n"); !strings.Contains(got, "1.2K credits left · not spent") {
		t.Errorf("set not to:\n%s", got)
	}
}

// The Usage page's headline says how many calls its cost leaves out for
// having no known price (#1856), not only a "+" after the sum.
func TestUsagePageSaysCallsUnpriced(t *testing.T) {
	home(t)
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)
	oldClock := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = oldClock })
	old := usage.LogCalls
	usage.LogCalls = func(time.Time) []sessions.Call { return nil }
	t.Cleanup(func() { usage.LogCalls = old })
	for i := range 3 {
		usage.Append(usage.Record{Time: now.Add(-time.Duration(i+1) * time.Minute), Agent: "claude", Provider: "relay", Model: "kimi-k3-auto", Input: 500, Output: 50, Status: 200})
	}
	m := press(t, model{w: 160, h: 60, page: pageUsage}, "t")
	if v := m.viewUsage(); !strings.Contains(v, "(3 calls unpriced)") {
		t.Fatal(v)
	}
}

// u on the Usage page shows a window by how much of it is left rather than
// used, as the app's toggle does, and that choice is Settings' QuotaLeft
// where the app keeps it: the app and the tray panel change it there, so the
// TUI starts from it (#122).
func TestQleftSeededFromSettings(t *testing.T) {
	home(t)
	if err := settings.Save(settings.Settings{QuotaLeft: true}); err != nil {
		t.Fatal(err)
	}
	if m := newModel(); !m.qleft {
		t.Fatal("Settings say left, and the TUI starts showing used")
	}
}

// u writes what it picked to Settings, so the pick survives the next start
// and the app's own toggle and the menu bar follow it.
func TestQleftWritesBack(t *testing.T) {
	home(t)
	if settings.Load().QuotaLeft {
		t.Fatal("the sandbox's settings start with left chosen")
	}
	m := press(t, model{w: 120, h: 40, page: pageUsage}, "u")
	if !m.qleft || !settings.Load().QuotaLeft {
		t.Fatalf("after u: qleft %v, Settings %v", m.qleft, settings.Load().QuotaLeft)
	}
	m = press(t, m, "u")
	if m.qleft || settings.Load().QuotaLeft {
		t.Fatalf("after the second u: qleft %v, Settings %v", m.qleft, settings.Load().QuotaLeft)
	}
}

// The Usage page says how fast the replies wrote, as the app's Usage page
// does (ledGroupSpeed), on the totals and on each agent's and model's
// row: a measured speed with how many timed replies it is of, a floor of
// replies read from session files with "≥" and how many they are, and the
// one of more replies first (an X user asked for it in the TUI).
func TestUsagePageShowsTokensASecond(t *testing.T) {
	home(t)
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)
	oldClock := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = oldClock })
	// 500 tokens 1 s to the first and 5 s in all: 125 a second after it
	usage.Append(usage.Record{Time: now.Add(-time.Minute), Agent: "claude", Provider: "relay", Model: "m", Input: 50, Output: 500, TTFT: 1000, Millis: 5000, Status: 200})
	old := usage.LogCalls
	usage.LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{
			// timed: 600 tokens over the 3 s after the first, 200 a second
			{Time: now.Add(-5 * time.Minute), Agent: "claude", Session: "c1", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 1200, Output: 600}, TTFT: 1000, Millis: 4000},
			// untimed: at least 2000 tokens over 20 s, two of them
			{Time: now.Add(-4 * time.Minute), Agent: "claude", Session: "c1", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 1300, Output: 2000}, Millis: 20000},
			{Time: now.Add(-3 * time.Minute), Agent: "claude", Session: "c1", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 1400, Output: 2000}, Millis: 20000},
		}
	}
	t.Cleanup(func() { usage.LogCalls = old })
	m := press(t, model{w: 200, h: 60, page: pageUsage}, "t")
	v := m.viewUsage()
	gw, own, ok := strings.Cut(v, "not through magpie")
	if !ok {
		t.Fatal(v)
	}
	// the totals, the agent's row and the model's: three times each
	if n := strings.Count(gw, "125 tok/s · 1 timed reply"); n != 3 {
		t.Errorf("the gateway's calls say 125 tok/s %d times, want 3:\n%s", n, gw)
	}
	floorFirst := regexp.MustCompile(`≥\d+ tok/s · 2 replies; 200 tok/s · 1 timed reply`)
	if n := len(floorFirst.FindAllString(own, -1)); n != 3 {
		t.Errorf("the agents' own calls say floor then speed %d times, want 3:\n%s", n, own)
	}
	if strings.Contains(v, "tok/s · 1 timed replies") || strings.Contains(v, "2 reply;") {
		t.Errorf("a count with the wrong plural:\n%s", v)
	}
	// a narrow terminal cuts the speed rather than wrapping the line
	m.w = 90
	for _, l := range strings.Split(m.viewUsage(), "\n") {
		if w := lipgloss.Width(l); w > 90 && strings.Contains(l, "tok/s") {
			t.Errorf("a line %d wide at 90: %q", w, l)
		}
	}
}

// While the usage log can't be read (another program holds it, #11204) the
// Usage page names the file, and says neither that there were no calls nor
// that none went through magpie. Read again, it is as ever.
func TestUsagePageSaysLogUnread(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a file's mode keeps neither its owner on Windows nor root out")
	}
	home(t)
	usage.Append(usage.Record{Time: time.Now(), Agent: "claude", Provider: "relay", Model: "m", Input: 5, Status: 200})
	log := usage.Path()
	if err := os.Chmod(log, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(log, 0o600) })
	var own []sessions.Call
	old := usage.LogCalls
	usage.LogCalls = func(time.Time) []sessions.Call { return own }
	t.Cleanup(func() { usage.LogCalls = old })

	page := func(l string) string {
		t.Helper()
		was := lang
		lang = l
		defer func() { lang = was }()
		m := model{w: 160, h: 60, page: pageUsage, period: usage.All}
		m.reloadUsage()
		return m.viewUsage()
	}
	if v := page("en"); !strings.Contains(v, "usage.jsonl, so calls may be missing here") || strings.Contains(v, "no calls") {
		t.Errorf("nothing read:\n%s", v)
	}
	if v := page("zh"); !strings.Contains(v, "usage.jsonl，这里可能缺少部分调用") {
		t.Errorf("nothing read, in Chinese:\n%s", v)
	}
	own = []sessions.Call{{Time: time.Now(), Agent: "codex", Session: "c1", Model: "gpt-6-luna", Tokens: sessions.Tokens{Input: 1200, Output: 300}}}
	if v := page("en"); !strings.Contains(v, "gpt-6-luna") || !strings.Contains(v, "calls may be missing") || strings.Contains(v, "no calls") {
		t.Errorf("the agents' own calls alone:\n%s", v)
	}
	if err := os.Chmod(log, 0o600); err != nil {
		t.Fatal(err)
	}
	if v := page("en"); !strings.Contains(v, "relay/m") || strings.Contains(v, "calls may be missing") {
		t.Errorf("put right:\n%s", v)
	}
}
