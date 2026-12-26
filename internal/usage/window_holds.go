package usage

// What a whole subscription window holds (Chiao on Discord): the Usage
// page's account cards show each window's share used, as the vendor reads
// it; magpie knows what it routed through the account since the window
// began, so the whole is about that over the share. It is told only where
// that is honest: the window's start and the account's calls are known,
// magpie's log reaches back to the start, and enough of it is used for a
// rounded percent to scale up (provider.HoldsFloor).

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// magpie quota --json and GET /v1/magpie/quotas tell the same whole as the
// Usage page (#2333).
func init() { provider.ReckonHolds = WithWindowHolds }

// WithWindowHolds is qs with each window's Holds reckoned from the log, as
// it stood at now. qs itself, which the caller may share, is left as it is.
//
// A window whose whole Holds doesn't tell, where its vendor gives only a
// share used, has its whole in money (Spend) from magpie's spend against
// the share's fall instead, where the readings bear it out
// (window_spend.go); the log is read once for both.
func WithWindowHolds(qs []provider.SubscriptionQuota, now time.Time) []provider.SubscriptionQuota {
	hist := func(prov string) []provider.QuotaHistory {
		return provider.QuotaHistories(now.Add(-spendKept), prov, "")
	}
	since, ok := holdsSince(qs, now)
	if !ok { // none can be reckoned: each one only says why
		spends := planSpends(qs, now, time.Time{}, hist)
		out := carryHolds(windowHolds(qs, now, time.Time{}, nil, provider.Renames{}, nil, nil, func(func(Record)) {}), now)
		from, wait := spends.since()
		if !wait {
			return spends.apply(out, time.Time{})
		}
		s := readLogSnapshot()
		priceOf, renamed, same := apiPricer(), provider.UsageRenames(), provider.SamePlanAccounts()
		wanted := wantCallers(renamed, same)
		wanted.spends(spends)
		s.visitCallers(from, wanted, func(r Record) { spends.see(qs, r, priceOf, renamed, same) })
		return spends.apply(out, s.firstOwn)
	}
	s := readLogSnapshot()
	h := provider.QuotaHistories(since, "", "")
	started := withRecordedWindowStarts(qs, h, now)
	dry := dryRuns(started, h, now)
	spends := planSpends(started, now, s.firstOwn, hist)
	priceOf, renamed, same := apiPricer(), provider.UsageRenames(), provider.SamePlanAccounts()
	from := since
	if t, wait := spends.since(); wait && t.Before(from) {
		from = t
	}
	wanted := wantCallers(renamed, same)
	wanted.holds(heldWindowsOf(started, now, s.firstOwn), dry)
	wanted.spends(spends)
	out := windowHolds(started, now, s.firstOwn, priceOf, renamed, same, dry, func(fn func(Record)) {
		s.visitCallers(from, wanted, func(r Record) {
			spends.see(started, r, priceOf, renamed, same)
			if !r.Time.Before(since) { // holds reads what it always read
				fn(r)
			}
		})
	})
	return spends.apply(carryHolds(withSpansOf(out, qs), now), s.firstOwn)
}

// holdsSince is the earliest start of a window that could be reckoned.
func holdsSince(qs []provider.SubscriptionQuota, now time.Time) (time.Time, bool) {
	var since time.Time
	found := false
	for _, q := range qs {
		at := readAtOf(q, now)
		for _, w := range q.Windows {
			if start, _, why := holdsBounds(q, w, at); why == "" && (!found || start.Before(since)) {
				since, found = start, true
			}
		}
	}
	return since, found
}

func readAtOf(q provider.SubscriptionQuota, now time.Time) time.Time {
	if q.ReadAt != nil && !q.ReadAt.After(now) {
		return *q.ReadAt
	}
	return now
}

