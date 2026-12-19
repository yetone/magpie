package usage

// What a window holds in money, where its vendor tells only a share used
// (chen on Discord: OpenCode Go's and Command Code's plans had their
// Routing Tokens row say "not reckoned yet" for good). The share falls as
// the account spends, at what looks like the vendor's own prices, so the
// whole is what magpie spent through it, at API prices, over how far the
// share fell meanwhile: read stretch by stretch between the window's kept
// readings (provider.QuotaHistories) since it last started again, a fall
// with no call of magpie's in it left out as use outside magpie. It is
// told only where the readings bear it out: enough of them, a fall large
// enough for a rounded percent, little use outside magpie, and the fall
// following the spend along the way, not only from end to end.

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

const (
	// spendReadings is the fewest readings since the window started again
	// that its spend is reckoned from, and spendStretches the fewest
	// stretches in which magpie's spend and the share's fall met: the
	// fall's line through them is judged by them
	spendReadings  = 5
	spendStretches = 3
	// spendMoved is the least fall of the share, in points, reckoned
	// from: a percent the vendor rounds is 1 point either way
	spendMoved = 10.0
	// spendOutside is the most of the fall that may be use outside magpie
	spendOutside = 0.2
	// spendFit is the least R² of the fall on the spend, and spendDrift
	// how far the line's whole may be from the end-to-end one
	spendFit, spendSure = 0.85, 0.95
	spendDrift          = 0.3
	// spendShort is the longest window not reckoned: a window of a few
	// hours rolls, its share coming back as it goes
	spendShort = 5 * time.Hour
	// spendKept is how far back the readings are asked for: all that
	// history keeps
	spendKept = 45 * 24 * time.Hour
	// spendGap is the longest stretch with no fall that a fit runs on
	// across, and spendRegime how many times dearer or cheaper a token
	// of a stretch's calls may be than one of those before it: past
	// either, a cycle whose whole doesn't fit is fitted again from there
	// (chen in #help: an OpenCode Go month of deepseek-v4.1-flash, nine
	// days with none, then minimax-m4 at six times its price a token)
	spendGap    = 24 * time.Hour
	spendRegime = 3.0
)

// tokenUnit is whether a window's unit is tokens.
func tokenUnit(unit string) bool {
	u := strings.ToLower(strings.TrimSpace(unit))
	return u == "token" || u == "tokens"
}

// spendCall is one of magpie's calls a window counted: when, its cost at
// API prices and its tokens (input and output), or priced false.
type spendCall struct {
	at     time.Time
	cost   float64
	tokens int64
	priced bool
}

// spendWin is a window whose spend is reckoned: card q's window w, its
// account as the log names calls (provider, lowercased user), and the
// readings of its current cycle, oldest first.
type spendWin struct {
	q, w  int
	acct  string
	pts   []provider.QuotaPoint
	why   string
	calls []spendCall
}

// spendPlan is the windows of qs whose spend is reckoned, before the log
// is read: each one's readings, and a reason already where the readings
// alone rule it out.
type spendPlan struct {
	slots  []*spendWin
	byAcct map[string][]*spendWin
	// sole is a provider whose only card has no user (a plan's one key,
	// PlanQuotas): each of its calls is that card's, whatever key name
	// it was logged under
	sole map[string]bool
	// owns is each provider's own model ids, read once (#8661)
	owns   map[string]func(string) string
	keys   acctKeys   // see's account key, made once an account
	counts callCounts // see's CountsCall, once a window and model
}

