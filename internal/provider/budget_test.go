package provider

import (
	"math"
	"strings"
	"testing"
	"time"
)

// A budget is typed as a period and an amount, in USD or in yuan, as a
// key's spend cap is; off is none, and a period it doesn't have or an
// amount it can't hold is refused in a budget's words.
func TestParseBudget(t *testing.T) {
	for _, c := range []struct {
		period, amount, want string
		usd                  float64
	}{{"day", "20", SpendDay, 20}, {"Weekly", "$12.5", SpendWeek, 12.5}, {"per-month", "300", SpendMonth, 300}} {
		got, err := ParseBudget(c.period, c.amount)
		if err != nil || got == nil || got.Period != c.want || got.USD != c.usd || got.CNY != nil {
			t.Fatalf("%q %q: %+v %v", c.period, c.amount, got, err)
		}
	}
	if got, err := ParseBudget("week", "¥140"); err != nil || got == nil || got.CNY == nil || *got.CNY != 140 || got.Period != SpendWeek {
		t.Fatalf("in yuan: %+v %v", got, err)
	}
	if got, err := ParseBudget("month", "off"); err != nil || got != nil {
		t.Fatalf("off: %+v %v", got, err)
	}
	if _, err := ParseBudget("total", "20"); err == nil || !strings.Contains(err.Error(), "a budget is per day, per week or per month") {
		t.Fatalf("in all: %v", err)
	}
	if _, err := ParseBudget("day", "-3"); err == nil || !strings.Contains(err.Error(), "a budget") || strings.Contains(err.Error(), "spend cap") {
		t.Fatalf("below 0: %v", err)
	}
}

// Each period is a budget of its own: set, they are kept a period each, in
// day, week, month order; set again, the new amount takes the old one's
// place; nil takes one off and leaves the rest. One in yuan is kept with
// the rate it was set at. A subscription has none: refused, and routing
// reads none on one.
func TestSetBudget(t *testing.T) {
	signIn(t) // codex, a subscription
	old := cnyPerUSD
	cnyPerUSD = func() (float64, bool) { return 7.2, true }
	t.Cleanup(func() { cnyPerUSD = old })
	if err := Save(Provider{ID: "ds", Name: "DeepSeek", Chat: "https://api.deepseek.test/v1", Key: "sk-ds"}); err != nil {
		t.Fatal(err)
	}
	budgets := func() []SpendCap {
		t.Helper()
		p, err := Find("ds")
		if err != nil {
			t.Fatal(err)
		}
		return p.BudgetsOn()
	}
	yuan := 72.0
	for _, c := range []struct {
		period string
		c      *SpendCap
	}{{"month", &SpendCap{USD: 100}}, {"day", &SpendCap{USD: 5}}, {"week", &SpendCap{CNY: &yuan}}, {"day", &SpendCap{USD: 8}}} {
		if err := SetBudget("ds", c.period, c.c); err != nil {
			t.Fatal(c.period, err)
		}
	}
	bs := budgets()
	if len(bs) != 3 || bs[0].Period != SpendDay || bs[0].USD != 8 || bs[1].Period != SpendWeek || bs[2].Period != SpendMonth || bs[2].USD != 100 {
		t.Fatalf("kept %+v", bs)
	}
	if w := bs[1]; w.CNY == nil || *w.CNY != 72 || w.Rate != 7.2 || math.Abs(w.USD-10) > 1e-9 {
		t.Fatalf("week in yuan %+v", w)
	}
	if err := SetBudget("ds", "week", nil); err != nil {
		t.Fatal(err)
	}
	if bs := budgets(); len(bs) != 2 || bs[0].Period != SpendDay || bs[1].Period != SpendMonth {
		t.Fatalf("week off: %+v", bs)
	}
	// refused: a period it has none of, an amount past what one holds
	if err := SetBudget("ds", "year", &SpendCap{USD: 1}); err == nil {
		t.Fatal("a year's budget kept")
	}
	if err := SetBudget("ds", "day", &SpendCap{USD: MaxSpendCap + 1}); err == nil || !strings.Contains(err.Error(), "a budget") {
		t.Fatalf("too large: %v", err)
	}
	if bs := budgets(); len(bs) != 2 || bs[0].USD != 8 {
		t.Fatalf("a refused budget changed what was kept: %+v", bs)
	}
	// a budget kept by hand with no period of its own, or one in all, is
	// left out
	if got := normalBudgets([]SpendCap{{USD: 3, Period: SpendTotal}, {USD: 2}, {USD: 4, Period: SpendWeek}}); len(got) != 1 || got[0].Period != SpendWeek {
		t.Fatalf("normal %+v", got)
	}
	// a subscription's
	if bs := (&Provider{ID: "copilot", Account: &Account{}, Budgets: []SpendCap{{USD: 1, Period: SpendDay}}}).BudgetsOn(); bs != nil {
		t.Fatalf("a subscription's budgets %+v", bs)
	}
	if p, err := Find("codex"); err != nil || p.Account == nil {
		t.Fatalf("codex: %+v %v", p, err)
	}
	if err := SetBudget("codex", "day", &SpendCap{USD: 1}); err == nil || !strings.Contains(err.Error(), "subscription") {
		t.Fatalf("a subscription's budget: %v", err)
	}
}

