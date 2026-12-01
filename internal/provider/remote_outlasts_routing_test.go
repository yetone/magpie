package provider

import (
	"encoding/json"
	"testing"
	"time"
)

// #8352: a Remote magpie that tells Routing but not outlasts used to be
// weighed as if every credit left were lost at the reset. The card below
// is the reported shape: the plan's 500 spent, 4,274.4 extra credits left,
// the soonest 1,274.4 ending a day after the reset — but no outlasts field.
func TestRemoteRoutingRequiresToldOutlasts(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 26, 0, 0, time.UTC)
	reset := time.Date(2026, 11, 30, 15, 59, 59, 0, time.UTC)
	runsOut := time.Date(2026, 12, 1, 12, 23, 57, 0, time.UTC)

	var reply struct {
		Data []SubscriptionQuota `json:"data"`
	}
	raw := `{"object":"list","data":[{"provider":"claude","name":"Claude Code","user":"a@x.com","kind":"subscription","windows":[{"name":"Total credits","used":14.512,"resetsAt":"2026-11-30T15:59:59Z","runsOutAt":"2026-12-01T12:23:57Z","runsOut":1274.4,"amount":725.6,"limit":5000,"unit":"credits"}],"routing":[{"span":2592000000000000}]}]}`
	if err := json.Unmarshal([]byte(raw), &reply); err != nil {
		t.Fatal(err)
	}
	old := withRouting(reply.Data)
	if len(old) != 1 {
		t.Fatalf("one card told, got %d", len(old))
	}
	if old[0].routable {
		pace, _ := allowanceOf(old[0].Windows, now).Pace("m", now)
		t.Fatalf("a Remote card with Routing but no outlasts is routable: pace %.3f%%/h, want it left out of routing (~1%%/h with outlasts, ~15%%/h without)", pace)
	}

	// A peer that does tell outlasts is still weighed; zero means that
	// none of what is left outlasts the reset, not that nothing was told.
	card := SubscriptionQuota{Provider: "claude", Name: "Claude Code", User: "a@x.com", Kind: "subscription", Windows: []QuotaWindow{
		{Name: "Total credits", Used: 100 * 725.6 / 5000, Amount: 725.6, Limit: 5000, Unit: "credits",
			ResetsAt: &reset, RunsOutAt: &runsOut, RunsOut: 1274.4, Outlasts: 4274.4},
	}}
	told, err := json.Marshal(ToldRouting([]SubscriptionQuota{card}))
	if err != nil {
		t.Fatal(err)
	}
	var peers []SubscriptionQuota
	if err := json.Unmarshal(told, &peers); err != nil {
		t.Fatal(err)
	}
	got := withRouting(peers)
	if len(got) != 1 || !got[0].routable {
		t.Fatalf("a Remote card that tells outlasts was left out: %+v", got)
	}
	pace, due := allowanceOf(got[0].Windows, now).Pace("m", now)
	t.Logf("the reported card with outlasts told: pace %.3f%%/h by %v", pace, due)
	if pace >= 1.5 || !due.Equal(runsOut) {
		t.Fatalf("pace %.3f%%/h by %v, want <1.5%%/h by %v", pace, due, runsOut)
	}
	zero := card
	zero.Windows = []QuotaWindow{card.Windows[0]}
	zero.Windows[0].Outlasts = 0
	gotZero := withRouting(ToldRouting([]SubscriptionQuota{zero}))
	if len(gotZero) != 1 || !gotZero[0].routable {
		t.Fatalf("a told outlasts of zero was left out: %+v", gotZero)
	}
}

// #8352: a card from a magpie that tells no ToldOutlasts is still weighed
// when none of its windows has credits ending on a day of their own, or
// when one says its Outlasts: only the reported shape is left out, so a
// receiver upgraded before its peer keeps routing by the peer's other
// cards.
func TestRemoteRoutingOlderPeerOtherCardsWeighed(t *testing.T) {
	reset := time.Date(2026, 11, 30, 15, 59, 59, 0, time.UTC)
	runsOut := time.Date(2026, 12, 1, 12, 23, 57, 0, time.UTC)
	plain := SubscriptionQuota{Provider: "codex", Name: "Codex", User: "a@x.com", Kind: "subscription",
		Windows: []QuotaWindow{{Name: "5 hours", Used: 40, ResetsAt: &reset}},
		Routing: []lastWindow{{Span: 5 * time.Hour}}}
	said := SubscriptionQuota{Provider: "workbuddy", Name: "WorkBuddy", User: "a@x.com", Kind: "subscription",
		Windows: []QuotaWindow{{Name: "Total credits", Used: 14.5, Amount: 725.6, Limit: 5000, Unit: "credits",
			ResetsAt: &reset, RunsOutAt: &runsOut, RunsOut: 1274.4, Outlasts: 4274.4}},
		Routing: []lastWindow{{Span: 30 * 24 * time.Hour}}}
	untold := said
	untold.Windows = []QuotaWindow{said.Windows[0]}
	untold.Windows[0].Outlasts = 0
	raw, err := json.Marshal([]SubscriptionQuota{plain, said, untold})
	if err != nil {
		t.Fatal(err)
	}
	var peers []SubscriptionQuota
	if err := json.Unmarshal(raw, &peers); err != nil {
		t.Fatal(err)
	}
	got := withRouting(peers)
	if !got[0].routable {
		t.Errorf("an older peer's card with no credits of their own end is left out of routing")
	}
	if !got[1].routable {
		t.Errorf("an older peer's card that says its outlasts is left out of routing")
	}
	if got[2].routable {
		t.Errorf("an older peer's card whose credits end on their own day, with no outlasts, is weighed")
	}
}
