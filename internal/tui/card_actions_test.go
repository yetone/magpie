package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// The Usage page's a lists the buttons a plugin's cards name; one picked
// runs through the plugin (asking first when the plugin said to: only y
// goes on), the line says what came of it, and nothing runs before.
func TestUsageCardActions(t *testing.T) {
	var ran []string
	was := runCardAction
	t.Cleanup(func() { runCardAction = was })
	runCardAction = func(_ context.Context, p, user, id string) (plugin.ActionResult, error) {
		ran = append(ran, p+"/"+user+" "+id)
		return plugin.ActionResult{URL: "https://fake.example/top-up"}, nil
	}
	m := model{w: 160, h: 60, page: pageUsage}
	m.quotas = []provider.SubscriptionQuota{{Provider: "claude", User: "x@y.z"}}
	if strings.Contains(m.View(), "card actions") {
		t.Fatal("the footer offers card actions with none on the page")
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	if m2 := next.(model); m2.mode == modePick || !strings.Contains(m2.flash, "no card names an action") {
		t.Fatalf("a with no actions: mode %v, flash %q", m2.mode, m2.flash)
	}

	m.quotas = append(m.quotas, provider.SubscriptionQuota{Provider: "fakeco", Name: "FakeCo", User: "a@fake",
		Actions: []plugin.UsageAction{{ID: "use-reset", Label: "Use a banked reset", Confirm: "Spends one banked reset."}, {ID: "top-up", Label: "Top up"}}})
	if v := m.View(); !strings.Contains(v, "card actions") {
		t.Fatalf("no card actions in the footer:\n%s", v)
	}
	if ls := strings.Join(quotaLines(m.quotas, false, false, 160, time.Now()), "\n"); !strings.Contains(ls, "▸ Use a banked reset · Top up") {
		t.Fatalf("the card's line doesn't name its actions:\n%s", ls)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	m = next.(model)
	if m.mode != modePick || len(m.pk.items) != 2 || len(ran) != 0 {
		t.Fatalf("a: mode %v, items %+v, ran %q", m.mode, m.pk.items, ran)
	}
	msg := m.pk.onPick("fakeco/a@fake/top-up")()
	if r, ok := msg.(cardActionMsg); !ok || !r.ok || !strings.Contains(r.text, "Top up") || !strings.Contains(r.text, "https://fake.example/top-up") {
		t.Fatalf("top-up: %#v", msg)
	}
	ask, ok := m.pk.onPick("fakeco/a@fake/use-reset")().(askMsg)
	if !ok || !strings.Contains(ask.a.hint, "Spends one banked reset.") || len(ran) != 1 {
		t.Fatalf("use-reset didn't ask first: %#v, ran %q", ask, ran)
	}
	if f, ok := ask.a.onEnter("n")().(flashMsg); !ok || len(ran) != 1 {
		t.Fatalf("n: %#v, ran %q", f, ran)
	}
	if r, ok := ask.a.onEnter("y")().(cardActionMsg); !ok || !r.ok {
		t.Fatalf("y: %#v", r)
	}
	if got := strings.Join(ran, "|"); got != "fakeco/a@fake top-up|fakeco/a@fake use-reset" {
		t.Fatalf("ran %q", got)
	}
}
