package provider

// An account resting out of its allowance is back as soon as a reading of
// its windows finds the one it was out of started again, rather than when
// its rest runs out: a Claude account's rest is as long as Claude Code's
// refusal said, and a new /usage, what Claude Code says as it answers, or
// the reset passing (elapsed) can show the window renewed before then.
// Allowances, which routing reads each account's windows by, tells
// OnRenewed's hooks so, for every subscription: the built-ins' and a
// plugin's (as "plugin:<id>") alike.

import (
	"slices"
	"strings"
	"time"
)

// reading is an account's windows as Allowances last read them, and when.
type reading struct {
	a  Allowance
	at time.Time
}

// renewedFrom says whether a, read at now, finds the account full till
// sooner than was, read at wasAt, did (the rule a key's reading is told
// renewed by, keyAllowances' keep): for the whole account, or for a pool
// of some models only with the whole account's windows over it. A window
// used below share, or whose reset passed, is full no more; one full with
// its reset not known is full for good. Only the windows both readings
// have are weighed, so one not read this time tells nothing; nor does one
// read alike, nor one renewed while another over the same models is
// still full: the five hours started again in a week used up. A reset
// said in seconds from now reads a little off each time, so full till
// sooner by resetDrift or less is the same reset (UHk175F94117434 on X).
func (a Allowance) renewedFrom(was Allowance, wasAt time.Time, share float64, now time.Time) bool {
	type key struct{ name, model string }
	keyOf := func(l Limit) key { return key{l.Name, l.Model} }
	read := map[key]bool{}
	for _, l := range a {
		read[keyOf(l)] = true
	}
	whole := func(l Limit) bool { return l.Model == "" && l.matches == nil }
	sooner := func(in func(Limit) bool) bool {
		in2 := func(l Limit) bool { return read[keyOf(l)] && in(l) }
		return was.fullTill(in2, share, wasAt).Sub(a.fullTill(in2, share, now)) > resetDrift
	}
	if sooner(whole) {
		return true
	}
	for _, w := range was {
		if whole(w) {
			continue
		}
		// the windows of all but the same models (a plugin's, its free
		// ones left out) hold one another as the whole account's do. By
		// their names, as which models are free may have changed since
		pool := map[key]bool{keyOf(w): true}
		for _, l := range was {
			if w.notModels != nil && slices.Equal(l.notModels, w.notModels) {
				pool[keyOf(l)] = true
			}
		}
		if sooner(func(l Limit) bool { return whole(l) || pool[keyOf(l)] }) {
			return true
		}
	}
	return false
}

// startedAgain says whether a window that was had full at wasAt stands
// started again in fact, as a, read at now, has it: its reset, standing
// at wasAt, has gone by since, or the same window's reset stands a new,
// later cycle now — a pool of some models as much as the whole account's
// (Factory's Standard renewed leaves its Opus back, #1979). A reset later
// by resetDrift or less is the same cycle read a little off: ChatGPT says
// a Codex window's reset in seconds from now too, and a spent account
// told started again by that alone was asked back hours before its reset
// (UHk175F94117434 on X). A window
// merely read less than full, its reset unchanged, is not one: a
// vendor's usage can say so while its own refusal stands, and what rests
// by the vendor's word waits for this rather than that (#2718). A window
// not read this time tells nothing here.
func (a Allowance) startedAgain(was Allowance, wasAt time.Time, share float64, now time.Time) bool {
	type key struct{ name, model string }
	keyOf := func(l Limit) key { return key{l.Name, l.Model} }
	read := map[key]time.Time{}
	for _, l := range a {
		read[keyOf(l)] = l.Resets
	}
	for _, l := range was {
		if l.Used < share || l.Resets.IsZero() || !l.Resets.After(wasAt) {
			continue // not full at wasAt, its reset not said, or gone by already
		}
		resets, ok := read[keyOf(l)]
		if !ok {
			continue
		}
		if !l.Resets.After(now) || resets.Sub(l.Resets) > resetDrift {
			return true
		}
	}
	return false
}

