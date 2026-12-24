package provider

// A pause with an amount (IsaacInJoy on X): "from 08:30 to 17:30, 100M
// tokens of this model, then the group's others; no limit outside those
// hours". A pause rule (grouprule.go) with one leaves its model out only
// once the model has used that many tokens since the rule's hours began
// that day; with no hours, since the day did. Its hours, days, agents and
// folders are the pause's own, and still say when and for whom it holds.
//
// What counts is what a provider's budget of tokens counts
// (SpendCap.Tokens): uncached input, output and cache writes, and cache
// reads when asked, of every call magpie sent that provider's model,
// whichever group or agent asked. This package can't read the usage log:
// the gateway tells what was used (AmountJudge).

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// PauseAfter is the amount a pause waits for.
type PauseAfter struct {
	Tokens     int64 `json:"tokens"`
	CacheReads bool  `json:"cacheReads,omitempty"` // cache reads count too
}

// Text is the amount as a rule's conditions show it.
func (a PauseAfter) Text() string {
	s := "after " + TokensText(a.Tokens) + " tokens"
	if a.CacheReads {
		s += " with cache reads"
	}
	return s
}

// clean checks an amount.
func (a PauseAfter) clean() error {
	if a.Tokens < 1 || a.Tokens > MaxBudgetTokens {
		return fmt.Errorf("a pause's amount is a count of tokens above 0 and up to %d, not %d", int64(MaxBudgetTokens), a.Tokens)
	}
	return nil
}

// ruleFields are a Rule's as they are, without its MarshalJSON.
type ruleFields Rule

// pauseAfterJSON is how an amount is kept: the pause's conditions inside
// it. A magpie from before amounts doesn't read "after", and a pause with
// no condition it reads never holds there: the rule is ignored on another
// computer or after a downgrade, where conditions beside it would have
// kept the model out all through its hours.
type pauseAfterJSON struct {
	PauseAfter
	Time          *TimeWindow `json:"time,omitempty"`
	Agents        []string    `json:"agents,omitempty"`
	Folders       []string    `json:"folders,omitempty"`
	ExceptFolders []string    `json:"exceptFolders,omitempty"`
	Where         []Cond      `json:"where,omitempty"`
}

// MarshalJSON keeps a rule with an amount as pauseAfterJSON has it, any
// other as its fields are.
func (r Rule) MarshalJSON() ([]byte, error) {
	if r.After == nil {
		return json.Marshal(ruleFields(r))
	}
	after := pauseAfterJSON{*r.After, r.Time, r.Agents, r.Folders, r.ExceptFolders, r.Where}
	r.Time, r.Agents, r.Folders, r.ExceptFolders, r.Where = nil, nil, nil, nil, nil
	return json.Marshal(struct {
		ruleFields
		After pauseAfterJSON `json:"after"`
	}{ruleFields(r), after})
}

// UnmarshalJSON reads a rule, its conditions beside its amount or inside
// it: one given in both places is the one beside it, as a page sends it.
func (r *Rule) UnmarshalJSON(b []byte) error {
	in := struct {
		*ruleFields
		After *pauseAfterJSON `json:"after"`
	}{ruleFields: (*ruleFields)(r)}
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	a := in.After
	if a == nil {
		return nil
	}
	r.After = &a.PauseAfter
	if r.Time == nil {
		r.Time = a.Time
	}
	if len(r.Agents) == 0 {
		r.Agents = a.Agents
	}
	if len(r.Folders) == 0 {
		r.Folders = a.Folders
	}
	if len(r.ExceptFolders) == 0 {
		r.ExceptFolders = a.ExceptFolders
	}
	if len(r.Where) == 0 {
		r.Where = a.Where
	}
	return nil
}

// allDay reports whether the window is every hour of every day: only its
// zone says anything, whose day an amount counts.
func (w TimeWindow) allDay() bool { return w.From == w.To && len(w.Days) == 0 }

// amountWindow is the hours the rule's amount counts in: its own, or the
// whole day on this computer's clock.
func (r Rule) amountWindow() TimeWindow {
	if r.Time != nil {
		return *r.Time
	}
	return TimeWindow{From: "00:00", To: "00:00"}
}

