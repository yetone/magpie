package sessions

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// While an agent works, its session's file grows between two polls of the
// Usage or Sessions page and nothing else does. Each poll then put every
// day and every session of every kept range together again: ~140 ms and
// ~97 MB for a history of 18k files, to change one day's rows and one
// session's (#2278). The ranges kept are brought up to date instead, from
// the files that changed: the sessions those files are of are summed up
// again, and the days those files' own changed on, from every file with
// something on them; the rest is the kept ranges' own.

// statsFrom is what a range's stats are made from beside the files' own
// parses.
type statsFrom struct {
	statsView
	identities map[string]CodexIdentity
	taskTitles map[codexTaskTitle]string
	// for the read alone, nil once kept: the files, with the usage
	// antigravityUsage gives them, the same as kept, and the folder and
	// app of each session of theirs
	files        []file
	kept         []keptFile
	folder, apps map[string]string
}

// statsView is how a read counts the files' parses.
type statsView struct {
	copies map[string]string // the session a copy's files count in, by key
	copied map[string]*state // what a copy's or a branch's file counts, by path
}

// statsFromOf reads it of files.
func statsFromOf(files []file) *statsFrom {
	s := &statsFrom{files: antigravityUsage(files)}
	s.identities = codexIdentitySnapshot(s.files)
	s.taskTitles = codexSubagentTaskTitles(s.files)
	// a copy of a conversation is counted in the session it is kept in
	// (ccCopies): its subagents' files, and what its own file holds that
	// the keeper's doesn't (ccCopyStates), not the messages both hold. A
	// branch (ccFamily) is its own session, and counts only what the
	// session it was forked from doesn't hold, so the shared part is
	// counted once.
	copies, branches := ccFamily(s.files)
	s.statsView = statsView{copies: copies, copied: ccCopyStates(s.files, ccJoin(copies, branches))}
	return s
}

// done lets go of what only the read needed.
func (s *statsFrom) done() {
	if s != nil {
		s.files, s.kept, s.folder, s.apps = nil, nil, nil, nil
	}
}

// usage is the usage antigravityUsage gives f, nil for f's parse's own.
func (f *file) usage() *state {
	if f.more == nil {
		return nil
	}
	return f.more.antigravityUsage
}

// counted is the session, by key, that the file at path of the session key
// counts in, and what of it counts there: st, its parse, but for a copy's
// file or a branch's. nil when nothing does.
func (v statsView) counted(key, path string, st *state) (string, *state) {
	own := v.copied[path]
	if keeper := v.copies[key]; keeper != "" {
		return keeper, own
	}
	return key, cmp.Or(own, st)
}

// statsOnly is the part of a range statsOfRange makes: the days in dates,
// and the sessions in keys. from is the range's first day.
type statsOnly struct {
	dates, keys map[string]bool
	from        string
}

// foldersOf is each session's folder, by key, as its own file has it: a
// subagent's file counts in it too.
func foldersOf(files []keptFile) map[string]string {
	folder := map[string]string{}
	for i := range files {
		if f := &files[i]; f.main && f.st != nil && f.st.Cwd != "" && folder[f.key] == "" {
			folder[f.key] = f.st.Cwd
		}
	}
	return folder
}

// filesChanged is how the files listed differ from those kept.
type filesChanged struct {
	was []keptFile // those changed or gone, as kept
	now []int      // those changed or new, in the listing
	// moved: files came or went, so those after them are not where they
	// were. When none did, was[i] was where now[i] is.
	moved bool
}

// resyncWithin is how far the listing is looked through for where it and
// the kept files meet again after files came or went.
const resyncWithin = 64

// changedFiles is how files differ from kept. ok is false when too much
// does for the difference to be worth following, or when files both have
// are in another order.
func changedFiles(kept []keptFile, files []file) (c filesChanged, ok bool) {
	most := 64 + len(files)/8
	gone := map[fileOf]bool{}
	var came []int
	i, j := 0, 0
	for i < len(kept) || j < len(files) {
		if len(c.was)+len(c.now) > most {
			return c, false
		}
		if i < len(kept) && j < len(files) && kept[i].path == files[j].path {
			if kept[i] != keptFileOf(files[j]) {
				c.was, c.now = append(c.was, kept[i]), append(c.now, j)
			}
			i, j = i+1, j+1
			continue
		}
		// some went, or some came, or both: on to the nearest file both have
		a, b, met := resync(kept[i:], files[j:])
		if !met {
			return c, false
		}
		c.moved = true
		for ; a > 0; a-- {
			c.was = append(c.was, kept[i])
			gone[fileOf{kept[i].key, kept[i].path}] = true
			i++
		}
		for ; b > 0; b-- {
			c.now, came = append(c.now, j), append(came, j)
			j++
		}
	}
	for _, j := range came {
		if gone[fileOf{files[j].key, files[j].path}] {
			return c, false // it moved
		}
	}
	return c, true
}

