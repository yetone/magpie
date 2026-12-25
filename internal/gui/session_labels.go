package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// The user's own labels on sessions (internal/labels): put on on the
// Sessions page, and picked by on the Usage page's Sessions and Requests.

// sessionLabels are the labels as they are now, none when they can't be
// read: a page is drawn without them, and putting one on says why.
func sessionLabels() labels.View {
	v, _ := labels.Read()
	return v
}

// labelsOf are s's labels, by any id its requests can name it by.
func labelsOf(v labels.View, s *sessions.Session) []string {
	if v.None() {
		return nil
	}
	var refs [8]labels.Ref
	at := refs[:0]
	sessions.EachGatewayKey(s, func(agent, id string) bool {
		at = append(at, labels.Ref{Agent: agent, ID: id})
		return true
	})
	return v.OfAny(at...)
}

// labelPick is whether a session is under label, nil when none is picked.
func labelPick(label string) func(agent, session string) bool {
	if label == "" {
		return nil
	}
	v := sessionLabels()
	return func(agent, session string) bool { return v.Has(agent, session, label) }
}

// labelRequests puts each request's session's labels on it, and every label
// in use on the page, to pick by.
func labelRequests(l *usageapi.Ledger) {
	v := sessionLabels()
	if v.None() {
		return
	}
	l.Labels = v.Counts()
	for i := range l.Rows {
		l.Rows[i].Labels = v.Of(l.Rows[i].Agent, l.Rows[i].Session)
	}
}

// titleRequests puts its session's title on each request made on another
// computer that shares them.
func titleRequests(l *usageapi.Ledger) {
	of := map[string]map[string]string{}
	for i := range l.Rows {
		r := &l.Rows[i]
		if r.Computer == "" || r.Session == "" {
			continue
		}
		ts, ok := of[r.Computer]
		if !ok {
			ts = usage.SharedTitlesOf(r.Computer)
			of[r.Computer] = ts
		}
		r.Title = ts[r.Agent+":"+r.Session]
	}
}

// labelRoutes: a label is put on sessions, or taken off them, each given by
// every key it goes by (managedJSON.Keys); every label in use is answered.
func labelRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/sessions/labels", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Sessions []struct {
				Agent string   `json:"agent"`
				ID    string   `json:"id"`
				Keys  []string `json:"keys"`
			} `json:"sessions"`
			Label string `json:"label"`
			On    bool   `json:"on"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		var all [][]labels.Ref
		for _, s := range in.Sessions {
			refs := []labels.Ref{{Agent: s.Agent, ID: s.ID}}
			for _, k := range s.Keys {
				if ref, ok := labels.RefOf(k); ok {
					refs = append(refs, ref)
				}
			}
			all = append(all, refs)
		}
		if len(all) == 0 {
			fail(rw, fmt.Errorf("no session is given"))
			return
		}
		name, err := labels.Set(all, in.Label, in.On)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]any{"label": name, "labels": sessionLabels().Counts()})
	})
}

// labelStats keeps the last few ranges summed under a label. They are made
// from a pass of their own over the labelled sessions' files, only when the
// page asks for a label, and again only when the range's whole stats or the
// labels changed.
var labelStats struct {
	sync.Mutex
	m map[labelStatsKey]labelStatsKept
}

type labelStatsKey struct {
	days  int
	label string
}

type labelStatsKept struct {
	whole uint64 // the whole range's gen (statsForGen)
	stamp string // the labels'
	st    sessions.Stats
	gen   uint64
}

const labelStatsMost = 4

// statsLabelled is statsForGen over the sessions under label alone.
func statsLabelled(days int, label string) (sessions.Stats, uint64) {
	days = max(0, days)
	v := sessionLabels()
	_, whole := statsForGen(days)
	key := labelStatsKey{days, label}
	labelStats.Lock()
	k, ok := labelStats.m[key]
	labelStats.Unlock()
	if ok && k.whole == whole && k.stamp == v.Stamp() {
		return k.st, k.gen
	}
	has := func(agent, id string) bool { return v.Has(agent, id, label) }
	st, native := sessions.StatsPicked(days, has)
	st = withGatewayPicked(st, days, native, has)
	if ok && sameStats(k.st, st) {
		k.whole, k.stamp = whole, v.Stamp()
	} else {
		k = labelStatsKept{whole: whole, stamp: v.Stamp(), st: st, gen: statsGen.Add(1)}
	}
	labelStats.Lock()
	defer labelStats.Unlock()
	if labelStats.m == nil || len(labelStats.m) >= labelStatsMost && !ok {
		labelStats.m = map[labelStatsKey]labelStatsKept{}
	}
	labelStats.m[key] = k
	return k.st, k.gen
}

func letGoLabelStats() {
	labelStats.Lock()
	labelStats.m = nil
	labelStats.Unlock()
}

// statsAsked is the stats a page asks for: of every session, or of those
// under label.
func statsAsked(days int, label string) (sessions.Stats, uint64) {
	if label == "" {
		return statsForGen(days)
	}
	return statsLabelled(days, label)
}

// withGatewayPicked is withGatewaySessions with the gateway's sessions has
// is true of alone: their own days are the whole of what is added, as a
// request that names no session is under no label.
func withGatewayPicked(st sessions.Stats, days int, nativeKeys map[string]bool, has func(agent, id string) bool) sessions.Stats {
	gs, _ := usage.GatewaySessionWindowExcept(statsSince(st, days), nativeKeys)
	title := sessions.GatewayTitler()
	var ext []sessions.ExternalSession
	var daily []sessions.ExternalDayUsage
	for _, g := range gs {
		if !has(g.Agent, g.ID) {
			continue
		}
		e := gatewayListed(g, title)
		e.Daily = gatewayDays(g)
		ext, daily = append(ext, e), append(daily, e.Daily...)
	}
	return sessions.MergeExternalStats(st, daily, ext)
}
