package sessions

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// The Sessions page's poll finds one session grown while an agent works,
// and the listing kept was then made again whole: every session grouped,
// sorted and assembled to change one row. The rows of the sessions the
// changed files are of are made again instead, and put where they sort;
// the rest is the kept listing's own (#2278).

// listFrom is what a listing's rows are made from beside their own files.
type listFrom struct {
	copies, branches map[string]string // ccFamily's
	identities       map[string]CodexIdentity
	taskTitles       map[codexTaskTitle]string
}

func listFromOf(files []file) listFrom {
	copies, branches := ccFamily(files)
	return listFrom{copies: copies, branches: branches,
		identities: codexIdentitySnapshot(files), taskTitles: codexSubagentTaskTitles(files)}
}

// rowsMade counts the rows assembled for a listing (row), for the tests:
// what a poll costs is told by them. Guarded by mu.
var rowsMade int

// row is the row of the session key, of groups' files: a copy of it, or the
// session it branched from, is named only when it is among them.
func (from *listFrom) row(key string, groups map[string][]file, copyIDs map[string][]string, price func(string) *catalog.Price,
	titles func(string) string, orca func(agent, id string) orcaName) (Session, bool) {
	if from.copies[key] != "" || len(groups[key]) == 0 {
		return Session{}, false
	}
	rowsMade++
	s, ok := assemble(groups[key], price, titles, orca)
	if !ok {
		return s, false
	}
	s.Copies = copyIDs[key]
	setBranch(&s, from.branches[key], groups)
	setSessionCodexIdentity(&s, from.identities)
	setSessionCodexTaskTitle(&s, from.taskTitles)
	return s, true
}

// listPlace says where a session's row goes among those last active when
// it was: by when their files last changed, in unix nanoseconds.
type listPlace struct {
	key    string
	latest int64
}

func placeOf(key string, fs []file) listPlace {
	p := listPlace{key, math.MinInt64}
	for i := range fs {
		t := fs[i].changedTime()
		if st := cache[fs[i].path]; st != nil && st.Last.After(t) {
			t = st.Last
		}
		if !t.IsZero() {
			p.latest = max(p.latest, t.UnixNano())
		}
	}
	return p
}

func (p listPlace) compare(q listPlace) int {
	return cmp.Or(cmp.Compare(q.latest, p.latest), strings.Compare(p.key, q.key))
}

// listOrder is a listing's order: the last active first.
func listOrder(a, b *Session, p, q listPlace) int {
	return cmp.Or(b.Last.Compare(a.Last), p.compare(q))
}

// grow brings the listing kept up to date with files, which differ from
// those it was made of by c: it is what listing them anew would make. It
// reports false when that takes listing them anew.
func (k *listKept) grow(c filesChanged, files []file, price func(string) *catalog.Price, titles func(string) string) bool {
	// what Antigravity's databases share is told apart over all of them
	if slices.ContainsFunc(c.was, func(f keptFile) bool { return f.agent == "antigravity" }) ||
		slices.ContainsFunc(c.now, func(j int) bool { return files[j].agent == "antigravity" }) {
		return false
	}
	was, now := k.from, listFromOf(files)

	// the sessions to make again: those the changed files are of, a copy
	// kept in another session than it was, the ones these are kept in,
	// those Codex says something else of, and those branched from one of
	// these
	keys := map[string]bool{}
	for i := range c.was {
		keys[c.was[i].key] = true
	}
	for _, j := range c.now {
		keys[files[j].key] = true
	}
	changedIDs(was.copies, now.copies, func(key string) { keys[key] = true })
	changedIDs(was.branches, now.branches, func(key string) { keys[key] = true })
	for _, key := range slices.Collect(maps.Keys(keys)) {
		for _, keeper := range []string{was.copies[key], now.copies[key]} {
			if keeper != "" {
				keys[keeper] = true
			}
		}
	}
	for key, head := range now.branches {
		if keys[head] {
			keys[key] = true
		}
	}
	ids := map[string]bool{}
	changedIDs(was.identities, now.identities, func(id string) { ids[id] = true })
	changedIDs(was.taskTitles, now.taskTitles, func(t codexTaskTitle) { ids[t.child] = true })
	if len(ids) > 0 {
		for i := range k.out {
			if k.out[i].Agent == "codex" && ids[k.out[i].ID] {
				keys[k.places[i].key] = true
			}
		}
	}

	// made of their files, and those of the sessions their rows name
	named := maps.Clone(keys)
	for key := range keys {
		named[now.branches[key]] = true
	}
	for key, keeper := range now.copies {
		if keys[keeper] {
			named[key] = true
		}
	}
	groups := byKey(files, func(f *file) bool { return named[f.key] })
	copyIDs, orca := copiesByKeeper(now.copies, groups), orcaTitleOf()
	price, titles = k.asking(price, titles)
	var places []listPlace
	var rows []Session
	for key := range keys {
		p := placeOf(key, groups[key])
		if k.cut && p.compare(k.last) > 0 {
			continue // among those left out, which of them comes first unknown
		}
		if s, ok := now.row(key, groups, copyIDs, price, titles, orca); ok {
			at := 0
			for at < len(rows) && listOrder(&rows[at], &s, places[at], p) < 0 {
				at++
			}
			rows, places = slices.Insert(rows, at, s), slices.Insert(places, at, p)
		}
	}
	k.put(keys, rows, places)
	if len(k.out) > k.limit {
		k.cutToLimit()
	} else if k.cut && len(k.out) < k.limit {
		return false // one of those left out is listed now
	}
	k.names(rows)
	k.titles.settle()
	k.from = now
	k.made++
	if c.moved {
		k.keepFiles(files)
	} else {
		for _, j := range c.now {
			k.files[j] = keptFileOf(files[j])
		}
	}
	return true
}

// put puts rows, in the listing's order, in place of the rows of keys.
func (k *listKept) put(keys map[string]bool, rows []Session, places []listPlace) {
	n := 0 // rows staying
	for i := range k.places {
		if keys[k.places[i].key] {
			continue
		}
		if n != i {
			k.out[n], k.places[n] = k.out[i], k.places[i]
		}
		n++
	}
	if all := n + len(rows); all <= len(k.out) {
		clear(k.out[all:])
		k.out, k.places = k.out[:all], k.places[:all]
	} else {
		k.out, k.places = append(k.out, rows[:all-len(k.out)]...), append(k.places, places[:all-len(k.places)]...)
	}
	// from the last on, each moves those after it to where they end up
	for i := len(rows) - 1; i >= 0; i-- {
		at := sort.Search(n, func(j int) bool { return listOrder(&k.out[j], &rows[i], k.places[j], places[i]) > 0 })
		copy(k.out[at+i+1:], k.out[at:n])
		copy(k.places[at+i+1:], k.places[at:n])
		k.out[at+i], k.places[at+i] = rows[i], places[i]
		n = at
	}
}

// cutToLimit leaves out the rows past the limit, by their places, as a
// listing made anew stops at it.
func (k *listKept) cutToLimit() {
	places := slices.Clone(k.places)
	slices.SortFunc(places, listPlace.compare)
	k.cut, k.last = true, places[k.limit-1]
	n := 0
	for i := range k.places {
		if k.places[i].compare(k.last) <= 0 {
			k.out[n], k.places[n] = k.out[i], k.places[i]
			n++
		}
	}
	clear(k.out[n:])
	clear(k.places[n:])
	k.out, k.places = k.out[:n], k.places[:n]
}
