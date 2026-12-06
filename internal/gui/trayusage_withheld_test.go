package gui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// plugins#1761: Antigravity's card was ticked for the menu bar, and when
// magpie stopped reading Antigravity's usage (v0.1.5042) it left the menu
// bar and the tooltip without a word. A ticked card of a provider whose
// usage magpie doesn't read stays in the tooltip, once a provider, saying
// why; it draws no cell, and a card of another provider is unchanged.
func TestTrayWithheldCardSaysWhy(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	old, oldSum := trayWithheldCard, trayTotalSum
	trayWithheldCard = func(pid string) (string, bool) {
		switch pid {
		case "agy-cli":
			return "Antigravity CLI", true
		case "agy-tui":
			return "Antigravity TUI", true
		case "antigravity":
			return "Antigravity Plugin", true
		}
		return "", false
	}
	trayTotalSum = func(usage.Period) usage.Totals { return usage.Totals{Calls: 3, Input: 1000, Output: 200} }
	t.Cleanup(func() { trayWithheldCard, trayTotalSum = old, oldSum })

	ids := []string{"agy-cli|a@example.com", "agy-cli|*", "agy-tui|*", "antigravity|*", "nobody|b@example.com", "usage:today"}
	if err := settings.Save(settings.Settings{TrayUsages: ids, TrayNoCost: true}); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"en", "zh"} {
		cards := trayUsageCards(context.Background(), lang, ids)
		cells, label, tip := trayCardsView(lang, cards, time.Now(), false, false, nil)
		// agy-cli's and agy-tui's usage is read when the user refreshes
		// it (#1824); the withdrawn Antigravity plugin's never
		want := "Antigravity CLI: magpie reads its usage only when you refresh it"
		tui := "Antigravity TUI: magpie reads its usage only when you refresh it"
		withheld := "Antigravity Plugin: magpie doesn't read its usage: reading it can get the account suspended"
		if lang == "zh" {
			want = "Antigravity CLI: magpie 只在你刷新时读取它的额度"
			tui = "Antigravity TUI: magpie 只在你刷新时读取它的额度"
			withheld = "Antigravity Plugin: magpie 不读取它的额度：读取可能导致账号被封"
		}
		if n := strings.Count(tip, "Antigravity CLI"); n != 1 || !strings.Contains(tip, want) {
			t.Errorf("%s: tooltip %q, want %q once", lang, tip, want)
		}
		if n := strings.Count(tip, "Antigravity TUI"); n != 1 || !strings.Contains(tip, tui) {
			t.Errorf("%s: tooltip %q, want %q once", lang, tip, tui)
		}
		if n := strings.Count(tip, "Antigravity Plugin"); n != 1 || !strings.Contains(tip, withheld) {
			t.Errorf("%s: tooltip %q, want %q once", lang, tip, withheld)
		}
		if strings.Contains(tip, "nobody") {
			t.Errorf("%s: a provider magpie reads got the line: %q", lang, tip)
		}
		if len(cells) != 1 || !strings.HasPrefix(label, "Σ") {
			t.Errorf("%s: cells %+v label %q, want magpie's own total alone", lang, cells, label)
		}
	}
}

// agy-cli's card with no reading yet (none kept, none asked for) says in
// the tray's words that it is read when the user refreshes it; a card of
// another provider, and agy-cli's with a reading, keep theirs.
func TestTrayNotAskedSaysWhen(t *testing.T) {
	notYet := provider.SubscriptionQuota{Provider: provider.AgyCLIID, Name: "Antigravity CLI", User: "a@example.com", Error: provider.ErrUsageNotAsked.Error()}
	read := provider.SubscriptionQuota{Provider: provider.AgyCLIID, Name: "Antigravity CLI", User: "b@example.com", Plan: "Pro"}
	other := provider.SubscriptionQuota{Provider: "codex", Name: "Codex", Error: provider.ErrUsageNotAsked.Error()}
	in := []provider.SubscriptionQuota{notYet, read, other}
	got := trayNotAsked("zh", in)
	if got[0].Error != "magpie 只在你刷新时读取它的额度" || got[1].Error != "" || got[2].Error != other.Error {
		t.Fatalf("%+v", got)
	}
	if in[0].Error != notYet.Error {
		t.Fatal("the cards given were changed in place")
	}
}
