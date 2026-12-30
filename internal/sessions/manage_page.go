package sessions

import (
	"cmp"
	"hash/maphash"
	"slices"
	"strings"
	"time"
)

// The management page shows a page of an agent's sessions, 500 of the
// thousands a long history has. Its rows are placed first, by what says
// where each goes (its id, its last moment and the thread it is a subagent
// of), and only the ones the page shows are made whole: priced, titled,
// their subagents and their agent's program looked for. Making every one
// of ~11k Codex threads whole for the 500 shown was most of the ~190 MB an
// open of the page allocated.

// fileGroups are files by session, each session's in the files' order. A
// session of one file, as most are, is a slice of the files themselves:
// byKey copies every file. So the files are only read, and a session of
// more has a copy of its own, in order (sortSessionFiles).
type fileGroups struct {
	at    map[string]int32 // where in lists a session is, by its key
	lists [][]file
}

func groupFiles(files []file) fileGroups {
	mains := 0 // about as many sessions: a subagent's file is one of its own's
	for i := range files {
		if files[i].main {
			mains++
		}
	}
	g := fileGroups{at: make(map[string]int32, mains)}
	in := make([]int32, len(files)) // each file's session
	n := make([]int32, 0, mains)    // how many files each session has
	for i := range files {
		at, ok := g.at[files[i].key]
		if !ok {
			at = int32(len(n))
			n = append(n, 0)
			g.at[files[i].key] = at
		}
		n[at]++
		in[i] = at
	}
	many := 0
	for _, c := range n {
		if c > 1 {
			many += int(c)
		}
	}
	g.lists = make([][]file, len(n))
	room := make([]file, many)
	for i := range files {
		at := in[i]
		if n[at] == 1 {
			g.lists[at] = files[i : i+1 : i+1]
			continue
		}
		if g.lists[at] == nil {
			g.lists[at] = room[:0:n[at]]
			room = room[n[at]:]
		}
		g.lists[at] = append(g.lists[at], files[i])
	}
	for _, fs := range g.lists {
		if len(fs) > 1 {
			sortSessionFiles(fs)
		}
	}
	return g
}

// of is the files of the session key names, nil for none.
func (g fileGroups) of(key string) []file {
	if at, ok := g.at[key]; ok {
		return g.lists[at]
	}
	return nil
}

// agentRows are the sessions of one agent, newest first, placed and not
// made whole. Under mu, and until done is called.
type agentRows struct {
	agent      string
	all        []file
	groups     fileGroups
	rows       []agentRow
	order      []int32 // rows, newest first
	identities map[string]CodexIdentity
	// copies are the sessions that are no row (ccCopies), branches as
	// ccFamily gives them
	copies, branches map[string]string
	pending          map[string]bool // paths not read yet (quickRead)
	done             func()
}

// agentRow is what places a session among its agent's.
type agentRow struct {
	files  []file
	id     string
	last   time.Time
	parent string // the thread it is a subagent of, "" for none
}

func (l *agentRows) at(i int) *agentRow { return &l.rows[l.order[i]] }

// rowsOf places agent's sessions. all is every session file and groups
// all's; quick reads what changed as quickRead does.
func rowsOf(agent string, all []file, groups fileGroups, quick bool) *agentRows {
	pending, done := readFor(all, func(f *file) bool { return f.agent == agent }, quick)
	l := placeRows(agent, all, groups, lastOf)
	l.pending, l.done = pending, done
	return l
}

// placeRows places agent's sessions by the parses kept, last being when a
// session's files were last active.
func placeRows(agent string, all []file, groups fileGroups, last func([]file) time.Time) *agentRows {
	l := &agentRows{agent: agent, all: all, groups: groups, done: func() {}}
	if agent == "antigravity" {
		var mine []file
		for i := range all {
			if all[i].agent == agent {
				mine = append(mine, all[i])
			}
		}
		l.groups = groupFiles(antigravityUsage(mine))
	}
	if agent == "codex" {
		l.identities = codexIdentitySnapshot(all)
	}
	if parserFor(agent).claude {
		l.copies, l.branches = ccFamily(all)
	}
	n := 0
	for _, fs := range l.groups.lists {
		if fs[0].agent == agent {
			n++
		}
	}
	l.rows = make([]agentRow, 0, n)
	for _, fs := range l.groups.lists {
		if fs[0].agent != agent || l.copies[fs[0].key] != "" {
			continue
		}
		r := agentRow{files: fs, id: sessionID(fs), last: last(fs)}
		if i, ok := l.identities[r.id]; ok && i.Role == codexRoleSubagent {
			r.parent = i.ParentSession
		}
		l.rows = append(l.rows, r)
	}
	gone := orphanSubagents(len(l.rows), func(i int) (string, string) { return l.rows[i].id, l.rows[i].parent })
	l.order = make([]int32, 0, len(l.rows))
	for i := range l.rows {
		if gone == nil || !gone[i] {
			l.order = append(l.order, int32(i))
		}
	}
	slices.SortFunc(l.order, func(i, j int32) int {
		a, b := &l.rows[i], &l.rows[j]
		if c := b.last.Compare(a.last); c != 0 {
			return c
		}
		return cmp.Or(cmp.Compare(a.id, b.id), cmp.Compare(a.files[0].path, b.files[0].path))
	})
	return l
}

