package provider

// An account's usage cap: the share of its usage windows a subscription
// account is used to at most (a Discord ask: a new Claude account kept to
// 70% of its five hours and its week, so it isn't run hard). Once a window
// that counts the model is at or past it, routing takes the account for
// used up — as at 100% — and goes on to the user's other accounts; the
// account is free again when that window renews. The gateway leaves it out
// of a request (gateway/fallback.go), and Codex or Claude Code signed in
// to it are signed in to another (NextLogin).
//
// One share for every window by default, and a share of its own for any
// window the user sets one on (willz on Discord: a friend's account stops
// at 50% of its five hours while its week may go to 40%). A window is known
// by its name as the vendor's reading gives it, in lower case
// (WindowCapID): "5 hours", "weekly", "7 days · opus", a pool's "gemini ·
// 5 hours" — the name routing already tells one reading's windows from the
// next by. The windows differ by vendor, so the overrides are kept per
// account (AccountWindowCaps), set where the window is shown. A window's
// own share is 1–99, or 100 for "no cap on this window" under an account
// cap; one with none of its own takes the account's. The account is held
// while any window is at or past its own share. The on-demand windows
// (Aside) are not the allowance and never count.
//
// A window whose reading counts it in a unit, with its total (WorkBuddy's
// credits, a plan's requests or tokens), can instead be capped at a fixed
// amount of that unit (9won_25273 on Discord: at most N credits a day of a
// daily-credits window, then the next account), kept per account and
// window (AccountWindowAmounts). The account is held once the window's
// count is at or past the amount, as at a share; a window read without a
// total leaves the amount aside and takes the account's share. A window
// has a share of its own or an amount, never both: setting one clears the
// other.
//
// A window can also be kept to its pace (AccountWindowPaces, cap_pace.go):
// held while more of it is used than is free so far, and going on once
// more is. It goes with a share or an amount, whichever comes first, and
// holds nothing near the line (NearCap) or in turns of one.
//
// The cap reads the vendor's own count of the window, so what the account
// spent outside magpie (the vendor's app, another machine) counts toward
// it as the vendor reports it; magpie can only hold back its own requests.
//
// All of an account's caps can be told to stop chosen models only, the
// account's others going on past them (AccountCapModels, cap_models.go).
//
// A key whose own windows magpie reads has the same cap (key_allowance.go),
// set by the key's id: once a window is at or past it, routing goes on to
// the provider's other keys and its fallbacks, and the key is back when the
// window renews. A key whose windows aren't known (not read yet, or the
// read failed) is not held.
//
// The cap is the user's, not the vendor's: what it holds back never spends
// a Codex reset. The resets are spent on the vendor's own 100% (weekUsedUp,
// usedUp, BackAt, heldUp), which the cap doesn't touch.
//
// A share takes one decimal place, 0.1–99.9 (dzxx on Discord: 99% of a
// 3,194-credit pool leaves 32 credits unused, 99.9% leaves 3). A share
// with a decimal is kept twice. AccountCaps and AccountWindowCaps hold its
// whole percent, rounded down and never below 1, as they held every cap
// before: an older magpie decodes them as whole numbers, and a decimal
// there would make it refuse all of providers.json. AccountCapsPermille
// and AccountWindowCapsPermille hold the share itself in tenths of a
// percent (999 for 99.9). An older magpie reads the whole percent alone,
// so it holds the account a little early (at 99 for 99.9, at 1 for
// 0.1–0.9), never not at all, and drops the per-mille maps when it next
// saves; this magpie then reads the whole percent it left. A per-mille
// value whose whole percent isn't the one beside it was left by an edit
// that didn't know it, and is not read (capFrom). A whole share is kept
// as it always was, with no per-mille entry.

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
)

// TakesUsageCap says whether p has usage windows a cap can hold it at: a
// subscription's accounts, or the keys of a vendor whose keys tell their
// plan's windows (an OpenCode Go key's 5 hours, week and month, a sub2api
// key's limits: key_allowance.go). A key's cap is set and kept as an
// account's, by the key's id, and read from the key's windows as last read.
func (p *Provider) TakesUsageCap() bool { return p.Account != nil || readsKeyWindows(*p) }

// MinCap and MaxCap bound an account's cap, in percent, one decimal place
// at most: none is no cap.
const (
	MinCap = 0.1
	MaxCap = 99.9
)

