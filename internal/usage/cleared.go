package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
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
	// by the names a magpie passing a call on gives them, within each
	// name's observed period
	passed passedWindows
	// held are the session files' calls held back for a twin written from
	// CC Switch (ccswitch.go)
	held *ccsHeld
	key  string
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
	held := ccsHeldAs.Load()
	// P and H are left out when empty, so a key without them is the one
	// written before they were: a computer that keeps no other's days and
	// holds back no call builds no cache again
	b, _ := json.Marshal(struct {
		M []settings.UsageClear
		N string
		P passedWindows `json:",omitempty"`
		H string        `json:",omitempty"`
	}{marks, names, passed, held.key()})
	key := string(b)
	if cur := clearedAs.Load(); cur != nil && cur.key == key {
		return cur
	}
	c := &clearSet{marks: marks, passed: passed, held: held, key: key}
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
// own days (passedOn), a session file's call whose twin was written from
// CC Switch (ccsHeld), or one the user cleared (clears).
func (c *clearSet) hides(r *Record) bool {
	if c == nil {
		return false
	}
	if r.Via != "" && c.passedOn(r) {
		return true
	}
	if c.held.holds(r) {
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
	for _, w := range c.passed[strings.ToLower(r.Via)] {
		if !r.Time.Before(w.From) && (w.Until.IsZero() || r.Time.Before(w.Until)) {
			return true
		}
	}
	return false
}

// A reused name can identify multiple computers or disjoint periods.
// Both bounds must enter the page cache key in readCleared.
type passedWindow struct{ From, Until time.Time }
type passedWindows map[string][]passedWindow

func (from passedWindows) add(name string, w passedWindow) {
	short, _, _ := strings.Cut(name, ".")
	from[name] = append(from[name], w)
	if short != "" && short != name {
		from[short] = append(from[short], w)
	}
}

// Cache only a summary of each day examined. Published maps are immutable.
type passedDay struct {
	size        int64
	mod         time.Time
	first, last time.Time
	hasCalls    bool
	name        string
}

type passedFrom map[string]passedDay

var passedAs atomic.Pointer[passedFrom]

// day reuses an unchanged file, including a day with Served but no Calls.
func (next passedFrom) day(path string, prev *passedFrom) (passedDay, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return passedDay{}, false
	}
	if prev != nil {
		if d, ok := (*prev)[path]; ok && d.size == fi.Size() && d.mod.Equal(fi.ModTime()) {
			next[path] = d
			return d, true
		}
	}
	day, ok := readShared(path)
	if !ok {
		return passedDay{}, false
	}
	d := passedDay{size: fi.Size(), mod: fi.ModTime(), name: strings.ToLower(strings.TrimSpace(day.Name))}
	for _, c := range day.Calls {
		if c.Time.IsZero() {
			continue
		}
		if !d.hasCalls || c.Time.After(d.last) {
			d.last = c.Time
		}
		if !d.hasCalls || c.Time.Before(d.first) {
			d.first = c.Time
			d.hasCalls = true
		}
	}
	next[path] = d
	return d, true
}

func readPassed() passedWindows {
	cs, err := os.ReadDir(OthersDir())
	if err != nil || len(cs) == 0 {
		return nil
	}
	prev := passedAs.Load()
	next := make(passedFrom)
	self, _ := Computer()
	var from passedWindows
	for _, c := range cs {
		id := c.Name()
		if !c.IsDir() || !validID(id) || id == self {
			continue
		}
		ds, _ := os.ReadDir(filepath.Join(OthersDir(), id))
		var days []string
		for _, d := range ds {
			if day, ok := strings.CutSuffix(d.Name(), ".json"); ok {
				days = append(days, day)
			}
		}
		slices.Sort(days)
		// The name sidecar labels the computer today. The day files
		// themselves record which name it used in the past.
		var name string
		var span passedWindow
		var last time.Time
		for _, day := range days {
			d, ok := next.day(sharedFile(id, day), prev)
			if !ok {
				continue
			}
			if d.name != name {
				if !span.From.IsZero() {
					// Until is exclusive. Include the last observed instant
					// without inferring the sender's midnight from a timestamp.
					span.Until = last.Add(time.Nanosecond)
					if d.hasCalls && d.first.Before(span.Until) {
						span.Until = d.first
					}
					from.add(name, span)
				}
				name = d.name
				span = passedWindow{}
				last = time.Time{}
			}
			// A blank name or Served-only day can close a previous
			// name, but cannot start a window of forwarded calls.
			if name == "" || !d.hasCalls {
				continue
			}
			if from == nil {
				from = make(passedWindows)
			}
			if span.From.IsZero() || d.first.Before(span.From) {
				span.From = d.first
			}
			if d.last.After(last) {
				last = d.last
			}
		}
		if !span.From.IsZero() {
			from.add(name, span)
		}
	}
	// Never publish a stale scan over a concurrent KeepShared invalidation.
	passedAs.CompareAndSwap(prev, &next)
	return from
}
