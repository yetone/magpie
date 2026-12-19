package provider

// What a whole subscription window holds, as the Usage page's account
// cards say beside its share used: what magpie routed through the account
// since the window began, over the share the vendor says is used. Package
// usage reckons it (WithWindowHolds), from its log; here are the figures and
// the window's bounds.

import (
	"strings"
	"time"
)

// WindowHolds is a window's whole allowance reckoned from magpie's own
// calls: Tokens of input and output (cache traffic aside, as the Usage
// page counts tokens unless its pick is With cache, when the card adds
// Routed's cache over Used itself) and, when every call's model has an API list price,
// Cost at those prices (cache reads and writes at the vendor's own rates).
// Routed is what magpie routed through the account in the window so far,
// up to when the share was read, and Used that share. A call made with the
// account outside magpie is in Used but not in Routed, so the estimate is
// then lower than the window really holds.
//
// BaseCost is Cost with every call at its model's base rates, no API
// long-context premium (catalog.Price.Tiers) (#5861, NorethSea): a plan's
// own use has none (OpenAI bills no long-context surcharge in Codex), so
// two cycles whose calls' sizes differ compare by it. It is there only
// when some call was over a tier's size, else it is Cost.
type WindowHolds struct {
	Tokens   int64   `json:"tokens"`
	Cost     float64 `json:"cost,omitempty"`
	BaseCost float64 `json:"baseCost,omitempty"`
	Priced   bool    `json:"priced"`
	Used     float64 `json:"used"`
	Routed   struct {
		Calls      int     `json:"calls"`
		Tokens     int64   `json:"tokens"`
		CacheRead  int64   `json:"cacheRead,omitempty"`
		CacheWrite int64   `json:"cacheWrite,omitempty"`
		Cost       float64 `json:"cost,omitempty"`
		BaseCost   float64 `json:"baseCost,omitempty"`
	} `json:"routed"`
	Since time.Time `json:"since"`
	// PrevAt is set when this is the last window's whole, carried over a
	// reset until the new window has enough data (Musikrv77852 on X): the
	// time that figure was last reckoned. Since is then that window's start.
	PrevAt *time.Time `json:"prevAt,omitempty"`
	// AsOf is set when this is the window's own whole as last reckoned
	// while it still had some left, kept on once a call in it may have
	// been paid from credits, a bonus or extra usage instead (HoldsCredits,
	// Norethcy on X): when that figure was reckoned. Calls since aren't in
	// it, as the window's share can no longer tell them apart.
	AsOf *time.Time `json:"asOf,omitempty"`
}

// WindowSpend is a window's whole in money where its vendor tells only a
// share used (chen on Discord: OpenCode Go's and Command Code's plans):
// what magpie spent through the account at API prices, over how far the
// share fell meanwhile, read between the window's kept readings
// (QuotaHistories) since it last started again. A stretch in which the
// share fell with no call of magpie's was use outside magpie (Outside),
// and is left out rather than taken for magpie's; one in which magpie
// spent and the share didn't move yet carries its spend on to the next
// fall. Cost is the window's whole at those prices, PerM what a million
// tokens (input and output) of the calls it was read from cost, and Sure
// how far it is borne out: "measured" when magpie alone used the window
// up, "high" when the fall follows the spend closely (R2 at least 0.95)
// over 10 points or more, else "medium". Where it isn't borne out at all,
// there is none, and SpendWhy says why.
type WindowSpend struct {
	Cost     float64   `json:"cost"`
	PerM     float64   `json:"perM,omitempty"`
	Used     float64   `json:"used"`              // points of the share magpie's spend explains
	Outside  float64   `json:"outside,omitempty"` // points it fell with no call of magpie's
	Readings int       `json:"readings"`
	Calls    int       `json:"calls"`
	R2       float64   `json:"r2"`
	Sure     string    `json:"sure"`
	Since    time.Time `json:"since"` // the first reading it was read from
}

// Why a window's spend isn't told (QuotaWindow.SpendWhy).
const (
	SpendShort    = "short"      // a window of a few hours: its share comes back as it goes
	SpendFew      = "few"        // too few readings since it started again
	SpendStill    = "still"      // the share moved too little
	SpendOutside  = "outside"    // too much of the fall was use outside magpie
	SpendUnsteady = "unsteady"   // the fall doesn't follow magpie's spend
	SpendUnpriced = "unpriced"   // a call of magpie's through it has no API price
	SpendBalance  = HoldsBalance // its card tells a balance its calls may have been paid from
)

// HoldsFloor is the least share used a window's whole is reckoned from:
// below it a percent the vendor rounds is too coarse to scale up.
const HoldsFloor = 5.0

// Why a window's whole isn't told (QuotaWindow.HoldsWhy), for the GUI to
// say "not enough data" and why rather than leave it out (#2045).
const (
	HoldsLow        = "low"     // under HoldsFloor used
	HoldsNoClock    = "clock"   // no reset clock, so no known start
	HoldsNoSpan     = "span"    // a reset clock but no length, so no known start
	HoldsBeforeLog  = "log"     // began before magpie's log does
	HoldsNoneRouted = "none"    // magpie routed nothing it counts in it
	HoldsCredits    = "credits" // a call in it may have been paid from credits
	// HoldsBalance: the card tells a balance of its own beside its
	// windows (Codex's credits), which its calls may have been paid from
	HoldsBalance = "balance"
)