// resync is how many files went from the front of kept, and how many came
// to the front of files, before the first both have.
func resync(kept []keptFile, files []file) (gone, came int, ok bool) {
	for n := 1; n <= resyncWithin; n++ {
		for g := max(0, n-len(files)); g <= min(n, len(kept)); g++ {
			c := n - g
			if g == len(kept) && c == len(files) ||
				g < len(kept) && c < len(files) && kept[g].path == files[c].path {
				return g, c, true
			}
		}
	}
	return 0, 0, false
}

// fileOf names a file in a listing.
type fileOf struct{ key, path string }

// fileRows is where a file's days are counted in the days' rows.
type fileRows struct {
	agent, cwd string
	st         *state
}

// filesOf are those of files that are of, or count in, a session of keys.
func (v statsView) filesOf(files []keptFile, keys map[string]bool) []keptFile {
	var of []keptFile
	for i := range files {
		f := &files[i]
		if key, _ := v.counted(f.key, f.path, f.st); keys[key] || keys[f.key] {
			of = append(of, *f)
		}
	}
	return of
}

// rowsOf is it for each of files that counts in one of keys, when files
// are all of theirs. ok is false when a file is listed twice.
func (v statsView) rowsOf(files []keptFile, keys map[string]bool) (rows map[fileOf]fileRows, ok bool) {
	folder, apps := foldersOf(files), appsOf(files)
	rows = make(map[fileOf]fileRows, len(files))
	for i := range files {
		f := &files[i]
		id := fileOf{f.key, f.path}
		if _, twice := rows[id]; twice {
			return nil, false
		}
		if key, st := v.counted(f.key, f.path, f.st); st != nil && keys[key] {
			rows[id] = fileRows{agent: cmp.Or(apps[key], f.agent), cwd: cmp.Or(folder[key], st.Cwd), st: st}
		}
	}
	return rows, true
}

// changedIDs are the ids a and b, by id, don't say the same of.
func changedIDs[K comparable, V comparable](a, b map[K]V, changed func(K)) {
	if reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer() {
		return
	}
	for id, v := range a {
		if w, ok := b[id]; !ok || w != v {
			changed(id)
		}
	}
	for id := range b {
		if _, ok := a[id]; !ok {
			changed(id)
		}
	}
}

