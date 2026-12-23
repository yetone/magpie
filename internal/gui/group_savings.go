package gui

import (
	"cmp"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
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
	at   time.Time
	out  map[string]groupSaving
	from savedFrom
}

// groupSavings is groupSaving for every group with a call in the week and
// two or more members of a known price, by id.
func groupSavings(now time.Time) map[string]groupSaving {
	savings.Lock()
	defer savings.Unlock()
	if savings.out != nil && now.Sub(savings.at) >= 0 && now.Sub(savings.at) < savingsKept {
		return savings.out
	}
	dearest := dearNow(now)
	from, ok := savedFromNow(now, dearest)
	if ok && savings.out != nil && savings.from.same(from, now) {
		savings.at = now
		return savings.out
	}
	out := sumSavings(usage.Week.Since(now), usage.Week.Until(now), dearest, nil)
	savings.at, savings.out, savings.from = now, out, from
	return out
}

// savedFrom is what a reading of the savings was made from: the log as it
// stood, the providers, settings and catalog (Stamp), the day, and each
// group's priciest member at its price then. The window's sidebar asks
// for the month's savings each minute on every page, and each reading
// read every call of the month again and priced it (~25 ms of CPU and
// ~5 MB allocated a minute in a live magpie, 13% of all it allocated)
// while nothing had changed: no call, no price, no group. One made from the same is the
// same reading, used again until savedRebuild has gone by, for what a
// Stamp can't see (another app rewriting an account's file).
type savedFrom struct {
	log     uint64
	stamp   provider.Stamp
	day     string
	dearest map[string]dear
	made    time.Time
}

// savedRebuild is how long a reading is used again at most, nothing it is
// made from having changed.
const savedRebuild = 10 * time.Minute

// savedFromNow is what a reading made now is made from, and false when the
// log can't say it is unchanged (not read to its end, or a test's own
// calls): read again then.
func savedFromNow(now time.Time, dearest map[string]dear) (savedFrom, bool) {
	log, known := usage.LogVersion()
	return savedFrom{log: log, stamp: provider.StampNow(), day: now.Format(time.DateOnly), dearest: dearest, made: now}, known
}

// same says a reading made from f gives what one made from now would, and
// isn't older than savedRebuild.
func (f savedFrom) same(now savedFrom, at time.Time) bool {
	if f.made.IsZero() || at.Sub(f.made) < 0 || at.Sub(f.made) >= savedRebuild {
		return false
	}
	if f.log != now.log || f.stamp != now.stamp || f.day != now.day || len(f.dearest) != len(now.dearest) {
		return false
	}
	for id, d := range f.dearest {
		n, ok := now.dearest[id]
		if !ok || !sameDear(d, n) {
			return false
		}
	}
	return true
}

// sameDear says a and b are the same member at the same price.
func sameDear(a, b dear) bool {
	return a.member == b.member && a.name == b.name && a.price.Input == b.price.Input && a.price.Output == b.price.Output &&
		a.price.CacheRead == b.price.CacheRead && a.price.CacheWrite == b.price.CacheWrite &&
		a.price.CacheWrite1h == b.price.CacheWrite1h && a.price.Peak == b.price.Peak && slices.Equal(a.price.Tiers, b.price.Tiers) &&
		slices.EqualFunc(a.peaks, b.peaks, sameDear)
}

// dear is a group's priciest member, "provider/model", at its price now.
type dear struct {
	member string
	price  catalog.Price
	name   string // the group's name
	// peaks are the members of a lower list price that cost more than it
	// in their own peak hours (catalog.Peak), the priciest of each kind of
	// peak: a call made then is weighed against that one, as at. DeepSeek's
	// hours are China's working day, so a group there had most of its calls
	// on such a member said to cost more than its priciest one
	peaks []dear
}

// at is the member of the group a call made at t would have cost the most
// on, at its price at that hour, and whether that is a peak one.
func (d dear) at(t time.Time) (member string, price catalog.Price, peak bool) {
	member, price, peak = d.member, d.price.In(t), d.price.Peak.At(t)
	for _, p := range d.peaks {
		if p.price.Peak.At(t) {
			if pr := p.price.AtPeak(); pricier(pr, price) {
				member, price, peak = p.member, pr, true
			}
		}
	}
	return member, price, peak
}

