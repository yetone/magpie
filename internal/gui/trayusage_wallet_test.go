package gui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Kimi Code's booster (加油包) is a wallet window set aside beside the plan's
// windows. The menu bar's tooltip says what is left on it, as the panel's
// card does under its rings (apple_test_src on X: it showed only on the
// Usage page); the label stays the plan's percent.
func TestTrayTipSaysWalletLeft(t *testing.T) {
	now := time.Now()
	r5, r7 := now.Add(2*time.Hour), now.Add(72*time.Hour)
	left := 98.5
	q := provider.SubscriptionQuota{Provider: "kimi-code", Name: "Kimi Code", User: "k@example.com", Windows: []provider.QuotaWindow{
		{Name: "5 hours", Used: 30, ResetsAt: &r5, Span: 5 * time.Hour},
		{Name: "Week", Used: 50, ResetsAt: &r7, Span: 7 * 24 * time.Hour},
		{Name: "Extra usage", Balance: &left, Unit: "CNY", Aside: true},
	}}
	label, tip := trayCardText("en", q, now, false, false, nil)
	if label != "30% · 50%" {
		t.Fatalf("label: %q", label)
	}
	if !strings.Contains(tip, "\nExtra usage 98.5 CNY left") {
		t.Fatalf("en tip: %q", tip)
	}
	_, tip = trayCardText("zh", q, now, false, false, nil)
	if strings.Contains(tip, "Extra usage") || !strings.Contains(tip, "剩余 98.5") {
		t.Fatalf("zh tip: %q", tip)
	}
}

// A wallet the plugin words itself (#9532, a balance with no total whose
// name says it is what is left) says those words in the tooltip, as its
// card does, in every language.
func TestTrayTipSaysWalletInItsOwnWords(t *testing.T) {
	now := time.Now()
	left := 10996.0
	q := provider.SubscriptionQuota{Provider: "musicbuddy-plugin", Name: "MusicBuddy", User: "m", Windows: []provider.QuotaWindow{
		{Name: "积分", Balance: &left, BalanceText: "10,996"},
	}}
	for _, lang := range []string{"en", "zh"} {
		for _, left := range []bool{false, true} {
			label, tip := trayCardText(lang, q, now, left, false, nil)
			// a wallet-only card says its figure, never a share it wasn't
			// sent (#9606: "0%" and "积分 0% used")
			if label != "10,996" {
				t.Errorf("%s left=%v label: %q", lang, left, label)
			}
			if tip != "MusicBuddy\n积分 10,996" {
				t.Errorf("%s left=%v tip: %q", lang, left, tip)
			}
		}
	}
}

// A wallet window that isn't set aside is no window of the plan: alone
// on its card the menu bar says what is left on it, and beside a plan's
// windows it adds no "0%" to them, in the label, the tooltip or the
// choices Settings offers (#9606).
func TestTrayWalletIsNoShareUsed(t *testing.T) {
	now := time.Now()
	r5 := now.Add(2 * time.Hour)
	left := 12.5
	alone := provider.SubscriptionQuota{Provider: "pts-plugin", Name: "Points", User: "p", Windows: []provider.QuotaWindow{
		{Name: "Credits", Balance: &left, Unit: "USD"},
	}}
	label, tip := trayCardText("en", alone, now, false, false, nil)
	if label != "12.5 USD" || tip != "Points\nCredits 12.5 USD left" {
		t.Errorf("alone: label %q, tip %q", label, tip)
	}
	// a card's own balance comes first, its wallet under it in the
	// tooltip, and a wallet only set aside still makes no card of its own
	own := alone
	own.Balance = "$3.00"
	if label, tip := trayCardText("en", own, now, false, false, nil); label != "$3.00" || tip != "Points · $3.00\nCredits 12.5 USD left" {
		t.Errorf("own balance: label %q, tip %q", label, tip)
	}
	// a wallet set aside beside one that isn't is said in the tooltip,
	// not in the label
	extra := 7.0
	mixed := alone
	mixed.Windows = []provider.QuotaWindow{
		{Name: "Credits", Balance: &left, Unit: "USD"},
		{Name: "Booster", Balance: &extra, Unit: "USD", Aside: true},
	}
	if label, tip := trayCardText("en", mixed, now, false, false, nil); label != "12.5 USD" || tip != "Points\nCredits 12.5 USD left\nBooster 7 USD left" {
		t.Errorf("mixed: label %q, tip %q", label, tip)
	}
	aside := alone
	aside.Windows = []provider.QuotaWindow{{Name: "Credits", Balance: &left, Unit: "USD", Aside: true}}
	if label, tip := trayCardText("en", aside, now, false, false, nil); label != "" || tip != "" {
		t.Errorf("aside: label %q, tip %q", label, tip)
	}
	beside := provider.SubscriptionQuota{Provider: "pts-plugin", Name: "Points", User: "p", Windows: []provider.QuotaWindow{
		{Name: "5 hours", Used: 30, ResetsAt: &r5, Span: 5 * time.Hour},
		{Name: "Credits", Balance: &left, Unit: "USD"},
	}}
	label, tip = trayCardText("en", beside, now, false, false, nil)
	if label != "30%" || strings.Contains(tip, "Credits 0%") || !strings.Contains(tip, "\nCredits 12.5 USD left") {
		t.Errorf("beside: label %q, tip %q", label, tip)
	}
	var kinds []string
	for _, c := range trayChoices(beside) {
		kinds = append(kinds, c.kind)
	}
	if !slices.Equal(kinds, []string{"5h"}) {
		t.Errorf("beside: choices %q", kinds)
	}
}