// grow brings the ranges kept, and native, up to date with files, which
// differ from those they were read from by c: what they come to is what
// reading them again would. It reports false when that takes reading them
// again, and leaves out a range that does. asked are the ranges this read
// is for; one no read asked for lately is let go.
func (k *statsHeld) grow(c filesChanged, files []file, asked []int, price func(string) *catalog.Price, titles func(string) string,
	orca func(agent, id string) orcaName, alias func(string) string) bool {
	if k.from == nil {
		return false
	}
	// what Antigravity's databases share is told apart over all of them
	for i := range c.was {
		if c.was[i].agent == "antigravity" {
			return false
		}
	}
	for _, j := range c.now {
		if files[j].agent == "antigravity" {
			return false
		}
	}
	was, now := k.from, statsFromOf(files)

	// the sessions to sum up again: those a changed file is of or counts
	// in, a copy kept in another session than it was, with both of these,
	// those counting another part of a copy's or branch's file, and those
	// Codex says something else of
	keys := map[string]bool{}
	changedIDs(was.copies, now.copies, func(key string) {
		keys[key] = true
		for _, keeper := range []string{was.copies[key], now.copies[key]} {
			if keeper != "" {
				keys[keeper] = true
			}
		}
	})
	of := func(v statsView, f *keptFile) {
		key, _ := v.counted(f.key, f.path, f.st)
		keys[f.key], keys[key] = true, true
	}
	for i := range c.was {
		of(was.statsView, &c.was[i])
	}
	for _, j := range c.now {
		f := keptFileOf(files[j])
		of(now.statsView, &f)
	}
	paths, ids := map[string]bool{}, map[string]bool{}
	changedIDs(was.copied, now.copied, func(path string) { paths[path] = true })
	changedIDs(was.identities, now.identities, func(id string) { ids[id] = true })
	changedIDs(was.taskTitles, now.taskTitles, func(t codexTaskTitle) { ids[t.child] = true })
	if len(paths)+len(ids) > 0 {
		for i := range k.files {
			f := &k.files[i]
			if paths[f.path] || f.agent == "codex" && len(ids) > 0 &&
				(ids[strings.TrimPrefix(f.key, "codex:")] || f.st != nil && ids[f.st.ID]) {
				of(now.statsView, f)
			}
		}
	}

	wasOf := was.filesOf(k.files, keys)
	if c.moved {
		k.files = make([]keptFile, len(files))
		for i, f := range files {
			k.files[i] = keptFileOf(f)
		}
	} else {
		for _, j := range c.now {
			k.files[j] = keptFileOf(files[j])
		}
	}
	now.kept = k.files

	// the days to add up again: those a file's own changed on, and each of
	// a file's that counts under another agent or folder than it did
	dates := map[string]bool{}
	rowsWas, ok := was.rowsOf(wasOf, keys)
	if !ok {
		return false
	}
	rowsNow, ok := now.rowsOf(now.filesOf(now.kept, keys), keys)
	if !ok {
		return false
	}
	every := func(st *state) {
		for date := range st.Days.all() {
			dates[date] = true
		}
	}
	for id, a := range rowsWas {
		b, ok := rowsNow[id]
		if !ok {
			every(a.st)
			continue
		}
		if a.agent != b.agent || a.cwd != b.cwd || k.inRangesOtherwise(a.st, b.st) {
			every(a.st)
			every(b.st)
			continue
		}
		if a.st == b.st {
			continue
		}
		for date, d := range a.st.Days.all() {
			if e, ok := b.st.Days.get(date); !ok || d != e && !reflect.DeepEqual(d, e) {
				dates[date] = true
			}
		}
		for date := range b.st.Days.all() {
			if _, ok := a.st.Days.get(date); !ok {
				dates[date] = true
			}
		}
	}
	for id, b := range rowsNow {
		if _, ok := rowsWas[id]; !ok {
			every(b.st)
		}
	}

	// the files of them: those of the sessions, those with something on
	// the days, and the rest of these ones' sessions, which say what
	// folder and agent it counts in
	with := maps.Clone(keys)
	days := slices.Collect(maps.Keys(dates))
	for i := range now.files {
		f := &now.files[i]
		key, st := now.counted(f.key, f.path, cmp.Or(f.usage(), now.kept[i].st))
		if st != nil && !with[key] && slices.ContainsFunc(days, func(date string) bool { _, ok := st.Days.find(date); return ok }) {
			with[key] = true
		}
	}
	part := &statsFrom{statsView: now.statsView, identities: now.identities, taskTitles: now.taskTitles}
	for i := range now.files {
		f := &now.files[i]
		if key, _ := now.counted(f.key, f.path, nil); with[key] || with[f.key] {
			part.files, part.kept = append(part.files, *f), append(part.kept, now.kept[i])
		}
	}
	part.folder, part.apps = foldersOf(part.kept), appsOf(part.kept)

	groups := byKey(part.files, func(f *file) bool { return keys[f.key] })
	listed := make(map[string]Session, len(groups))
	for key, fs := range groups {
		if s, ok := assembleListed(fs, price, titles, orca); ok {
			listed[key] = s
		}
	}
	if k.native != nil {
		k.native = nativeGrown(k.native, listedAs(wasOf, keys, price, titles, orca), listed)
	}

	for days, r := range k.ranges {
		if !slices.Contains(asked, days) && time.Since(r.asked) >= rangeKeptFor {
			delete(k.ranges, days)
			continue
		}
		only := &statsOnly{dates: dates, keys: keys, from: r.From}
		st := statsOfRange(days, k.today, part, listed, only, price, titles, orca)
		keepDesktop(st)
		if alias != nil {
			aliasOwned(&st, alias)
		}
		if r.Stats, ok = r.with(st, only, days); !ok {
			delete(k.ranges, days)
			continue
		}
		k.ranges[days] = r
	}
	k.from = now
	k.titles.settle()
	return true
}