// lastOf is when the session of fs, in order (sortSessionFiles), was last
// active, as assembleListed says it.
func lastOf(fs []file) time.Time {
	var last time.Time
	for i := range fs {
		if st := cmp.Or(fs[i].m().antigravityUsage, cache[fs[i].path]); st != nil && st.Last.After(last) {
			last = st.Last
		}
	}
	if last.IsZero() {
		last = fs[0].mod.Time()
	}
	return last
}

// drop takes the rows out says off the list.
func (l *agentRows) drop(out func(r *agentRow) bool) {
	l.order = slices.DeleteFunc(l.order, func(i int32) bool { return out(&l.rows[i]) })
}

// place is where row i's session is and the thread it is a subagent of,
// for tops and subagentsAmong.
func (l *agentRows) place(i int) (sessionAt, string) {
	r := l.at(i)
	return sessionAt{l.agent, r.files[0].m().wsl, r.id}, r.parent
}

// conversations is how many conversations the rows are (CountConversations).
func (l *agentRows) conversations() int { return countTops(len(l.order), l.place) }

// whole makes the rows named whole, in the order named, each with what its
// subagents spent (Whole), theirs summed from the whole list. alias renames
// their models (provider.UsageAlias), nil for none.
func (l *agentRows) whole(rows []int, alias func(string) string) []Managed {
	// the sessions copied from and branched off, by key, as setBranch and
	// copiesByKeeper look them up
	kin := map[string][]file{}
	for k, keeper := range l.copies {
		if fs := l.groups.of(k); len(fs) > 0 && fs[0].agent == l.agent {
			kin[k], kin[keeper] = fs, l.groups.of(keeper)
		}
	}
	for _, head := range l.branches {
		kin[head] = l.groups.of(head)
	}
	copyIDs := copiesByKeeper(l.copies, kin)
	price, titles, orca := pricer(), codexTitleOf(), orcaTitleOf()
	var tasks map[codexTaskTitle]string // read for the first row that needs them
	out := make([]Managed, 0, len(rows))
	for _, i := range rows {
		fs := l.at(i).files
		s, _ := assemble(fs, price, titles, orca)
		s.Copies = copyIDs[fs[0].key]
		setBranch(&s, l.branches[fs[0].key], kin)
		setSessionCodexIdentity(&s, l.identities)
		if untitledSubagent(&s) {
			if tasks == nil {
				tasks = codexSubagentTaskTitles(l.all)
			}
			setSessionCodexTaskTitle(&s, tasks)
		}
		listed(&s)
		// a WSL distro's too (TJHHHH): moved out over \\wsl.localhost
		m := Managed{Session: s, Files: len(fs)}
		m.Deletable, m.Undeletable = rowDeletable(l.agent, s, fs)
		m.Forget = !Deletable(l.agent) && Forgettable(l.agent)
		m.Permanent = l.agent == "opencode" && m.Deletable && !m.Forget
		m.Deletable = m.Deletable || m.Forget
		for _, f := range fs {
			m.Size += f.size
			m.Pending = m.Pending || l.pending[f.path]
			if st := cache[f.path]; st != nil && f.main {
				for _, d := range st.Days.all() {
					m.Messages += d.Prompts + d.Replies
				}
			}
		}
		out = append(out, m)
	}
	if l.agent == "codex" {
		codexProviders(out, l.groups.of)
	}
	aliasManaged(out, alias)
	kids := subagentsAmong(len(l.order), l.place)
	if kids == nil {
		return out
	}
	made := make(map[int]*Session, len(rows)) // the sessions made, by row
	for j, i := range rows {
		made[i] = &out[j].Session
	}
	for j, i := range rows {
		under := kids.under(i)
		if len(under) == 0 {
			continue
		}
		out[j].Whole = wholeOf(&out[j].Session, len(under), func(n int) *Session {
			i := under[n]
			if made[i] == nil {
				// not on the page: only what it spent is asked of it
				s, _ := assembleListed(l.at(i).files, price, titles, orca)
				if alias != nil {
					aliasSession(&s, alias)
				}
				made[i] = &s
			}
			return made[i]
		})
	}
	return out
}