// spendCandidate is whether w of card q is one whose spend is tried: no
// whole told by Holds, for want of a user on the card (a provider's
// only key), a reset clock or the log reaching back to its start, and
// none of what makes a window's whole never told (holdsBounds).
func spendCandidate(q provider.SubscriptionQuota, w provider.QuotaWindow, at time.Time, first time.Time) bool {
	if q.Error != "" || q.From != "" || paidApart(q) {
		return false
	}
	// a window counted in tokens is counted, not reckoned; one counted
	// in credits is reckoned too, for a group whose calls don't say what
	// they cost in them (Command Code's, chen in #help): the Routing page
	// counts by the credits where they do (WorkBuddy's)
	if w.Limit > 0 && tokenUnit(w.Unit) || w.Unlimited || w.Text || w.Aside || w.Family != "" || w.Pool != "" || w.Balance != nil || w.NotReadSince != nil || math.IsNaN(w.Used) {
		return false
	}
	if w.ResetsAt != nil && !w.ResetsAt.After(at) {
		return false // read before its reset, which has passed
	}
	start, _, why := holdsBounds(q, w, at)
	switch why {
	case "-":
		return q.User == "" // the bounds are fine, the account isn't named
	case provider.HoldsNoClock, provider.HoldsNoSpan:
		return true
	case "":
		return first.IsZero() || first.After(start) // HoldsBeforeLog
	}
	return false
}

// planSpends is the windows of qs whose spend is tried, with their
// readings from hist (provider.QuotaHistories); first is the log's first
// call of magpie's own.
func planSpends(qs []provider.SubscriptionQuota, now, first time.Time, hist func(prov string) []provider.QuotaHistory) *spendPlan {
	p := &spendPlan{byAcct: map[string][]*spendWin{}, sole: map[string]bool{}}
	cards := map[string]int{}
	for _, q := range qs {
		if q.From == "" {
			cards[q.Provider]++
		}
	}
	lines := map[string]map[string][]provider.QuotaPoint{} // provider → account and window → readings
	for i, q := range qs {
		if q.User == "" && cards[q.Provider] != 1 {
			continue // which key's calls are its own isn't known
		}
		at := readAtOf(q, now)
		for j, w := range q.Windows {
			if !spendCandidate(q, w, at, first) {
				// a balance of its own beside its windows is why one that
				// would be tried isn't, said as the holds say it: a key's
				// card (ClinePass) tells no holds to say it for it
				if bare := q; paidApart(q) {
					if bare.Balance = ""; spendCandidate(bare, w, at, first) {
						p.slots = append(p.slots, &spendWin{q: i, w: j, why: provider.SpendBalance})
					}
				}
				continue
			}
			s := &spendWin{q: i, w: j, acct: q.Provider + "\x00" + strings.ToLower(q.User)}
			p.slots = append(p.slots, s)
			if span := provider.WindowSpan(w); span > 0 && span <= spendShort {
				s.why = provider.SpendShort
				continue
			}
			if lines[q.Provider] == nil {
				lines[q.Provider] = map[string][]provider.QuotaPoint{}
				for _, h := range hist(q.Provider) {
					for _, l := range h.Lines {
						lines[q.Provider][h.Provider+"\x00"+strings.ToLower(h.User)+"\x00"+l.Name] = l.Points
					}
				}
			}
			s.pts = cycleReadings(lines[q.Provider][s.acct+"\x00"+w.LineName()], w, at)
			if why := spendReadingsWhy(s.pts); why != "" {
				s.why = why
				continue
			}
			if q.User == "" {
				p.sole[q.Provider] = true
			}
			p.byAcct[s.acct] = append(p.byAcct[s.acct], s)
		}
	}
	return p
}

// cycleReadings is the readings of w's current cycle among pts (its
// line's, oldest first), with the card's own reading of it, at, after
// them when newer: those since the last that started the window again.
// A reading past its own reset says nothing of the window then.
func cycleReadings(pts []provider.QuotaPoint, w provider.QuotaWindow, at time.Time) []provider.QuotaPoint {
	var out []provider.QuotaPoint
	for _, p := range pts {
		if p.ResetsAt != nil && !p.ResetsAt.After(p.At) {
			continue
		}
		out = append(out, p)
	}
	if n := len(out); n == 0 || out[n-1].At.Before(at) {
		p := provider.QuotaPoint{At: at, Left: max(0, 100-w.Used), ResetsAt: w.ResetsAt}
		if p.ResetsAt == nil && w.ResetSecs > 0 {
			end := at.Add(time.Duration(w.ResetSecs) * time.Second)
			p.ResetsAt = &end
		}
		if p.ResetsAt == nil && w.Limit > 0 && !math.IsInf(w.Limit, 0) {
			p.Limit = w.Limit
		}
		out = append(out, p)
	}
	start := 0
	for i := 1; i < len(out); i++ {
		if out[i].StartsCycleAfter(out[i-1]) && !topUp(out[i-1], out[i]) {
			start = i
		}
	}
	return inAmounts(out[start:])
}

