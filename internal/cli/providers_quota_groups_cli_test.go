package cli

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// magpie provider set writes every field of a quota group, show lists them,
// and an empty quota.<name>= removes one (#8507)
func TestProviderSetQuotaGroups(t *testing.T) {
	groupsHome(t)
	args := []string{
		"provider", "set", "a",
		"quota.Overseas models.used=$data.month.used",
		"quota.Overseas models.limit=100",
		"quota.Overseas models.url=https://relay.example.com/month",
		"quota.Overseas models.method=POST",
		"quota.Overseas models.reset=data.month.resets_at@",
		"quota.Overseas models.period=week",
		"quota.Overseas models.expiring=sum(data.batches.*.left)",
		"quota.Overseas models.expires=data.batches.*.ends",
		"quota.Overseas models.models=claude-opus-5-5,gpt-5.5,claude-opus-5-5",
		"quota.Overseas models.stats=true",
		"quota.Overseas models.alert=80",
	}
	if _, err := printed(t, func() error { return providerCmd(args) }); err != nil {
		t.Fatal(err)
	}
	p := mustFind(t, "a")
	if len(p.QuotaGroups) != 1 {
		t.Fatalf("quota groups: %+v", p.QuotaGroups)
	}
	g := p.QuotaGroups[0]
	if g.Name != "Overseas models" || g.Used != "$data.month.used" || g.Limit != "100" ||
		g.URL != "https://relay.example.com/month" || g.Method != "POST" ||
		g.Reset != "data.month.resets_at@" || g.Period != "week" || g.RunsOut != "sum(data.batches.*.left)" || g.RunsOutAt != "data.batches.*.ends" || !g.StatsOnly || g.Alert != 80 ||
		!slices.Equal(g.Models, []string{"claude-opus-5-5", "gpt-5.5"}) {
		t.Fatalf("saved group: %+v", g)
	}

	out, err := printed(t, func() error { return showProviderAsking(*mustFind(t, "a"), false) })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Overseas models", "$data.month.used", "100", "https://relay.example.com/month",
		"POST", "data.month.resets_at@", "week", "expiring sum(data.batches.*.left) at data.batches.*.ends", "claude-opus-5-5", "gpt-5.5", "statistics only", "80%",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("show doesn't say %q:\n%s", want, out)
		}
	}

	if _, err := printed(t, func() error {
		return providerCmd([]string{"provider", "set", "a", "quota.OVERSEAS MODELS.limit=150"})
	}); err != nil {
		t.Fatal(err)
	}
	if g := mustFind(t, "a").QuotaGroups; len(g) != 1 || g[0].Name != "Overseas models" || g[0].Limit != "150" {
		t.Fatalf("case-insensitive update: %+v", g)
	}
	if _, err := printed(t, func() error {
		return providerCmd([]string{"provider", "set", "a", "quota.OVERSEAS MODELS.url="})
	}); err != nil {
		t.Fatal(err)
	}
	out, err = printed(t, func() error { return providerCmd([]string{"provider", "show", "a"}) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Overseas models") || !strings.Contains(out, "limit 150") {
		t.Fatalf("provider show doesn't list the group:\n%s", out)
	}
	if _, err := printed(t, func() error {
		return providerCmd([]string{"provider", "set", "a", "quota.OVERSEAS MODELS="})
	}); err != nil {
		t.Fatal(err)
	}
	if g := mustFind(t, "a").QuotaGroups; len(g) != 0 {
		t.Fatalf("removal left %+v", g)
	}
}

