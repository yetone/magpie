package usage

// A Remote magpie's usage (#6211, myvoice2007 on X: the laptop shows what
// the computer at home did). A gateway key whose owner let it
// (access.Key.Usage) reads this computer's calls, every one of them,
// whoever made it, by whole days: GET /v1/magpie/usage/days, which the
// magpie on the other computer keeps beside the days a sync brings
// (remote_kept.go).
//
// What goes is RemoteCall and nothing else: a list of its own rather than
// a Record with fields taken out, so that a field added to Record later
// doesn't go with it. No account, session, folder, repository, address,
// key's name, error text or id of an answer is in it, and none is in the
// words it has either (remote_told.go).

import (
	"cmp"
	"slices"
	"time"
)

// RemoteCall is a call as another computer's magpie is told it, by the
// names Record has them under.
type RemoteCall struct {
	Time            time.Time `json:"t"`
	Agent           string    `json:"agent"`
	Provider        string    `json:"provider"` // its id here; RemoteAnswer.Providers names it
	Model           string    `json:"model"`
	Operation       string    `json:"operation,omitempty"`
	Kind            string    `json:"kind,omitempty"`
	Requested       string    `json:"req,omitempty"`
	Served          string    `json:"served,omitempty"`
	Wire            string    `json:"wire,omitempty"`
	Input           int       `json:"in,omitempty"`
	Output          int       `json:"out,omitempty"`
	CacheRead       int       `json:"cache_read,omitempty"`
	CacheWrite      int       `json:"cache_write,omitempty"`
	CacheWrite1h    int       `json:"cache_write_1h,omitempty"`
	CacheUnknown    bool      `json:"cache_unknown,omitempty"`
	Reasoning       int       `json:"reasoning,omitempty"`
	ReasoningHidden bool      `json:"reasoning_hidden,omitempty"`
	Effort          string    `json:"effort,omitempty"`
	TierSent        string    `json:"tier_sent,omitempty"`
	TierServed      string    `json:"tier_served,omitempty"`
	Millis          int64     `json:"ms,omitempty"`
	TTFT            int64     `json:"ttft_ms,omitempty"`
	FirstText       int64     `json:"first_text_ms,omitempty"`
	Flow            int64     `json:"flow_ms,omitempty"`
	Status          int       `json:"status,omitempty"`
	// Failed is a call an agent's session file says an error ended, which
	// has no status to tell it by. What the error said isn't told.
	Failed   bool `json:"failed,omitempty"`
	Rejected bool `json:"rejected,omitempty"`
	Tries    int  `json:"tries,omitempty"`
	HandedOn bool `json:"handed_on,omitempty"`
	// Source is "log" or SourceReported, "" for the gateway's own.
	Source string `json:"source,omitempty"`
	// RequestID is a reported call's id alone (SourceReported): two
	// computers that read one account's list of calls each have it, and it
	// is counted once by this (SettleShared).
	RequestID string `json:"rid,omitempty"`
	// Cost is what the call counts as here, in USD, at this computer's
	// prices; nil for a model it has no price for.
	Cost *float64 `json:"cost,omitempty"`
}

// remoteFailed is what a RemoteCall's Failed reads as where it is kept.
const remoteFailed = "failed"

// RemoteDay is one day's calls, oldest first, the day where they were made.
type RemoteDay struct {
	Day   string       `json:"day"`
	Calls []RemoteCall `json:"calls"`
	// Served is SharedDay.Served.
	Served []string `json:"served,omitempty"`
}

// RemoteFace is what a provider is called where the calls were made, and
// the preset it was made from, by which the other computer knows its icon.
type RemoteFace struct {
	Name   string `json:"name"`
	Preset string `json:"preset,omitempty"`
}

// RemoteAnswer is this computer's days as GET /v1/magpie/usage/days has them.
type RemoteAnswer struct {
	Computer string `json:"computer"`
	Name     string `json:"name"`
	Host     string `json:"host,omitempty"`
	// From is the first day the answer covers, which can be later than the
	// one asked for: the days before it are asked for next. A day from From
	// to To that isn't among Days had no calls.
	From      string                `json:"from"`
	To        string                `json:"to"`
	Days      []RemoteDay           `json:"days"` // newest first
	Providers map[string]RemoteFace `json:"providers,omitempty"`
}

// remoteStep is the most days one answer covers.
const remoteStep = 31

// RemoteOldest is the first day another computer is told of: as many as a
// sync keeps (SharedDays).
func RemoteOldest(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local).AddDate(0, 0, 1-SharedDays)
}

