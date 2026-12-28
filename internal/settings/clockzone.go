package settings

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// The zones the times of day were typed in (ClockZones). magpie in a UTC
// container read a check-in at 09:00 typed in UTC+8 as 09:00 UTC, 17:00
// for its user (wenruoa, plugins#1346). The Settings page sends the
// browser's zone with every save (clockZone); a time of day the save
// changes is kept with it. A save that sends no zone (the CLI, which runs
// on this computer, an older page) leaves the time it changes on this
// computer's clock.

// The ClockZones keys: each names the setting whose times of day it holds.
const (
	ClockCheckin     = "checkinAt"
	ClockBarkDaily   = "barkDaily"
	ClockCodexWarm   = "codexWarmAts" // CodexWarmAt, the list's first, with it
	ClockClaudeWarm  = "claudeWarmAts"
	ClockCodexQuiet  = "codexWarmQuiet"
	ClockClaudeQuiet = "claudeWarmQuiet"
)

// ClockCodexWarmOf is the ClockZones key of a ChatGPT account's own time
// of day (CodexWarmAtOf).
func ClockCodexWarmOf(user string) string {
	return "codexWarmAtOf/" + strings.ToLower(strings.TrimSpace(user))
}

// ClockClaudeWarmOf is the ClockZones key of a Claude account's own time
// of day (ClaudeWarmAtOf).
func ClockClaudeWarmOf(user string) string {
	return "claudeWarmAtOf/" + strings.ToLower(strings.TrimSpace(user))
}

// CheckinKey is the key of the check-in by (WorkBuddyCheckin.By: ""
// WorkBuddy's, "trae", "plugin:<id>", "relay:<id>") in CheckinAtOf.
func CheckinKey(by string) string {
	if by = strings.TrimSpace(by); by == "" {
		return "workbuddy"
	}
	return by
}

// ClockCheckinOf is the ClockZones key of one check-in's own time of day
// (CheckinAtOf), by its CheckinKey.
func ClockCheckinOf(key string) string { return "checkinAtOf/" + key }

// ClockIn is the zone the times of day key names are read in: the one
// they were set in, else own, the clock's own (time.Local, this
// computer's, as before zones were kept).
func (s Settings) ClockIn(key string, own *time.Location) *time.Location {
	if l, ok := zoneNamed(s.ClockZones[key]); ok {
		return l
	}
	return own
}

// SetClockZone keeps zone (an IANA name) as the one key's times of day
// were set in. None, one this magpie doesn't know, or one on this
// computer's clock keeps none, so the time follows this computer as it
// did: a magpie on the desk goes on following it to another zone.
func (s *Settings) SetClockZone(key, zone string) {
	of := maps.Clone(s.ClockZones)
	if of == nil {
		of = map[string]string{}
	}
	delete(of, key)
	if l, ok := zoneNamed(strings.TrimSpace(zone)); ok && !sameClock(l, time.Local) {
		of[key] = l.String()
	}
	s.ClockZones = of
	if len(of) == 0 {
		s.ClockZones = nil
	}
}

// ClocksSetIn is the settings page's save, s, over cur: cur's zones, and
// zone (the browser's, "" when the save sent none) for each time of day
// s changes. Bark's daily time is set on its own (SetClockZone there).
func (s *Settings) ClocksSetIn(cur Settings, zone string) {
	s.ClockZones = cur.ClockZones
	for _, c := range []struct {
		key      string
		was, now []string
	}{
		{ClockCheckin, []string{oneClock(cur.CheckinAt)}, []string{oneClock(s.CheckinAt)}},
		{ClockCodexWarm, warmList(cur.CodexWarmAt, cur.CodexWarmAts), warmList(s.CodexWarmAt, s.CodexWarmAts)},
		{ClockClaudeWarm, warmList(cur.ClaudeWarmAt, cur.ClaudeWarmAts), warmList(s.ClaudeWarmAt, s.ClaudeWarmAts)},
		{ClockCodexQuiet, []string{oneSpan(cur.CodexWarmQuiet)}, []string{oneSpan(s.CodexWarmQuiet)}},
		{ClockClaudeQuiet, []string{oneSpan(cur.ClaudeWarmQuiet)}, []string{oneSpan(s.ClaudeWarmQuiet)}},
	} {
		switch {
		case slices.Equal(c.now, []string{""}) || len(c.now) == 0:
			s.SetClockZone(c.key, "") // none set: no zone to keep
		case !slices.Equal(c.was, c.now):
			s.SetClockZone(c.key, zone)
		}
	}
}