// minWhole and maxWhole bound a cap's whole percent as AccountCaps keeps
// it (capFrom).
const (
	minWhole = 1
	maxWhole = 99
)

// permilleOf is a share in tenths of a percent.
func permilleOf(share float64) int { return int(math.Round(share * 10)) }

// wholeCap is the whole percent kept for a share of pm tenths, for an
// older magpie to read: rounded down, so it holds no later than the share,
// and never below 1, which it would read as no cap.
func wholeCap(pm int) int { return max(pm/10, minWhole) }

// capFrom is the share a whole percent kept with its per-mille value
// stands for: the per-mille one when it is a share with a decimal whose
// whole percent is the one kept, else the whole percent.
func capFrom(whole, pm int) float64 {
	if pm > 0 && pm < 1000 && pm%10 != 0 && wholeCap(pm) == whole {
		return float64(pm) / 10
	}
	return float64(whole)
}

// CapOK says whether share is one a cap takes: MinCap to MaxCap, with one
// decimal place at most.
func CapOK(share float64) bool {
	return share >= MinCap && share <= MaxCap && math.Abs(share*10-math.Round(share*10)) < 1e-6
}

// FormatCap is a share as it is written: "70", "99.9", never "70.0".
func FormatCap(share float64) string {
	return strconv.FormatFloat(math.Round(share*10)/10, 'f', -1, 64)
}

// AccountCap is the share (0.1–99.9) of its windows the account user of p
// is used to at most, 0 when it has no cap. An account not had from All or
// AlsoOn (made afresh by its sign-in) carries none of the provider's
// settings: they are read from providers.json then.
func (p *Provider) AccountCap(user string) float64 {
	caps, pm := p.AccountCaps, p.AccountCapsPermille
	if caps == nil {
		if s, ok := storedPicks(p.ID); ok {
			caps, pm = s.AccountCaps, s.AccountCapsPermille
		}
	}
	k := accountKey(user)
	return capFrom(caps[k], pm[k])
}

// AccountCapOf is AccountCap of the provider id, 0 when there is none.
func AccountCapOf(id, user string) float64 {
	if s, ok := storedPicks(id); ok {
		k := accountKey(user)
		return capFrom(s.AccountCaps[k], s.AccountCapsPermille[k])
	}
	return 0
}

// CapShares are p's account caps and windows' own caps as shares, by
// account and window as AccountCaps and AccountWindowCaps keep them, with
// the decimal of one that has one: what the GUI shows and sets.
func (p *Provider) CapShares() (all map[string]float64, windows map[string]map[string]float64) {
	for k, v := range p.AccountCaps {
		if all == nil {
			all = make(map[string]float64, len(p.AccountCaps))
		}
		all[k] = capFrom(v, p.AccountCapsPermille[k])
	}
	for k, ws := range p.AccountWindowCaps {
		if windows == nil {
			windows = make(map[string]map[string]float64, len(p.AccountWindowCaps))
		}
		m := make(map[string]float64, len(ws))
		for w, v := range ws {
			m[w] = capFrom(v, p.AccountWindowCapsPermille[k][w])
		}
		windows[k] = m
	}
	return all, windows
}

// KeyCapHeld is how the key k of p is held at the usage cap set on it for
// model at now, by the windows read gives of it (KeyAllowance, or a test's):
// nil when it has no cap, its windows aren't known (not read yet, or the
// read failed: unknown is not spent) or each is below its share.
func (p *Provider) KeyCapHeld(k KeyAccount, model string, now time.Time, read func(Provider) (Allowance, bool)) *CapHold {
	caps := p.CapsOn(p.CapsOf(keyID(k.Key)), model)
	if !caps.Holds() {
		return nil
	}
	al, ok := p.readKey(k, read)
	if !ok {
		return nil
	}
	return al.CapHeld(model, caps, now)
}

// readKey is read of p with the key k: apart, so the copy of p it takes is
// only on the stack for a key with a cap.
//
//go:noinline
func (p *Provider) readKey(k KeyAccount, read func(Provider) (Allowance, bool)) (Allowance, bool) {
	return read(p.WithKey(k))
}

