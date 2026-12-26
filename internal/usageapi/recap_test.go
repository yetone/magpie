package usageapi

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// recapHome gives a test a home of its own with no calls, and holds the
// usage clock at now.
func recapHome(t *testing.T, now time.Time) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	old := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = old })
}

// A year's recap (0x0717_ on X) sums that year's calls alone, starts at its
// first day with a call when that is after January 1, names the models,
// agents and providers with the most tokens, and counts the days used and
// the busiest one. A day before the heatmap's 53 weeks is counted too, from
// the index's own sums of a picked range, and so is the year before, which
// it offers once that year has a call.
func TestRecapOfAYear(t *testing.T) {
	zone := time.UTC
	recapHome(t, time.Date(2026, 12, 19, 12, 0, 0, 0, zone))
	at := func(y int, m time.Month, d, hour int) time.Time { return time.Date(y, m, d, hour, 0, 0, 0, zone) }
	call := func(when time.Time, agent, prov, model string, in int) {
		usage.Append(usage.Record{Time: when, Agent: agent, Provider: prov, Model: model, Input: in, Output: 10, Status: 200})
	}
	// 2025: one day in June, out of the heatmap's weeks, and one in
	// December, in them
	call(at(2025, 6, 1, 9), "claude", "deepseek", "deepseek-v4", 100)
	call(at(2025, 12, 30, 9), "claude", "deepseek", "deepseek-v4", 100)
	// 2026: from March 3, its busiest day July 10
	call(at(2026, 3, 3, 9), "claude", "deepseek", "deepseek-v4", 100)
	call(at(2026, 3, 3, 10), "claude", "deepseek", "deepseek-v4", 100)
	for i := range 3 {
		call(at(2026, 7, 10, 9+i), "codex", "openai", "gpt-5.5", 1000)
	}
	call(at(2026, 12, 19, 8), "codex", "openai", "gpt-5.5", 1000)

	r, err := RecapOf(context.Background(), 0, zone)
	if err != nil {
		t.Fatal(err)
	}
	if r.Year != 2026 || r.From != "2026-03-03" || r.To != "2026-12-19" {
		t.Errorf("this year's recap is %d from %q to %q, want 2026 from 2026-03-03 to 2026-12-19", r.Year, r.From, r.To)
	}
	if r.Calls != 6 || r.Input != 4200 || r.Output != 60 {
		t.Errorf("2026 has %d calls, %d in and %d out, want 6, 4200 and 60", r.Calls, r.Input, r.Output)
	}
	if r.Days != 3 || r.Busiest == nil || r.Busiest.Date != "2026-07-10" || r.Busiest.Calls != 3 {
		t.Errorf("2026 used %d days, busiest %+v; want 3, 2026-07-10 with 3 calls", r.Days, r.Busiest)
	}
	ids := func(s []Share) (out []string) {
		for _, x := range s {
			out = append(out, x.ID)
		}
		return out
	}
	if got := ids(r.Models); !slices.Equal(got, []string{"gpt-5.5", "deepseek-v4"}) {
		t.Errorf("2026's models %v, want gpt-5.5 then deepseek-v4", got)
	}
	if got := ids(r.Agents); !slices.Equal(got, []string{"codex", "claude"}) {
		t.Errorf("2026's agents %v, want codex then claude", got)
	}
	if got := ids(r.Providers); !slices.Equal(got, []string{"openai", "deepseek"}) {
		t.Errorf("2026's providers %v, want openai then deepseek", got)
	}
	if r.Providers[0].Name == "" || r.Agents[0].Name == "" {
		t.Errorf("the shares are named: providers %+v, agents %+v", r.Providers, r.Agents)
	}
	// a model has its provider's logo, as on the Overview
	for i, m := range r.Models {
		if want := r.Providers[i].Icon; m.Icon == "" || m.Icon != want {
			t.Errorf("model %s's logo %q, want its provider's %q", m.ID, m.Icon, want)
		}
	}
	if !slices.Equal(r.Years, []int{2026, 2025}) {
		t.Errorf("years offered %v, want 2026 and 2025", r.Years)
	}

	r, err = RecapOf(context.Background(), 2025, zone)
	if err != nil {
		t.Fatal(err)
	}
	if r.Year != 2025 || r.From != "2025-06-01" || r.To != "2025-12-31" || r.Calls != 2 || r.Days != 2 {
		t.Errorf("2025's recap: %d from %q to %q, %d calls on %d days; want 2025 from 2025-06-01 to 2025-12-31, 2 calls on 2 days", r.Year, r.From, r.To, r.Calls, r.Days)
	}
	if r.Busiest == nil || r.Busiest.Date != "2025-06-01" {
		t.Errorf("2025's busiest day %+v, want the first of the two alike, 2025-06-01", r.Busiest)
	}

	// a year to come is this one
	if r, _ := RecapOf(context.Background(), 2030, zone); r.Year != 2026 {
		t.Errorf("a recap of 2030 is of %d, want this year's", r.Year)
	}
}

// A year with no call has no first day, no busiest day and nothing named,
// and offers this year alone.
func TestRecapOfAnEmptyYear(t *testing.T) {
	recapHome(t, time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	r, err := RecapOf(context.Background(), 0, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if r.Calls != 0 || r.From != "" || r.Days != 0 || r.Busiest != nil || len(r.Models) != 0 || !slices.Equal(r.Years, []int{2026}) {
		t.Errorf("an empty year's recap: %+v", r)
	}
}

// A year's days before the heatmap's weeks are read a range at a time, and
// a range of one day comes back an hour each: its hours are one day of the
// recap, not one each (#10721). The heatmap starts 180, 61 and 362 days
// into 2025 here, so the last range has 60 days, one and two.
func TestRecapDayBeforeTheHeatmapIsOneDay(t *testing.T) {
	for _, n := range []int{180, 61, 362} {
		from := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC).AddDate(0, 0, n)
		t.Run(from.Format(time.DateOnly), func(t *testing.T) {
			recapHome(t, from.AddDate(0, 0, 364))
			// three calls in as many hours of the last day before the
			// heatmap's, two on its first
			start := from.AddDate(0, 0, -1)
			for day, calls := range []int{3, 2} {
				for i := range calls {
					usage.Append(usage.Record{Time: start.AddDate(0, 0, day).Add(time.Duration(i) * time.Hour), Agent: "codex", Provider: "openai", Model: "m", Input: 10, Status: 200})
				}
			}
			if h := usage.HeatmapOf(usage.Filter{Zone: time.UTC}); h.From != from.Format(time.DateOnly) {
				t.Fatalf("the heatmap starts %s, want %s for this case", h.From, from.Format(time.DateOnly))
			}
			r, err := RecapOf(context.Background(), 2025, time.UTC)
			if err != nil {
				t.Fatal(err)
			}
			want := start.Format(time.DateOnly)
			if r.Days != 2 || r.From != want || r.Busiest == nil || r.Busiest.Date != want || r.Busiest.Calls != 3 || r.Busiest.Tokens != 30 {
				t.Errorf("%d days from %s, busiest %+v; want 2 from %s, busiest with its 3 calls and 30 tokens", r.Days, r.From, r.Busiest, want)
			}
		})
	}
}
