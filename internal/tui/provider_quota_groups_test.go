package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// g edits a custom provider's quota group in the TUI: Used and Limit are
// asked first, and the rare fields stay folded until Advanced is chosen
// (#8507)
func TestTUIEditsProviderQuotaGroup(t *testing.T) {
	home(t)
	m := press(t, model{w: 140, h: 40}, "2", "g")
	if m.mode != modeAsk || m.ask.input.Placeholder != "a quota group's name" {
		t.Fatalf("g opened %q (mode %v), not the group name", m.ask.input.Placeholder, m.mode)
	}
	m = typeIn(m, "Overseas models")
	m = press(t, m, "enter")
	if m.mode != modeAsk || m.ask.input.Placeholder != "$data.month.used" {
		t.Fatalf("after the name it asked %q (mode %v), not Used", m.ask.input.Placeholder, m.mode)
	}
	m = typeIn(m, "$data.month.used")
	m = press(t, m, "enter")
	if m.mode != modeAsk || m.ask.input.Placeholder != "100" {
		t.Fatalf("after Used it asked %q (mode %v), not Limit", m.ask.input.Placeholder, m.mode)
	}
	m = typeIn(m, "100")
	m = press(t, m, "enter")
	if m.mode != modeAsk || m.ask.input.Placeholder != "advanced fields? yes" {
		t.Fatalf("after Limit it asked %q (mode %v), not the folded fields", m.ask.input.Placeholder, m.mode)
	}
	m = typeIn(m, "yes")
	m = press(t, m, "enter")
	for _, c := range []struct {
		placeholder string
		value       string
	}{
		{"https://relay.example.com/month", "https://relay.example.com/month"},
		{"POST or GET", "POST"},
		{"data.month.resets_at@", "data.month.resets_at@"},
		{"day, week, month, or none", "week"},
		{"sum(data.batches.*.left)", "sum(data.batches.*.left)"},
		{"data.batches.*.expires_at", "data.batches.*.expires_at"},
		{"claude-opus-5-5,gpt-5.5", "claude-opus-5-5,gpt-5.5"},
		{"statistics only? no", "yes"},
		{"80", "80"},
	} {
		if m.mode != modeAsk || m.ask.input.Placeholder != c.placeholder {
			t.Fatalf("asked %q (mode %v), not %q", m.ask.input.Placeholder, m.mode, c.placeholder)
		}
		m = typeIn(m, c.value)
		m = press(t, m, "enter")
	}
	wantFlash(t, m, true, "A quota group Overseas models")
	p, err := provider.Find("a")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.QuotaGroups) != 1 {
		t.Fatalf("quota groups: %+v", p.QuotaGroups)
	}
	g := p.QuotaGroups[0]
	if g.Name != "Overseas models" || g.Used != "$data.month.used" || g.Limit != "100" ||
		g.URL != "https://relay.example.com/month" || g.Method != "POST" ||
		g.Reset != "data.month.resets_at@" || g.Period != "week" || g.RunsOut != "sum(data.batches.*.left)" || g.RunsOutAt != "data.batches.*.expires_at" || !g.StatsOnly || g.Alert != 80 ||
		!slices.Equal(g.Models, []string{"claude-opus-5-5", "gpt-5.5"}) {
		t.Fatalf("saved group: %+v", g)
	}
}

// A bad period is refused in place, with its text kept for a correction,
// and no part of the saved group changes before the correction is accepted.
func TestTUIProviderQuotaGroupRefusesBadAdvancedValue(t *testing.T) {
	home(t)
	if err := provider.Save(provider.Provider{
		ID: "a", Name: "A", Key: "ka", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"},
		QuotaGroups: []provider.QuotaGroup{{Name: "Spend", Used: "50", Limit: "100"}},
	}); err != nil {
		t.Fatal(err)
	}
	m := press(t, model{w: 140, h: 40}, "2", "g")
	m = typeIn(m, "Spend")
	m = press(t, m, "enter")
	m = press(t, m, "enter", "enter")
	m = typeIn(m, "yes")
	m = press(t, m, "enter")
	m = press(t, m, "enter", "enter", "enter")
	m = typeIn(m, "year")
	m = press(t, m, "enter")
	if m.mode != modeAsk || m.ask.input.Placeholder != "day, week, month, or none" || m.ask.input.Value() != "year" {
		t.Fatalf("bad period left ask %q with %q (mode %v)", m.ask.input.Placeholder, m.ask.input.Value(), m.mode)
	}
	if !strings.Contains(m.viewAsk(), "day, week, month") {
		t.Fatalf("bad period is not shown:\n%s", m.viewAsk())
	}
	m = press(t, m, "ctrl+u")
	m = typeIn(m, "week")
	m = press(t, m, "enter", "enter", "enter", "enter", "enter", "enter")
	wantFlash(t, m, true, "A quota group Spend saved")
	if g := mustFindTUI(t, "a").QuotaGroups; len(g) != 1 || g[0].Period != "week" {
		t.Fatalf("corrected period was not saved: %+v", g)
	}
}