// KeyCapLeaves are the models on p's list that the usage cap holding
// the key k as a whole (KeyCapHeld for model "") holds none of, by the
// windows read gives: a window that counts only some models (paidOnly:
// OpenCode Go's count none of its free ones) leaves the others to the
// key, as the gateway asks KeyCapHeld per model. The Providers page said
// the key was passed over while its free models were served (xzhih on
// X, #7773). Nil when it isn't held, or holds every model.
func (p *Provider) KeyCapLeaves(k KeyAccount, now time.Time, read func(Provider) (Allowance, bool)) []string {
	caps := p.CapsOf(keyID(k.Key))
	if !caps.Holds() {
		return nil
	}
	al, ok := p.readKey(k, read)
	if !ok || al.CapHeld("", caps, now) == nil {
		return nil
	}
	var out []string
	for _, m := range p.Available() {
		if al.CapHeld(m.ID, p.CapsOn(caps, m.ID), now) == nil {
			out = append(out, m.ID)
		}
	}
	return out
}

// KeyAccountOf is the key of p with the id ref (KeyInfo.ID), and whether
// p has it.
func (p Provider) KeyAccountOf(ref string) (KeyAccount, bool) {
	i, ok := findKey(&p, ref)
	switch {
	case !ok:
		return KeyAccount{}, false
	case i < 0:
		return p.first(), true
	}
	return p.Keys[i], true
}

// WindowCaps is what holds an account at a share of its windows: its usage
// cap for every window (All), the share of each window the user set one
// on (Windows, by WindowCapID, in whole percent with Permille beside it:
// read them by Window; 100 is none on that window), and Credits for a
// Codex account set not to spend its credits, which holds any window with
// no cap at the vendor's own 100%.
type WindowCaps struct {
	All     float64
	Windows map[string]int
	// Permille: the windows' own shares with a decimal, in tenths of a
	// percent, beside their whole percent in Windows
	// (AccountWindowCapsPermille, capFrom)
	Permille map[string]int
	// Amounts are the windows capped at a fixed amount of their own unit
	// instead, by WindowCapID (AccountWindowAmounts)
	Amounts map[string]float64
	// Paces are the windows kept to their pace, by WindowCapID
	// (AccountWindowPaces, cap_pace.go)
	Paces map[string]bool
	// Models are the models alone these caps stop (AccountCapModels,
	// cap_models.go): none for every model. CapsOn has them as they are
	// for one model, Some then set where it is on the list; asked of no
	// model, such caps hold what whole keeps
	Models  []string
	Some    bool
	Credits bool
	// user is the account they are of (accountKey), for its windows' last
	// readings (aheadOf)
	user string
}

