package provider

import "testing"

// A balance a window already tells as its left is the same money twice
// (FrankYa25198244 on X): a quota group's limit less its amount, or a
// wallet window's own. One told apart stays: other money, another
// currency, a figure past the balance's decimals, a percentage window.
func TestBalanceRepeated(t *testing.T) {
	wallet := 300.0
	month := QuotaWindow{Name: "Month", Group: true, Amount: 12.5, Limit: 100, Unit: "USD", Used: 12.5}
	for _, c := range []struct {
		name string
		q    SubscriptionQuota
		want bool
	}{
		{"a group's left", SubscriptionQuota{Balance: "$87.50", Windows: []QuotaWindow{month}}, true},
		{"at its decimals", SubscriptionQuota{Balance: "$87.5", Windows: []QuotaWindow{month}}, true},
		{"a unit-less count", SubscriptionQuota{Balance: "1,200", Windows: []QuotaWindow{{Name: "Premium requests", Amount: 300, Limit: 1500}}}, true},
		{"a wallet window", SubscriptionQuota{Balance: "300", Windows: []QuotaWindow{{Name: "Credits", Balance: &wallet}}}, true},
		{"other money", SubscriptionQuota{Balance: "$20.00", Windows: []QuotaWindow{month}}, false},
		{"another currency", SubscriptionQuota{Balance: "¥87.50", Windows: []QuotaWindow{month}}, false},
		{"past its decimals", SubscriptionQuota{Balance: "$87.52", Windows: []QuotaWindow{month}}, false},
		{"scaled", SubscriptionQuota{Balance: "87.5K credits", Windows: []QuotaWindow{month}}, false},
		{"several amounts", SubscriptionQuota{Balance: "$87.50", BalanceParts: []BalancePart{{Text: "$87.50"}, {Text: "¥3.00"}}, Windows: []QuotaWindow{month}}, false},
		{"a percentage", SubscriptionQuota{Balance: "$60.00", Windows: []QuotaWindow{{Name: "5 hours", Used: 40}}}, false},
		{"failed", SubscriptionQuota{Balance: "$87.50", Error: "401", Windows: []QuotaWindow{month}}, false},
		{"no windows", SubscriptionQuota{Balance: "$87.50"}, false},
		// OpenRouter's $0.00 beside its free models' 50 of 50 (#4599)
		{"requests left", SubscriptionQuota{Balance: "$0.00", Windows: []QuotaWindow{{Name: "Free models", Amount: 50, Limit: 50, Unit: "requests", Used: 100}}}, false},
	} {
		if got := BalanceRepeated(c.q); got != c.want {
			t.Errorf("%s: BalanceRepeated(%q) = %v, want %v", c.name, c.q.Balance, got, c.want)
		}
	}
}