// movedFrom is the resets, still ahead, of the windows was had that a, read
// at now, finds started again: used less, not full, with a reset later than
// the old by more than resetDrift. Unlike startedAgain it asks nothing of
// how full the window was read: an account read at 95% was refused at 100%
// between two readings, its week was then reset early by the vendor, and
// its rest till the old reset stood for days beside a card at 0% (a user on
// Discord). Told of the old resets, the gateway ends only a rest that named
// one of them. A window nothing is used of, its reset moving on with the
// clock, isn't one started again.
func (a Allowance) movedFrom(was Allowance, share float64, now time.Time) []time.Time {
	type key struct{ name, model string }
	read := map[key]Limit{}
	for _, l := range a {
		read[key{l.Name, l.Model}] = l
	}
	var gone []time.Time
	for _, w := range was {
		l, ok := read[key{w.Name, w.Model}]
		if ok && w.Resets.After(now) && l.Used < w.Used && l.Used < share && l.Resets.Sub(w.Resets) > resetDrift {
			gone = append(gone, w.Resets)
		}
	}
	return gone
}

// SameReset says a and b are one reset, read a little off from one another
// (resetDrift).
func SameReset(a, b time.Time) bool { return a.Sub(b).Abs() <= resetDrift }

// eased says whether a, read at now, finds a window was, read before it,
// also had clearly roomier: used at least easedBy points less, or its
// reset at least easedSooner sooner than it stood. A plan raised, a reset bought
// or the vendor easing its limit shows so, while the window need not have
// been read full before: mayne_wong on X (agy-cli), an account refused
// till a reset 115h on, its plan upgraded, was answered that refusal till
// magpie restarted, as no reading had found its window full (renewedFrom)
// and the reset was not a later cycle (startedAgain). Only windows both
// readings have are weighed: one not read this time, or a reading that
// failed, tells nothing.
func (a Allowance) eased(was Allowance, now time.Time) bool {
	type key struct{ name, model string }
	before := map[key]Limit{}
	for _, l := range was {
		before[key{l.Name, l.Model}] = l
	}
	for _, l := range a {
		w, ok := before[key{l.Name, l.Model}]
		if !ok {
			continue
		}
		if w.Used-l.Used >= easedBy {
			return true
		}
		if !w.Resets.IsZero() && !l.Resets.IsZero() && w.Resets.After(now) && w.Resets.Sub(l.Resets) >= easedSooner {
			return true
		}
	}
	return false
}

// easedBy and easedSooner are how much roomier a window reads for eased:
// past what a window counting down by itself shows between two readings
// a minute apart, and past a reset said in seconds from now.
const (
	easedBy     = 10.0
	easedSooner = resetDrift
)

// resetDrift is how far one reset reads off between two readings: one
// said in seconds from now (ChatGPT's reset_after_seconds, the
// x-codex-*-reset-after-seconds headers) moves with the time it took to
// come. A reset moved by no more than this is the same reset.
const resetDrift = 10 * time.Minute

// roomFor is whether a, read at now, leaves model room: none of the
// windows that count it used to share with its reset still ahead, or not
// known. For "" it is the whole account: no window full at all.
func (a Allowance) roomFor(share float64, now time.Time) func(model string) bool {
	return func(model string) bool {
		model = strings.ToLower(model)
		for _, l := range a {
			if (model == "" || l.applies(model)) && l.Used >= share && (l.Resets.IsZero() || l.Resets.After(now)) {
				return false
			}
		}
		return true
	}
}

// fullTill is when the windows in leaves full at share at now renew: the
// last of their resets, zero when none is full, and far off when one is
// full with its reset not known.
func (a Allowance) fullTill(in func(Limit) bool, share float64, now time.Time) time.Time {
	var t time.Time
	for _, l := range a {
		switch {
		case !in(l) || l.Used < share:
		case l.Resets.IsZero():
			return time.Unix(1<<62, 0)
		case l.Resets.After(now) && l.Resets.After(t):
			t = l.Resets
		}
	}
	return t
}

// renewalShare is the share at which routing counts the windows of
// agent's accounts full (SpentShareOf its provider's routing): a plugin's
// ("plugin:<id>") by the provider its accounts are listed under.
func renewalShare(agent string) float64 {
	id := agent
	if p, ok := strings.CutPrefix(agent, "plugin:"); ok {
		id = PluginID(p)
	}
	share, _ := loginSwitching(id)
	return share
}