// WindowCapID is how a window is known to its cap: its name, trimmed, in
// lower case.
func WindowCapID(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// Window is the share the user set on the window id (WindowCapID) itself:
// 0.1–99.9, 100 for none on it, 0 when it has none of its own.
func (c WindowCaps) Window(id string) float64 {
	return capFrom(c.Windows[id], c.Permille[id])
}

// Of is the share at which the window named name holds the account, 0 for
// none, and whether it is the credits that hold it there.
func (c WindowCaps) Of(name string) (share float64, credits bool) {
	share = c.All
	if v := c.Window(WindowCapID(name)); v > 0 {
		share = v
	}
	if share >= 100 {
		share = 0
	}
	if share <= 0 && c.Credits {
		return 100, true
	}
	return share, false
}

// limitShare is the share at which a window holds the account, as Of
// (own when aside), with an amount cap on it read against the window's
// count: amount is then the cap in the window's unit, and share that
// amount as a share of the window's total of. A window read without a
// total (of 0) leaves its amount aside.
func (c WindowCaps) limitShare(name string, of float64, aside bool) (share float64, credits bool, amount float64) {
	if a := c.Amounts[WindowCapID(name)]; a > 0 && of > 0 {
		return a / of * 100, false, a
	}
	if aside {
		return c.own(name), false, 0
	}
	n, credits := c.Of(name)
	return n, credits, 0
}

// past says whether a window at used percent, count of its unit, is at or
// past the cap limitShare gave: by its count when the cap is an amount.
func past(share, amount, used, count float64) bool {
	if share <= 0 {
		return false
	}
	if amount > 0 {
		return count >= amount
	}
	return used >= share
}

// own is the share at which a window set aside holds the account (Limit's
// aside): only a cap the user set on that window itself, never the
// account's or the credits', 0 for none.
func (c WindowCaps) own(name string) float64 {
	if v := c.Window(WindowCapID(name)); v >= MinCap && v <= MaxCap {
		return v
	}
	return 0
}

// Holds says whether any window can hold the account before the vendor
// does.
func (c WindowCaps) Holds() bool {
	for _, on := range c.Paces {
		if on {
			return true
		}
	}
	return c.HoldsAt()
}

// HoldsAt is Holds by a share or an amount: a line a turn can run past,
// which an account is kept to one turn at a time near. A window kept to
// its pace has none.
func (c WindowCaps) HoldsAt() bool {
	if c.All > 0 || c.Credits {
		return true
	}
	for _, v := range c.Amounts {
		if v > 0 {
			return true
		}
	}
	for _, v := range c.Windows {
		if v >= minWhole && v <= maxWhole {
			return true
		}
	}
	return false
}

// CapsOf is the caps of the account user of p: its usage cap
// and its windows' own. As with AccountCap, an account made afresh beside
// the agent's own reads them from providers.json. None for a request
// the caps don't hold (CapsPassed).
func (p *Provider) CapsOf(user string) WindowCaps {
	if p.CapsPassed {
		return WindowCaps{}
	}
	src := p
	if p.AccountCaps == nil && p.AccountWindowCaps == nil && p.AccountWindowAmounts == nil && p.AccountWindowPaces == nil {
		if s, ok := storedPicks(p.ID); ok {
			src = s
		}
	}
	return capsOfKey(src, accountKey(user))
}

// capsOfKey is the caps p keeps for the account k (accountKey).
func capsOfKey(p *Provider, k string) WindowCaps {
	return WindowCaps{All: capFrom(p.AccountCaps[k], p.AccountCapsPermille[k]), Windows: p.AccountWindowCaps[k], Permille: p.AccountWindowCapsPermille[k], Amounts: p.AccountWindowAmounts[k], Paces: p.AccountWindowPaces[k], Models: p.AccountCapModels[k], user: k}
}

// AccountCapsOf is CapsOf of the provider id.
func AccountCapsOf(id, user string) WindowCaps {
	if s, ok := storedPicks(id); ok {
		return capsOfKey(s, accountKey(user))
	}
	return WindowCaps{}
}

// SetWindowCap sets the share of the window named window of the account ref
// of the subscription id: 0.1–99.9, 100 for no cap on that window whatever
// the account's cap, or 0 to have it follow the account's cap again.
func SetWindowCap(id, ref, window string, cap float64) error {
	return SetWindowCaps(id, ref, []string{window}, cap)
}

// SetWindowCaps is SetWindowCap of several windows at once: a family's
// models' own (Antigravity's Gemini 3.1 Pro (High) and (Low)), which the
// GUI shows as one meter.
func SetWindowCaps(id, ref string, windows []string, cap float64) error {
	if cap != 0 && cap != 100 && !CapOK(cap) {
		return fmt.Errorf("a window's cap is a share from %s%% to %s%%, with one decimal place at most, or 100%% for none on it, not %v%%", FormatCap(MinCap), FormatCap(MaxCap), cap)
	}
	p, k, ws, err := windowsToCap(id, ref, windows)
	if err != nil {
		return err
	}
	pm := permilleOf(cap)
	if !slices.ContainsFunc(ws, func(w string) bool {
		return permilleOf(capsOfKey(p, k).Window(w)) != pm || p.AccountWindowAmounts[k][w] > 0
	}) {
		return nil
	}
	p.AccountWindowAmounts = withoutAmounts(p.AccountWindowAmounts, k, ws)
	all, fine := cloneNested(p.AccountWindowCaps), cloneNested(p.AccountWindowCapsPermille)
	for _, w := range ws {
		switch {
		case cap == 0:
			setNested(all, k, w, 0)
			setNested(fine, k, w, 0)
		case cap == 100:
			setNested(all, k, w, 100)
			setNested(fine, k, w, 0)
		default:
			setNested(all, k, w, wholeCap(pm))
			fpm := 0
			if pm%10 != 0 {
				fpm = pm // only a share with a decimal
			}
			setNested(fine, k, w, fpm)
		}
	}
	p.AccountWindowCaps, p.AccountWindowCapsPermille = nilIfEmpty(all), nilIfEmpty(fine)
	return Save(*p)
}

// cloneNested is a deep copy of m, never nil.
func cloneNested(m map[string]map[string]int) map[string]map[string]int {
	out := make(map[string]map[string]int, len(m))
	for u, ws := range m {
		out[u] = maps.Clone(ws)
	}
	return out
}

// setNested sets m[k][w] to v, or takes it out for 0, with an account
// left with nothing taken out too.
func setNested(m map[string]map[string]int, k, w string, v int) {
	if v == 0 {
		delete(m[k], w)
		if len(m[k]) == 0 {
			delete(m, k)
		}
		return
	}
	if m[k] == nil {
		m[k] = map[string]int{}
	}
	m[k][w] = v
}

func nilIfEmpty[M ~map[K]V, K comparable, V any](m M) M {
	if len(m) == 0 {
		return nil
	}
	return m
}

// SetWindowAmount caps the windows named windows of the account ref of the
// subscription id at amount of their own unit (credits, requests, tokens),
// in place of a share of their own; 0 lifts it, and the windows follow the
// account's cap again.
func SetWindowAmount(id, ref string, windows []string, amount float64) error {
	if amount < 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return fmt.Errorf("a window's cap is an amount above 0, not %v", amount)
	}
	p, k, ws, err := windowsToCap(id, ref, windows)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(ws, func(w string) bool {
		_, own := p.AccountWindowCaps[k][w]
		return p.AccountWindowAmounts[k][w] != amount || own
	}) {
		return nil
	}
	amts := withoutAmounts(p.AccountWindowAmounts, k, nil)
	if amount > 0 {
		if amts == nil {
			amts = map[string]map[string]float64{}
		}
		if amts[k] == nil {
			amts[k] = map[string]float64{}
		}
		for _, w := range ws {
			amts[k][w] = amount
		}
	} else {
		amts = withoutAmounts(amts, k, ws)
	}
	p.AccountWindowAmounts = amts
	// an amount stands in for the window's own share
	if p.AccountWindowCaps[k] != nil || p.AccountWindowCapsPermille[k] != nil {
		all, fine := cloneNested(p.AccountWindowCaps), cloneNested(p.AccountWindowCapsPermille)
		for _, w := range ws {
			setNested(all, k, w, 0)
			setNested(fine, k, w, 0)
		}
		p.AccountWindowCaps, p.AccountWindowCapsPermille = nilIfEmpty(all), nilIfEmpty(fine)
	}
	return Save(*p)
}

