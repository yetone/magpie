package usage

import (
	"maps"
	"slices"
	"sync"
	"time"
)

// codexUsedDays is how far back CodexUsed and AntigravityUsed look.
const codexUsedDays = 30

// usedFresh is how long the lists are used once read.
const usedFresh = time.Minute

// usedMemo is one agent's models used (agentUsed), kept for usedFresh.
type usedMemo struct {
	sync.Mutex
	agent string
	path  string    // the log the lists are of, "" for none read
	at    time.Time // when they were read, zero when usedNew has a newer model
	all   []string
	byKey map[string][]string
	rows  usedRows  // what was counted for them, which the next read goes on from
	load  *usedLoad // the read under way
}

// usedLoad is the read of the log under way.
type usedLoad struct {
	path string
	done chan struct{} // closed when it is over
	// stale: usedNew was told of a model since it began, which it may not
	// have seen
	stale bool
}

// usedRows is when each model was last used, by the caller's key, in the
// full blocks of the log up to cur.
type usedRows struct {
	cur  Cursor
	last map[keyModel]time.Time
}

type keyModel struct{ key, model string }

var (
	codexUsedMemo       = usedMemo{agent: "codex"}
	antigravityUsedMemo = usedMemo{agent: "antigravity"}
)

// CodexUsed is the models Codex asked for in the last 30 days, as its
// records name them (a ChatGPT account's own as codex/<slug>), most
// recently used first, at most 100. Codex's model list puts these where the
// Codex app reads it (codexcat.Fit). It is read again at most once a
// minute, the list's ETag being on every reply Codex gets, or at once when
// Codex uses a model it hadn't (codexUsedNew). One caller reads it, the
// calls since the last read alone; the others have the list as it was
// meanwhile. A call that failed counts: the user chose that model all the
// same.
func CodexUsed() []string {
	all, _ := codexUsedMemo.used()
	return all
}

// CodexUsedBy is CodexUsed for the Codex calls made with one gateway key
// alone: a key's holder is told nothing of what others used.
func CodexUsedBy(keyID string) []string {
	_, byKey := codexUsedMemo.used()
	return byKey[keyID]
}

// AntigravityUsed is CodexUsed for Antigravity's app: the models it asked
// for in the last 30 days, as it asks them (at a level, "<id>:high", when
// one was picked in its menu), most recently used first. Its catalog
// gives these their effort menu first (gateway.antigravityFit): it takes
// 32 entries, one a level, so with as many models as that, no model had
// a menu (memory on Discord).
func AntigravityUsed() []string {
	all, _ := antigravityUsedMemo.used()
	return all
}

// used is m's lists, read when they aren't fresh: by one caller at a time,
// the others going by the lists there are until it is done, or waiting for
// it when there are none. Each reply to Codex asks, so a read that every
// caller did for itself, and that was a minute old when it ended on a busy
// computer, was done over and over (#11204).
func (m *usedMemo) used() ([]string, map[string][]string) {
	for {
		path := Path()
		m.Lock()
		load := m.load
		if load != nil && load.path != path {
			load = nil // another log's
		}
		// kept from the read's end on: a slow one is no older than a quick one
		if age := time.Since(m.at); m.path == path && (load != nil || age >= 0 && age < usedFresh) {
			all, byKey := m.all, m.byKey
			m.Unlock()
			return all, byKey
		}
		if load != nil {
			m.Unlock()
			<-load.done
			continue
		}
		load = &usedLoad{path: path, done: make(chan struct{})}
		m.load = load
		rows := m.rows
		m.rows = usedRows{} // this read's alone until it is done
		m.Unlock()
		return m.read(load, rows)
	}
}

// read reads the log on from rows for load, and keeps the lists it returns.
func (m *usedMemo) read(load *usedLoad, rows usedRows) (all []string, byKey map[string][]string) {
	done := false
	defer func() { // after a panic too: those waiting then read it themselves
		m.Lock()
		if m.load == load {
			m.load = nil
			if done {
				m.path, m.at, m.all, m.byKey, m.rows = load.path, time.Now(), all, byKey, rows
				if load.stale {
					m.at = time.Time{}
				}
			}
		}
		m.Unlock()
		close(load.done)
	}()
	count := func(last map[keyModel]time.Time, r Record) {
		if k := (keyModel{r.CallerKeyID, r.Requested}); m.choice(r) && r.Time.After(last[k]) {
			last[k] = r.Time
		}
	}
	if rows.last == nil {
		rows.last = map[keyModel]time.Time{}
	}
	since := time.Now().Add(-codexUsedDays * 24 * time.Hour)
	tail := map[keyModel]time.Time{} // the last block's, read again each time
	rows.cur = visitLog(since, rows.cur,
		func() { clear(rows.last) },
		func(r Record) { count(rows.last, r) },
		func(r Record) { count(tail, r) })
	maps.DeleteFunc(rows.last, func(_ keyModel, at time.Time) bool { return at.Before(since) })
	last, keyLast := map[string]time.Time{}, map[string]map[string]time.Time{}
	for _, from := range []map[keyModel]time.Time{rows.last, tail} {
		for k, at := range from {
			of := keyLast[k.key]
			if of == nil {
				of = map[string]time.Time{}
				keyLast[k.key] = of
			}
			if at.After(of[k.model]) {
				of[k.model] = at
			}
			if at.After(last[k.model]) {
				last[k.model] = at
			}
		}
	}
	all, byKey = mostRecent(last), make(map[string][]string, len(keyLast))
	for id, of := range keyLast {
		byKey[id] = mostRecent(of)
	}
	done = true
	return all, byKey
}

// choice reports whether r is a call to a model the user chose in the
// memo's agent.
func (m *usedMemo) choice(r Record) bool {
	return r.Agent == m.agent && r.Kind == "" && !r.IsReported() && r.Requested != ""
}

// codexUsedNew has CodexUsed and AntigravityUsed read again on their next
// call when Append writes a call of their agent to a model they don't
// hold, for the call's key or at all.
func codexUsedNew(r Record) {
	codexUsedMemo.usedNew(r)
	antigravityUsedMemo.usedNew(r)
}

func (m *usedMemo) usedNew(r Record) {
	if !m.choice(r) {
		return
	}
	m.Lock()
	defer m.Unlock()
	// a list of 100 is full: a model past it waits for the minute
	isNew := func(l []string) bool { return len(l) < 100 && !slices.Contains(l, r.Requested) }
	if isNew(m.all) || isNew(m.byKey[r.CallerKeyID]) {
		m.at = time.Time{}
		if m.load != nil {
			m.load.stale = true
		}
	}
}

// mostRecent is the models in last, the latest first, at most 100.
func mostRecent(last map[string]time.Time) []string {
	used := make([]string, 0, len(last))
	for m := range last {
		used = append(used, m)
	}
	slices.SortFunc(used, func(a, b string) int {
		if c := last[b].Compare(last[a]); c != 0 {
			return c
		}
		if a < b {
			return -1
		}
		if a > b {
			return 1
		}
		return 0
	})
	if len(used) > 100 {
		used = used[:100]
	}
	return used
}
