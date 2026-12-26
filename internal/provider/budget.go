package provider

// A provider's budget (#1410): how much a provider of API keys may spend
// a day, a week or a month, in USD (or typed in yuan) as magpie's usage
// prices its calls, every key and model of it together. Each period is a
// budget of its own, so a day's and a week's hold together; once what
// magpie sent to the provider in one of them costs its budget or more,
// routing takes the whole provider for used up: never asked, so a group
// goes on to its next member and a model goes on to its fallbacks; with
// none, the request is answered 429 with which budget and when it renews.
// It is used again when that period renews.
//
// What is counted is the Usage page's estimate (usage.ProviderSpent), not
// the vendor's bill: the calls this computer sent, at the prices magpie
// knows, a call with no known price counting nothing. A usage log that
// can't be read holds the provider rather than count nothing spent.
//
// A budget can be one of tokens instead (SpendCap.Tokens): what the
// provider's calls may use in the period, counted from the same calls as
// a gateway key's token limit counts its own (uncached input, output and
// cache writes, and cache reads when it says so), with no price needed.
// A period has at most one budget of money and one of tokens, each held
// on its own. Both count every call magpie sent the provider, whoever
// asked: a gateway key's, an agent's on this computer with no key, a
// LAN caller's.
//
// A subscription has no budget: its own windows are what it spends, and
// an account's usage cap holds it (account_caps.go).

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// TokensText is a count of tokens as a budget's line says it, the same
// in the gateway's reasons, the CLI and the GUI (budget.js budgetTokens):
// 950, 1.2K, 100M, 1.5B.
func TokensText(n int64) string {
	trim := func(f float64, unit string) string {
		s := strconv.FormatFloat(f, 'f', 1, 64)
		if f >= 100 {
			s = strconv.FormatFloat(f, 'f', 0, 64)
		}
		return strings.TrimSuffix(s, ".0") + unit
	}
	switch {
	case n >= 1e12:
		return trim(float64(n)/1e12, "T")
	case n >= 1e9:
		return trim(float64(n)/1e9, "B")
	case n >= 1e6:
		return trim(float64(n)/1e6, "M")
	case n >= 1e3:
		return trim(float64(n)/1e3, "K")
	}
	return strconv.FormatInt(max(n, 0), 10)
}

// MaxBudgetTokens bounds a budget of tokens: a thousand trillion.
const MaxBudgetTokens = 1_000_000_000_000_000

// SpendWeek is a budget's week: Monday to Monday in the Usage page's days.
// A key's spend cap has no week (checkSpendCap).
const SpendWeek = "week"

// budgetPeriods are the periods a provider has a budget in, in the order
// they are kept and told.
var budgetPeriods = []string{SpendDay, SpendWeek, SpendMonth}

// BudgetsOn is p's budgets as routing holds it to them: none for a
// subscription, whose budgets are never set (SetBudget) nor kept.
func (p *Provider) BudgetsOn() []SpendCap {
	if p.Account != nil {
		return nil
	}
	return p.Budgets
}

// SetBudget gives the provider id the budget c for its period, in money
// or in tokens as c says; nil takes the period's budget of money off.
func SetBudget(id, period string, c *SpendCap) error {
	return setBudget(id, period, c != nil && c.IsTokens(), c)
}

// SetTokenBudget gives the provider id the budget of tokens c for its
// period, nil to take the period's budget of tokens off.
func SetTokenBudget(id, period string, c *SpendCap) error {
	if c != nil && !c.IsTokens() {
		return fmt.Errorf("a budget of tokens is a count of tokens above 0 and up to %d, not %d", int64(MaxBudgetTokens), c.Tokens)
	}
	return setBudget(id, period, true, c)
}

// setBudget gives id's period the budget c of its kind, tokens or money;
// nil takes that kind's off and leaves the other.
func setBudget(id, period string, tokens bool, c *SpendCap) error {
	per, err := budgetPeriod(period)
	if err != nil {
		return err
	}
	if c != nil {
		c.Period = per
		if err := prepareBudget(c); err != nil {
			return err
		}
	}
	p, err := Find(id)
	if err != nil {
		return err
	}
	if p.Account != nil {
		return fmt.Errorf("%s is a subscription: a budget is for a provider of API keys (an account's cap is a share of its usage windows, magpie provider account-cap)", p.Name)
	}
	out := slices.DeleteFunc(slices.Clone(p.Budgets), func(b SpendCap) bool { return b.Period == per && b.IsTokens() == tokens })
	if c == nil && len(out) == len(p.Budgets) {
		return nil
	}
	if c != nil {
		out = append(out, *c)
	}
	p.Budgets = normalBudgets(out)
	return Save(*p)
}

// budgetPeriod is the period a budget is set for, as typed: day, week or
// month.
func budgetPeriod(s string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "day", "daily", "a-day", "per-day":
		return SpendDay, nil
	case "week", "weekly", "a-week", "per-week":
		return SpendWeek, nil
	case "month", "monthly", "a-month", "per-month":
		return SpendMonth, nil
	}
	return "", fmt.Errorf("a budget is per %s, per %s or per %s, not %q", SpendDay, SpendWeek, SpendMonth, s)
}