// holdsBounds is the window of q's account to reckon w's whole over, where
// w can be: an account's own card, a window that runs out and starts again
// on a known clock, counts a whole account's or some named models' calls,
// and is used enough, and a reading not past its reset. why is empty where
// it can be, else the provider.Holds* reason it can't, or "-" for a window
// whose whole is never told (no reason worth a line on the card).
func holdsBounds(q provider.SubscriptionQuota, w provider.QuotaWindow, at time.Time) (start, end time.Time, why string) {
	if q.Error != "" || q.From != "" || q.User == "" {
		return time.Time{}, time.Time{}, "-"
	}
	// An Antigravity pool's window is told, by its models' calls (max2020 on
	// Discord); the models' own windows drawing on it, and a pool whose
	// models aren't known, aren't.
	pool := w.PoolWindow() && provider.HasPoolMembers(q.Windows, w)
	// a wallet (Balance) has no whole: its Used, on a capped account, is
	// what it spent in the cap's period (provider's wallet_spend.go)
	if w.Unlimited || w.Aside && !pool || w.Family != "" || w.Pool != "" && !pool || w.Balance != nil || math.IsNaN(w.Used) {
		return time.Time{}, time.Time{}, "-"
	}
	if paidApart(q) {
		return time.Time{}, time.Time{}, provider.HoldsBalance
	}
	if w.Used < provider.HoldsFloor {
		return time.Time{}, time.Time{}, provider.HoldsLow
	}
	start, end, ok := w.Bounds(at)
	if !ok {
		// a reset without a length (Command Code's Credits, chen in
		// #help) is not a window with no reset: its card says when
		if w.ResetsAt != nil || w.ResetSecs > 0 {
			return time.Time{}, time.Time{}, provider.HoldsNoSpan
		}
		return time.Time{}, time.Time{}, provider.HoldsNoClock
	}
	if !end.After(at) || !start.Before(at) {
		return time.Time{}, time.Time{}, "-"
	}
	return start, end, ""
}

// paidApart is whether q tells a balance of its own beside its windows,
// one its calls may have been paid from instead (Codex's credits, a
// ClinePass key's beside its limits): then no window of it is reckoned,
// and the window says so (HoldsBalance). A balance that is what one of
// its windows has left, in that window's unit, is that window told
// again, not a purse beside it: Meoo's "0 积分" beside its 积分用量 of
// 5,533 of 5,533 积分 (chen on Discord, v0.1.5874), which left all four
// of its accounts out of a group's Tokens row with no reason.
func paidApart(q provider.SubscriptionQuota) bool {
	if q.Balance == "" {
		return false
	}
	n, ok := provider.BalanceNumber(q.Balance)
	unit := balanceUnit(q.Balance)
	if !ok || unit == "" {
		return true
	}
	for _, w := range q.Windows {
		if w.Limit <= 0 || math.IsInf(w.Limit, 0) || w.Balance != nil || !strings.EqualFold(strings.TrimSpace(w.Unit), unit) {
			continue
		}
		// read with the card, so the same number but for how either was
		// rounded ("1.2k credits")
		if left := max(0, w.Limit-max(0, w.Amount)); math.Abs(left-n) <= max(0.5, 0.01*w.Limit) {
			return false
		}
	}
	return true
}

