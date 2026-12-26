package usageapi

// The year in review (0x0717_ on X: 「会有2026 recap相关的年度报告吗」): a
// year of the calls the Usage page counts, in one sheet. It is read from
// what the page reads already, on this computer, and sent nowhere: the
// Requests tab's index over the year's days (LedgerPageContext) for its sums
// and the models, agents and providers with the most tokens, and the
// heatmap's days (HeatmapContext) for the days used and the busiest one. A
// day the heatmap's 53 weeks don't reach is read from a picked range of 60
// days or fewer, which the index sums a day each, or an hour each when the
// range is one day (#10721).

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// RecapTop is how many models, agents and providers a recap names.
const RecapTop = 5

// Recap is a year's calls, summed.
type Recap struct {
	Year int `json:"year"`
	// From is the first day of the year with a call, To the last day
	// counted: today in this year, else the year's last; both YYYY-MM-DD
	// in the reader's zone. From is "" when the year has no call.
	From string `json:"from"`
	To   string `json:"to"`
	// Years are this year and the one before it when that one has a call
	// in the heatmap's weeks, newest first: the years a recap is offered of
	Years []int `json:"years"`
	usage.Totals
	// Days is how many days had a call, Busiest the one with the most
	Days    int        `json:"days"`
	Busiest *usage.Day `json:"busiest,omitempty"`
	// The page counts tokens without the cache's, or with them when the
	// reader has it so: the lists are ranked and cut both ways, for a list
	// cut by one lacks a row the other has at its top (#10722)
	RecapLists
	WithCache RecapLists `json:"with_cache"`
}

// RecapLists are the models, agents and providers with the most tokens, the
// most first, at most RecapTop each.
type RecapLists struct {
	Models    []Share `json:"models"`
	Agents    []Share `json:"agents"`
	Providers []Share `json:"providers"`
}

// recapLists are the lists of by, whose own are the most tokens first.
func recapLists(by map[string][]Share) RecapLists {
	top := func(s []Share) []Share { return append([]Share{}, s[:min(len(s), RecapTop)]...) }
	out := RecapLists{Models: top(by["model"]), Agents: top(by["agent"]), Providers: top(by["provider"])}
	// a model's logo is its provider's, as the Overview shows it: the one
	// that served most of its tokens this year (modelAt is the most first)
	for i := range out.Models {
		for _, at := range by["modelAt"] {
			if _, model, _ := strings.Cut(at.ID, "/"); model == out.Models[i].ID {
				out.Models[i].Icon = at.Icon
				break
			}
		}
	}
	return out
}

// recapChunk is the most days one range read for the days before the
// heatmap's: a picked range longer than 60 days is summed a week each.
const recapChunk = 60

// RecapOf is the year's recap of every call the Usage page counts (the
// Overview's All: through magpie, agents' own session files and calls apps
// reported), its days in zone (nil this computer's). A year after this one
// is this one.
func RecapOf(ctx context.Context, year int, zone *time.Location) (Recap, error) {
	if zone == nil {
		zone = usage.Zone("")
	}
	now := usage.Clock().In(zone)
	if year <= 0 || year > now.Year() {
		year = now.Year()
	}
	first := time.Date(year, 1, 1, 12, 0, 0, 0, zone)
	last := time.Date(year, 12, 31, 12, 0, 0, 0, zone)
	if year == now.Year() {
		last = now
	}
	out := Recap{Year: year, To: last.Format(time.DateOnly), Years: []int{now.Year()}, RecapLists: recapLists(nil), WithCache: recapLists(nil)}
	f := usage.Filter{Zone: zone}

	p, ok := usage.RangeOf(first.Format(time.DateOnly), out.To)
	if !ok {
		return out, nil
	}
	l, err := LedgerPageContext(ctx, p, f, 0, 1)
	if err != nil {
		return Recap{}, err
	}
	if err := usage.NotCounted(l.Calls); err != nil {
		return Recap{}, err // not a year with no calls
	}
	out.Totals = l.Totals
	// the ledger's lists count the cache's tokens (usage.Totals.AllTokens)
	out.WithCache = recapLists(l.By)
	for _, shares := range l.By {
		slices.SortFunc(shares, func(a, b Share) int {
			return cmp.Or(cmp.Compare(b.Tokens(), a.Tokens()), cmp.Compare(b.Calls, a.Calls), cmp.Compare(a.ID, b.ID))
		})
	}
	out.RecapLists = recapLists(l.By)

	h, err := HeatmapContext(ctx, f)
	if err != nil {
		return Recap{}, err
	}
	y := strconv.Itoa(year) + "-"
	days := []usage.Day{}
	before := false // a call in the heatmap's weeks before this year
	for _, d := range h.Days {
		if d.Calls > 0 && d.Date < strconv.Itoa(now.Year())+"-" {
			before = true
		}
		if len(d.Date) > len(y) && d.Date[:len(y)] == y && d.Date <= out.To {
			days = append(days, d)
		}
	}
	if before {
		out.Years = append(out.Years, now.Year()-1)
	}
	if year < now.Year() && year != out.Years[len(out.Years)-1] {
		out.Years = append(out.Years, year)
	}
	// the days the heatmap doesn't reach, a range of 60 days at most at a
	// time: each point of its series is a day, or an hour of the one day
	// left over, so points of one date are summed
	if from := first.Format(time.DateOnly); h.From > from {
		var early []usage.Day
		end, _ := time.ParseInLocation(time.DateOnly, h.From, zone)
		end = end.AddDate(0, 0, -1)
		if s := last.Format(time.DateOnly); end.Format(time.DateOnly) > s {
			end = last
		}
		for at := first; at.Format(time.DateOnly) <= end.Format(time.DateOnly); at = at.AddDate(0, 0, recapChunk) {
			to := at.AddDate(0, 0, recapChunk-1)
			if to.Format(time.DateOnly) > end.Format(time.DateOnly) {
				to = end
			}
			rp, ok := usage.RangeOf(at.Format(time.DateOnly), to.Format(time.DateOnly))
			if !ok {
				break
			}
			part, err := LedgerPageContext(ctx, rp, f, 0, 1)
			if err != nil {
				return Recap{}, err
			}
			for _, pt := range part.Series {
				if pt.Calls == 0 {
					continue
				}
				date := pt.Time.In(zone).Format(time.DateOnly)
				if len(early) == 0 || early[len(early)-1].Date != date {
					early = append(early, usage.Day{Date: date})
				}
				d := &early[len(early)-1]
				d.Calls += pt.Calls
				d.Tokens += pt.AllTokens()
				d.Cost += pt.Cost
				d.Unpriced += pt.Unpriced
			}
		}
		days = append(early, days...)
	}
	for i, d := range days {
		if d.Calls == 0 {
			continue
		}
		if out.From == "" {
			out.From = d.Date
		}
		out.Days++
		if out.Busiest == nil || d.Calls > out.Busiest.Calls {
			out.Busiest = &days[i]
		}
	}
	return out, nil
}
