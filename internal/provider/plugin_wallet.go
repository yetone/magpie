package provider

// Whether a plugin's account spends its vendor's wallet past its plan.
// Open Design's Design Plan has a 5 hours and a 7 days window; once one
// is used up, Open Design goes on serving the account and bills the
// request to the account's wallet balance (its preflight's funding
// "wallet", apiWalletEnabled). That is money the user put in for other
// uses, so magpie doesn't spend it unless the user says so: by default
// routing holds such an account at 100% of any window with no cap of its
// own, as a Codex account set not to spend its credits is held
// (codex_credits.go), even when it is the only account or every account
// is used up. The user's other accounts, groups and fallbacks take the
// request, and with none left it is refused with why (cappedError). The
// hold goes by magpie's latest reading, so a request in the minute after
// a window fills may still reach the account.
//
// Set per account (SetSpendsWallet), the account is let spend its wallet
// past the plan: it is then asked once every account with room is used
// up, as before.

import (
	"slices"

	"github.com/yetone/magpie/internal/settings"
)

// walletPastPlan are the plugin providers (PluginProvider) whose vendor
// bills an account's wallet balance once a plan window is used up,
// rather than refusing it there.
var walletPastPlan = map[string]bool{"opendesign": true}

// WalletPastPlan says whether the vendor of the plugin provider id
// bills an account's wallet once its plan's window is used up.
func WalletPastPlan(id string) bool { return walletPastPlan[id] }

func walletKey(id, user string) string { return id + ":" + accountKey(user) }

// SpendsWallet says whether the account user of the plugin provider id
// is let spend its wallet past its plan (WalletPastPlan): false unless
// the user turned it on.
func SpendsWallet(id, user string) bool {
	return accountKey(user) != "" && slices.Contains(settings.Load().PluginSpendsWallet, walletKey(id, user))
}

// SetSpendsWallet lets the account user of the plugin provider id spend
// its wallet past its plan, or not.
func SetSpendsWallet(id, user string, on bool) error {
	k := walletKey(id, user)
	s := settings.Load()
	s.PluginSpendsWallet = slices.DeleteFunc(s.PluginSpendsWallet, func(v string) bool { return v == k })
	if on && accountKey(user) != "" {
		s.PluginSpendsWallet = append(s.PluginSpendsWallet, k)
	}
	return settings.Save(s)
}

// HoldsWallet says whether the account user of p is held at 100% of a
// used-up window so as not to spend its vendor's wallet (HoldCaps).
func HoldsWallet(p Provider, user string) bool {
	id := p.PluginProvider()
	return WalletPastPlan(id) && !SpendsWallet(id, user)
}
