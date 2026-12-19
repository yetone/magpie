package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Clearing the Usage page's figures (CrazyMouse_TT on X: a local model
// deployed again and benchmarked, its requests, speed and cache wanted from
// nothing). A clear is kept in settings (settings.UsageCleared) and read
// over whatever the pages count, never written into usage.jsonl: the log
// keeps every call, so a key's spending limit (package budget), the
// allowances' window holds and the gateway's own reads of it (Visit) still
// count the calls cleared, and the agents' session files and other
// computers' shared days, which magpie can't rewrite, are cleared the same
// way as its own log.

// clearSet is the user's clears as last read, the usage aliases a model's
// clear takes in, and a key for the caches built on what they hide.
type clearSet struct {
	marks []settings.UsageClear
	alias func(string) string
	// all is the latest clear of everything, zero for none
	all time.Time
	// passed is passedOn's computers: the ones whose days are kept here,
	// by the names a magpie passing a call on gives them, each from its
	// first call kept here
	passed map[string]time.Time
	key    string
}

var clearedAs atomic.Pointer[clearSet]

// readCleared reads the user's clears again, for a pass over the usage:
// each record of the pass is then judged by what was read here
// (clearedNow). It reads settings.json, so it is called before any lock a
// reader of the usage waits on.
func readCleared() *clearSet {
	marks := settings.UsageClearedNow()
	names := ""
	if len(marks) > 0 {
		names = provider.UsageNamesKey()
	}
	passed := readPassed()
	// P is left out when empty, so a key without it is the one written
	// before it was: a computer that keeps no other's days builds no
	// cache again
	b, _ := json.Marshal(struct {
		M []settings.UsageClear
		N string
		P map[string]time.Time `json:",omitempty"`
	}{marks, names, passed})
	key := string(b)
	if cur := clearedAs.Load(); cur != nil && cur.key == key {
		return cur
	}
	c := &clearSet{marks: marks, passed: passed, key: key}
	if len(marks) > 0 {
		c.alias = provider.UsageAlias()
	}
	for _, m := range marks {
		if m.Provider == "" && m.Model == "" && m.Time().After(c.all) {
			c.all = m.Time()
		}
	}
	clearedAs.Store(c)
	return c
}

// clearedKey is what the caches of counted records key on.
func clearedKey() string { return readCleared().key }

// clearedNow is the clears the last readCleared read; nil before any.
func clearedNow() *clearSet { return clearedAs.Load() }

// hides is whether r is left out of the rows the usage pages list beside
// the other computers' (keepsRow): a call another computer counts in its
// own days (passedOn), or one the user cleared (clears).
func (c *clearSet) hides(r *Record) bool {
	if c == nil {
		return false
	}
	if r.Via != "" && c.passedOn(r) {
		return true
	}
	return c.clears(r)
}

// clears is whether the user cleared r from the usage pages: a clear of
// everything, or of its provider's model, made at or after its time. r's
// provider is the one it is shown under (renameBy) and its model is taken
// by its own id or by the usage alias it is counted under, as the
// Overview's Models list names it.
func (c *clearSet) clears(r *Record) bool {
	if c == nil || len(c.marks) == 0 {
		return false
	}
	if !c.all.IsZero() && !r.Time.After(c.all) {
		return true
	}
	model := ""
	for _, m := range c.marks {
		if m.Model == "" || r.Time.After(m.Time()) || m.Provider != r.Provider {
			continue
		}
		if strings.EqualFold(r.Model, m.Model) {
			return true
		}
		if c.alias != nil {
			if model == "" {
				model = c.alias(r.Model)
			}
			if strings.EqualFold(model, c.alias(m.Model)) {
				return true
			}
		}
	}
	return false
}

// clearedSince is when the usage counted begins after a clear of
// everything: first, or the clear's time when it is later.
func (c *clearSet) clearedSince(first time.Time) time.Time {
	if c == nil || c.all.IsZero() || !first.IsZero() && first.After(c.all) {
		return first
	}
	return c.all
}

