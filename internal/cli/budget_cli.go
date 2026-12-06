package cli

import (
	"fmt"
	"time"

	"github.com/yetone/magpie/internal/provider"
	stats "github.com/yetone/magpie/internal/usage"
)

const budgetUsage = "magpie provider budget <id> [day|week|month <amount>|off]"

// budgetCmd shows, or sets, how much a provider of API keys may spend a
// day, a week or a month, every key and model of it together (#1410): in
// USD as the Usage page prices its calls, or typed in yuan ("¥140"). At
// one, routing takes the provider for used up until that period renews
// (provider/budget.go), as a gateway key's limit holds the key
// (magpie gateway-key limit).
func budgetCmd(rest []string) error {
	if len(rest) != 1 && len(rest) != 3 {
		return fmt.Errorf("%s", budgetUsage)
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if p.Account != nil {
		return fmt.Errorf("%s is a subscription: a budget is for a provider of API keys (an account's cap is a share of its usage windows, magpie provider account-cap)", p.Name)
	}
	if len(rest) == 3 {
		c, err := provider.ParseBudget(rest[1], rest[2])
		if err != nil {
			return err
		}
		if err := provider.SetBudget(p.ID, rest[1], c); err != nil {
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
	for _, b := range bs {
		start, reset := b.Window(now)
		spent, _, ok := stats.ProviderSpent(p.ID, start)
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
	fmt.Println(muted.Render("an estimate: magpie's usage of this computer's calls, at the prices it knows"))
	return nil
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