// dearMembers is the priciest member of each group with two or more
// members of a known price, by its price now, by the group's id.
func dearMembers(now time.Time) map[string]dear {
	dearPasses.Add(1)
	set := settings.Shared()
	dearest := map[string]dear{}
	// each provider's free models, its list built once for all its
	// members in every group: a member holds its provider's value as
	// the provider's entry has it, so one of an id, key and account is
	// the same provider
	type freeKey struct {
		id, key string
		acct    *provider.Account
	}
	frees := map[freeKey]func(string) bool{}
	for _, g := range provider.Groups() {
		_, ms, ok := provider.FindGroup(g.Ref())
		if !ok {
			continue
		}
		priced, best := 0, dear{}
		var peaks []dear // the members with peak hours
		seen := map[string]bool{}
		for _, m := range ms {
			key := m.Provider.ID + "/" + m.Model
			if seen[key] {
				continue
			}
			seen[key] = true
			fk := freeKey{m.Provider.ID, m.Provider.Key, m.Provider.Account}
			free := frees[fk]
			if free == nil {
				free = m.Provider.FreeModels()
				frees[fk] = free
			}
			pr, ok := m.Provider.PriceAtFree(set, m.Model, now, free)
			if !ok || pr.Input == 0 && pr.Output == 0 {
				continue // free, or no price: nothing to weigh
			}
			priced++
			d := dear{member: m.ID, price: pr}
			if len(m.Path) > 0 {
				d.member = m.Path[len(m.Path)-1]
			}
			if pr.Peak != "" {
				peaks = append(peaks, d)
			}
			if priced == 1 || pricier(pr, best.price) {
				best = d
			}
		}
		if priced >= 2 {
			best.name, best.peaks = g.Name, dearerAtPeak(peaks, best.price)
			dearest[g.ID] = best
		}
	}
	return dearest
}

// dearerAtPeak is the priciest of ms for each kind of peak hours, those
// that then cost more than price does at any hour it isn't at its own.
func dearerAtPeak(ms []dear, price catalog.Price) []dear {
	var out []dear
	for _, k := range catalog.Peaks {
		if k == price.Peak {
			continue // in the same hours the priciest stays the priciest
		}
		var top *dear
		for i := range ms {
			if ms[i].price.Peak == k && (top == nil || pricier(ms[i].price, top.price)) {
				top = &ms[i]
			}
		}
		if top != nil && pricier(top.price.AtPeak(), price) {
			out = append(out, *top)
		}
	}
	return out
}

// sumSavings is groupSaving of each group in dearest for its calls from
// since to until (none past it when until is zero; one stamped ahead of
// the period's end is not in it, #10031); each call it counts is given to
// each, if it is not nil, too: a priced one with its price, cost and
// alone, one of no known price with none (p nil).
func sumSavings(since, until time.Time, dearest map[string]dear, each func(id string, r usage.Record, p *catalog.Price, cost, alone float64)) map[string]groupSaving {
	savedPasses.Add(1)
	out := map[string]groupSaving{}
	if len(dearest) == 0 {
		return out
	}
	price := usage.Pricer()
	groupOf := groupsOf{}
	usage.Visit(since, func(r usage.Record) {
		if !until.IsZero() && !r.Time.Before(until) {
			return
		}
		if r.HandedOn || r.IsRejected() || r.Input+r.Output+r.CacheRead+r.CacheWrite == 0 {
			// a try another took over, one never sent, or one that
			// spent nothing (cancelled, refused): no call to weigh
			return
		}
		id, ok := groupOf.of(r.Requested)
		d, dear := dearest[id]
		if !ok || !dear {
			return
		}
		s := out[id]
		s.Member = d.member
		if p := price(r); p != nil {
			_, dearer, _ := d.at(r.Time)
			cost, alone := r.CostAt(*p), r.CostAt(dearer)
			s.Calls++
			s.Cost += cost
			s.Alone += alone
			if each != nil {
				each(id, r, p, cost, alone)
			}
		} else {
			s.Unpriced++
			if each != nil {
				each(id, r, nil, 0, 0)
			}
		}
		out[id] = s
	})
	return out
}

// routingSaving is what every routing group saved over a period, summed:
// what the window's sidebar, the tray panel and the top of the Routing
// groups page say in large type, so what routing is worth is seen as
// magpie opens. Each group is weighed against its own priciest member,
// as its card is (groupSaving).
type routingSaving struct {
	Period   string  `json:"period"`
	Cost     float64 `json:"cost"`
	Alone    float64 `json:"alone"`
	Calls    int     `json:"calls"`
	Unpriced int     `json:"unpriced,omitempty"`
	// Groups are those with a priced call, the most saved first
	Groups []groupSaved `json:"groups"`
	// Days are each day of the period, the oldest first: from the first
	// day with a call for all of it. A day of no call is in it, at 0
	Days []daySaved `json:"days"`
}

