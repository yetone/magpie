package gui

import (
	"net/http"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// groupTokenDays is how many days a group's card draws its tokens over:
// two weeks, so the last seven are said beside the seven before them.
const groupTokenDays = 14

// priceCalls is the fewest calls of a model that said what they cost in
// credits for its price to be told (groupRate): one call's figure may be
// rounded by its vendor, or be a short reply's floor.
const priceCalls = 3

// groupTokens is each routing group's tokens, day by day, over the last
// groupTokenDays days, oldest first: the input and output of the calls
// that asked for it (group/<id>, a found group's auto/<model>), cache
// traffic aside, as the Usage page and a window's whole (WindowHolds)
// count tokens. A group's card on the Routing page draws them as a small
// chart and says the last seven days' sum, beside what its plans are
// reckoned to have left. A try handed on to another, one never sent and a
// call of no tokens are left out, as the savings leave them.
type groupTokens struct {
	Days   []string           `json:"days"`   // YYYY-MM-DD, the computer's own days
	Groups map[string][]int64 `json:"groups"` // by group id, one a day; only groups with a token
	// Rates is what a token of each group costs in a provider's own
	// credits, by group id, then provider id (groupRate): the card
	// reckons the tokens a window counted in credits has left by it,
	// so two groups on the same accounts, one of a dear model and one of
	// a cheap one, are told apart (chen on Discord). Only providers whose
	// replies said what each call cost (usage.Record.Credits, WorkBuddy's
	// usage.credit) have one.
	Rates map[string]map[string]groupRate `json:"rates,omitempty"`
	// Costs is what a million of each group's tokens cost on a provider
	// at API prices, in US dollars, by group id, then provider id
	// (groupRate, from the calls' own models at usage.APICoster): a
	// window whose whole is told in money (WindowSpend, chen on Discord)
	// has its tokens for the group by it.
	Costs map[string]map[string]groupRate `json:"costs,omitempty"`
}

// groupRate is what a group's tokens cost on one provider, in its plan's
// own credits: each of the group's models on it at what its calls on
// that provider cost over the groupTokenDays days (credits over input
// and output tokens, any group's call or none, so long as priceCalls
// said), weighed by the group's own tokens on that model in those days.
// A group that sent none to the provider's measured models yet weighs
// each of them alike. Models with no measured price are left out of it.
// A group with none of its models measured there is told at what every
// call on the provider cost together (Average), so long as priceCalls
// said: a provider that prices its calls in credits is never reckoned
// from what magpie routed (holds), which leaves use outside magpie out
// (chen in #help). With fewer calls than that, PerM is 0 and the card
// says too few calls said their cost.
type groupRate struct {
	PerM    float64  `json:"perM"`              // credits a million tokens, input and output; 0: too few calls
	Models  []string `json:"models"`            // the models it is of, the most used first
	ByUse   bool     `json:"byUse"`             // weighed by the group's tokens; false: each model alike
	Calls   int      `json:"calls"`             // the calls their prices were read from
	Average bool     `json:"average,omitempty"` // none of Models priced: every model's calls on the provider together
}

var groupTokensRead struct {
	sync.Mutex
	at  time.Time
	out *groupTokens
}

// groupTokenUse is groupTokens as of now, read again at most once a
// minute (savingsKept): the page asks each time it draws the groups.
func groupTokenUse(now time.Time) groupTokens {
	groupTokensRead.Lock()
	defer groupTokensRead.Unlock()
	if o := groupTokensRead.out; o != nil && now.Sub(groupTokensRead.at) >= 0 && now.Sub(groupTokensRead.at) < savingsKept {
		return *o
	}
	out := sumGroupTokens(now)
	groupTokensRead.at, groupTokensRead.out = now, &out
	return out
}

// spent is what a model's calls said they cost (credits over tokens), or
// what they cost at API prices (credits in US dollars).
type spent struct {
	credits float64
	tokens  int64
	calls   int
}

// add counts one call of n tokens that cost credits.
func (s *spent) add(credits float64, n int64) {
	s.credits += credits
	s.tokens += n
	s.calls++
}

// priced is whether s says a price: priceCalls calls or more, of more
// than nothing.
func (s *spent) priced() bool {
	return s != nil && s.calls >= priceCalls && s.tokens > 0 && s.credits > 0
}

// spentOn is what each provider's calls said they cost together, every
// model's (the "" model of prices).
func spentOn(prices map[[2]string]*spent) map[string]*spent {
	out := map[string]*spent{}
	for pm, s := range prices {
		o := out[pm[0]]
		if o == nil {
			o = &spent{}
			out[pm[0]] = o
		}
		o.credits += s.credits
		o.tokens += s.tokens
		o.calls += s.calls
	}
	return out
}

func sumGroupTokens(now time.Time) groupTokens {
	loc := now.Location()
	y, m, d := now.Date()
	first := time.Date(y, m, d-(groupTokenDays-1), 0, 0, 0, 0, loc)
	out := groupTokens{Days: make([]string, groupTokenDays), Groups: map[string][]int64{}}
	index := make(map[string]int, groupTokenDays)
	for i := range groupTokenDays {
		day := time.Date(y, m, d-(groupTokenDays-1)+i, 0, 0, 0, 0, loc).Format(time.DateOnly)
		out.Days[i] = day
		index[day] = i
	}
	renamed := provider.UsageRenames()
	prices := map[[2]string]*spent{} // provider, model → what its calls said they cost
	costs := map[[2]string]*spent{}  // provider, model → what its calls cost at API prices
	costOf := usage.APICoster()
	mix := map[string]map[[2]string]int64{} // group → provider, model → its tokens
	usage.Visit(first, func(r usage.Record) {
		n := int64(r.Input) + int64(r.Output)
		if r.HandedOn || r.IsRejected() || n <= 0 {
			return
		}
		// by who answered, under the id it has now, as a card is
		pm := [2]string{renamed.Own(r.Provider, r.Time), r.Model}
		if r.Credits != nil && *r.Credits >= 0 && r.Status < 400 {
			s := prices[pm]
			if s == nil {
				s = &spent{}
				prices[pm] = s
			}
			s.add(*r.Credits, n)
		}
		if r.Status < 400 {
			if usd, ok := costOf(r); ok {
				s := costs[pm]
				if s == nil {
					s = &spent{}
					costs[pm] = s
				}
				s.credits += usd
				s.tokens += n
				s.calls++
			}
		}
		id, ok := savingGroupOf(r.Requested)
		if !ok {
			return
		}
		if mix[id] == nil {
			mix[id] = map[[2]string]int64{}
		}
		mix[id][pm] += n
		i, ok := index[r.Time.In(loc).Format(time.DateOnly)]
		if !ok {
			return // before the first day, or a clock ahead of today
		}
		days := out.Groups[id]
		if days == nil {
			days = make([]int64, groupTokenDays)
			out.Groups[id] = days
		}
		days[i] += n
	})
	models := groupModels()
	out.Rates = groupRates(models, prices, mix)
	out.Costs = groupRates(models, costs, mix)
	return out
}

// groupModels is each group's models by provider, as routing finds its
// members now (a group in it, its members too), by group id.
func groupModels() map[string]map[string][]string {
	out := map[string]map[string][]string{}
	for _, g := range provider.Groups() {
		_, ms, ok := provider.FindGroup(g.Ref())
		if !ok {
			continue
		}
		by := map[string][]string{}
		for _, m := range ms {
			if !slices.Contains(by[m.Provider.ID], m.Model) {
				by[m.Provider.ID] = append(by[m.Provider.ID], m.Model)
			}
		}
		out[g.ID] = by
	}
	return out
}

// groupRates is groupRate for each group and provider with a model of
// a measured price (priceCalls or more calls that said theirs, of more
// than nothing), else, on a provider some of whose calls said a price,
// the provider's average (or 0, too few): models is each group's models
// by provider, prices what each provider's model's calls said they
// cost, mix each group's own tokens by provider and model.
func groupRates(models map[string]map[string][]string, prices map[[2]string]*spent, mix map[string]map[[2]string]int64) map[string]map[string]groupRate {
	out := map[string]map[string]groupRate{}
	whole := spentOn(prices)
	for id, by := range models {
		for prov, ms := range by {
			type one struct {
				model string
				perM  float64
				calls int
				use   int64
			}
			var has []one
			var use int64
			for _, m := range ms {
				s := prices[[2]string{prov, m}]
				if !s.priced() {
					continue
				}
				o := one{m, s.credits / float64(s.tokens) * 1e6, s.calls, mix[id][[2]string{prov, m}]}
				has = append(has, o)
				use += o.use
			}
			if len(has) == 0 {
				all := whole[prov]
				if all == nil || all.calls == 0 {
					continue // its calls say no price: not a provider of credits
				}
				if out[id] == nil {
					out[id] = map[string]groupRate{}
				}
				r := groupRate{Models: slices.Clone(ms), Calls: all.calls, Average: true}
				if all.priced() {
					r.PerM = all.credits / float64(all.tokens) * 1e6
				}
				out[id][prov] = r
				continue
			}
			sort.SliceStable(has, func(a, b int) bool { return has[a].use > has[b].use })
			r := groupRate{ByUse: use > 0}
			for _, o := range has {
				if r.ByUse {
					r.PerM += o.perM * float64(o.use) / float64(use)
					if o.use == 0 {
						continue // weighs nothing: not one it is of
					}
				} else {
					r.PerM += o.perM / float64(len(has))
				}
				r.Models = append(r.Models, o.model)
				r.Calls += o.calls
			}
			if out[id] == nil {
				out[id] = map[string]groupRate{}
			}
			out[id][prov] = r
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func groupTokensRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/usage/groups", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, groupTokenUse(usage.Clock()))
	})
}
