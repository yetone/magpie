package tui

import (
	"slices"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// usageShown is the cards the Usage page leaves as the app's Overview does
// (onkashiko on X: a card hidden in the app's window still showed
// elsewhere), provider.ShownQuotas, and without their resets when
// Settings' Allowance card details take them off (CardHide "resets",
// Yi_timeL on X), as the app's cards are. Only what is shown.
func usageShown(qs []provider.SubscriptionQuota, s settings.Settings) []provider.SubscriptionQuota {
	qs = provider.ShownQuotas(qs, &s)
	if !slices.Contains(s.CardHide, "resets") {
		return qs
	}
	out := make([]provider.SubscriptionQuota, len(qs))
	for i, q := range qs {
		q.Resets = nil
		out[i] = q
	}
	return out
}