type groupSaved struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	groupSaving
	// Daily is the group's own [cost, alone] on each of the period's Days,
	// in their order: the line drawn beside its name and in the chart
	// when it is picked
	Daily [][2]float64 `json:"daily"`
}

type daySaved struct {
	Day   string  `json:"day"` // YYYY-MM-DD, the computer's own day
	Cost  float64 `json:"cost"`
	Alone float64 `json:"alone"`
}

var routingSaved struct {
	sync.Mutex
	at    map[usage.Period]time.Time
	out   map[usage.Period]routingSaving
	proof map[usage.Period]map[string]*savedProof // by group id
	from  map[usage.Period]savedFrom
}

// savedPeriod is the period the request asks for: 7d, 30d or all, and
// 30d for anything else.
func savedPeriod(q string) usage.Period {
	switch p := usage.Period(q); p {
	case usage.Week, usage.Month, usage.All:
		return p
	}
	return usage.Month
}

// routingSavings is routingSaving over p as of now, read again at most
// once a minute (savingsKept).
func routingSavings(now time.Time, p usage.Period) routingSaving {
	routingSaved.Lock()
	defer routingSaved.Unlock()
	out, _ := savedLocked(now, p)
	return out
}

// savedLocked is routingSavings with routingSaved held, and the evidence
// of each group's figure from the same reading (savedProof).
func savedLocked(now time.Time, p usage.Period) (routingSaving, map[string]*savedProof) {
	if out, ok := routingSaved.out[p]; ok {
		if at := routingSaved.at[p]; now.Sub(at) >= 0 && now.Sub(at) < savingsKept {
			return out, routingSaved.proof[p]
		}
	}
	since := p.Since(now)
	// the priciest members as every period and the trace priced them this
	// minute: each period's reading priced every group's members again
	dearest := dearNow(now)
	from, known := savedFromNow(now, dearest)
	if out, ok := routingSaved.out[p]; ok && known && routingSaved.from[p].same(from, now) {
		routingSaved.at[p] = now
		return out, routingSaved.proof[p]
	}
	days := map[string]*daySaved{}
	byGroup := map[string]map[string]*[2]float64{} // id → day → [cost, alone]
	proofs := map[string]*savedProof{}
	first := ""
	per := sumSavings(since, p.Until(now), dearest, func(id string, r usage.Record, pr *catalog.Price, cost, alone float64) {
		proofs[id] = proofs[id].add(r, pr, cost, alone)
		if pr == nil {
			return
		}
		proofs[id].atPeak(r, *pr, dearest[id])
		day := r.Time.In(now.Location()).Format(time.DateOnly)
		d := days[day]
		if d == nil {
			d = &daySaved{Day: day}
			days[day] = d
		}
		d.Cost += cost
		d.Alone += alone
		g := byGroup[id]
		if g == nil {
			g = map[string]*[2]float64{}
			byGroup[id] = g
		}
		gd := g[day]
		if gd == nil {
			gd = &[2]float64{}
			g[day] = gd
		}
		gd[0] += cost
		gd[1] += alone
		if first == "" || day < first {
			first = day
		}
	})
	out := routingSaving{Period: string(p), Groups: []groupSaved{}, Days: []daySaved{}}
	for id, s := range per {
		if pr := proofs[id]; pr != nil {
			pr.done(id, p, dearest[id], s)
		}
		out.Cost += s.Cost
		out.Alone += s.Alone
		out.Calls += s.Calls
		out.Unpriced += s.Unpriced
		if s.Calls > 0 {
			out.Groups = append(out.Groups, groupSaved{ID: id, Name: dearest[id].name, groupSaving: s})
		}
	}
	sort.Slice(out.Groups, func(i, j int) bool {
		a, b := out.Groups[i], out.Groups[j]
		if sa, sb := a.Alone-a.Cost, b.Alone-b.Cost; sa != sb {
			return sa > sb
		}
		return a.ID < b.ID
	})
	// every day from the period's first (all: the first with a call) to
	// today, so the line is drawn over time, not over the days of calls
	start := first
	if !since.IsZero() {
		start = since.In(now.Location()).Format(time.DateOnly)
	}
	if start != "" {
		at, err := time.ParseInLocation(time.DateOnly, start, now.Location())
		today := now.Format(time.DateOnly)
		for ; err == nil; at = at.AddDate(0, 0, 1) {
			day := at.Format(time.DateOnly)
			if day > today {
				break
			}
			if d := days[day]; d != nil {
				out.Days = append(out.Days, *d)
			} else {
				out.Days = append(out.Days, daySaved{Day: day})
			}
		}
	}
	for i := range out.Groups {
		g := &out.Groups[i]
		g.Daily = make([][2]float64, len(out.Days))
		for j, d := range out.Days {
			if v := byGroup[g.ID][d.Day]; v != nil {
				g.Daily[j] = *v
			}
		}
	}
	if routingSaved.out == nil {
		routingSaved.at = map[usage.Period]time.Time{}
		routingSaved.out = map[usage.Period]routingSaving{}
		routingSaved.proof = map[usage.Period]map[string]*savedProof{}
		routingSaved.from = map[usage.Period]savedFrom{}
	}
	if !known {
		from = savedFrom{}
	}
	routingSaved.at[p], routingSaved.out[p], routingSaved.proof[p], routingSaved.from[p] = now, out, proofs, from
	return out, proofs
}