// withoutAmounts is a copy of m with account k's amounts on windows ws
// left out (none for a nil ws); nil for none left.
func withoutAmounts(m map[string]map[string]float64, k string, ws []string) map[string]map[string]float64 {
	var out map[string]map[string]float64
	for u, as := range m {
		c := maps.Clone(as)
		if u == k {
			for _, w := range ws {
				delete(c, w)
			}
		}
		if len(c) == 0 {
			continue
		}
		if out == nil {
			out = map[string]map[string]float64{}
		}
		out[u] = c
	}
	return out
}

// SetAccountCap caps the account ref of the subscription id at cap percent
// of its windows, one decimal place at most; 0 lifts the cap.
func SetAccountCap(id, ref string, cap float64) error {
	if cap != 0 && !CapOK(cap) {
		return fmt.Errorf("a cap is a share from %s%% to %s%% of each window, with one decimal place at most, not %v%%", FormatCap(MinCap), FormatCap(MaxCap), cap)
	}
	p, k, err := accountToCap(id, ref)
	if err != nil {
		return err
	}
	pm := permilleOf(cap)
	if permilleOf(p.AccountCap(k)) == pm && (cap != 0 || p.AccountCaps[k] == 0) {
		return nil
	}
	caps, fine := maps.Clone(p.AccountCaps), maps.Clone(p.AccountCapsPermille)
	if caps == nil {
		caps = map[string]int{}
	}
	if fine == nil {
		fine = map[string]int{}
	}
	delete(fine, k)
	if cap == 0 {
		delete(caps, k)
	} else {
		caps[k] = wholeCap(pm)
		if pm%10 != 0 {
			fine[k] = pm // a share with a decimal
		}
	}
	p.AccountCaps, p.AccountCapsPermille = caps, nilIfEmpty(fine)
	return Save(*p)
}

// accountToCap is the provider id and the key its account ref's caps are
// kept by.
func accountToCap(id, ref string) (*Provider, string, error) {
	p, err := Find(id)
	if err != nil {
		return nil, "", err
	}
	if !p.TakesUsageCap() {
		return nil, "", fmt.Errorf("%s has keys with no usage windows magpie reads, not subscription accounts with windows to cap", p.Name)
	}
	r, ok := p.accountRef(ref)
	if !ok {
		return nil, "", fmt.Errorf("%s has no account %q", p.Name, ref)
	}
	return p, accountKey(r), nil
}