// RemoteDays are this computer's calls of the days from from to to (its
// own days), newest day first, whole days only: it stops before the day
// that would bring it past most calls, though it always has one day. As in
// OwnDays, a call another magpie passed on here is that computer's to
// count, and is left out. They are kept there as whole days, so when calls of
// theirs can't be read here there is no answer, and the fault says why.
func RemoteDays(from, to time.Time, most int) (RemoteAnswer, *LogFault) {
	readCleared() // what the user cleared from Usage here isn't told
	now := Clock()
	midnight := func(t time.Time) time.Time {
		t = t.Local()
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
	}
	from, to = midnight(from), midnight(to) // whole days, whatever the hour asked with
	if today := midnight(now); to.After(today) {
		to = today
	}
	if first := RemoteOldest(now); from.Before(first) {
		from = first
	}
	if first := to.AddDate(0, 0, 1-remoteStep); from.Before(first) {
		from = first
	}
	id, name := Computer()
	a := RemoteAnswer{Computer: id, Name: name, Host: otherHost(name), From: from.Format(time.DateOnly), To: to.Format(time.DateOnly), Days: []RemoteDay{}}
	// asked before VisitWhole, which waits for no file that is held
	if f := WholeLog(from.Add(-24 * time.Hour)); f != nil {
		return RemoteAnswer{}, f
	}
	rows, fault := ownRows(from, to.AddDate(0, 0, 1))
	if fault != nil {
		return RemoteAnswer{}, fault
	}
	days := map[string]*RemoteDay{}
	day := func(at string) *RemoteDay {
		if days[at] == nil {
			days[at] = &RemoteDay{Day: at, Calls: []RemoteCall{}}
		}
		return days[at]
	}
	for i := len(rows) - 1; i >= 0; i-- { // oldest first
		d := day(rows[i].Time.Local().Format(time.DateOnly))
		d.Calls = append(d.Calls, remoteCallOf(&rows[i]))
	}
	for at, rids := range ServedDays(from) {
		if at <= a.To {
			day(at).Served = rids
		}
	}
	all := make([]*RemoteDay, 0, len(days))
	for _, d := range days {
		all = append(all, d)
	}
	slices.SortFunc(all, func(x, y *RemoteDay) int { return cmp.Compare(y.Day, x.Day) })
	n := 0
	for i, d := range all {
		if n += len(d.Calls); i > 0 && n > most {
			// the days after this one are told, this one is asked for next
			at, _ := time.ParseInLocation(time.DateOnly, d.Day, time.Local)
			a.From = at.AddDate(0, 0, 1).Format(time.DateOnly)
			break
		}
		a.Days = append(a.Days, *d)
	}
	return a, nil
}

// ownRows are the ledger's rows this computer counts as its own, newest
// first, from since up to until: OwnDays' choice of them, or why the log's
// can't all be read.
func ownRows(since, until time.Time) ([]Row, *LogFault) {
	var recs []Record
	if f := VisitWhole(since.Add(-24*time.Hour), func(r Record) { recs = append(recs, r) }); f != nil {
		return nil, f
	}
	rows, _, _, _ := ledgerWithShared(since, until, Filter{}, recs, sessionCalls(since), nil)
	held := ccsHeldAs.Load()
	return slices.DeleteFunc(rows, func(r Row) bool { return r.Via != "" || held.holds(&r.Record) }), nil
}

func remoteCallOf(r *Row) RemoteCall {
	c := RemoteCall{
		Time: r.Time, Agent: toldAgent(r), Provider: r.Provider, Model: toldModel(r.Model), Operation: r.Operation, Kind: r.Kind,
		Requested: toldModel(r.Requested), Served: toldModel(r.Record.Served), Wire: toldModel(r.Wire),
		Input: r.Input, Output: r.Output, CacheRead: r.CacheRead, CacheWrite: r.CacheWrite, CacheWrite1h: r.CacheWrite1h, CacheUnknown: r.CacheUnknown,
		Reasoning: r.Reasoning, ReasoningHidden: r.ReasoningHidden, Effort: SentLevel(r.Record), TierSent: r.TierSent, TierServed: r.TierServed,
		Millis: r.Millis, TTFT: r.TTFT, FirstText: r.FirstText, Flow: r.Flow, Status: r.Status, Failed: r.Status == 0 && r.Failed(),
		Rejected: r.Rejected, Tries: r.Tries, HandedOn: r.HandedOn, Source: r.Source,
	}
	if r.Source == SourceReported {
		c.RequestID = r.RequestID
	}
	if r.Priced {
		cost := r.Cost
		c.Cost = &cost
	}
	return c
}

// shared is the call as this computer keeps another's (SharedDay).
func (c RemoteCall) shared() SharedCall {
	r := Record{
		Time: c.Time, Agent: c.Agent, Provider: c.Provider, Model: c.Model, Operation: c.Operation, Kind: c.Kind,
		Requested: c.Requested, Served: c.Served, Wire: c.Wire,
		Input: c.Input, Output: c.Output, CacheRead: c.CacheRead, CacheWrite: c.CacheWrite, CacheWrite1h: c.CacheWrite1h, CacheUnknown: c.CacheUnknown,
		Reasoning: c.Reasoning, ReasoningHidden: c.ReasoningHidden, Effort: c.Effort, TierSent: c.TierSent, TierServed: c.TierServed,
		Millis: c.Millis, TTFT: c.TTFT, FirstText: c.FirstText, Flow: c.Flow, Status: c.Status,
		Rejected: c.Rejected, Tries: c.Tries, HandedOn: c.HandedOn, OwnCost: c.Cost,
	}
	if c.Failed {
		r.Error = remoteFailed
	}
	if c.Source == SourceReported {
		r.RequestID = c.RequestID
	}
	return SharedCall{Record: r, Source: c.Source}
}
