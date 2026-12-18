package gui

import (
	"context"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// A card ticked or unticked under Settings › Allowances in the menu bar
// took seconds to show or go: the menu bar was drawn only after every
// vendor had been read again (up to the read's 15s), and after a read
// under way had ended. The tick is drawn at once from what the vendors
// said last, asking none of them; the read that follows confirms it.
func TestTrayTickDrawnFromLastReading(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Save(settings.Settings{}); err != nil {
		t.Fatal(err)
	}
	oldAsk, oldSum := trayAsk, trayTotalSum
	trayTotalSum = func(usage.Period) usage.Totals { return usage.Totals{} }
	trayKept.Lock()
	oldAll, oldOK := trayKept.all, trayKept.ok
	trayKept.all, trayKept.ok = nil, false
	trayKept.Unlock()
	t.Cleanup(func() {
		trayAsk, trayTotalSum = oldAsk, oldSum
		trayKept.Lock()
		trayKept.all, trayKept.ok = oldAll, oldOK
		trayKept.Unlock()
	})
	asked := 0
	trayAsk = func(context.Context) []provider.SubscriptionQuota {
		asked++
		return []provider.SubscriptionQuota{
			{Provider: "claude", Name: "Claude", User: "a@example.com", Windows: []provider.QuotaWindow{{Name: "5 hours", Used: 40}}},
			{Provider: "kimi", Name: "Kimi", Windows: []provider.QuotaWindow{{Name: "Weekly", Used: 10}}},
		}
	}
	names := func(cards []provider.SubscriptionQuota) (out []string) {
		for _, q := range cards {
			out = append(out, trayCardID(q))
		}
		return out
	}

	// nothing read yet: a vendor's card can't be drawn without asking,
	// magpie's own totals can
	if _, ok := trayPickedNow("en", []string{"kimi"}); ok {
		t.Fatal("a vendor's card drawn before anything was read")
	}
	if _, ok := trayPickedNow("en", []string{"usage:today"}); !ok {
		t.Fatal("magpie's own total waited for a vendor's reading")
	}

	// the loop's read, with Claude ticked
	if got := names(trayUsageCards(context.Background(), "en", []string{"claude|a@example.com"})); len(got) != 1 || got[0] != "claude|a@example.com" || asked != 1 {
		t.Fatalf("read: %v, asked %d", got, asked)
	}
	// Kimi ticked: drawn at once, no vendor asked
	cards, ok := trayPickedNow("en", []string{"claude|a@example.com", "kimi"})
	if got := names(cards); !ok || len(got) != 2 || got[1] != "kimi" {
		t.Fatalf("ticked: %v %v", got, ok)
	}
	// Claude unticked: gone at once
	cards, ok = trayPickedNow("en", []string{"kimi"})
	if got := names(cards); !ok || len(got) != 1 || got[0] != "kimi" {
		t.Fatalf("unticked: %v %v", got, ok)
	}
	if asked != 1 {
		t.Fatalf("a tick asked the vendors %d times, want none", asked-1)
	}
}
