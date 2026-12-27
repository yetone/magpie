package usage

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// A plugin that lists its accounts' calls made outside magpie
// (plugin.Provider.Calls, auth.calls: Cursor's editor and cursor-agent,
// WaiooT on X) has them read into the log as reported calls, so the Usage
// page counts what the subscription spent wherever it was spent. Each is
// written once (its rid, kept by IngestReported); the calls the plugin
// sent for magpie's own gateway are the plugin's to leave out, or to list
// marked own (plugins#1835), which are noted as served here and shared
// with this computer's days, so another computer reading the same account
// counts them by this one's gateway row.
//
// A vendor lists a call before it ends, and goes on adding to it while it
// runs (Cursor's usage events, plugins#1835): a call is written once it is
// outsideSettle old and a reading at least outsideStill after it was first
// seen so finds it unchanged, or once it is outsideFinal old as it is.
// Until then it is pending, and the account's mark stays at the oldest
// pending call, so a restart reads it again.

// outsideEvery is how often the calls are read, and outsideOverlap how far
// back each reading starts before the last one ended: a vendor lists a
// call some time after it was made, and one listed late is still read.
// outsideBack is how far back the first reading goes.
const (
	outsideEvery   = 10 * time.Minute
	outsideOverlap = 30 * time.Minute
	outsideBack    = 30 * 24 * time.Hour
	// outsideSettle is how old a call must be before it is written: room
	// for it to end, and for another computer's gateway that served it to
	// say so through usage sync (every 15 minutes each way)
	outsideSettle = time.Hour
	// outsideStill is how long a call must stay as it is between two
	// readings
	outsideStill = 5 * time.Minute
	// outsideFinal is how old a call is when it is written as read
	outsideFinal = 6 * time.Hour
)

// outsidePending are the calls read but not written yet, by the
// provider's account (the marks' key), then the vendor's rid; under
// outsideMu.
var outsidePending = map[string]map[string]pendingCall{}

type pendingCall struct {
	c plugin.OutsideCall
	// seen is when the call was first read as it is
	seen time.Time
}

// sameCall is whether two readings of a call say the same of it.
func sameCall(a, b plugin.OutsideCall) bool {
	return a.Model == b.Model && a.In == b.In && a.Out == b.Out && a.CacheRead == b.CacheRead && a.CacheWrite == b.CacheWrite &&
		(a.Cost == nil) == (b.Cost == nil) && (a.Cost == nil || *a.Cost == *b.Cost)
}

// outsideIO is what a reading reaches outside the package, for the tests.
var outsideIO = struct {
	providers func() []plugin.Provider
	calls     func(ctx context.Context, provider, account string, since time.Time) ([]plugin.OutsideCall, error)
	now       func() time.Time
}{plugin.Cached, plugin.AccountCalls, time.Now}

// outsideMu holds one reading at a time.
var outsideMu sync.Mutex

func outsidePath() string { return filepath.Join(filepath.Dir(Path()), "plugin-calls.json") }