// A bad quota group value is refused before anything is written, and --help
// names the form (#8507)
func TestProviderSetQuotaGroupsRefusesBadValues(t *testing.T) {
	groupsHome(t)
	if _, err := printed(t, func() error {
		return providerCmd([]string{"provider", "set", "a", "quota.Spend.used=50", "quota.Spend.limit=100"})
	}); err != nil {
		t.Fatal(err)
	}
	before := mustFind(t, "a").QuotaGroups
	for _, kv := range []string{
		"quota.Bad.used=",
		"quota.Bad.period=year",
		"quota.Bad.stats=maybe",
		"quota.Bad.alert=101",
		"quota.Bad.alert=half",
		"quota.Bad.method=PUT",
		"quota.Bad.unknown=x",
		"quota.Bad=not-empty",
		"quota..used=1",
	} {
		err := providerCmd([]string{"provider", "set", "a", kv})
		if err == nil {
			t.Errorf("%s: accepted", kv)
		}
		if got := mustFind(t, "a").QuotaGroups; !slices.EqualFunc(got, before, func(a, b provider.QuotaGroup) bool {
			return a.Name == b.Name && a.Used == b.Used && a.Limit == b.Limit
		}) {
			t.Errorf("%s changed the saved groups: %+v", kv, got)
		}
	}

	// a valid pair followed by a bad one writes neither
	err := providerCmd([]string{"provider", "set", "a", "quota.New.used=1", "quota.New.period=year"})
	if err == nil {
		t.Fatal("a bad pair after a valid one was accepted")
	}
	if slices.ContainsFunc(mustFind(t, "a").QuotaGroups, func(g provider.QuotaGroup) bool { return g.Name == "New" }) {
		t.Fatal("the valid pair before a refused one was written")
	}

	help := helpFor([]string{"provider", "set", "--help"})
	for _, want := range []string{"quota.<name>.used", "quota.<name>.stats", "quota.<name>="} {
		if !strings.Contains(help, want) {
			t.Errorf("provider set --help doesn't name %q:\n%s", want, help)
		}
	}
}

// `magpie provider show` still shows a provider whose custom id is show;
// the new explicit form is `magpie provider show <id>`.
func TestProviderShowCustomIDKeepsOldEntry(t *testing.T) {
	groupsHome(t)
	if err := provider.Save(provider.Provider{
		ID: "show", Name: "Show provider", Key: "ks", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"},
	}); err != nil {
		t.Fatal(err)
	}
	out, err := printed(t, func() error { return providerCmd([]string{"provider", "show"}) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Show provider") {
		t.Fatalf("provider show lost the custom id:\n%s", out)
	}
}

// A user's own groups are never rewritten (#8507): changing one field of
// one group, or another setting of the provider, leaves every other field
// and every other group as it was saved, the GUI's included.
func TestProviderSetQuotaGroupKeepsTheOthers(t *testing.T) {
	groupsHome(t)
	p := mustFind(t, "a")
	p.QuotaGroups = []provider.QuotaGroup{
		{Name: "Spend", Used: "$data.used", Limit: "$data.limit", URL: "http://127.0.0.1:1/spend", Method: "POST", Reset: "data.reset@", Period: "month", Models: []string{"m"}, Alert: 70},
		{Name: "Opus only", Used: "40%", Models: []string{"claude-opus-5-5"}, StatsOnly: true, Alert: 90},
	}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	before := mustFind(t, "a").QuotaGroups
	if _, err := printed(t, func() error {
		return providerCmd([]string{"provider", "set", "a", "quota.spend.limit=200", "name=Renamed"})
	}); err != nil {
		t.Fatal(err)
	}
	after := mustFind(t, "a").QuotaGroups
	want := slices.Clone(before)
	want[0].Limit = "200"
	if !reflect.DeepEqual(after, want) {
		t.Fatalf("groups after one field:\n%+v\nwant\n%+v", after, want)
	}
	if _, err := printed(t, func() error {
		return providerCmd([]string{"provider", "set", "a", "name=Again"})
	}); err != nil {
		t.Fatal(err)
	}
	if got := mustFind(t, "a").QuotaGroups; !reflect.DeepEqual(got, want) {
		t.Fatalf("groups after a setting that isn't theirs:\n%+v\nwant\n%+v", got, want)
	}
}