// capTyped is a share as typed: digits, with one decimal place at most,
// "." or "," before it.
var capTyped = lazyre.New(`^(\d+([.,]\d)?|[.,]\d)$`)

// ParseCap reads a cap as the CLI takes it: "70", "70%", "99.9", or off
// (none, 0, -) for no cap.
func ParseCap(s string) (float64, error) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	switch strings.ToLower(s) {
	case "off", "none", "no", "-", "0", "100":
		return 0, nil
	}
	bad := fmt.Errorf("a cap is a share from %s to %s (percent), with one decimal place at most, or off, not %q", FormatCap(MinCap), FormatCap(MaxCap), s)
	if !capTyped.MatchString(s) {
		return 0, bad
	}
	n, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
	if err != nil || !CapOK(n) {
		return 0, bad
	}
	return math.Round(n*10) / 10, nil
}

// normalAccountCaps is m as it is kept: keys in lower case, caps' whole
// percents within 1–99, accounts without one left out; nil for none.
func normalAccountCaps(m map[string]int) map[string]int {
	var out map[string]int
	for u, c := range m {
		u = accountKey(u)
		if u == "" || c < minWhole || c > maxWhole {
			continue
		}
		if out == nil {
			out = map[string]int{}
		}
		out[u] = c
	}
	return out
}

// normalCapsPermille is m as it is kept beside caps (normalAccountCaps):
// keys in lower case, only shares with a decimal whose whole percent is
// the one caps keeps (capFrom); nil for none.
func normalCapsPermille(m, caps map[string]int) map[string]int {
	var out map[string]int
	for u, pm := range m {
		u = accountKey(u)
		if c := caps[u]; u == "" || capFrom(c, pm) == float64(c) {
			continue
		}
		if out == nil {
			out = map[string]int{}
		}
		out[u] = pm
	}
	return out
}

// normalWindowCapsPermille is normalCapsPermille of the windows' own
// shares, beside wins (normalWindowCaps).
func normalWindowCapsPermille(m, wins map[string]map[string]int) map[string]map[string]int {
	var out map[string]map[string]int
	for u, ws := range m {
		u = accountKey(u)
		for w, pm := range ws {
			w = WindowCapID(w)
			if c := wins[u][w]; u == "" || w == "" || capFrom(c, pm) == float64(c) {
				continue
			}
			if out == nil {
				out = map[string]map[string]int{}
			}
			if out[u] == nil {
				out[u] = map[string]int{}
			}
			out[u][w] = pm
		}
	}
	return out
}

// normalWindowCaps is m as it is kept: accounts and windows in lower case,
// whole percents within 1–100, empty ones left out; nil for none.
func normalWindowCaps(m map[string]map[string]int) map[string]map[string]int {
	var out map[string]map[string]int
	for u, ws := range m {
		u = accountKey(u)
		for w, c := range ws {
			w = WindowCapID(w)
			if u == "" || w == "" || c < minWhole || c > 100 {
				continue
			}
			if out == nil {
				out = map[string]map[string]int{}
			}
			if out[u] == nil {
				out[u] = map[string]int{}
			}
			out[u][w] = c
		}
	}
	return out
}

// normalWindowAmounts is m as it is kept: accounts and windows in lower
// case, amounts above 0, empty ones left out; nil for none.
func normalWindowAmounts(m map[string]map[string]float64) map[string]map[string]float64 {
	var out map[string]map[string]float64
	for u, ws := range m {
		u = accountKey(u)
		for w, a := range ws {
			w = WindowCapID(w)
			if u == "" || w == "" || !(a > 0) || math.IsInf(a, 0) {
				continue
			}
			if out == nil {
				out = map[string]map[string]float64{}
			}
			if out[u] == nil {
				out[u] = map[string]float64{}
			}
			out[u][w] = a
		}
	}
	return out
}

// CapHold is how an account is held by its caps for a model: the share
// used of the fullest window holding it, that window's cap, when the last
// of those windows renews (zero when one doesn't say), and Credits when
// only the credits hold it, at 100%.
type CapHold struct {
	Used    float64
	Cap     float64
	Back    time.Time
	Credits bool
	// Amount is the cap when the fullest window holding it is capped at a
	// fixed amount (AccountWindowAmounts): Count of it used, in Unit. Cap
	// is then that amount as a share, rounded up to a whole percent.
	Amount, Count float64
	Unit          string
	// Window is the name of the fullest window holding it (Limit.Name),
	// Own whether the cap holding it there is that window's own
	// (WindowCaps.Window, an amount included) rather than the account's:
	// a reason names where that cap is changed (zwm_vincent on X)
	Window string
	Own    bool
	// Pace is when the window is held by its pace alone (cap_pace.go): Cap
	// is then the share of it free to use so far, and Back when more is
	// free than was used, not when it renews.
	Pace bool
	// Some is when the cap stops chosen models only, this one among them
	// (WindowCaps.Models): the account goes on for its others.
	Some bool
}