// oneClock is at as normal keeps it: 09:00 whichever way it came.
func oneClock(at string) string {
	at = strings.TrimSpace(at)
	if h, m, ok := Clock(at); ok {
		return fmt.Sprintf("%02d:%02d", h, m)
	}
	return at
}

// ClockSpan is the hours span ("01:00-06:00") names, each end in minutes
// from midnight; they go past midnight when to is before from. ok is
// false for one that can't be read, or that ends when it begins.
func ClockSpan(span string) (from, to int, ok bool) {
	a, b, cut := strings.Cut(span, "-")
	h, m, ok1 := Clock(strings.TrimSpace(a))
	h2, m2, ok2 := Clock(strings.TrimSpace(b))
	from, to = h*60+m, h2*60+m2
	return from, to, cut && ok1 && ok2 && from != to
}

// InClockSpan says whether at, on its own clock, is in span's hours: from
// their first minute until their last ends. None is in one that can't be
// read.
func InClockSpan(span string, at time.Time) bool {
	from, to, ok := ClockSpan(span)
	if !ok {
		return false
	}
	now := at.Hour()*60 + at.Minute()
	if from < to {
		return from <= now && now < to
	}
	return from <= now || now < to
}

// oneSpan is span as normal keeps it: 01:00-06:00 whichever way it came.
func oneSpan(span string) string {
	span = strings.TrimSpace(span)
	if from, to, ok := ClockSpan(span); ok {
		return fmt.Sprintf("%02d:%02d-%02d:%02d", from/60, from%60, to/60, to%60)
	}
	return span
}

// warmList is the times of day a warm-up's at and ats come to, as normal
// keeps them.
func warmList(at string, ats []string) []string {
	if ats == nil && strings.TrimSpace(at) != "" {
		ats = []string{at}
	}
	return clocks(ats)
}

// normalClockZones is s's zones without what can't be read: a zone this
// magpie doesn't know (settings.json edited by hand), or one kept for a
// time of day no longer set.
func normalClockZones(s Settings) map[string]string {
	set := func(k string) bool {
		switch k {
		case ClockCheckin:
			return s.CheckinAt != ""
		case ClockBarkDaily:
			return s.BarkDaily != ""
		case ClockCodexWarm:
			return len(s.CodexWarmAts) > 0
		case ClockClaudeWarm:
			return len(s.ClaudeWarmAts) > 0
		case ClockCodexQuiet:
			return s.CodexWarmQuiet != ""
		case ClockClaudeQuiet:
			return s.ClaudeWarmQuiet != ""
		}
		for key, at := range s.CheckinAtOf {
			if k == ClockCheckinOf(key) {
				return at != ""
			}
		}
		for user, at := range s.CodexWarmAtOf {
			if k == ClockCodexWarmOf(user) {
				return at != "" && at != "off"
			}
		}
		for user, at := range s.ClaudeWarmAtOf {
			if k == ClockClaudeWarmOf(user) {
				return at != "" && at != "off"
			}
		}
		return false
	}
	var out map[string]string
	for k, z := range s.ClockZones {
		if _, ok := zoneNamed(z); ok && set(k) {
			if out == nil {
				out = map[string]string{}
			}
			out[k] = z
		}
	}
	return out
}

// sameClock says whether two zones keep the same time from three years
// back to two on: "Asia/Shanghai" and a system set to Beijing do, with
// no name to compare (time.Local's is "Local").
func sameClock(a, b *time.Location) bool {
	y := time.Now().Year()
	end := time.Date(y+2, time.January, 1, 0, 0, 0, 0, time.UTC)
	for t := time.Date(y-3, time.January, 1, 0, 0, 0, 0, time.UTC); t.Before(end); t = t.Add(12 * time.Hour) {
		_, oa := t.In(a).Zone()
		_, ob := t.In(b).Zone()
		if oa != ob {
			return false
		}
	}
	return true
}
