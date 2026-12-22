package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	stats "github.com/yetone/magpie/internal/usage"
)

const budgetUsage = "magpie provider budget <id> [day|week|month <amount>|<n> tokens [--cache-reads]|tokens off|off]"

// budgetCmd shows, or sets, how much a provider of API keys may spend a
// day, a week or a month, every key and model of it together (#1410): in
// USD as the Usage page prices its calls, or typed in yuan ("¥140"); or
// how many tokens its calls may use ("100m tokens", or --tokens 100000000),
// counted from the usage log with no price needed, cache reads too with
// --cache-reads. At one, routing takes the provider for used up until that
// period renews (provider/budget.go), whoever asked: a gateway key, an
// agent on this computer with no key. off takes the period's budgets off,
// "tokens off" its budget of tokens alone.
func budgetCmd(rest []string) error {
	if len(rest) == 0 || len(rest) == 2 {
		return fmt.Errorf("%s", budgetUsage)
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if p.Account != nil {
		return fmt.Errorf("%s is a subscription: a budget is for a provider of API keys (an account's cap is a share of its usage windows, magpie provider account-cap)", p.Name)
	}
	if len(rest) > 1 {
		if err := setBudgetArgs(p.ID, rest[1], rest[2:]); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	bs := p.BudgetsOn()
	if len(bs) == 0 {
		fmt.Println(p.Name, muted.Render("· no budget"))
		return nil
	}
	now := time.Now()
	money := false
	for _, b := range bs {
		start, reset := b.Window(now)
		use, ok := stats.ProviderUsed(p.ID, start)
		if b.IsTokens() {
			fmt.Println(tokenBudgetLine(p.Name, b, use, ok, reset))
			continue
		}
		money = true
		spent := use.USD
		amount, cur := b.Amount()
		capText := spendMoney(amount, cur)
		if !ok {
			fmt.Printf("%s · %s %s · %s\n", p.Name, capText, budgetPeriodText(b.Period), "spend unknown: the usage log can't be read, so the provider is held")
			continue
		}
		spentText := spendMoney(spent, "usd")
		left := max(b.USD-spent, 0)
		leftText := spendMoney(left, "usd")
		if cur == "cny" && b.Rate > 0 {
			spentText, leftText = spendMoney(spent*b.Rate, "cny"), spendMoney(left*b.Rate, "cny")
		}
		line := fmt.Sprintf("%s · %s of %s %s · %s left", p.Name, spentText, capText, budgetPeriodText(b.Period), leftText)
		if spent >= b.USD {
			line = fmt.Sprintf("%s · %s of %s %s · used up until %s", p.Name, spentText, capText, budgetPeriodText(b.Period), reset.Format("Jan 2 15:04"))
		}
		fmt.Println(line)
	}
	if money {
		fmt.Println(muted.Render("an estimate: magpie's usage of this computer's calls, at the prices it knows"))
	} else {
		fmt.Println(muted.Render("magpie's usage of the calls it sent the provider, whoever asked"))
	}
	return nil
}

// setBudgetArgs sets the budget of period that args type: an amount of
// money, off (every budget of the period), "<n> tokens", "--tokens <n>"
// or "tokens <n>", either with --cache-reads, or "tokens off".
func setBudgetArgs(id, period string, args []string) error {
	var tokens, cacheReads bool
	var count []string
	for i := 0; i < len(args); i++ {
		switch a := strings.ToLower(args[i]); a {
		case "tokens", "token":
			tokens = true
		case "--tokens", "-tokens":
			if i+1 >= len(args) {
				return fmt.Errorf("--tokens takes a count: %s", budgetUsage)
			}
			tokens = true
			count = append(count, args[i+1])
			i++
		case "--cache-reads", "--cache-read", "-cache-reads":
			cacheReads = true
		default:
			if strings.HasPrefix(a, "--tokens=") {
				tokens = true
				count = append(count, args[i][len("--tokens="):])
				continue
			}
			if strings.HasPrefix(a, "-") && a != "-" {
				return fmt.Errorf("%q is not an option of a budget: %s", args[i], budgetUsage)
			}
			if strings.HasSuffix(a, "tokens") && a != "tokens" {
				tokens = true
			}
			count = append(count, args[i])
		}
	}
	if len(count) != 1 {
		return fmt.Errorf("%s", budgetUsage)
	}
	if !tokens {
		if cacheReads {
			return fmt.Errorf("--cache-reads is for a budget of tokens (%s)", budgetUsage)
		}
		c, err := provider.ParseBudget(period, count[0])
		if err != nil {
			return err
		}
		if c == nil {
			// off takes the period's budgets off, of money and of tokens
			if err := provider.SetTokenBudget(id, period, nil); err != nil {
				return err
			}
		}
		return provider.SetBudget(id, period, c)
	}
	c, err := provider.ParseTokenBudget(period, count[0], cacheReads)
	if err != nil {
		return err
	}
	if c == nil && cacheReads {
		return fmt.Errorf("--cache-reads is for a budget of tokens set, not one taken off")
	}
	return provider.SetTokenBudget(id, period, c)
}

// tokenBudgetLine is a budget of tokens' line: used of it, left, or when
// it renews used up.
func tokenBudgetLine(name string, b provider.SpendCap, use stats.ProviderUse, ok bool, reset time.Time) string {
	limit := provider.TokensText(b.Tokens) + " tokens"
	if b.CacheReads {
		limit += " (cache reads counted)"
	}
	if !ok {
		return fmt.Sprintf("%s · %s %s · use unknown: the usage log can't be read, so the provider is held", name, limit, budgetPeriodText(b.Period))
	}
	used := use.Tokens(b.CacheReads)
	if used >= b.Tokens {
		return fmt.Sprintf("%s · %s of %s %s · used up until %s", name, provider.TokensText(used), limit, budgetPeriodText(b.Period), reset.Format("Jan 2 15:04"))
	}
	return fmt.Sprintf("%s · %s of %s %s · %s left · resets %s", name, provider.TokensText(used), limit, budgetPeriodText(b.Period), provider.TokensText(b.Tokens-used), reset.Format("Jan 2 15:04"))
}

// budgetPeriodText is a budget's period as a line tells it.
func budgetPeriodText(period string) string {
	switch period {
	case provider.SpendWeek:
		return "this week"
	case provider.SpendMonth:
		return "this month"
	}
	return "today"
}