// CapHeld says how an allowance, as last known, holds the account for
// model at now: some window counting model at or past its own share of
// caps (WindowCaps.Of), not renewed since; nil when none is. A window
// whose reset has passed is empty again; no caps hold nothing.
func (a Allowance) CapHeld(model string, caps WindowCaps, now time.Time) *CapHold {
	return a.CapHeldWithin(model, caps, 0, now)
}

// CapHeldWithin is CapHeld for a window less than points under its share
// too: a turn that spends that many would take it past. A cap at a fixed amount
// holds at the amount still, the credits a Codex account is set not
// to spend at 100%, and a window kept to its pace where its last reading
// put it. Held by both a share and a pace, it is the share that is told,
// and it goes on when both let it.
func (a Allowance) CapHeldWithin(model string, caps WindowCaps, points float64, now time.Time) *CapHold {
	caps = caps.whole()
	h, pace := a.shareHeldWithin(model, caps, points, now), a.aheadHeld(model, caps, now)
	if h == nil {
		h, pace = pace, nil
	}
	if h != nil {
		// the account's others don't go on when its credits hold it too
		h.Some = caps.Some && a.shareHeldWithin(model, caps.always(), 0, now) == nil
	}
	if pace != nil && !h.Back.IsZero() && pace.Back.After(h.Back) {
		h.Back = pace.Back
	}
	return h
}

// shareHeldWithin is CapHeldWithin by a share or an amount, a pace left out.
func (a Allowance) shareHeldWithin(model string, caps WindowCaps, points float64, now time.Time) *CapHold {
	if !caps.HoldsAt() {
		return nil
	}
	model = strings.ToLower(model)
	caps = a.extraCapped(model, caps, now)
	var h *CapHold
	unknown, byCap := false, false
	for _, l := range a.capLimits(model) {
		if l.extra {
			continue // held by extraCapped's 100%, not by itself
		}
		share, credits, amount := caps.limitShare(l.Name, l.Of, l.aside)
		if !past(share, amount, l.Used, l.Amount) && (credits || share <= 0 || amount > 0 || l.Used <= share-points) {
			continue
		}
		if !l.Resets.IsZero() && !l.Resets.After(now) {
			continue // renewed since it was read
		}
		if h == nil {
			h = &CapHold{}
		}
		if l.Used > h.Used || h.Cap == 0 {
			h.Used, h.Cap = l.Used, min(share, 100)
			if amount > 0 {
				h.Cap = min(math.Ceil(share), 100)
			}
			h.Amount, h.Count, h.Unit = 0, 0, ""
			if amount > 0 {
				h.Amount, h.Count, h.Unit = amount, l.Amount, l.Unit
			}
			h.Window, h.Own = l.Name, !credits && (amount > 0 || caps.own(l.Name) > 0)
		}
		byCap = byCap || !credits
		if l.Resets.IsZero() {
			unknown = true
		} else if l.Resets.After(h.Back) {
			h.Back = l.Resets
		}
	}
	if h == nil {
		return nil
	}
	if unknown {
		h.Back = time.Time{}
	}
	h.Credits = !byCap
	return h
}

// extraCapped is caps with Credits set — the account held at 100% of any
// plan window with no cap of its own, as ClaudeNoExtraUsage holds it —
// when a counts model with a Claude account's extra usage (Limit.extra)
// at or past a cap the user set on it, not renewed since: what the plan
// has left is still used, and no more extra usage is spent.
func (a Allowance) extraCapped(model string, caps WindowCaps, now time.Time) WindowCaps {
	if caps.Credits {
		return caps
	}
	for _, l := range a.capLimits(model) {
		if !l.extra {
			continue
		}
		share, _, amount := caps.limitShare(l.Name, l.Of, l.aside)
		if !past(share, amount, l.Used, l.Amount) || !l.Resets.IsZero() && !l.Resets.After(now) {
			continue
		}
		caps.Credits = true
		return caps
	}
	return caps
}

