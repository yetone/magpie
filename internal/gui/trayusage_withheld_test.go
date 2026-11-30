package gui

import (
	"context"
	"strings"
	"testing"
	"time"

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
		if pid == "agy-cli" {
			return "Antigravity CLI", true
		}
		return "", false
	}
	trayTotalSum = func(usage.Period) usage.Totals { return usage.Totals{Calls: 3, Input: 1000, Output: 200} }
	t.Cleanup(func() { trayWithheldCard, trayTotalSum = old, oldSum })

	ids := []string{"agy-cli|a@example.com", "agy-cli|*", "nobody|b@example.com", "usage:today"}
	if err := settings.Save(settings.Settings{TrayUsages: ids, TrayNoCost: true}); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"en", "zh"} {
		cards := trayUsageCards(context.Background(), lang, ids)
		cells, label, tip := trayCardsView(lang, cards, time.Now(), false, false, nil)
		want := "Antigravity CLI: magpie doesn't read its usage: reading it can get the account suspended"
		if lang == "zh" {
			want = "Antigravity CLI: magpie 不读取它的额度：读取可能导致账号被封"
		}
		if n := strings.Count(tip, "Antigravity CLI"); n != 1 || !strings.Contains(tip, want) {
			t.Errorf("%s: tooltip %q, want %q once", lang, tip, want)
		}
		if strings.Contains(tip, "nobody") {
			t.Errorf("%s: a provider magpie reads got the line: %q", lang, tip)
		}
		if len(cells) != 1 || !strings.HasPrefix(label, "Σ") {
			t.Errorf("%s: cells %+v label %q, want magpie's own total alone", lang, cells, label)
		}
	}
}