// A week's budget runs Monday to Monday in the Usage page's days, the
// zone it is asked in kept. Run under TZ=UTC and TZ=Pacific/Kiritimati.
func TestBudgetWeekWindow(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	far := time.FixedZone("far", 13*3600)
	for _, c := range []struct {
		now, start time.Time
	}{
		// Thursday the 31st, late: from Monday the 28th to Monday 4 January
		{time.Date(2026, 12, 31, 23, 30, 0, 0, far), time.Date(2026, 12, 28, 0, 0, 0, 0, far)},
		// a Sunday is the week's last day, not its first
		{time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC), time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)},
		// a Monday's first minute is its own week's
		{time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)},
	} {
		s, r := SpendCap{USD: 1, Period: SpendWeek}.Window(c.now)
		if !s.Equal(c.start) || !r.Equal(c.start.AddDate(0, 0, 7)) || s.Location() != c.now.Location() {
			t.Errorf("at %v: week %v..%v, want from %v", c.now, s, r, c.start)
		}
	}
	// asked in this computer's zone, it is this computer's Monday
	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.Local)
	if s, _ := (SpendCap{USD: 1, Period: SpendWeek}).Window(now); !s.Equal(time.Date(2026, 12, 7, 0, 0, 0, 0, time.Local)) {
		t.Errorf("local: from %v", s)
	}
}

// A budget of tokens is typed as a count, k/m/b/t or a bare number,
// "tokens" after it or not, and refused past what one holds; off is none.
func TestParseTokenBudget(t *testing.T) {
	for in, want := range map[string]int64{"100m": 100e6, "100M tokens": 100e6, "2.5B": 2.5e9, "500k": 500e3, "100000000": 100e6, "100_000_000": 100e6, "1,000": 1000, "3t": 3e12, "7 tokens": 7} {
		if got, err := ParseTokenCount(in); err != nil || got != want {
			t.Errorf("%q: %d %v, want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0", "-5", "abc", "1.5x", "--help", "2000t", "$5"} {
		if got, err := ParseTokenCount(in); err == nil {
			t.Errorf("%q taken as %d", in, got)
		}
	}
	c, err := ParseTokenBudget("day", "100m", true)
	if err != nil || c == nil || c.Tokens != 100e6 || !c.CacheReads || c.Period != SpendDay || c.USD != 0 {
		t.Fatalf("day 100m: %+v %v", c, err)
	}
	if c, err := ParseTokenBudget("week", "off", false); err != nil || c != nil {
		t.Fatalf("off: %+v %v", c, err)
	}
	if _, err := ParseTokenBudget("year", "100m", false); err == nil {
		t.Fatal("a year's budget of tokens")
	}
}

// A period holds a budget of money and one of tokens, each set and taken
// off on its own; one budget is never of both, a key's spend cap never of
// tokens.
func TestSetTokenBudget(t *testing.T) {
	signIn(t)
	if err := Save(Provider{ID: "ds", Name: "DeepSeek", Chat: "https://api.deepseek.test/v1", Key: "sk-ds"}); err != nil {
		t.Fatal(err)
	}
	budgets := func() []SpendCap {
		t.Helper()
		p, err := Find("ds")
		if err != nil {
			t.Fatal(err)
		}
		return p.BudgetsOn()
	}
	if err := SetBudget("ds", "day", &SpendCap{USD: 5}); err != nil {
		t.Fatal(err)
	}
	if err := SetTokenBudget("ds", "day", &SpendCap{Tokens: 100e6}); err != nil {
		t.Fatal(err)
	}
	if err := SetTokenBudget("ds", "month", &SpendCap{Tokens: 1e9, CacheReads: true}); err != nil {
		t.Fatal(err)
	}
	if err := SetTokenBudget("ds", "day", &SpendCap{Tokens: 200e6}); err != nil {
		t.Fatal(err)
	}
	bs := budgets()
	if len(bs) != 3 || bs[0].USD != 5 || bs[0].IsTokens() || bs[1].Tokens != 200e6 || bs[1].Period != SpendDay || bs[2].Tokens != 1e9 || !bs[2].CacheReads {
		t.Fatalf("kept %+v", bs)
	}
	// the money budget off leaves the tokens, and the other way
	if err := SetBudget("ds", "day", nil); err != nil {
		t.Fatal(err)
	}
	if bs := budgets(); len(bs) != 2 || bs[0].Tokens != 200e6 {
		t.Fatalf("money off: %+v", bs)
	}
	if err := SetTokenBudget("ds", "day", nil); err != nil {
		t.Fatal(err)
	}
	if bs := budgets(); len(bs) != 1 || bs[0].Period != SpendMonth {
		t.Fatalf("tokens off: %+v", bs)
	}
	// refused: both at once, a count past what one holds, a key's cap of
	// tokens
	if err := SetTokenBudget("ds", "day", &SpendCap{Tokens: 5, USD: 1}); err == nil {
		t.Fatal("a budget of money and tokens kept")
	}
	if err := SetTokenBudget("ds", "day", &SpendCap{Tokens: MaxBudgetTokens + 1}); err == nil {
		t.Fatal("too many tokens kept")
	}
	if err := SetKeySpendCap("ds", "sk-ds", &SpendCap{Tokens: 5}); err == nil || !strings.Contains(err.Error(), "tokens") {
		t.Fatalf("a key's spend cap of tokens: %v", err)
	}
	if bs := budgets(); len(bs) != 1 {
		t.Fatalf("a refused budget changed what was kept: %+v", bs)
	}
}