// NearCap says whether an allowance, as last known, has some window
// counting model within points of its own share of caps (or past it) at
// now, not renewed since: a careful provider reads such an account again
// before it is sent a request (Provider.CapCareful). No caps are near
// nothing.
func (a Allowance) NearCap(model string, caps WindowCaps, points float64, now time.Time) bool {
	caps = caps.whole()
	if !caps.HoldsAt() {
		return false
	}
	model = strings.ToLower(model)
	caps = a.extraCapped(model, caps, now)
	for _, l := range a.capLimits(model) {
		share, _, amount := caps.limitShare(l.Name, l.Of, l.aside)
		if share <= 0 || l.Used < share-points && (amount <= 0 || l.Amount < amount) {
			continue
		}
		if !l.Resets.IsZero() && !l.Resets.After(now) {
			continue // renewed since it was read
		}
		return true
	}
	return false
}

// capReached says whether an account's windows that stop it for every
// model are, one of them, at or past its own share of caps at now —
// usedPast at the share, those renewed since they were read left out — or
// ahead of the pace it is kept to. No caps reach nothing.
func capReached(q SubscriptionQuota, caps WindowCaps, now time.Time) bool {
	caps = caps.whole()
	for _, w := range q.Windows {
		share, _, amount := caps.limitShare(w.Name, w.Limit, false)
		if w.Aside || w.Model != "" || !past(share, amount, w.Used, w.Amount) {
			continue
		}
		if w.ResetsAt != nil && !w.ResetsAt.After(now) {
			continue
		}
		return true
	}
	return aheadReached(q, caps, now)
}

// capNear says whether one of the windows capReached reads is within
// points of its cap at now, or past it.
func capNear(q SubscriptionQuota, caps WindowCaps, points float64, now time.Time) bool {
	caps = caps.whole()
	for _, w := range q.Windows {
		share, _, _ := caps.limitShare(w.Name, w.Limit, false)
		if w.Aside || w.Model != "" || w.Unlimited || w.Text || share <= 0 || w.Used < share-points {
			continue
		}
		if w.ResetsAt != nil && !w.ResetsAt.After(now) {
			continue
		}
		return true
	}
	return false
}

func withCappedWindows(src []QuotaWindow) []QuotaWindow {
	if src == nil {
		return nil
	}
	ws := make([]QuotaWindow, len(src))
	for i, w := range src {
		// a pool's own window holds its models (allowanceOf)
		pool := w.PoolWindow() && HasPoolMembers(src, w)
		w.Capped = (!w.Aside || pool) && !w.Unlimited
		w.CapsSome = w.Capped && (w.Model != "" || w.matches != nil || pool)
		// set aside, it still holds at a cap the user set on it
		// before (allowanceOf), and at no other
		w.OwnCap = w.Aside && !w.Unlimited && !w.Text && w.Model == "" && !pool
		w.Capped = w.Capped || w.OwnCap
		if openRouterFreeWindow(w) {
			// routing doesn't set this one aside (openRouterFreeOnly):
			// the key's own cap holds its free models too
			w.CapsSome, w.OwnCap = true, false
		}
		if w.Capped {
			w.CapID = WindowCapID(w.Name)
		}
		if pool {
			w.CapID = WindowCapID(w.LineName())
		}
		ws[i] = w
	}
	return ws
}

// WithCapped is m with Capped set on each window an account's usage cap
// counts, for the GUI to mark the cap and say an account is held at it as
// routing does — a window one model's own counts for that model, so it is
// marked as the rest are; the windows are copied, the cache's left as they
// are.
func WithCapped(m map[string]SubscriptionQuota) map[string]SubscriptionQuota {
	out := make(map[string]SubscriptionQuota, len(m))
	for u, q := range m {
		q.Windows = withCappedWindows(q.Windows)
		out[u] = q
	}
	return out
}

// WithCappedList is WithCapped over a slice of cards (GET /api/usage/quotas),
// leaving remote magpie cards untouched; used so key-plan rows on the
// Providers page (#10768) mark and set per-window caps identically to
// subscription account rows.
func WithCappedList(qs []SubscriptionQuota) []SubscriptionQuota {
	out := make([]SubscriptionQuota, len(qs))
	for i, q := range qs {
		if q.From == "" && len(q.Windows) > 0 {
			q.Windows = withCappedWindows(q.Windows)
		}
		out[i] = q
	}
	return out
}