// everyRow makes every row whole.
func (l *agentRows) everyRow(alias func(string) string) []Managed {
	rows := make([]int, len(l.order))
	for i := range rows {
		rows[i] = i
	}
	return l.whole(rows, alias)
}

// ccFamilyMemo is what ccFamily last said of a few lists of files, by what
// it judged them by (ccFamilySum): the management page and each poll of
// Sessions ask it of every Claude Code file two or three times over while
// none of them has changed. The maps are shared: they are only read. Under
// mu; the last asked is first.
var ccFamilyMemo []ccFamilySaid

const ccFamilyMemoSize = 4

type ccFamilySaid struct {
	sum              ccFamilySum
	copies, branches map[string]string
}

// ccFamilySum names a list of files by all that ccFamily judges them by:
// each Claude Code main file's place, change and first and last message.
// The day is in it, as what is kept on disk is marked used by the day.
type ccFamilySum struct {
	hash  uint64
	files int
	size  int64
	day   int64
}

var ccFamilySeed = maphash.MakeSeed()

func ccFamilySumOf(files []file) ccFamilySum {
	s := ccFamilySum{day: ccToday()}
	var h maphash.Hash
	h.SetSeed(ccFamilySeed)
	word := func(v string) {
		h.WriteString(v)
		h.WriteByte(0)
	}
	num := func(v int64) { maphash.WriteComparable(&h, v) }
	for i := range files {
		f := &files[i]
		if !f.main || !parserFor(f.agent).claude {
			continue
		}
		st := cache[f.path]
		if st == nil {
			continue
		}
		m := st.more()
		if m.Root == "" || m.Leaf == "" {
			continue
		}
		s.files++
		s.size += f.size
		word(f.key)
		word(f.m().wsl)
		word(f.path)
		word(m.Root)
		word(m.Leaf)
		num(f.size)
		num(f.mod.UnixNano())
		num(st.Start.UnixNano())
		num(int64(len(m.Compacts)))
		for _, c := range m.Compacts {
			word(c)
		}
	}
	s.hash = h.Sum64()
	return s
}

// ccFamily is ccFamilyJudged, kept while none of the files changes.
func ccFamily(files []file) (copies, branches map[string]string) {
	sum := ccFamilySumOf(files)
	if sum.files < 2 {
		return ccFamilyJudged(files)
	}
	for i, k := range ccFamilyMemo {
		if k.sum == sum {
			copy(ccFamilyMemo[1:i+1], ccFamilyMemo[:i])
			ccFamilyMemo[0] = k
			return k.copies, k.branches
		}
	}
	copies, branches = ccFamilyJudged(files)
	if len(ccFamilyMemo) < ccFamilyMemoSize {
		ccFamilyMemo = append(ccFamilyMemo, ccFamilySaid{})
	}
	copy(ccFamilyMemo[1:], ccFamilyMemo)
	ccFamilyMemo[0] = ccFamilySaid{sum, copies, branches}
	return copies, branches
}

// codexThreads are the Codex threads of groups by the id in their files'
// names, each with the thread it is a subagent of, "" for none.
func codexThreads(all []file, groups fileGroups) (ids, parents []string) {
	n := 0
	for _, fs := range groups.lists {
		if fs[0].agent == "codex" {
			n++
		}
	}
	if n == 0 {
		return nil, nil
	}
	identities := codexIdentitySnapshot(all)
	ids, parents = make([]string, 0, n), make([]string, 0, n)
	for _, fs := range groups.lists {
		if fs[0].agent != "codex" {
			continue
		}
		id, parent := strings.TrimPrefix(fs[0].key, "codex:"), ""
		if i, ok := identities[id]; ok && i.Role == codexRoleSubagent {
			parent = i.ParentSession
		}
		ids, parents = append(ids, id), append(parents, parent)
	}
	return ids, parents
}