// Bounds is when w, read at readAt, began and ends: its reset, and that
// less how long it runs; a month's window began on the same day a month
// before. ok is false when either isn't known.
func (w QuotaWindow) Bounds(readAt time.Time) (start, end time.Time, ok bool) {
	switch {
	case w.ResetsAt != nil:
		end = *w.ResetsAt
	case w.ResetSecs > 0:
		end = readAt.Add(time.Duration(w.ResetSecs) * time.Second)
	default:
		return time.Time{}, time.Time{}, false
	}
	span := windowSpan(w)
	if span <= 0 {
		return time.Time{}, time.Time{}, false
	}
	return cycleStart(end, span), end, true
}

// cycleStart is when a window that ends at end and runs span began: a
// month's window (30 days, as vendors and windowSpan say a month) began on
// the same day a month before, not 30 days before.
func cycleStart(end time.Time, span time.Duration) time.Time {
	if span == 30*24*time.Hour {
		return end.AddDate(0, -1, 0)
	}
	return end.Add(-span)
}

// Counts is whether a call to model counts against w: every model, or
// only the ones its scope names ("opus", a plugin's list).
func (w QuotaWindow) Counts(model string) bool {
	return Limit{Model: w.Model, matches: w.matches}.applies(strings.ToLower(model))
}

// PoolWindow is whether w is one of an Antigravity pool's own windows
// ("Gemini" · 5 hours, · 7 days), the allowance its models share, not a
// model's own window drawing on it.
func (w QuotaWindow) PoolWindow() bool { return w.Pool != "" && w.Family == "" }

// LineName is the name w's readings are kept under (quota-history.json)
// and its line drawn by: a pool's window with its pool's name before its
// own ("Gemini · 5 hours"), as every pool has a "5 hours".
func (w QuotaWindow) LineName() string {
	if w.Pool != "" {
		return w.Pool + " · " + w.Name
	}
	return w.Name
}

// CountsIn is whether a call to model counts against w, one of ws, the
// windows of its account's card: a pool's window counts its models' calls
// (PoolMembers), by the model's own id or the one its effort word is a
// level of (gemini-3.8-flash is gemini-3.8-flash-medium's); any other as
// Counts says.
func (w QuotaWindow) CountsIn(ws []QuotaWindow, model string) bool {
	if !w.PoolWindow() {
		return w.Counts(model)
	}
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return false
	}
	// walked in place, not as PoolMembers' copies: the Usage page and
	// routing ask this for every logged call against every pool window
	mf := EffortFamily(m)
	found := false
	eachPoolMember(ws, w, func(o *QuotaWindow) bool {
		id := strings.ToLower(o.Model)
		f := EffortFamily(id)
		found = id == m || strings.ToLower(f) == m || mf == f
		return !found
	})
	return found
}

// CountsCall matches a logged, listed model id against its window.
// Vendors and plugins bind their own ids; user quota groups bind the
// listed ids picked from magpie's model list (#8661)
func (w QuotaWindow) CountsCall(ws []QuotaWindow, model string, own func(string) string) bool {
	if !w.Group {
		model = own(model)
	}
	return w.CountsIn(ws, model)
}

// PoolMembers are the per-model windows among ws whose models draw on
// pool window w's allowance: the ones its pool's name was given to
// (googleAccount.pools), else, when none was (a pool read with only its
// 7 days, as an Antigravity Starter plan's), the ones of a family its
// name says ("Claude & GPT": Claude, GPT-OSS) and no other pool took. A
// pool named for one model ("Gemini 4 Argon") has only the models it was
// given.
func PoolMembers(ws []QuotaWindow, w QuotaWindow) []QuotaWindow {
	var out []QuotaWindow
	eachPoolMember(ws, w, func(o *QuotaWindow) bool {
		out = append(out, *o)
		return true
	})
	return out
}

// HasPoolMembers is len(PoolMembers(ws, w)) > 0, without the copy.
func HasPoolMembers(ws []QuotaWindow, w QuotaWindow) bool {
	found := false
	eachPoolMember(ws, w, func(*QuotaWindow) bool { found = true; return false })
	return found
}

// eachPoolMember calls fn with each of PoolMembers(ws, w), in their order,
// until fn says to stop, copying none of them and allocating nothing.
func eachPoolMember(ws []QuotaWindow, w QuotaWindow, fn func(*QuotaWindow) bool) {
	given := false
	for i := range ws {
		if o := &ws[i]; o.Family != "" && o.Model != "" && o.Pool == w.Pool {
			given = true
			if !fn(o) {
				return
			}
		}
	}
	if given || versioned(w.Pool) {
		return
	}
	for i := range ws {
		o := &ws[i]
		if o.Family == "" || o.Model == "" || o.Pool != "" {
			continue
		}
		f, _, _ := strings.Cut(o.Family, "-")
		if f != "" && poolSays(w.Pool, f) && !fn(o) {
			return
		}
	}
}

// poolSays is whether one of pool's words (split at spaces and "&")
// is family, by case: "Claude & GPT" names claude and GPT.
func poolSays(pool, family string) bool {
	for pool != "" {
		k := strings.IndexAny(pool, " &")
		word := pool
		if k >= 0 {
			word, pool = pool[:k], pool[k+1:]
		} else {
			pool = ""
		}
		if word != "" && strings.EqualFold(word, family) {
			return true
		}
	}
	return false
}
