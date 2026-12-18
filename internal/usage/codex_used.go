package usage

import (
	"slices"
	"sync"
	"time"
)

// codexUsedDays is how far back CodexUsed and AntigravityUsed look.
const codexUsedDays = 30

// usedMemo is one agent's models used (agentUsed), kept for a minute.
type usedMemo struct {
	sync.Mutex
	agent string
	path  string
	at    time.Time
	gen   int // counted up by usedNew: a read begun before it is not kept
	all   []string
	byKey map[string][]string
}

var (
	codexUsedMemo       = usedMemo{agent: "codex"}
	antigravityUsedMemo = usedMemo{agent: "antigravity"}
)

// CodexUsed is the models Codex asked for in the last 30 days, as its
// records name them (a ChatGPT account's own as codex/<slug>), most
// recently used first, at most 100. Codex's model list puts these where the
// Codex app reads it (codexcat.Fit). It is read again at most once a
// minute, the list's ETag being on every reply Codex gets, or at once when
// Codex uses a model it hadn't (codexUsedNew). A call that failed counts:
// the user chose that model all the same.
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

func (m *usedMemo) used() ([]string, map[string][]string) {
	path, now := Path(), time.Now()
	m.Lock()
	if m.path == path && now.Sub(m.at) < time.Minute && !m.at.After(now) {
		all, byKey := m.all, m.byKey
		m.Unlock()
		return all, byKey
	}
	gen := m.gen
	m.Unlock() // the read is done outside: a reply's ETag waits on the lock
	last := map[string]time.Time{}
	keyLast := map[string]map[string]time.Time{}
	readLogSnapshot().visit(now.Add(-codexUsedDays*24*time.Hour), func(r Record) {
		if !m.choice(r) {
			return
		}
		if r.Time.After(last[r.Requested]) {
			last[r.Requested] = r.Time
		}
		k := keyLast[r.CallerKeyID]
		if k == nil {
			k = map[string]time.Time{}
			keyLast[r.CallerKeyID] = k
		}
		if r.Time.After(k[r.Requested]) {
			k[r.Requested] = r.Time
		}
	})
	all := mostRecent(last)
	byKey := make(map[string][]string, len(keyLast))
	for id, k := range keyLast {
		byKey[id] = mostRecent(k)
	}
	m.Lock()
	if m.gen == gen {
		m.path, m.at, m.all, m.byKey = path, now, all, byKey
	}
	m.Unlock()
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
		m.gen++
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