// outsideMarks are when each provider's account (provider + "\x00" + the
// plugin's account key) was last read up to.
func readOutsideMarks() map[string]time.Time {
	m := map[string]time.Time{}
	if b, err := os.ReadFile(outsidePath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func writeOutsideMarks(m map[string]time.Time) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	p := outsidePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// lastThrough is the time of the newest call magpie's gateway sent to
// provider (as the log names it), zero for none. The first reading starts
// after it: the plugin's own calls are left out only from the version that
// knows them, so one sent before could be read as made outside.
func lastThrough(id string) time.Time {
	s, err := statLogStream(Path())
	if err != nil {
		return time.Time{}
	}
	f, err := s.open(0)
	if err != nil {
		return time.Time{}
	}
	defer f.Close()
	mark := []byte(`"provider":` + quoted(id))
	var last time.Time
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.Contains(line, mark) || bytes.Contains(line, reportedMark) {
			continue
		}
		var r struct {
			T        time.Time `json:"t"`
			Provider string    `json:"provider"`
		}
		if json.Unmarshal(line, &r) == nil && r.Provider == id && r.T.After(last) {
			last = r.T
		}
	}
	return last
}

func quoted(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// ReadOutsideCalls reads each such plugin's accounts' calls since the
// last reading and writes the ones settled (above) to the log. A reading
// that fails keeps its mark, so the next one asks again from there. The
// first reading of an account by a magpie that knows the plugin's own
// calls goes 30 days back for those alone, so what another computer read
// of them before is counted once too.
func ReadOutsideCalls(ctx context.Context) {
	outsideMu.Lock()
	defer outsideMu.Unlock()
	marks := readOutsideMarks()
	changed := false
	for _, p := range outsideIO.providers() {
		if !p.Calls {
			continue
		}
		id := provider.PluginID(p.ID)
		for _, a := range p.Accounts {
			key := p.ID + "\x00" + a.Key
			ownKey := key + "\x00own"
			now := outsideIO.now()
			since, ok := marks[key]
			if !ok {
				since = now.Add(-outsideBack)
				if t := lastThrough(id); t.After(since) {
					since = t.Add(time.Minute)
				}
			}
			from := since
			if _, ok := marks[ownKey]; !ok && now.Add(-outsideBack).Before(from) {
				from = now.Add(-outsideBack)
			}
			user := provider.PluginAccountUser(p.ID, a.Key)
			// through the account's own proxy, else its provider's, as
			// its requests and usage go (ViaLogin), never the global one
			// past them: accounts given proxies of their own are kept off
			// one address (chen on Discord)
			calls, err := outsideIO.calls(provider.ViaLogin(ctx, id, user), p.ID, a.Key, from)
			if err != nil {
				continue
			}
			served := map[string]time.Time{}
			var outside []plugin.OutsideCall
			for _, c := range calls {
				at := time.UnixMilli(c.T)
				switch {
				case c.Own:
					served[p.ID+":"+c.RID] = at
				case !at.Before(since): // before it only for the plugin's own
					outside = append(outside, c)
				}
			}
			if err := keepServed(served, now); err != nil {
				continue
			}
			due, oldest := settleOutside(key, p.ID, outside, now)
			recs := make([]Record, 0, len(due))
			for _, c := range due {
				recs = append(recs, outsideRecord(p.ID, id, user, c))
			}
			if len(recs) > 0 {
				if _, err := ingestReported(recs); err != nil {
					continue
				}
			}
			// the next reading starts a little back from now, for calls
			// listed late, and from the oldest call still pending; never
			// before this one's start
			next := now.Add(-outsideOverlap)
			if !oldest.IsZero() && oldest.Before(next) {
				next = oldest
			}
			if next.Before(since) {
				next = since
			}
			marks[key] = next
			marks[ownKey] = now
			changed = true
		}
	}
	if changed {
		_ = writeOutsideMarks(marks)
	}
	SettleShared()
}

// settleOutside are the calls of one reading of an account (key) of
// plugin pluginID to write now, as the head of this file says, and the
// time of the oldest still pending (zero for none). A call this
// computer's log has, or another computer's gateway served, is dropped.
// Called with outsideMu held.
func settleOutside(key, pluginID string, calls []plugin.OutsideCall, now time.Time) (due []plugin.OutsideCall, oldest time.Time) {
	pend := outsidePending[key]
	if pend == nil {
		pend = map[string]pendingCall{}
	}
	rids := map[string]bool{}
	for _, c := range calls {
		rids[pluginID+":"+c.RID] = true
	}
	logged, ok := reportedHas(rids)
	if !ok {
		logged = map[string]bool{}
	}
	elsewhere := othersServed()
	next := map[string]pendingCall{}
	for _, c := range calls {
		rid := pluginID + ":" + c.RID
		if logged[rid] || elsewhere[rid] {
			continue
		}
		at := time.UnixMilli(c.T)
		age := now.Sub(at)
		was, had := pend[c.RID]
		switch {
		case age >= outsideFinal:
		case !had || !sameCall(was.c, c):
			next[c.RID] = pendingCall{c: c, seen: now}
			continue
		case age < outsideSettle || now.Sub(was.seen) < outsideStill:
			next[c.RID] = was
			continue
		}
		due = append(due, c)
	}
	// a call no longer listed is let go: a reading starts at the oldest
	// pending, so it would have been
	for _, p := range next {
		if at := time.UnixMilli(p.c.T); oldest.IsZero() || at.Before(oldest) {
			oldest = at
		}
	}
	if len(next) == 0 {
		delete(outsidePending, key)
	} else {
		outsidePending[key] = next
	}
	return due, oldest
}

// servedPath keeps the rids of the calls a plugin listed as its own, which
// this computer's gateway served (plugins#1835), each with its time: the
// days shared with the other computers say them (SharedDay.Served).
func servedPath() string { return filepath.Join(filepath.Dir(Path()), "plugin-served.json") }

// servedMu holds plugin-served.json still while it is written.
var servedMu sync.Mutex

func readServed() map[string]int64 {
	m := map[string]int64{}
	if b, err := os.ReadFile(servedPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// keepServed adds rids to plugin-served.json, and lets those past the
// days shared go.
func keepServed(rids map[string]time.Time, now time.Time) error {
	if len(rids) == 0 {
		return nil
	}
	servedMu.Lock()
	defer servedMu.Unlock()
	m := readServed()
	n := len(m)
	for rid, at := range rids {
		if _, ok := m[rid]; !ok {
			m[rid] = at.UnixMilli()
		}
	}
	gone := now.AddDate(0, 0, -SharedDays-2).UnixMilli()
	for rid, at := range m {
		if at < gone {
			delete(m, rid)
		}
	}
	if len(m) == n {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(servedPath()), 0o755); err != nil {
		return err
	}
	return edit.WriteAtomic(servedPath(), b)
}

// ownServed are the rids of plugin-served.json.
func ownServed() map[string]bool {
	servedMu.Lock()
	defer servedMu.Unlock()
	out := map[string]bool{}
	for rid := range readServed() {
		out[rid] = true
	}
	return out
}

// ServedDays are the rids of the calls a plugin listed as its own from the
// day of since on, by the day they were made here, each day's sorted: what
// this computer's shared days say it served (SharedDay.Served).
func ServedDays(since time.Time) map[string][]string {
	servedMu.Lock()
	m := readServed()
	servedMu.Unlock()
	from := since.Format(time.DateOnly)
	out := map[string][]string{}
	for rid, at := range m {
		day := time.UnixMilli(at).Local().Format(time.DateOnly)
		if day >= from {
			out[day] = append(out[day], rid)
		}
	}
	for _, rids := range out {
		slices.Sort(rids)
	}
	return out
}

// outsideRecord is the log's row of a call plugin (whose provider id is
// id) said its account user made outside magpie: by the plugin's own
// agent (Cursor's is the "cursor" agent), with the vendor's cost when it
// gave one a call could have (remoteCostMost, as another magpie's calls).
func outsideRecord(pluginID, id, user string, c plugin.OutsideCall) Record {
	if c.Cost != nil && !(*c.Cost >= 0 && *c.Cost <= remoteCostMost) {
		c.Cost = nil
	}
	return Record{
		Time:            time.UnixMilli(c.T).UTC(),
		Agent:           pluginID,
		Provider:        id,
		ProviderAccount: user,
		Model:           c.Model,
		Input:           int(c.In),
		Output:          int(c.Out),
		CacheRead:       int(c.CacheRead),
		CacheWrite:      int(c.CacheWrite),
		Status:          200,
		RequestID:       pluginID + ":" + c.RID,
		Session:         c.Session,
		OwnCost:         c.Cost,
	}
}

// KeepOutsideCallsRead reads the calls made outside magpie a minute after
// the start and every outsideEvery after, until ctx ends.
func KeepOutsideCallsRead(ctx context.Context) {
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		rctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		ReadOutsideCalls(rctx)
		cancel()
		t.Reset(outsideEvery)
	}
}