// Calls another magpie passed on here (a Remote magpie provider; rgb_cn on
// X). The computer the agent is on records the call as its own, and when
// it shares its usage it puts that row in its days; this computer's
// gateway records the same call again, with Via naming that computer. Both
// rows on one page counted the call twice: two synced computers showed one
// day as 158 requests and 61M tokens here, 80 and 30M there. A call is
// counted by the computer it was made on, as OwnDays already leaves such
// rows out of this computer's days, so this computer's row of it is left
// out of the rows the pages list beside the other computers' once that
// computer's days are kept here, and every synced computer counts the call
// once. The Overview, this computer's gateway and agents alone, has no
// copy beside it and still counts it (clears, not hides). Nothing is
// rewritten: the gateway's log keeps the row, a key's limit and the
// allowances still count it, and a row from before the other computer's
// first call kept here, which no day kept here has, is still counted.

// passedOn is whether r is a call a computer whose days are kept here
// passed on to this one, at or after that computer's first call kept here:
// the agent's computer counts it, in the day it put on the server. Via is
// that computer's host name up to its first dot (MacBook-Pro, not
// MacBook-Pro.local), as the passing magpie names itself.
func (c *clearSet) passedOn(r *Record) bool {
	if len(c.passed) == 0 {
		return false
	}
	from, ok := c.passed[strings.ToLower(r.Via)]
	return ok && !r.Time.Before(from)
}

// passedFrom is readPassed's last answer, and what it was read from.
type passedFrom struct {
	stamp string
	from  map[string]time.Time
}

var passedAs atomic.Pointer[passedFrom]

// readPassed is, by every name a passing magpie can give it, each other
// computer whose days are kept here and the time of its first call kept
// here. A day is read again only when the days kept, a computer's name or
// its earliest day's file changed. A computer none of whose days reads
// has no first call known, and its rows are left as they are, counted
// twice as before rather than lost.
func readPassed() map[string]time.Time {
	cs, err := os.ReadDir(OthersDir())
	if err != nil || len(cs) == 0 {
		return nil
	}
	type kept struct {
		id, name string
		days     []string
	}
	var all []kept
	var stamp strings.Builder
	for _, c := range cs {
		if !c.IsDir() || !validID(c.Name()) {
			continue
		}
		k := kept{id: c.Name()}
		ds, _ := os.ReadDir(filepath.Join(OthersDir(), k.id))
		for _, d := range ds {
			if day, ok := strings.CutSuffix(d.Name(), ".json"); ok {
				k.days = append(k.days, day)
			}
		}
		if len(k.days) == 0 {
			continue
		}
		slices.Sort(k.days)
		b, _ := os.ReadFile(nameFile(k.id))
		k.name = strings.ToLower(strings.TrimSpace(string(b)))
		stamp.WriteString(k.id + "\x00" + k.name + "\x00" + strings.Join(k.days, ","))
		if fi, err := os.Stat(sharedFile(k.id, k.days[0])); err == nil {
			stamp.WriteString("\x00" + strconv.FormatInt(fi.Size(), 10) + "@" + strconv.FormatInt(fi.ModTime().UnixNano(), 10))
		}
		stamp.WriteString("\n")
		all = append(all, k)
	}
	if len(all) == 0 {
		return nil
	}
	if cur := passedAs.Load(); cur != nil && cur.stamp == stamp.String() {
		return cur.from
	}
	self, _ := Computer()
	var from map[string]time.Time
	for _, k := range all {
		if k.id == self || k.name == "" { // no name kept: nothing names it as Via
			continue
		}
		first, ok := firstKept(k.id, k.days)
		if !ok {
			continue
		}
		short, _, _ := strings.Cut(k.name, ".")
		for _, n := range []string{k.name, short} {
			if was, ok := from[n]; n != "" && (!ok || first.Before(was)) {
				if from == nil {
					from = map[string]time.Time{}
				}
				from[n] = first
			}
		}
	}
	passedAs.Store(&passedFrom{stamp: stamp.String(), from: from})
	return from
}

// firstKept is the time of a computer's first call kept here: the first
// of its earliest day (of days, in order) that reads and has a call.
func firstKept(id string, days []string) (time.Time, bool) {
	for _, day := range days {
		d, ok := readShared(sharedFile(id, day))
		if !ok || len(d.Calls) == 0 {
			continue
		}
		first := d.Calls[0].Time
		for _, c := range d.Calls[1:] {
			if c.Time.Before(first) {
				first = c.Time
			}
		}
		return first, true
	}
	return time.Time{}, false
}