// pricier is whether a costs more than b: by output, which a turn's
// price mostly is once its cache is warm, then by input, then by what its
// cache is read and written at. Of two at one list price, the one with
// peak hours: OpenCode Go bills DeepSeek's models double in them, and
// weighed against the same model elsewhere at one price all day, a group's
// calls there were said to cost more than its priciest member (chen on
// Discord, 12-23).
func pricier(a, b catalog.Price) bool {
	if c := cmp.Or(cmp.Compare(a.Output, b.Output), cmp.Compare(a.Input, b.Input),
		cmp.Compare(a.CacheRead, b.CacheRead), cmp.Compare(a.CacheWrite, b.CacheWrite)); c != 0 {
		return c > 0
	}
	return a.Peak != "" && b.Peak == ""
}

// savedPasses counts sumSavings' reads of the log, for a test.
var savedPasses atomic.Int64

// dearPasses counts dearMembers' passes, for a test.
var dearPasses atomic.Int64

// routeDear is dearMembers kept a minute for the Routing page's trace,
// priced on every poll, a second or two apart (routeAlone), and for each
// period's savings and the groups' (savedLocked, groupSavings): read
// only.
var routeDear struct {
	sync.Mutex
	at time.Time
	m  map[string]dear
}

func dearNow(now time.Time) map[string]dear {
	routeDear.Lock()
	m, at := routeDear.m, routeDear.at
	routeDear.Unlock()
	if m != nil && !now.Before(at) && now.Sub(at) < time.Minute {
		return m
	}
	m = dearMembers(now) // read outside the lock: it reads settings and every group
	routeDear.Lock()
	routeDear.m, routeDear.at = m, now
	routeDear.Unlock()
	return m
}

// routeAlone is what a route's calls would have cost on the priciest
// member of the group its model asked for, each call's own tokens at that
// member's price, as the groups' savings weigh them (sumSavings): the
// Routing stage's coin is what it saved, this less its cost. 0 for a
// route that asked for no group of two priced members, or with a call of
// no known price.
func routeAlone(model string, recs []usage.Record, unpriced int) float64 {
	if unpriced > 0 || len(recs) == 0 {
		return 0
	}
	id, ok := savingGroupOf(model)
	if !ok {
		return 0
	}
	d, ok := dearNow(time.Now())[id]
	if !ok {
		return 0
	}
	sum := 0.0
	for _, r := range recs {
		_, dearer, _ := d.at(r.Time)
		sum += r.CostAt(dearer)
	}
	return sum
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

// groupsOf is savingGroupOf over one pass of the log, each ref read once:
// a log names a few refs in many calls, and reading one reads the groups
// file's stamp (provider.GroupIDOf, for a group listed by another name),
// a stat a call.
type groupsOf map[string]groupOfRef

type groupOfRef struct {
	id string
	ok bool
}

func (g groupsOf) of(req string) (string, bool) {
	if s, hit := g[req]; hit {
		return s.id, s.ok
	}
	id, ok := savingGroupOf(req)
	g[req] = groupOfRef{id, ok}
	return id, ok
}

func groupSavingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/groups/savings", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, groupSavings(usage.Clock()))
	})
	mux.HandleFunc("GET /api/groups/saved", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, routingSavings(usage.Clock(), savedPeriod(r.URL.Query().Get("period"))))
	})
	mux.HandleFunc("GET /api/groups/saved/proof", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		pr, ok := savedProofOf(usage.Clock(), savedPeriod(q.Get("period")), q.Get("group"))
		if !ok {
			http.Error(rw, "no such group's savings in the period", http.StatusNotFound)
			return
		}
		writeJSON(rw, pr)
	})
}