// topUp is whether b, read after a, is a window with no reset given more,
// both readings telling its whole: credits granted to a pool (a Meoo
// account's 2,000 a day, Raccoon's 300 a day that each lapse after a
// week, chen on Discord), not a window started again. What a credit
// costs stays, so the readings before it are still ones to reckon from,
// once both are told in credits (inAmounts).
func topUp(a, b provider.QuotaPoint) bool {
	return a.ResetsAt == nil && b.ResetsAt == nil && a.Limit > 0 && b.Limit > 0
}

// inAmounts is pts with each reading's Left a percent of the last one's
// whole, where they tell theirs: what was left in credits, so a fall
// across a grant that changed the whole is what was spent. A reading
// kept before wholes were (no Limit) takes the next one's.
func inAmounts(pts []provider.QuotaPoint) []provider.QuotaPoint {
	n := len(pts)
	if n == 0 || pts[n-1].Limit <= 0 {
		return pts
	}
	out := slices.Clone(pts)
	whole, now := 0.0, pts[n-1].Limit
	for i := n - 1; i >= 0; i-- {
		if out[i].Limit > 0 {
			whole = out[i].Limit
		}
		out[i].Left = out[i].Left * whole / now
	}
	return out
}

// spendReadingsWhy is why pts can't be reckoned from whatever magpie
// spent: too few of them, or a fall too small.
func spendReadingsWhy(pts []provider.QuotaPoint) string {
	if len(pts) < spendReadings {
		return provider.SpendFew
	}
	moved := 0.0
	for i := 1; i < len(pts); i++ {
		moved += max(0, pts[i-1].Left-pts[i].Left)
	}
	if moved < spendMoved {
		return provider.SpendStill
	}
	return ""
}

// since is the earliest reading a window waiting on the log has: its
// calls from then on are the ones read.
func (p *spendPlan) since() (time.Time, bool) {
	var since time.Time
	found := false
	for _, ss := range p.byAcct {
		for _, s := range ss {
			if t := s.pts[0].At; !found || t.Before(since) {
				since, found = t, true
			}
		}
	}
	return since, found
}

// see takes one call from the log for the windows it counts in: the
// card's provider's (by the id it has now), answered by its account, or
// by any key of a provider whose only card has no user.
func (p *spendPlan) see(qs []provider.SubscriptionQuota, r Record, priceOf func(Record) *catalog.Price, renamed provider.Renames, same map[string]string) {
	if len(p.byAcct) == 0 || r.IsRejected() || r.IsReported() || r.Input+r.Output == 0 {
		return
	}
	r.Provider = renamed.Own(r.Provider, r.Time)
	who := r.Account()
	if who == "" {
		who = r.ProviderKeyName
	}
	acct := p.keys.of(r.Provider, who)
	if to, ok := same[acct]; ok {
		acct = to
	}
	ss := p.byAcct[acct]
	if ss == nil && p.sole[r.Provider] {
		ss = p.byAcct[r.Provider+"\x00"]
	}
	for _, s := range ss {
		if !r.Time.After(s.pts[0].At) || r.Time.After(s.pts[len(s.pts)-1].At) {
			continue
		}
		if !p.counts.of(qs, s.q, s.w, r.Provider, r.Model, p.ownOf(r.Provider)) {
			continue
		}
		c := spendCall{at: r.Time, tokens: int64(r.Input + r.Output)}
		if pr := holdsPrice(qs[s.q].Provider, r, priceOf); pr != nil {
			c.cost, c.priced = r.CostAt(*pr), true
		}
		s.calls = append(s.calls, c)
	}
}

