package gui

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// groupSaving is what a routing group's calls of the last seven days
// cost, beside what the same calls would have cost on its priciest
// member alone: what routing among its members saved, which a group's
// card on the Routing page says (Ramp's router.com shows its users the
// same sum). Both are at list prices, a plan's calls too, as the Usage
// page prices them; a call whose price magpie doesn't know is in
// neither, only counted, and one of no tokens (cancelled, refused) is
// not a call.
type groupSaving struct {
	Cost  float64 `json:"cost"`  // what its priced calls cost
	Alone float64 `json:"alone"` // the same calls at Member's price
	// Member is the priciest of its members now, "provider/model", which
	// Alone is priced at
	Member   string `json:"member"`
	Calls    int    `json:"calls"`              // its calls priced
	Unpriced int    `json:"unpriced,omitempty"` // its calls of no known price
}

// savingsKept is how long one reading of the week is answered again: the
// page asks each time it draws the groups, and a new call or two moves the
// sum by cents.
const savingsKept = time.Minute

var savings struct {
	sync.Mutex
	at  time.Time
	out map[string]groupSaving
}

// groupSavings is groupSaving for every group with a call in the week and
// two or more members of a known price, by id.
func groupSavings(now time.Time) map[string]groupSaving {
	savings.Lock()
	defer savings.Unlock()
	if savings.out != nil && now.Sub(savings.at) >= 0 && now.Sub(savings.at) < savingsKept {
		return savings.out
	}
	set := settings.Shared()
	// the priciest member of each group, by its price now
	type dear struct {
		member string
		price  catalog.Price
	}
	dearest := map[string]dear{}
	for _, g := range provider.Groups() {
		_, ms, ok := provider.FindGroup(g.Ref())
		if !ok {
			continue
		}
		priced, best := 0, dear{}
		seen := map[string]bool{}
		for _, m := range ms {
			key := m.Provider.ID + "/" + m.Model
			if seen[key] {
				continue
			}
			seen[key] = true
			pr, ok := m.Provider.PriceAt(set, m.Model, now)
			if !ok || pr.Input == 0 && pr.Output == 0 {
				continue // free, or no price: nothing to weigh
			}
			priced++
			if priced == 1 || pricier(pr, best.price) {
				best = dear{m.ID, pr}
				if len(m.Path) > 0 {
					best.member = m.Path[len(m.Path)-1]
				}
			}
		}
		if priced >= 2 {
			dearest[g.ID] = best
		}
	}
	out := map[string]groupSaving{}
	if len(dearest) > 0 {
		price := usage.Pricer()
		usage.Visit(usage.Week.Since(now), func(r usage.Record) {
			if r.HandedOn || r.IsRejected() || r.Input+r.Output+r.CacheRead+r.CacheWrite == 0 {
				// a try another took over, one never sent, or one that
				// spent nothing (cancelled, refused): no call to weigh
				return
			}
			id, ok := savingGroupOf(r.Requested)
			d, dear := dearest[id]
			if !ok || !dear {
				return
			}
			s := out[id]
			s.Member = d.member
			if p := price(r); p != nil {
				s.Calls++
				s.Cost += r.CostAt(*p)
				s.Alone += r.CostAt(d.price)
			} else {
				s.Unpriced++
			}
			out[id] = s
		})
	}
	savings.at, savings.out = now, out
	return out
}

// pricier is whether a costs more than b: by output, which a turn's
// price mostly is once its cache is warm, then by input.
func pricier(a, b catalog.Price) bool {
	if a.Output != b.Output {
		return a.Output > b.Output
	}
	return a.Input > b.Input
}

// savingGroupOf is the group id a call asked for, as the gateway logs it
// (group/<id>, a found group's auto/<model>), with the reasoning level an
// agent put after it (":high") and Claude Code's [1m] taken off.
func savingGroupOf(req string) (string, bool) {
	id, ok := provider.GroupIDOf(req)
	if !ok {
		return "", false
	}
	if i := strings.LastIndexByte(id, ':'); i > 0 {
		id = id[:i]
	}
	return id, id != ""
}

func groupSavingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/groups/savings", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, groupSavings(usage.Clock()))
	})
}