// balanceUnit is what a balance is counted in, as told after its number
// ("0 积分", "12.3k credits"); "" where something comes before the number
// (a currency's sign) or nothing after it.
func balanceUnit(s string) string {
	m := balanceAmount.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

var balanceAmount = lazyre.New(`^\s*-?\d[\d,]*(?:\.\d+)?\s*[kKM]?\s+(\S.*)$`)

// dryRun is a stretch in which one of an account's windows had nothing
// left (#2010, NorethSea): from the last reading that still had some (zero
// when none is known) through the first that read none, to its known reset
// or the first reading that had some again, whichever is earlier (zero
// while neither is known). A call the vendor answered in it
// may have been paid from credits (Codex) or extra usage (Claude), not
// from the windows, and nothing in the log tells which. line is the
// window's (LineName): only a call that window counts drew on it.
type dryRun struct {
	lastLeft, firstDry, refilled time.Time
	line                         string
}

// draws is whether a call to model drew on the window that ran dry, by
// ws, its card's windows. Antigravity's Claude & GPT pool running dry
// left every Gemini call answered meanwhile looking paid from credits,
// and the Gemini rows said "not enough data" though the account has no
// credits (tmr11235 on X). A window the card no longer has may have
// counted any call.
func (d dryRun) draws(ws []provider.QuotaWindow, model string, own func(string) string) bool {
	for _, w := range ws {
		if w.Family == "" && w.LineName() == d.line {
			return w.CountsCall(ws, model, own)
		}
	}
	return true
}

func (d dryRun) holds(t time.Time) bool {
	return !t.Before(d.lastLeft) && (d.refilled.IsZero() || t.Before(d.refilled))
}

// dryRuns is each account's dry runs, by provider and lowercased user,
// from its windows' kept readings and the card's own reading of them.
func dryRuns(qs []provider.SubscriptionQuota, hist []provider.QuotaHistory, now time.Time) map[string][]dryRun {
	out := map[string][]dryRun{}
	lines := map[string][]provider.QuotaPoint{} // account and window → readings, oldest first
	for _, h := range hist {
		for _, l := range h.Lines {
			lines[h.Provider+"\x00"+strings.ToLower(h.User)+"\x00"+l.Name] = l.Points
		}
	}
	for _, q := range qs {
		if q.User == "" {
			continue
		}
		at := readAtOf(q, now)
		for _, w := range q.Windows {
			if w.Unlimited || w.Aside || w.Family != "" || math.IsNaN(w.Used) {
				continue
			}
			// kept under its line's name, as history keeps it: two
			// pools' "7 days" are two windows
			k := q.Provider + "\x00" + strings.ToLower(q.User) + "\x00" + w.LineName()
			pts := lines[k]
			if n := len(pts); n == 0 || pts[n-1].At.Before(at) {
				p := provider.QuotaPoint{At: at, Left: max(0, 100-w.Used), ResetsAt: w.ResetsAt}
				if p.ResetsAt == nil && w.ResetSecs > 0 {
					end := at.Add(time.Duration(w.ResetSecs) * time.Second)
					p.ResetsAt = &end
				}
				pts = append(append([]provider.QuotaPoint(nil), pts...), p)
			}
			lines[k] = pts
		}
	}
	for k, pts := range lines {
		cut := strings.LastIndex(k, "\x00")
		acct, line := k[:cut], k[cut+1:]
		var run *dryRun
		var lastLeft time.Time
		for _, p := range pts {
			// A poll may see the refill after the first call in the new
			// window. The known reset ends the dry run, not that poll, and
			// the window had some left from then: a run that starts at the
			// next reading of none goes back to the reset, not to the
			// log's start.
			if run != nil && !run.refilled.IsZero() && !p.At.Before(run.refilled) {
				out[acct] = append(out[acct], *run)
				run, lastLeft = nil, run.refilled
			}
			if p.Left <= 0 && p.ResetsAt != nil && !p.ResetsAt.After(p.At) {
				continue // a stale dry reading cannot extend an expired window
			}
			switch {
			case p.Left > 0 && run != nil:
				run.refilled = p.At
				out[acct] = append(out[acct], *run)
				run, lastLeft = nil, p.At
			case p.Left > 0:
				lastLeft = p.At
			case run == nil:
				run = &dryRun{lastLeft: lastLeft, firstDry: p.At, line: line}
			}
			if run != nil && p.ResetsAt != nil {
				run.refilled = *p.ResetsAt
			}
		}
		if run != nil {
			out[acct] = append(out[acct], *run)
		}
	}
	return out
}

// windowHolds fills in each window's Holds from the calls read gives: the
// calls of the card's provider (by the id it has now) answered by its
// account, to a model the window counts, from the window's start to when
// its share was read. first is the log's first call: a window begun before
// it has calls magpie can't see, and isn't reckoned. Nor is a window with a
// call in one of its account's dry runs that may have been paid otherwise:
// one where the vendor answered a call after a reading of none left, or
// where no reading with some left is known before it. same maps an account
// to the one whose card reads the plan it draws on (a ChatGPT API account
// to the same ChatGPT account in Codex, provider.SamePlanAccounts): its
// calls are counted as that one's.
func windowHolds(qs []provider.SubscriptionQuota, now, first time.Time, priceOf func(Record) *catalog.Price, renamed provider.Renames, same map[string]string, dry map[string][]dryRun, read func(func(Record))) []provider.SubscriptionQuota {
	held := heldWindowsOf(qs, now, first)
	want, why, byAccount := held.want, held.why, held.byAccount
	cards := map[string][]provider.QuotaWindow{} // account → its card's windows
	owns := map[string]func(string) string{}
	ownOf := func(pid string) func(string) string {
		if owns[pid] == nil {
			owns[pid] = provider.OwnModelIDs(pid)
		}
		return owns[pid]
	}
	for _, q := range qs {
		cards[q.Provider+"\x00"+strings.ToLower(q.User)] = q.Windows
	}
	if len(want) == 0 && len(why) == 0 {
		return qs
	}
	sums := map[heldSlot]*provider.WindowHolds{}
	unpriced := map[heldSlot]bool{}
	type runKey struct {
		account string
		run     int
	}
	paidOtherwise := map[runKey]bool{} // the vendor answered a call after a reading of none left
	inRun := map[heldSlot][]runKey{}   // the dry runs a counted call fell in
	var keys acctKeys
	var counts callCounts
	read(func(r Record) {
		if r.IsRejected() || r.IsReported() || r.Input+r.Output == 0 {
			return
		}
		// who answered, not who a merge shows it under (Renames.Own)
		r.Provider = renamed.Own(r.Provider, r.Time)
		own := ownOf(r.Provider)
		// the call answers as the account it went out as, or, when it went
		// on a key (which names no account, #557), as the key: a plan's
		// card is on the key, named as the ledger names it (#3747)
		acct := keys.of(r.Provider, callerOf(&r).who)
		if to, ok := same[acct]; ok {
			acct = to
		}
		var runs []runKey
		for i, d := range dry[acct] {
			if !d.holds(r.Time) || !d.draws(cards[acct], r.Model, own) {
				continue
			}
			k := runKey{acct, i}
			runs = append(runs, k)
			if d.lastLeft.IsZero() || r.Status < 400 && !r.Time.Before(d.firstDry) {
				paidOtherwise[k] = true
			}
		}
		for _, s := range byAccount[acct] {
			b := want[s]
			if r.Time.Before(b.start) || r.Time.After(b.end) || !counts.of(qs, s.q, s.w, r.Provider, r.Model, own) {
				continue
			}
			inRun[s] = append(inRun[s], runs...)
			h := sums[s]
			if h == nil {
				h = &provider.WindowHolds{Since: b.start}
				sums[s] = h
			}
			h.Routed.Calls++
			h.Routed.Tokens += int64(r.Input + r.Output)
			h.Routed.CacheRead += int64(r.CacheRead)
			h.Routed.CacheWrite += int64(r.CacheWrite)
			if pr := holdsPrice(qs[s.q].Provider, r, priceOf); pr != nil {
				h.Routed.Cost += r.CostAt(*pr)
				h.Routed.BaseCost += r.CostAt(baseRates(*pr))
			} else {
				unpriced[s] = true
			}
		}
	})
	out := make([]provider.SubscriptionQuota, len(qs))
	copy(out, qs)
	cloned := map[int]bool{}
	window := func(s heldSlot) *provider.QuotaWindow {
		q := &out[s.q]
		if !cloned[s.q] { // the caller's windows are left as they are
			q.Windows, cloned[s.q] = append([]provider.QuotaWindow(nil), q.Windows...), true
		}
		return &q.Windows[s.w]
	}
	for s := range want {
		h := sums[s]
		switch {
		case h == nil || h.Routed.Tokens <= 0:
			why[s] = provider.HoldsNoneRouted
		case slices.ContainsFunc(inRun[s], func(k runKey) bool { return paidOtherwise[k] }):
			why[s] = provider.HoldsCredits
		}
	}
	for s, no := range why {
		window(s).HoldsWhy = no
	}
	for s, h := range sums {
		if why[s] != "" {
			continue
		}
		w := window(s)
		h.Used = w.Used
		scale := 100 / w.Used
		h.Tokens = int64(math.Round(float64(h.Routed.Tokens) * scale))
		if !unpriced[s] && h.Routed.Cost > 0 {
			h.Priced = true
			h.Cost = h.Routed.Cost * scale
			// told only where a premium was paid: the same figure twice
			// would ask the reader to tell them apart for nothing
			if math.Abs(h.Routed.Cost-h.Routed.BaseCost) > 1e-9 {
				h.BaseCost = h.Routed.BaseCost * scale
			} else {
				h.Routed.BaseCost = 0
			}
		} else {
			h.Routed.BaseCost = 0
		}
		w.Holds = h
	}
	return out
}

// heldSlot is a window of a card: its place among the cards, and in it.
type heldSlot struct{ q, w int }

// heldWindows are the windows windowHolds reckons a whole of from the
// account's calls in each, from start to end, and why one it doesn't isn't.
type heldWindows struct {
	want      map[heldSlot]struct{ start, end time.Time }
	why       map[heldSlot]string
	byAccount map[string][]heldSlot // by the card's account key (acctKeys)
}

func heldWindowsOf(qs []provider.SubscriptionQuota, now, first time.Time) heldWindows {
	h := heldWindows{map[heldSlot]struct{ start, end time.Time }{}, map[heldSlot]string{}, map[string][]heldSlot{}}
	for i, q := range qs {
		at := readAtOf(q, now)
		for j, w := range q.Windows {
			start, _, no := holdsBounds(q, w, at)
			switch {
			case no == "-":
				continue
			case no != "":
				h.why[heldSlot{i, j}] = no
				continue
			case first.IsZero() || first.After(start):
				h.why[heldSlot{i, j}] = provider.HoldsBeforeLog
				continue
			}
			k := q.Provider + "\x00" + strings.ToLower(q.User)
			h.byAccount[k] = append(h.byAccount[k], heldSlot{i, j})
			h.want[heldSlot{i, j}] = struct{ start, end time.Time }{start, at}
		}
	}
	return h
}

// holdsPrice is what a call weighs in the whole of a window of card's: its
// API price (priceOf), except where card is a ChatGPT plan's (Codex) and
// OpenAI says how fast the plan's included usage goes in the call's tier
// (catalog.PlanTierTimes): there it is the Standard price that many times
// over. A Fast or Ultrafast call priced at its API rate while it drew the
// window down faster made the whole read smaller the more of them there
// were (mu33410 on X: GPT-6.2 Ultrafast is 3x in the API, 6x of the plan).
func holdsPrice(card string, r Record, priceOf func(Record) *catalog.Price) *catalog.Price {
	tier := r.billedTier()
	if card != "codex" || tier == "" {
		return priceOf(r)
	}
	for _, m := range []string{strings.TrimSpace(r.Served), r.Model} {
		x, ok := catalog.PlanTierTimes(m, tier)
		if m == "" || !ok {
			continue
		}
		std := r
		std.TierAsked, std.TierSent, std.TierServed = "", "", ""
		pr := priceOf(std)
		if pr == nil {
			return nil
		}
		v := pr.Times(x)
		return &v
	}
	return priceOf(r)
}

// baseRates is pr without its long-context tiers: every call at the base
// rates however large its input (WindowHolds.BaseCost, #5861). A peak
// hour's price is kept, as that is what the vendor's base rate is then.
func baseRates(pr catalog.Price) catalog.Price {
	pr.Tiers = nil
	return pr
}

// apiPricer is each call's model at its API list price: its maker's, else
// the provider's own list, else the maker's of the model the user said it
// is the same as (provider.SamePriceIn), never a price the user set for the
// subscription (which may well be nothing) nor a rate it bills at. A model
// none of those prices is priced as the model the reply named (Served), as
// the ledger is (#1498), and so is a call the vendor answered with another
// model (servedInstead, #5340) when that one has a price. A price of
// nothing at all is no API price.
func apiPricer() func(Record) *catalog.Price {
	st := settings.Load()
	wires := st.Wires()
	prices := map[[5]string]*catalog.Price{}
	// each provider looked up once, nil when there is none by the id: a
	// lookup stats the files every provider is read from, ~10ms of a pass
	// over a busy month's models
	found := map[string]*provider.Provider{}
	find := func(id string) *provider.Provider {
		p, ok := found[id]
		if !ok {
			p, _ = provider.Find(id)
			found[id] = p
		}
		return p
	}
	one := func(providerID, model string) *catalog.Price {
		// what the user said it is, where that goes before its maker's
		v, ok := provider.SaidBeforeDated(&st, providerID, model)
		if !ok {
			v, ok = provider.MakerPrice(model)
		}
		if !ok || v.Cost(1e6, 1e6, 0, 0) == 0 {
			ok = false
			if p := find(providerID); p != nil {
				v, ok = p.ListPrice(model)
			}
		}
		if !ok || v.Cost(1e6, 1e6, 0, 0) == 0 { // the model the user said it is (#2344)
			v, ok = provider.SamePriceIn(&st, providerID, model)
		}
		if !ok || v.Cost(1e6, 1e6, 0, 0) == 0 {
			return nil
		}
		pr := v
		return &pr
	}
	return func(r Record) *catalog.Price {
		served := strings.TrimSpace(r.Served)
		if served == r.Model {
			served = ""
		}
		id := r.priceID()
		tier := r.billedTier()
		// tierKey's variadic append is a heap slice per call; a tier no
		// model's rate changes in on a date keys as itself
		tk := tier
		if catalog.TierDated(tier) {
			tk = r.tierKey(tier, served)
		}
		k := [5]string{id, r.Model, served, r.Effort, tk}
		if pr, ok := prices[k]; ok {
			return pr
		}
		// a call the vendor answered with another model is priced as the
		// model that ran (#5340), the asked-for one's price standing when
		// that one has none
		var pr *catalog.Price
		if servedInstead(wires, id, r.Model, r.Effort, served) {
			pr = one(id, served)
		}
		if pr == nil {
			pr = one(id, r.Model)
		}
		if pr == nil && served != "" {
			pr = one(id, served)
		}
		// a Fast call is worth Fast's API price (Pricer)
		pr = tierPriced(pr, tier, r.Time, served, r.Model)
		prices[k] = pr
		return pr
	}
}

// acctKeys makes the key a card's account goes by in the log,
// provider + "\x00" + lowercased user, once for each account: building
// it for every call was the Usage page's largest allocation. What it
// keeps is its own copy, so a reader whose strings are lent (lentRows)
// can't change a key under it.
type acctKeys struct {
	last acctKey // the log's calls come in runs of one account
	made map[[2]string]acctKey
}

type acctKey struct{ provider, who, key string }

func (a *acctKeys) of(provider, who string) string {
	if a.last.key != "" && provider == a.last.provider && who == a.last.who {
		return a.last.key
	}
	k, ok := a.made[[2]string{provider, who}]
	if !ok {
		p, w := strings.Clone(provider), strings.Clone(who)
		k = acctKey{p, w, p + "\x00" + strings.ToLower(w)}
		if a.made == nil {
			a.made = map[[2]string]acctKey{}
		}
		a.made[[2]string{p, w}] = k
	}
	a.last = k
	return k.key
}

// callCounts is CountsCall of card q's window w, remembered for each
// provider and model a call names: a pass asks it for every logged call
// against every window of its account, and a log names few models. The
// answer is the same for each (one own per provider, one qs a pass).
// Its keys are its own copies, as acctKeys' are.
type callCounts map[callCount]bool

type callCount struct {
	q, w            int
	provider, model string
}

func (c *callCounts) of(qs []provider.SubscriptionQuota, q, w int, pid, model string, own func(string) string) bool {
	if v, ok := (*c)[callCount{q, w, pid, model}]; ok {
		return v
	}
	v := qs[q].Windows[w].CountsCall(qs[q].Windows, model, own)
	if *c == nil {
		*c = callCounts{}
	}
	(*c)[callCount{q, w, strings.Clone(pid), strings.Clone(model)}] = v
	return v
}
