package sessions

import (
	"cmp"
	"slices"
	"time"
)

// The Sessions page's list of every agent's sessions, newest first (eachg0
// on X). An agent's own list reads what changed in all its files before it
// is placed. Doing that for each agent would read every session file on
// the computer to show one page, so here the rows are placed by what is
// known unread, and only the ones the page shows are read.

// EveryAgent is what ManageAsk.Pick answers for the sessions of every
// agent in one list. No agent has it as its id.
const EveryAgent = "*"

// rowAt is a row of one of ManagedRows' lists.
type rowAt struct{ list, row int32 }

// lastUnread is lastOf before the files are read: one that changed since
// its parse was active no later than it was written, so its row is where
// it will be once read, or above.
func lastUnread(fs []file) time.Time {
	last := lastOf(fs)
	for i := range fs {
		if at := fs[i].mod.Time(); toRead(&fs[i]) && at.After(last) {
			last = at
		}
	}
	return last
}

// toRead says whether f changed since the parse kept of it.
func toRead(f *file) bool { return !f.cold && unread(f, parsed(f.path)) }

// dropForgotten takes the sessions Forget took off the agent's list out.
func (l *agentRows) dropForgotten(list []hiddenGateway) {
	if len(list) == 0 || Deletable(l.agent) {
		return
	}
	hidden := hiddenIn(list)
	l.drop(func(r *agentRow) bool { return hidden(l.agent, r.id, r.last) })
}

// placeEvery places the sessions of agents in one list, reading none.
func placeEvery(agents []AgentCount, all []file, groups fileGroups, list []hiddenGateway) ManagedRows {
	r := ManagedRows{order: []rowAt{}}
	for i, a := range agents {
		l := placeRows(a.Agent, all, groups, lastUnread)
		l.dropForgotten(list)
		r.lists = append(r.lists, l)
		for row := range l.order {
			r.order = append(r.order, rowAt{int32(i), int32(row)})
		}
	}
	slices.SortFunc(r.order, func(a, b rowAt) int {
		la, lb := r.lists[a.list], r.lists[b.list]
		x, y := la.at(int(a.row)), lb.at(int(b.row))
		if c := y.last.Compare(x.last); c != 0 {
			return c
		}
		return cmp.Or(cmp.Compare(x.id, y.id), cmp.Compare(la.agent, lb.agent), cmp.Compare(a.row, b.row))
	})
	return r
}

// unreadOf are the files to read before the rows of page can be shown:
// theirs, those of the rows before them, which say where the page begins,
// and those of the subagents the rows of page sum (Whole). skip are the
// paths left out.
func (r ManagedRows) unreadOf(page []int, skip map[string]bool) []file {
	var out []file
	take := func(l *agentRows, row int) {
		for _, f := range l.at(row).files {
			if !skip[f.path] && toRead(&f) {
				out = append(out, f)
			}
		}
	}
	if len(page) == 0 {
		return nil
	}
	for i := range slices.Max(page) + 1 {
		take(r.row(i))
	}
	kids := make([]subagentTree, len(r.lists))
	for i, l := range r.lists {
		kids[i] = subagentsAmong(len(l.order), l.place)
	}
	for _, i := range page {
		if at := r.order[i]; kids[at.list] != nil {
			for _, row := range kids[at.list].under(int(at.row)) {
				take(r.lists[at.list], row)
			}
		}
	}
	return out
}

// manageEvery is the page ask.Page names of agents' sessions in one list.
// What it shows is read, as quickRead reads, and placed again: a file
// written to after its session's last turn (copied, touched) moves its row
// down, and brings one not read yet onto the page. That ends when the page
// is all read, or after as many turns as there are agents, so an open
// reads a page's rows an agent at most; rows still unread then say so
// (Pending), and the page asks again.
func manageEvery(ask ManageAsk, agents []AgentCount, all []file, groups fileGroups, list []hiddenGateway, alias func(string) string) []Managed {
	var want []file // read for this page
	taken := map[string]bool{}
	pending, done := map[string]bool(nil), func() {}
	defer func() { done() }()
	rows := placeEvery(agents, all, groups, list)
	var page []int
	for turn := 0; ; turn++ {
		if page = nil; ask.Page != nil {
			page = ask.Page(rows)
		} else {
			for i := range rows.Len() {
				page = append(page, i)
			}
		}
		more := rows.unreadOf(page, taken)
		if len(more) == 0 {
			break
		}
		if turn == max(len(agents), 2) {
			late := make(map[string]bool, len(pending)+len(more))
			for p := range pending {
				late[p] = true
			}
			for _, f := range more {
				late[f.path] = true
			}
			pending = late
			break
		}
		for _, f := range more {
			if !taken[f.path] {
				taken[f.path] = true
				want = append(want, f)
			}
		}
		// the glances of the turn before go first: quickRead lets mu go,
		// and puts back those it still needs
		done()
		pending, done = quickRead(want, all)
		rows = placeEvery(agents, all, groups, list)
	}
	of := make([][]int, len(rows.lists))
	for _, i := range page {
		at := rows.order[i]
		of[at.list] = append(of[at.list], int(at.row))
	}
	made := make([][]Managed, len(rows.lists))
	for i, l := range rows.lists {
		if l.pending = pending; len(of[i]) > 0 {
			made[i] = l.whole(of[i], alias)
		}
	}
	out := make([]Managed, 0, len(page))
	for _, i := range page {
		at := rows.order[i].list
		out = append(out, made[at][0])
		made[at] = made[at][1:]
	}
	return out
}