// ParseBudget reads a budget as the CLI takes it: its period (day, week
// or month) and an amount in USD ("20", "$20") or in yuan ("¥140",
// "140元"); off for none (nil).
func ParseBudget(period, amount string) (*SpendCap, error) {
	per, err := budgetPeriod(period)
	if err != nil {
		return nil, err
	}
	// the amount as a spend cap reads it, a day's standing in for the
	// period it doesn't have
	c, err := ParseSpendCap(amount, SpendDay)
	if err != nil || c == nil {
		return nil, budgetWording(err)
	}
	c.Period = per
	return c, nil
}

// ParseTokenBudget reads a budget of tokens as the CLI takes it: its
// period and a count (100000000, 100m, 1.5b, 500k, 100_000_000), off for
// none (nil); cacheReads counts the calls' cache reads too.
func ParseTokenBudget(period, count string, cacheReads bool) (*SpendCap, error) {
	per, err := budgetPeriod(period)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(strings.TrimSpace(count)) {
	case "off", "none", "no", "-":
		return nil, nil
	}
	n, err := ParseTokenCount(count)
	if err != nil {
		return nil, err
	}
	c := &SpendCap{Tokens: n, CacheReads: cacheReads, Period: per}
	if err := checkBudget(*c); err != nil {
		return nil, err
	}
	return c, nil
}

// ParseTokenCount reads a count of tokens: 100000000, 100,000,000,
// 100_000_000, 500k, 100m, 1.5b (or g); "tokens" after it is let be.
func ParseTokenCount(v string) (int64, error) {
	s := strings.ToLower(strings.TrimSpace(v))
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(s, "tokens"), "token"))
	s = strings.NewReplacer("_", "", ",", "", " ", "").Replace(s)
	mul := 1.0
	switch {
	case strings.HasSuffix(s, "k"):
		mul, s = 1e3, strings.TrimSuffix(s, "k")
	case strings.HasSuffix(s, "m"):
		mul, s = 1e6, strings.TrimSuffix(s, "m")
	case strings.HasSuffix(s, "b"), strings.HasSuffix(s, "g"):
		mul, s = 1e9, s[:len(s)-1]
	case strings.HasSuffix(s, "t"):
		mul, s = 1e12, strings.TrimSuffix(s, "t")
	}
	f, err := strconv.ParseFloat(s, 64)
	n := math.Round(f * mul)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || !(n >= 1) || n > MaxBudgetTokens {
		return 0, fmt.Errorf("a budget of tokens is a count above 0 and up to %d (100000000, 100m, 1.5b), not %q", int64(MaxBudgetTokens), v)
	}
	return int64(n), nil
}

// budgetWording is a spend cap's error told as a budget's.
func budgetWording(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), "a spend cap", "a budget"))
}

// prepareBudget is prepareSpendCap for a budget: one in yuan has USD
// worked out at the rate magpie last learned, then it is checked.
func prepareBudget(c *SpendCap) error {
	if c.Tokens != 0 {
		// an amount beside it is refused, never dropped: checkBudget
		return checkBudget(*c)
	}
	c.CacheReads = false
	per := c.Period
	c.Period = SpendDay
	c.Monthly, c.Since = nil, time.Time{}
	err := prepareSpendCap(c)
	c.Period = per
	if err != nil {
		return budgetWording(err)
	}
	return checkBudget(*c)
}

// checkBudget says what is wrong with a budget as it is kept, nil when
// nothing is: its period, and its amount as a spend cap's is checked.
func checkBudget(c SpendCap) error {
	if !slices.Contains(budgetPeriods, c.Period) {
		return fmt.Errorf("a budget is per %s, per %s or per %s, not %q", SpendDay, SpendWeek, SpendMonth, c.Period)
	}
	if c.Monthly != nil || !c.Since.IsZero() {
		return fmt.Errorf("a budget renews with the calendar's day, week or month")
	}
	if c.Tokens != 0 {
		if c.USD != 0 || c.CNY != nil || c.Rate != 0 {
			return fmt.Errorf("a budget is of money or of tokens, not both")
		}
		if c.Tokens < 0 || c.Tokens > MaxBudgetTokens {
			return fmt.Errorf("a budget of tokens is a count above 0 and up to %d, not %d", int64(MaxBudgetTokens), c.Tokens)
		}
		return nil
	}
	if c.CacheReads {
		return fmt.Errorf("cache reads are counted by a budget of tokens, not of money")
	}
	c.Period = SpendDay
	return budgetWording(checkSpendCap(c))
}

// normalBudgets is bs as kept: a period's budget of money and its budget
// of tokens, the last given of each, in day, week, month order, money
// before tokens; those that say nothing left out; nil for none.
func normalBudgets(bs []SpendCap) []SpendCap {
	var out []SpendCap
	for _, per := range budgetPeriods {
		for _, tokens := range []bool{false, true} {
			var got *SpendCap
			for j := len(bs) - 1; j >= 0; j-- {
				if bs[j].Period == per && (bs[j].Tokens != 0) == tokens {
					b := normalizeSpendCap(bs[j])
					got = &b
					break
				}
			}
			if got == nil || checkBudget(*got) != nil {
				continue
			}
			out = append(out, *got)
		}
	}
	return out
}