// ownOf is the provider pid's own id of a model its calls are logged
// by: a window names the vendor's id, a call the one the user lists it
// by (#8661).
func (p *spendPlan) ownOf(pid string) func(string) string {
	if p.owns == nil {
		p.owns = map[string]func(string) string{}
	}
	own := p.owns[pid]
	if own == nil {
		own = provider.OwnModelIDs(pid)
		p.owns[pid] = own
	}
	return own
}

// apply is qs with each tried window's Spend, or why there is none; first
// is the log's first call of magpie's own. qs itself is left as it is.
func (p *spendPlan) apply(qs []provider.SubscriptionQuota, first time.Time) []provider.SubscriptionQuota {
	if len(p.slots) == 0 {
		return qs
	}
	out := slices.Clone(qs)
	cloned := map[int]bool{}
	for _, s := range p.slots {
		var got *provider.WindowSpend
		why := s.why
		if why == "" {
			got, why = reckonSpend(s.pts, s.calls, first)
		}
		if s.w >= len(out[s.q].Windows) || out[s.q].Windows[s.w].Holds != nil {
			continue // its whole is told from what magpie routed after all
		}
		if !cloned[s.q] {
			out[s.q].Windows, cloned[s.q] = slices.Clone(out[s.q].Windows), true
		}
		w := &out[s.q].Windows[s.w]
		w.Spend, w.SpendWhy = got, why
	}
	return out
}

// reckonSpend is a window's whole in money from pts, its readings since
// it last started again, oldest first, and calls, magpie's calls it
// counted then; first is the log's first call of magpie's own, before
// which a stretch's calls aren't known. Else why it isn't told.
//
// Between two readings, a share that fell while magpie spent is a
// stretch the two meet in; one that fell with nothing of magpie's spent
// is use outside magpie, left out; spend with no fall yet (the vendor
// reads late, or rounds) is carried to the next fall. The whole is the
// spend over the fall it met, end to end, and is told only where a line
// through the start fits the running sums (R² of spendFit or more) and
// gives a whole within spendDrift of it.
func reckonSpend(pts []provider.QuotaPoint, calls []spendCall, first time.Time) (*provider.WindowSpend, string) {
	if first.IsZero() {
		return nil, provider.HoldsNoneRouted
	}
	// a stretch begun before the log's first call may have had calls the
	// log doesn't hold
	if i := slices.IndexFunc(pts, func(p provider.QuotaPoint) bool { return !p.At.Before(first) }); i < 0 {
		pts = nil
	} else {
		pts = pts[i:]
	}
	slices.SortFunc(calls, func(a, b spendCall) int { return a.at.Compare(b.at) })
	s, why := fitSpend(pts, calls)
	if why == "" || why == provider.HoldsNoneRouted {
		return s, why
	}
	// a cycle that doesn't fit whole may from where its calls changed
	// price or stopped for a day: the longest such tail that does is
	// told, from its own first reading (Since)
	for _, b := range spendBreaks(pts, calls) {
		if s, no := fitSpend(pts[b:], calls); no == "" {
			return s, ""
		}
	}
	return nil, why
}

// spendBreaks is where in pts a fit may start again, earliest first: the
// end of a stretch longer than spendGap in which the share didn't fall
// (the account lay idle; what was carried over it is dropped), and the
// start of one whose calls cost a token spendRegime times more or less
// than those since the last break did (another model, which the vendor
// may price apart from the API's ratio). calls are sorted.
func spendBreaks(pts []provider.QuotaPoint, calls []spendCall) []int {
	var out []int
	var cost float64 // what the calls since the last break cost, and their tokens
	var tokens int64
	k := 0
	for i := 1; i < len(pts); i++ {
		from, to := pts[i-1].At, pts[i].At
		for k < len(calls) && !calls[k].at.After(from) {
			k++
		}
		var c float64
		var tok int64
		for ; k < len(calls) && !calls[k].at.After(to); k++ {
			if calls[k].priced {
				c += calls[k].cost
				tok += calls[k].tokens
			}
		}
		if tok > 0 && c > 0 && tokens > 0 && cost > 0 {
			if r := (c / float64(tok)) / (cost / float64(tokens)); r > spendRegime || r < 1/spendRegime {
				if len(out) == 0 || out[len(out)-1] != i-1 {
					out = append(out, i-1)
				}
				cost, tokens = 0, 0
			}
		}
		cost += c
		tokens += tok
		if to.Sub(from) > spendGap && pts[i].Left >= pts[i-1].Left {
			out = append(out, i)
			cost, tokens = 0, 0
		}
	}
	return out
}

