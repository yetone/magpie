package gui

import (
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// agyPools is an agy plugin's Antigravity card (packages/agy-tui
// parseUsageReport): each model's window in its pool, reading the pool's
// most used bucket, then each pool's 7 days and 5 hours, set aside.
func agyPools() provider.SubscriptionQuota {
	week, five := 7*24*time.Hour, 5*time.Hour
	q := provider.SubscriptionQuota{Provider: "agy", Name: "Antigravity", User: "someone@gmail.com"}
	for _, m := range []struct{ name, id, family, pool string }{
		{"Claude Opus 5.5", "claude-opus-5-5", "Claude", "Claude & GPT"},
		{"Claude Sonnet 5.5", "claude-sonnet-5-5", "Claude", "Claude & GPT"},
		{"Gemini 3.8 Flash", "gemini-3.8-flash", "Gemini", "Gemini"},
		{"Gemini 4 Hydrogen", "gemini-4-hydrogen", "Gemini", "Gemini"},
		{"Gemini 4 Helium", "gemini-4-helium", "Gemini", "Gemini"},
		{"Gemini 4 Neon", "gemini-4-neon", "Gemini", "Gemini"},
	} {
		used := 12.0
		if m.pool != "Gemini" {
			used = 40
		}
		q.Windows = append(q.Windows, provider.QuotaWindow{Name: m.name, Model: m.id, Family: m.family, Pool: m.pool, Used: used, Span: week})
	}
	q.Windows = append(q.Windows,
		provider.QuotaWindow{Name: "7 days", Pool: "Claude & GPT", Used: 40, Span: week, Aside: true},
		provider.QuotaWindow{Name: "5 hours", Pool: "Claude & GPT", Used: 20, Span: five, Aside: true},
		provider.QuotaWindow{Name: "7 days", Pool: "Gemini", Used: 12, Span: week, Aside: true},
		provider.QuotaWindow{Name: "5 hours", Pool: "Gemini", Used: 3, Span: five, Aside: true})
	return q
}

// Antigravity counts its quota by pool, and a model's window there is its
// pool's most used one: Settings offers the pools' windows alone, not two
// Claude and four Gemini models beside them (Goodwu on Discord). Each pool
// can still be picked alone, and the card shows what was picked.
func TestTrayPoolsOfferNoModelMirrors(t *testing.T) {
	q := agyPools()
	out := withTrayKinds([]provider.SubscriptionQuota{q})
	var kinds []string
	for _, w := range out[0].Windows {
		if w.TrayKind != "" {
			if w.Model != "" {
				t.Errorf("a model's window mirroring its pool is offered: %+v", w)
			}
			kinds = append(kinds, w.TrayKind)
		}
	}
	want := []string{"7d:claude & gpt · 7 days", "5h:claude & gpt · 5 hours", "7d:gemini · 7 days", "5h:gemini · 5 hours"}
	if !slices.Equal(kinds, want) {
		t.Fatalf("kinds %q, want %q", kinds, want)
	}
	now := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	if cells, _, _ := trayCardsView("en", []provider.SubscriptionQuota{q}, now, false, false, map[string][]string{"agy": {"7d:gemini · 7 days"}}); len(cells) != 1 || !slices.Equal(cells[0].Rows, []string{"12%"}) {
		t.Fatalf("the Gemini pool's week alone: %+v", cells)
	}
	// a model's window with no pool window beside it is still offered
	q.Windows = slices.DeleteFunc(q.Windows, func(w provider.QuotaWindow) bool { return w.Model == "" })
	n := 0
	for _, w := range withTrayKinds([]provider.SubscriptionQuota{q})[0].Windows {
		if w.TrayKind != "" {
			n++
		}
	}
	if n < 2 {
		t.Fatalf("with no pool window, the models' windows are not offered (%d)", n)
	}
}