// A provider at the 12-group limit refuses a thirteenth at the name step
// instead of dropping it during Save and claiming success.
func TestTUIProviderQuotaGroupRefusesThirteenth(t *testing.T) {
	home(t)
	groups := make([]provider.QuotaGroup, 0, 12)
	for i := 1; i <= 12; i++ {
		groups = append(groups, provider.QuotaGroup{Name: "G" + string(rune('A'+i-1)), Used: "1", Limit: "2"})
	}
	if err := provider.Save(provider.Provider{
		ID: "a", Name: "A", Key: "ka", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"},
		QuotaGroups: groups,
	}); err != nil {
		t.Fatal(err)
	}

	m := press(t, model{w: 140, h: 40}, "2", "g")
	m = typeIn(m, "G13")
	m = press(t, m, "enter")
	if m.mode != modeAsk || m.ask.input.Placeholder != "a quota group's name" || m.ask.input.Value() != "G13" {
		t.Fatalf("thirteenth group left ask %q with %q (mode %v)", m.ask.input.Placeholder, m.ask.input.Value(), m.mode)
	}
	if !strings.Contains(m.viewAsk(), "at most 12") {
		t.Fatalf("thirteenth group is not shown:\n%s", m.viewAsk())
	}
	if got := mustFindTUI(t, "a").QuotaGroups; len(got) != 12 || slices.ContainsFunc(got, func(g provider.QuotaGroup) bool { return g.Name == "G13" }) {
		t.Fatalf("thirteenth group was saved: %+v", got)
	}
}

// A group with the same name created while the TUI asks for a new one is
// not overwritten or followed by a second copy. The save reads the provider
// again after the questions and refuses the now-duplicate name.
func TestTUIProviderQuotaGroupSaveRechecksSameName(t *testing.T) {
	home(t)
	m := press(t, model{w: 140, h: 40}, "2", "g")
	m = typeIn(m, "Race")
	m = press(t, m, "enter")
	m = typeIn(m, "10")
	m = press(t, m, "enter")
	m = typeIn(m, "100")
	m = press(t, m, "enter")
	if m.mode != modeAsk || m.ask.input.Placeholder != "advanced fields? yes" {
		t.Fatalf("not at the final save step: %q (mode %v)", m.ask.input.Placeholder, m.mode)
	}

	p := mustFindTUI(t, "a")
	p.QuotaGroups = append(p.QuotaGroups, provider.QuotaGroup{Name: "Race", Used: "90", Limit: "100"})
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, "enter")
	wantFlash(t, m, false, "Race already exists")
	got := mustFindTUI(t, "a").QuotaGroups
	if len(got) != 1 || got[0].Used != "90" {
		t.Fatalf("interactive same-name group changed: %+v", got)
	}
}

// While the TUI asks for a new group, another surface can fill the last
// slot. The final save must read that state and refuse instead of letting
// NormalQuotaGroups drop the new group and reporting success.
func TestTUIProviderQuotaGroupSaveRechecksCapacity(t *testing.T) {
	home(t)
	groups := make([]provider.QuotaGroup, 0, 12)
	for i := 1; i <= 11; i++ {
		groups = append(groups, provider.QuotaGroup{Name: "G" + string(rune('A'+i-1)), Used: "1", Limit: "2"})
	}
	if err := provider.Save(provider.Provider{
		ID: "a", Name: "A", Key: "ka", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"},
		QuotaGroups: groups,
	}); err != nil {
		t.Fatal(err)
	}

	m := press(t, model{w: 140, h: 40}, "2", "g")
	m = typeIn(m, "G12")
	m = press(t, m, "enter")
	m = typeIn(m, "10")
	m = press(t, m, "enter")
	m = typeIn(m, "100")
	m = press(t, m, "enter")
	if m.mode != modeAsk || m.ask.input.Placeholder != "advanced fields? yes" {
		t.Fatalf("not at the final save step: %q (mode %v)", m.ask.input.Placeholder, m.mode)
	}

	p := mustFindTUI(t, "a")
	p.QuotaGroups = append(p.QuotaGroups, provider.QuotaGroup{Name: "Taken", Used: "1", Limit: "2"})
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, "enter")
	wantFlash(t, m, false, "at most 12")
	got := mustFindTUI(t, "a").QuotaGroups
	if len(got) != 12 || slices.ContainsFunc(got, func(g provider.QuotaGroup) bool { return g.Name == "G12" }) {
		t.Fatalf("capacity race saved the thirteenth group: %+v", got)
	}
}

func mustFindTUI(t *testing.T, id string) provider.Provider {
	t.Helper()
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return *p
}