// fitSpend is reckonSpend's whole from pts, readings the log reaches
// back to, and calls, sorted, or why it isn't told.
func fitSpend(pts []provider.QuotaPoint, calls []spendCall) (*provider.WindowSpend, string) {
	if why := spendReadingsWhy(pts); why != "" {
		return nil, why
	}
	var spent, used, outside, carry float64
	var tokens, carryTokens int64
	var n, carryN, any int
	var xs, ys []float64 // the running spend and fall at each stretch they met in
	k := 0
	for i := 1; i < len(pts); i++ {
		from, to := pts[i-1].At, pts[i].At
		for k < len(calls) && !calls[k].at.After(from) {
			k++
		}
		cost, tok, m := carry, carryTokens, carryN
		for ; k < len(calls) && !calls[k].at.After(to); k++ {
			if !calls[k].priced {
				return nil, provider.SpendUnpriced
			}
			cost += calls[k].cost
			tok += calls[k].tokens
			m++
			any++
		}
		fell := pts[i-1].Left - pts[i].Left
		switch {
		case fell < 0 && topUp(pts[i-1], pts[i]):
			// credits granted: what was spent beside the grant is
			// hidden in it, so the calls go with it
			carry, carryTokens, carryN = 0, 0, 0
		case fell > 0 && cost > 0:
			spent += cost
			used += fell
			tokens += tok
			n += m
			carry, carryTokens, carryN = 0, 0, 0
			xs, ys = append(xs, spent), append(ys, used)
		case fell > 0:
			outside += fell
		case cost > 0:
			carry, carryTokens, carryN = cost, tok, m
		}
	}
	switch moved := used + outside; {
	case any == 0:
		return nil, provider.HoldsNoneRouted
	case moved < spendMoved:
		return nil, provider.SpendStill
	case outside > spendOutside*moved:
		return nil, provider.SpendOutside
	case len(xs) < spendStretches:
		return nil, provider.SpendFew
	}
	whole := 100 * spent / used
	// the fall on the spend, through the start: points a dollar
	var sxy, sxx, sy float64
	for i := range xs {
		sxy += xs[i] * ys[i]
		sxx += xs[i] * xs[i]
		sy += ys[i]
	}
	slope := sxy / sxx
	mean := sy / float64(len(ys))
	var res, tot float64
	for i := range xs {
		res += (ys[i] - slope*xs[i]) * (ys[i] - slope*xs[i])
		tot += (ys[i] - mean) * (ys[i] - mean)
	}
	r2 := 1.0
	if tot > 0 {
		r2 = 1 - res/tot
	}
	if r2 < spendFit || slope <= 0 || math.Abs(100/slope-whole) > spendDrift*whole {
		return nil, provider.SpendUnsteady
	}
	s := &provider.WindowSpend{Cost: whole, Used: used, Outside: outside, Readings: len(pts), Calls: n, R2: math.Round(r2*1000) / 1000, Since: pts[0].At}
	if tokens > 0 {
		s.PerM = spent / float64(tokens) * 1e6
	}
	switch {
	case pts[len(pts)-1].Left <= 0 && outside == 0:
		s.Sure = "measured"
	case r2 >= spendSure && used >= spendMoved:
		s.Sure = "high"
	default:
		s.Sure = "medium"
	}
	return s, ""
}

// APICoster is what a call costs at API prices, as a window's whole in
// money (WindowSpend) weighs it, or false where its model has no price:
// the Routing page turns that whole into a group's tokens by it.
func APICoster() func(Record) (float64, bool) {
	priceOf, renamed := apiPricer(), provider.UsageRenames()
	return func(r Record) (float64, bool) {
		pr := holdsPrice(renamed.Own(r.Provider, r.Time), r, priceOf)
		if pr == nil {
			return 0, false
		}
		return r.CostAt(*pr), true
	}
}
