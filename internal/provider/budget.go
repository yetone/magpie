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
// A subscription has no budget: its own windows are what it spends, and
// an account's usage cap holds it (account_caps.go).

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// SpendWeek is a budget's week: Monday to Monday in the Usage page's days.
// A key's spend cap has no week (checkSpendCap).
const SpendWeek = "week"

// budgetPeriods are the periods a provider has a budget in, in the order
// they are kept and told.
var budgetPeriods = []string{SpendDay, SpendWeek, SpendMonth}

// BudgetsOn is p's budgets as routing holds it to them: none for a
// subscription, whose budgets are never set (SetBudget) nor kept.
func (p Provider) BudgetsOn() []SpendCap {
	if p.Account != nil {
		return nil
	}
	return p.Budgets
}

// SetBudget gives the provider id the budget c for its period, nil to
// take the budget of period off.
func SetBudget(id, period string, c *SpendCap) error {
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
	out := slices.DeleteFunc(slices.Clone(p.Budgets), func(b SpendCap) bool { return b.Period == per })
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
	c.Period = SpendDay
	return budgetWording(checkSpendCap(c))
}

// normalBudgets is bs as kept: one budget a period, the last given, in
// day, week, month order; those that say nothing left out; nil for none.
func normalBudgets(bs []SpendCap) []SpendCap {
	var out []SpendCap
	for _, per := range budgetPeriods {
		var got *SpendCap
		for j := len(bs) - 1; j >= 0; j-- {
			if bs[j].Period == per {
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
	return out
}