// inRangesOtherwise says whether a range kept takes one of a and b and not
// the other: it leaves a file last written before it out (statsOfRange).
func (k *statsHeld) inRangesOtherwise(a, b *state) bool {
	for days := range k.ranges {
		if since := rangeSince(k.today, days); a.before(since) != b.before(since) {
			return true
		}
	}
	return false
}

// listedAs are the sessions of keys as they were listed when files were
// kept: the parses then are put back while they are put together.
func listedAs(files []keptFile, keys map[string]bool, price func(string) *catalog.Price, titles func(string) string,
	orca func(agent, id string) orcaName) map[string]Session {
	groups, held := map[string][]file{}, map[string]*state{}
	for i := range files {
		if f := &files[i]; keys[f.key] {
			g := file{agent: f.agent, key: f.key, path: f.path, size: f.size, mod: modTime(f.mod), main: f.main, readOnly: f.readOnly}
			if f.wsl != "" {
				g.w().wsl = f.wsl
			}
			groups[f.key] = append(groups[f.key], g)
			if _, twice := held[f.path]; !twice {
				held[f.path] = cache[f.path]
			}
			cache[f.path] = f.st
		}
	}
	defer func() {
		for path, st := range held {
			if cache[path] = st; st == nil {
				delete(cache, path)
			}
		}
	}()
	out := make(map[string]Session, len(groups))
	for key, fs := range groups {
		if ses, ok := assembleListed(fs, price, titles, orca); ok {
			out[key] = ses
		}
	}
	return out
}

// nativeGrown is native, every listed session's GatewayKeys, with the
// sessions was now as they are in now: native itself when they give what
// they did, and nil, to be read again, when one no longer gives a key,
// which another session may.
func nativeGrown(native map[string]bool, was, now map[string]Session) map[string]bool {
	gives := map[string]bool{}
	for _, s := range now {
		for _, key := range GatewayKeys(s) {
			gives[key] = true
		}
	}
	for _, s := range was {
		for _, key := range GatewayKeys(s) {
			if !gives[key] {
				return nil
			}
		}
	}
	out := native
	for key := range gives {
		if native[key] {
			continue
		}
		if len(out) == len(native) {
			out = maps.Clone(native) // a reader may still hold it
		}
		out[key] = true
	}
	return out
}

// with is the range with the days and sessions of only as part has them,
// in slices of its own: a reader may still hold the range's. ok is false
// when the range now begins on another day, which every session's days are
// counted from.
func (r keptRange) with(part Stats, only *statsOnly, days int) (Stats, bool) {
	out := Stats{From: r.From, To: r.To}
	out.Days = make([]Day, 0, len(r.Days)+len(part.Days))
	next := part.Days
	for _, d := range r.Days {
		for len(next) > 0 && next[0].Date <= d.Date {
			out.Days, next = append(out.Days, next[0]), next[1:]
		}
		if !only.dates[d.Date] {
			out.Days = append(out.Days, d)
		}
	}
	out.Days = append(out.Days, next...)
	if days == 0 && firstDay(out.Days, out.To) != out.From {
		return out, false
	}

	gone := make([]int, 0, len(only.keys))
	for i, key := range r.Keys {
		if only.keys[key] {
			gone = append(gone, i)
		}
	}
	n := len(r.Sessions) - len(gone) + len(part.Sessions)
	out.Sessions, out.Keys = make([]Summary, 0, n), make([]string, 0, n)
	at := 0
	// upTo takes the range's own sessions before i
	upTo := func(i int) {
		for at < i {
			end := i
			if len(gone) > 0 && gone[0] < i {
				end = gone[0]
			}
			out.Sessions, out.Keys = append(out.Sessions, r.Sessions[at:end]...), append(out.Keys, r.Keys[at:end]...)
			if at = end; len(gone) > 0 && gone[0] == at {
				at, gone = at+1, gone[1:]
			}
		}
	}
	for i := range part.Sessions {
		s := &part.Sessions[i]
		j, _ := slices.BinarySearchFunc(r.Sessions, s, func(a Summary, b *Summary) int { return summaryOrder(&a, b) })
		upTo(j)
		out.Sessions, out.Keys = append(out.Sessions, *s), append(out.Keys, s.Key)
	}
	upTo(len(r.Sessions))
	return out, true
}