// Span is the hours of the window at is in, as instants: when they began,
// when they end, and when the window next begins after that. ok is false
// when at is in none (Holds). Hours past midnight began the day before;
// the whole day is midnight to midnight. On a day the clock is put on or
// back they begin the first time it shows From (or as it skips over it)
// and end the first time after at that it shows To.
func (w TimeWindow) Span(at time.Time) (start, end, next time.Time, ok bool) {
	if !w.Holds(at) {
		return start, end, next, false
	}
	from, _ := clockMinutes(w.From)
	to, _ := clockMinutes(w.To)
	loc, _ := zoneOf(w.Zone)
	at = at.In(loc)
	y, mo, d := at.Date()
	if from == to {
		from, to = 0, 0
	} else if from > to && at.Hour()*60+at.Minute() < to {
		d--
	}
	start = clockAt(y, mo, d, from, loc, time.Time{})
	endDay := d
	if to <= from {
		endDay++
	}
	end = clockAt(y, mo, endDay, to, loc, at)
	for i := 1; i <= 7; i++ {
		day := time.Date(y, mo, d+i, 0, 0, 0, 0, time.UTC).Weekday()
		if len(w.Days) == 0 || slices.Contains(w.Days, Weekdays[day]) {
			next = clockAt(y, mo, d+i, from, loc, time.Time{})
			break
		}
	}
	return start, end, next, true
}

// clockAt is when a clock in loc shows mins past midnight on the day, the
// first time after after where it is put back over it and shows it twice.
// Where it is put on over it and never shows it, it is when that happens.
func clockAt(y int, mo time.Month, d, mins int, loc *time.Location, after time.Time) time.Time {
	shown := time.Date(y, mo, d, 0, mins, 0, 0, time.UTC)
	// as the offsets on either side of a change that day have it, the
	// earlier of two first
	offset := func(t time.Time) time.Duration {
		_, s := t.In(loc).Zone()
		return time.Duration(s) * time.Second
	}
	before, later := offset(shown.Add(-26*time.Hour)), offset(shown.Add(26*time.Hour))
	var last time.Time
	for _, off := range []time.Duration{before, later} {
		if t := shown.Add(-off); offset(t) == off {
			if last = t.In(loc); last.After(after) {
				return last
			}
		}
	}
	if !last.IsZero() {
		return last
	}
	t := shown.Add(-before).In(loc)
	if change, _ := t.ZoneBounds(); !change.IsZero() {
		return change
	}
	return t
}

// ModelRef is a provider's model, as the usage log has its calls.
type ModelRef struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// PauseAmount is a pause's amount as it counts for a member at a time.
type PauseAmount struct {
	PauseAfter
	By Paused // the member, and the rule it is of
	// Models are the models whose calls count: the member's own, or every
	// one of a group in the group the rule names, together.
	Models []ModelRef
	// Start, End: the hours it counts in; Next is when it begins anew.
	Start, End, Next time.Time
}

// AmountUse is what of a pause's amount is gone.
type AmountUse struct {
	Used   int64 `json:"used"`             // tokens of the calls in the usage log
	Flight int64 `json:"flight,omitempty"` // and those the requests under way are held at
	// Unread is why what was used can't be told; the model is then held,
	// as a provider with a budget is
	Unread string `json:"unread,omitempty"`
}

// Spent reports whether nothing of the amount a is left.
func (u AmountUse) Spent(a PauseAfter) bool {
	return u.Unread != "" || u.Used+u.Flight >= a.Tokens
}

// AmountJudge tells what of an amount is gone now.
type AmountJudge func(PauseAmount) AmountUse

// PausedAfter is, of a model paused by an amount, how much of it is gone
// and when it opens again.
type PausedAfter struct {
	PauseAfter
	AmountUse
	Until time.Time `json:"until"`
}

// Held is the member a's rule names, out by what u says is gone.
func (a PauseAmount) Held(u AmountUse, now time.Time) Paused {
	p := a.By
	p.After = &PausedAfter{PauseAfter: a.PauseAfter, AmountUse: u, Until: a.End}
	if u.Unread != "" {
		// what was used is unknown, never nothing: asked again soon
		if soon := now.Add(AmountUnreadRetry); soon.Before(a.End) {
			p.After.Until = soon
		}
	}
	return p
}

// AmountUnreadRetry is when a model held as its use can't be read is
// looked at again.
const AmountUnreadRetry = time.Minute

// modelsAt are the models of ms that a rule at depth d of m's way down
// naming use has: m's own, or those of the group in the group use names.
func modelsAt(ms []Member, m Member, d int, use string) []ModelRef {
	own := ModelRef{m.Provider.ID, m.Model}
	if use != m.Path[d] || d == len(m.Path)-1 {
		return []ModelRef{own} // the model itself
	}
	var out []ModelRef
	for _, o := range ms {
		if o, in := o.Homed(m.Path[:d+1]); in {
			if ref := (ModelRef{o.Provider.ID, o.Model}); !slices.Contains(out, ref) {
				out = append(out, ref)
			}
		}
	}
	if len(out) == 0 {
		out = []ModelRef{own}
	}
	return out
}
