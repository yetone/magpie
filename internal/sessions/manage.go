package sessions

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Managing sessions: every session of one agent, to look through and pick
// up again, and to delete — which never deletes. A deleted session's files
// are moved into magpie's own trash folder (<magpie dir>/trash/sessions/),
// with a note of where each came from, and a restore moves them back.
//
// Only the agents whose sessions are files of their own can be deleted:
// Claude Code's (and Qoder's and WorkBuddy's, kept the same way), Codex's,
// Pi's, omp's, Cursor CLI's (a chat's folder, its store and meta.json),
// DeepSeek Harness's (a session's folder, and its listing's cached row) and
// Droid's (a transcript and its .settings.json, and its subagents'; Droid's
// own session index is a cache it rebuilds from those files, as it does
// when it deletes an empty draft itself; zachzhao1984 on Discord) and
// Antigravity CLI's (agy: a conversation's brain folder, conversations/<id>.db
// and annotations/<id>.pbtxt, what agy's own delete removes; ysm119 on
// Discord) and Grok Build's (a session's folder whole, and its subagents'
// folders beside it, whose text Grok Build also copied into
// session_search.sqlite: that index's rows go first, grokSearchRowsDrop,
// and a session whose row can't be taken out stays where it is; #3003).
// agy's conversation_summaries.db and jetbox_summaries_proto.pb,
// which it keeps open, keep the row, and agy lists no conversation whose
// files are gone, as a restore brings it back to its /resume list. A
// restored Grok Build session is whole again, and the index rows it dropped
// (kept whole in the trash entry's grok_search.json) go back with it.
// Hermes's, Alma's and OpenMausBot's are rows in a database the agent keeps open and
// writes, so they are only listed, and so are OpenCode's and ZCode's, and
// Cline's, whose sessions.db lists a session whose files are gone. Kimi Code's are
// folders, but session_index.jsonl, which Kimi writes, names each one. A
// Claude Desktop (Cowork) session is a Claude Code folder inside a session
// Desktop keeps and lists itself. The agents' indexes are left as they are: Codex's
// session_index.jsonl (names by thread id) and its state database, and
// Claude Code's history.jsonl (the prompts typed, for the up arrow), are
// written by the agent while it runs, and a name or a prompt left for a
// session that is gone does nothing.

// Managed is a session as the management page lists it: what List has, and
// how big its files are, how many messages it has, and whether it can be
// deleted.
type Managed struct {
	Session
	Size      int64 `json:"size"`
	Messages  int   `json:"messages"`
	Files     int   `json:"files"`
	Deletable bool  `json:"deletable"`
	// Forget: Delete takes it off the list, its agent's files untouched
	Forget bool `json:"forget,omitempty"`
	// Permanent: Delete runs the agent's own command (e.g. `opencode session
	// delete`) to remove the session permanently rather than moving files to
	// magpie's trash, so Trash cannot restore it.
	Permanent bool `json:"permanent,omitempty"`
	// Undeletable: why a session of an agent whose sessions can be deleted
	// can't be: "cursor-editor", a chat Cursor's editor keeps in its own
	// database, or "read-only" (rowDeletable). The page says it on the
	// row's delete, never by leaving the control out (ysm119 on Discord).
	Undeletable string `json:"undeletable,omitempty"`
	// Pending: a file of it is still being read for the first time, and
	// what it spent and its messages aren't counted yet (the Sessions page
	// answers before such a read, manage_quick.go)
	Pending bool `json:"pending,omitempty"`
	// Codex: the provider the session was made with, and the one its Codex
	// uses now, whose sessions alone its history lists (#887)
	Provider     string `json:"provider,omitempty"`
	UsesProvider string `json:"uses_provider,omitempty"`
}

// AgentCount is an agent with sessions on this computer, and how many.
type AgentCount struct {
	Agent     string `json:"agent"`
	Count     int    `json:"count"`
	Deletable bool   `json:"deletable"`
}

// Deletable says whether magpie can move an agent's sessions to its trash:
// those kept as files of their own, in a layout magpie knows whole.
func Deletable(agent string) bool {
	switch agent {
	case "claude", "qoder", "qoder-cn", "workbuddy", "workbuddy-ai", "codebuddy", "codex", "pi", "raft", "cindy", "stepcode", "omp", "cursor", "dsh", "droid", "agy", "grok":
		return true
	case "opencode":
		// OpenCode keeps sessions in opencode.db; delete runs its own CLI
		// (`opencode session delete <id>`) while installed, and falls back to
		// Forget when uninstalled (uninstalled.go).
		return !cliGone("opencode")
	}
	return false
}

// rowDeletable says whether one session of an agent can be moved to the
// trash, and, for one that can't of an agent whose sessions can, why. A
// read-only session can't, except a Cursor editor transcript whose chat
// the editor keeps no longer (fileMore.loose): it is files of its own. Nor
// can OpenCode's in a WSL distro: its sessions are deleted through its own
// command, and the one here has this computer's.
func rowDeletable(agent string, s Session, fs []file) (bool, string) {
	if !Deletable(agent) {
		return false, ""
	}
	if agent == "opencode" && s.WSL != "" {
		return false, "read-only"
	}
	if !s.ReadOnly {
		return true, ""
	}
	if agent != "cursor" {
		return false, "read-only"
	}
	for _, f := range fs {
		if f.readOnly && !f.m().loose {
			return false, "cursor-editor"
		}
	}
	return true, ""
}

// ActiveWindow is how recently a session's file may have been written for
// it to count as in use, and not be deleted.
const ActiveWindow = time.Minute

// ErrActive is a session still being written: its agent may be running it.
var ErrActive = errors.New("the session was written to in the last minute; it may still be running")

// Agents are the agents with sessions on this computer, by how many.
func Agents() []AgentCount {
	readHermesAhead()
	storeMu.RLock()
	defer storeMu.RUnlock()
	mu.Lock()
	defer mu.Unlock()
	defer useDBs()()
	all := allFiles()
	return agentCounts(all, groupFiles(all))
}

// agentCounts counts them as rowsOf lists them, from the parses kept: a
// copy of a conversation is not a session of its own (ccCopies), and a
// Codex subagent thread whose parent is gone is no row (orphanSubagents).
func agentCounts(all []file, groups fileGroups) []AgentCount {
	copies := ccCopies(all)
	ids, parents := codexThreads(all, groups)
	thread := func(i int) (string, string) { return ids[i], parents[i] }
	orphans := orphanSubagents(len(ids), thread)
	// the count is of conversations: a subagent thread is part of the
	// one over it, drawn under it (shangyuan0818 on X: a conversation
	// with 86 subagents counted 87)
	top := tops(len(ids), func(i int) (sessionAt, string) { return sessionAt{id: ids[i]}, parents[i] })
	out := []AgentCount{}
	at := map[string]int{}
	codex := -1 // the thread the group is, of ids
	for _, fs := range groups.lists {
		if fs[0].agent == "codex" {
			codex++
			if orphans != nil && orphans[codex] || top[codex] != codex {
				continue
			}
		}
		if copies[fs[0].key] != "" {
			continue
		}
		i, ok := at[fs[0].agent]
		if !ok {
			i = len(out)
			at[fs[0].agent] = i
			out = append(out, AgentCount{Agent: fs[0].agent, Deletable: Removable(fs[0].agent)})
		}
		out[i].Count++
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Agent < out[j].Agent
	})
	return out
}

// forgottenOffCounts counts again, as their lists show them, the agents
// magpie can't delete the sessions of that have sessions Forget took off
// the list (the hidden list, up to their last request): agentCounts counts
// their files, so the tab of such an agent not shown still counted them
// while its list, once shown, left them out (handy on Discord: OpenCode's
// tab said 2 after both were deleted, 0 once clicked, 2 again on another
// tab). An agent left with none has no tab, as a deletable agent's last
// delete leaves it. Only an agent with a hidden session is read.
func forgottenOffCounts(counts []AgentCount, all []file, groups fileGroups, list []hiddenGateway) []AgentCount {
	if len(list) == 0 {
		return counts
	}
	some := map[string]bool{}
	for _, h := range list {
		some[h.Agent] = true
	}
	if !slices.ContainsFunc(counts, func(c AgentCount) bool { return some[c.Agent] && !Deletable(c.Agent) }) {
		return counts
	}
	out := make([]AgentCount, 0, len(counts))
	for _, c := range counts {
		if some[c.Agent] && !Deletable(c.Agent) {
			// as the manage page lists and counts the agent shown
			l := rowsOf(c.Agent, all, groups, true)
			l.dropForgotten(list)
			c.Count = l.conversations()
			l.done()
			if c.Count == 0 {
				continue
			}
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Agent < out[j].Agent
	})
	return out
}

// ListAgent is every session of one agent, the most recently active first,
// with no limit; one nothing was said in is listed too, to be cleared away.
func ListAgent(agent string) []Managed {
	alias := provider.UsageAlias()
	readHermesAhead()
	storeMu.RLock()
	defer storeMu.RUnlock()
	mu.Lock()
	defer mu.Unlock()
	loadCache()
	defer useDBs()()
	all := allFiles()
	l := rowsOf(agent, all, groupFiles(all), false)
	defer l.done()
	return l.everyRow(alias)
}

// NativeIDs are the ids of every session the agents named keep themselves,
// by agent: one nothing was said in too, as ListAgent lists it. It tells a
// gateway session an agent keeps from one only magpie saw. Only the named
// agents' files are looked at, and of those only the ones whose session id
// is inside the file are read when they changed.
func NativeIDs(agents map[string]bool) map[string]map[string]bool {
	readHermesAhead()
	storeMu.RLock()
	defer storeMu.RUnlock()
	mu.Lock()
	defer mu.Unlock()
	loadCache()
	defer useDBs()()
	out := make(map[string]map[string]bool, len(agents))
	for a := range agents {
		out[a] = map[string]bool{}
	}
	all := allFiles()
	eachNativeID(agents, all, groupFiles(all), false, func(agent, id string) { out[agent][id] = true })
	return out
}

// ManageAsk is what the session management page asks for. Its functions run
// under the sessions lock and must not call back into this package.
type ManageAsk struct {
	// Native are the agents whose own sessions' ids Keeps is told, each id
	// a request can name one by (as NativeIDs), before Pick is asked.
	Native map[string]bool
	Keeps  func(agent, id string)
	// Pick, given the counts, names the agent to list ("" for none,
	// EveryAgent for all of them).
	Pick func([]AgentCount) string
	// Page, given that agent's rows, names the ones the page shows; nil
	// shows every one. With EveryAgent it is asked again when reading the
	// rows it named moved them.
	Page func(ManagedRows) []int
}

// ManagedRows are the sessions of the agent the management page shows, or
// of every agent, newest first (those of one moment by id, then agent and
// path), before they are made whole. They are only good until
// ManageAsk.Page returns.
type ManagedRows struct {
	lists []*agentRows
	order []rowAt // the rows of lists, newest first; nil for the only list's
}

func (r ManagedRows) row(i int) (*agentRows, int) {
	if r.order == nil {
		return r.lists[0], i
	}
	return r.lists[r.order[i].list], int(r.order[i].row)
}

// Len is how many there are.
func (r ManagedRows) Len() int {
	n := 0
	for _, l := range r.lists {
		n += len(l.order)
	}
	return n
}

// Agent is the agent row i's session is of.
func (r ManagedRows) Agent(i int) string {
	l, _ := r.row(i)
	return l.agent
}

// ID is row i's session's id.
func (r ManagedRows) ID(i int) string {
	l, i := r.row(i)
	return l.at(i).id
}

// Last is when row i's session was last active.
func (r ManagedRows) Last(i int) time.Time {
	l, i := r.row(i)
	return l.at(i).last
}

// Conversations is how many conversations the rows are
// (CountConversations).
func (r ManagedRows) Conversations() int {
	n := 0
	for _, l := range r.lists {
		n += l.conversations()
	}
	return n
}

// ManageView is the session management page, read in one pass over every
// agent's files: the agents with sessions, and the agent shown with the
// sessions of it asked for, in the order asked (as ListAgent makes them).
type ManageView struct {
	Agents   []AgentCount
	Agent    string
	Sessions []Managed
}

// Manage reads the management page. Only ask.Native's agents and the one
// picked are read, and with EveryAgent only the rows shown: a change to
// another agent's sessions waits for a page that shows it (#2776). The
// sessions taken off an agent's list (Forget), until used again, are no
// rows.
func Manage(ask ManageAsk) ManageView {
	alias := provider.UsageAlias()
	hiddenMu.Lock()
	list := readHidden()
	hiddenMu.Unlock()
	readHermesAhead()
	storeMu.RLock()
	defer storeMu.RUnlock()
	mu.Lock()
	defer mu.Unlock()
	loadCache()
	defer useDBs()()
	all := allFiles()
	groups := groupFiles(all)
	v := ManageView{Agents: forgottenOffCounts(agentCounts(all, groups), all, groups, list)}
	if len(ask.Native) > 0 {
		eachNativeID(ask.Native, all, groups, true, ask.Keeps)
	}
	if v.Agent = ask.Pick(v.Agents); v.Agent == "" {
		return v
	}
	if v.Agent == EveryAgent {
		v.Sessions = manageEvery(ask, v.Agents, all, groups, list, alias)
		return v
	}
	l := rowsOf(v.Agent, all, groups, true)
	defer l.done()
	l.dropForgotten(list)
	if ask.Page == nil {
		v.Sessions = l.everyRow(alias)
	} else {
		v.Sessions = l.whole(ask.Page(ManagedRows{lists: []*agentRows{l}}), alias)
	}
	return v
}

// readFor brings the parses of the files of all that want takes up to
// date: all of them, or, quick, as quickRead does, with pending the paths
// still being read. The files that have nothing to read, nearly every one
// on nearly every ask, are not listed.
func readFor(all []file, want func(*file) bool, quick bool) (pending map[string]bool, done func()) {
	var stale []file
	for i := range all {
		if f := &all[i]; want(f) && !f.cold {
			if s := parsed(f.path); unread(f, s) || unnamed(f, s) {
				stale = append(stale, *f)
			}
		}
	}
	if !quick {
		refresh(stale, all)
		return nil, func() {}
	}
	return quickRead(stale, all)
}

// idInFile says which agents' session ids are read from inside the
// session's file, not taken from its name (as assemble does). ZCode's are:
// its database rows are the files, a fork's and a subagent's filed under
// the session they ran in (ocRoots), which a request names by their own ids
// (subIDs, zcodeBareID).
func idInFile(agent string) bool {
	switch agent {
	case "codex", "pi", "raft", "cindy", "stepcode", "omp", "dsh", "grok", "droid", "zcode":
		return true
	}
	return false
}

// eachNativeID tells keeps every id a request can name a session of the
// agents by (NativeIDs), and the agent it names it as.
func eachNativeID(agents map[string]bool, all []file, groups fileGroups, quick bool, keeps func(agent, id string)) {
	// Raft's Pi sessions are Pi's to the gateway (GatewayKeys)
	asked := func(agent string) bool { return agents[agent] || agent == "raft" && agents["pi"] }
	_, done := readFor(all, func(f *file) bool { return idInFile(f.agent) && asked(f.agent) }, quick)
	defer done()
	for _, fs := range groups.lists {
		a := fs[0].agent
		if !asked(a) {
			continue
		}
		id := sessionID(fs)
		if agents[a] {
			// by every id a request can name it (requestIDs, as
			// GatewayKeys), its subagents' too: their calls are counted in
			// it (subIDs)
			named := func(id string) {
				keeps(a, id)
				if bare, ok := bareRequestID(a, id); ok {
					keeps(a, bare)
				}
			}
			named(id)
			for _, sid := range subIDs(fs, id) {
				named(sid)
			}
		}
		if a == "raft" && agents["pi"] {
			keeps("pi", id)
		}
	}
}

// orphanSubagents says which of n Codex threads the list and its tab's
// count leave out, nil for none: a subagent thread whose parent thread is
// not among them, or is left out itself. Deleting a thread in Codex leaves
// its review, title and other subagent rollouts behind, and each was a row
// of its own, titled by the prompt Codex asked it (the guardian's "The
// following is the Codex agent history whose request action you are
// assessing…", flandern). Their calls are still counted by Usage. The list
// and the count both ask it, so the count is the rows the tab shows
// (lurx98 on X: Codex 6, then 0 rows). of gives a thread's id and the
// thread it is a subagent of, "" for none.
func orphanSubagents(n int, of func(int) (id, parent string)) []bool {
	var at map[string]int // the threads named as a parent; -1 for one not there
	for i := range n {
		if _, p := of(i); p != "" {
			if at == nil {
				at = map[string]int{}
			}
			at[p] = -1
		}
	}
	if at == nil {
		return nil
	}
	for i := range n {
		id, _ := of(i)
		if _, ok := at[id]; ok {
			at[id] = i
		}
	}
	gone := make([]bool, n)
	for dropped := true; dropped; {
		dropped = false
		for i := range n {
			_, p := of(i)
			if p == "" || gone[i] {
				continue
			}
			if j := at[p]; j < 0 || gone[j] {
				gone[i], dropped = true, true
			}
		}
	}
	return gone
}

// listed fills in what assemble leaves out of a session nothing was said
// in, as ListAgent lists it and Find finds it: how to resume it, and
// whether its conversation can be read.
func listed(s *Session) {
	if s.Resume == "" && !s.ReadOnly {
		s.Resume = resumeFor(s.WSL, s.Agent, s.ID, s.Cwd, s.Path)
	}
	if s.Carry == nil {
		s.Carry = carries(*s)
	}
	s.Transcript = readable(*s)
}

// TrashDir is where deleted sessions are kept: <magpie dir>/trash/sessions.
func TrashDir() string { return filepath.Join(settings.Dir(), "trash", "sessions") }

// Trashed is a deleted session in magpie's trash.
type Trashed struct {
	Key     string    `json:"key"` // its folder in the trash, <agent>/<name>
	Agent   string    `json:"agent"`
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Cwd     string    `json:"cwd"`
	Last    time.Time `json:"last"`
	Deleted time.Time `json:"deleted"`
	Size    int64     `json:"size"`
	Items   []moved   `json:"items"`
	// Gateway: a session seen only through magpie's gateway, whose items
	// are the conversation text magpie recorded of it (gateway_delete.go)
	Gateway bool `json:"gateway,omitempty"`
	// Forgot: a session of an agent that is gone, taken off the list
	// (Forget); nothing of it was moved, Restore lists it again
	Forgot bool `json:"forgot,omitempty"`
	// CodexCatalog: a Codex thread's rows in the Codex app's catalog,
	// taken out with it and put back on Restore (codex_catalog.go)
	CodexCatalog []codexCatalogRow `json:"codex_catalog,omitempty"`
	// KeptCalls: the month files its calls' numbers were kept in
	// (kept_calls.go), "<agent>/<YYYY-MM>", taken out of on Restore
	KeptCalls []string `json:"kept_calls,omitempty"`
	// Hid: the gateway's records of a native session that Delete hid
	// (hideGateway), shown again on Restore
	Hid []hiddenGateway `json:"hid,omitempty"`
}

// moved is one file or folder of a session moved to the trash: where it
// was, and its name in the trash folder's files/.
type moved struct {
	From string `json:"from"`
	Name string `json:"name"`
}

// manifest is the note kept beside a trashed session's files.
const manifest = "session.json"

// Delete moves a session's files to magpie's trash: its own file, the
// folder of its subagents and tool results beside it, its other files (a
// Codex session's later segments, its subagents' elsewhere) and, for Claude
// Code, the file history, todos and environment it keeps by the session's
// id. A session any file of which was written in the last minute is not
// touched (ErrActive). One in a WSL distro is moved out of it over
// \\wsl.localhost the same way, its Claude Code files from the distro's
// ~/.claude, and Restore puts it back there.
func Delete(agent, id string) (Trashed, error) { return DeleteSeen(agent, id, nil) }

// DeleteSeen is Delete, hiding of the gateway's records of the session
// (hideGateway) those seen names ("<agent>|<id>"), every one for a nil
// seen: a record the gateway doesn't have would only grow the hidden list.
func DeleteSeen(agent, id string, seen func(key string) bool) (Trashed, error) {
	if !Deletable(agent) {
		return Trashed{}, fmt.Errorf("magpie can't delete %s sessions", agent)
	}
	if !safeID.MatchString(id) {
		return Trashed{}, errors.New("no such session")
	}
	readHermesAhead()
	storeMu.Lock()
	defer storeMu.Unlock()
	mu.Lock()
	defer mu.Unlock()
	loadCache()
	defer useDBs()()
	all := allFiles()
	groups := byKey(all, func(f *file) bool { return f.agent == agent })
	var mine []file
	for _, f := range all {
		if f.agent == agent {
			mine = append(mine, f)
		}
	}
	refresh(mine, all)
	// the session as the page lists it: by the id assemble gives it
	var fs []file
	var s Session
	key := ""
	price, titles, orca := pricer(), codexTitleOf(), orcaTitleOf()
	for k, g := range groups {
		if one, _ := assembleListed(g, price, titles, orca); one.ID == id {
			fs, s, key = g, one, k
			break
		}
	}
	if len(fs) == 0 {
		return Trashed{}, errors.New("no such session")
	}
	if ok, why := rowDeletable(agent, s, fs); !ok {
		if why == "cursor-editor" {
			return Trashed{}, errors.New("Cursor's editor keeps this chat in its own database: delete it in Cursor")
		}
		return Trashed{}, errors.New("this session is read only")
	}
	if agent == "opencode" {
		return deleteOpenCode(id, fs, s, seen)
	}
	paths := sessionPaths(agent, id, fs)
	// the copies of its conversation go with it: they were listed as
	// this session, and one would come back as its row after (ccCopies)
	if len(paths) > 0 {
		for k, keeper := range ccCopies(mine) {
			if c := groups[k]; keeper == key && len(c) > 0 && !c[0].readOnly {
				paths = append(paths, sessionPaths(agent, sessionID(c), c)...)
				fs = append(fs[:len(fs):len(fs)], c...)
				s.Copies = append(s.Copies, sessionID(c))
			}
		}
	}
	if len(paths) == 0 {
		// a stopped distro's listing, of files since gone
		wslForget(fs)
		return Trashed{}, errors.New("no such session")
	}
	now := time.Now()
	for _, p := range paths {
		if recent(p, now) {
			return Trashed{}, ErrActive
		}
	}
	// agy holds a conversation's presence lock while it has it open, idle
	// for longer than a minute too
	if agent == "agy" {
		// and its subagents' conversations theirs (agyFold)
		for _, c := range append([]string{id}, agySubIDs(fs)...) {
			if agyHeld(filepath.Join(agyDataDir(fs), "presence", c+".lock")) {
				return Trashed{}, ErrActive
			}
		}
	}
	// Grok Build's search index keeps a copy of the text of every session
	// going, a subagent's under its own id: those rows go before a file
	// does, so a delete that can't take them out moves nothing and the
	// session is whole rather than gone from the list and found by search
	var grokRows []grokSearchRow
	if agent == "grok" {
		var err error
		if grokRows, err = grokSearchRowsDrop(append([]string{id}, subIDs(fs, id)...)); err != nil {
			return Trashed{}, err
		}
	}
	// a delete that stops after that puts the rows back
	undone := func() { grokSearchPut(grokRows) }
	t := Trashed{Agent: agent, ID: id, Title: s.Title, Cwd: s.Cwd, Last: s.Last, Deleted: now}
	name := now.UTC().Format("20060102T150405.000000000") + "-" + id
	dir := filepath.Join(TrashDir(), agent, name)
	t.Key = agent + "/" + name
	// what its calls spent stays in Usage once its files are gone: their
	// numbers are kept before a file moves, and a delete that can't keep
	// them moves nothing
	kept, err := keepCallsIn(paths, t.Key)
	if err != nil {
		unkeepTrash(t.Key, kept)
		undone()
		return Trashed{}, fmt.Errorf("keeping what its calls spent: %w", err)
	}
	t.KeptCalls = kept
	grokBack := undone
	undone = func() {
		grokBack()
		unkeepTrash(t.Key, kept)
	}
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o700); err != nil {
		undone()
		return Trashed{}, err
	}
	if err := grokSearchKeep(dir, grokRows); err != nil {
		os.RemoveAll(dir)
		undone()
		return Trashed{}, err
	}
	for i, p := range paths {
		m := moved{From: p, Name: strconv.Itoa(i) + "-" + filepath.Base(p)}
		t.Size += sizeOf(p)
		if err := move(p, filepath.Join(dir, "files", m.Name)); err != nil {
			// what was moved goes back, and the session stays as it was
			for _, back := range t.Items {
				move(filepath.Join(dir, "files", back.Name), back.From)
			}
			os.RemoveAll(dir)
			undone()
			return Trashed{}, err
		}
		t.Items = append(t.Items, m)
		// the note is kept as it grows, so a crash leaves it naming
		// every file moved so far
		writeManifest(dir, t)
	}
	// the gateway's record of it, by every id a request names it by,
	// isn't listed again as a session seen only through the gateway
	// (handy on Discord: a deleted session went from its agent's rows to
	// "Seen through the gateway", and its tab kept its count); a request
	// after the delete lists it again, as for a deleted gateway session
	keys := GatewayKeys(s)
	if seen != nil {
		keys = slices.DeleteFunc(keys, func(k string) bool { return !seen(k) })
	}
	if hid, err := hideGateway(keys, now); err != nil {
		log.Printf("sessions: deleting %s: its gateway record stays listed: %v", t.Key, err)
	} else {
		t.Hid = hid
	}
	if err := writeManifest(dir, t); err != nil {
		return Trashed{}, err
	}
	for _, f := range fs {
		delete(cache, f.path)
		ccUUIDDrop(f.path)
	}
	saveCache()
	forgetSessionListings(paths)
	wslForget(fs)
	if agent == "codex" {
		// the Codex app's list of it, which it keeps apart from the files
		var homes []string
		for _, p := range paths {
			homes = append(homes, codexHomeOf(p))
		}
		tidyCodexCatalog(homes)
		if b, err := os.ReadFile(filepath.Join(dir, manifest)); err == nil {
			json.Unmarshal(b, &t)
		}
		t.Key = agent + "/" + name
	}
	return t, nil
}

// sessionPaths are the files and folders a session's delete moves, none
// inside another.
func sessionPaths(agent, id string, fs []file) []string {
	var out []string
	add := func(p string) {
		if _, err := os.Lstat(p); err == nil {
			out = append(out, p)
		}
	}
	if agent == "cursor" {
		// a chat is its folder, its subagents' chats theirs, and the
		// transcripts Cursor wrote of it
		cwd := ""
		for _, f := range fs {
			if f.readOnly {
				// an editor transcript, never the folder it is in
				for _, p := range cursorEditorPaths(f, id) {
					add(p)
				}
				continue
			}
			add(filepath.Dir(f.path))
			if st := cache[f.path]; st != nil && f.main {
				cwd = st.Cwd
			}
		}
		for _, p := range cursorTranscripts(cwd, id) {
			add(p)
		}
		return out
	}
	if agent == "agy" {
		// what agy's own delete (its /resume picker) removes: the
		// conversation's brain folder, its trajectory database with the
		// journal files SQLite keeps beside it, and its annotations; and
		// the same of each subagent's conversation filed under it
		dir := agyDataDir(fs)
		if dir == "" {
			return nil
		}
		for _, c := range append([]string{id}, agySubIDs(fs)...) {
			add(filepath.Join(dir, "brain", c))
			db := filepath.Join(dir, "conversations", c+".db")
			for _, p := range []string{db, db + "-wal", db + "-shm", db + "-journal"} {
				add(p)
			}
			add(filepath.Join(dir, "annotations", c+".pbtxt"))
		}
		return out
	}
	if agent == "grok" {
		// a session is its folder: updates.jsonl, summary.json, the locks
		// Grok Build writes beside them, prompt_context.json, terminal/ and
		// the rest of what it kept there. Its subagents' sessions are
		// folders of their own beside it (grokFiles folds them into this
		// one), so each moves whole as well. What the cwd's folder holds
		// for every session there (prompt_history.jsonl) stays.
		for _, f := range fs {
			if d := filepath.Dir(f.path); !contains(out, d) {
				add(d)
			}
		}
		return out
	}
	if agent == "dsh" {
		// each session's own folder (the parent's and its subagents'), and
		// the row dsh caches of it for its listing; none at all when one
		// isn't in a folder of its own, rather than half the session
		for _, f := range fs {
			if dshSessionDir(f) == "" {
				return nil
			}
		}
		for _, f := range fs {
			add(dshSessionDir(f))
			add(dshCacheRecord(f.m().sid))
		}
		return out
	}
	for _, f := range fs {
		if f.main {
			add(f.path)
			// the compressed form a rollout is read past while both are there
			if agent == "codex" {
				add(rolloutTwin(f.path))
			}
			// the folder beside it: a Claude Code session's subagents and
			// tool results, an omp session's artifacts
			if agent != "codex" && agent != "pi" && agent != "raft" && agent != "cindy" && agent != "stepcode" {
				if d := strings.TrimSuffix(f.path, ".jsonl"); d != f.path {
					if fi, err := os.Stat(d); err == nil && fi.IsDir() {
						add(d)
					}
				}
			}
		}
	}
	for _, f := range fs {
		if !f.main && !inside(f.path, out) {
			add(f.path)
		}
	}
	if agent == "droid" {
		// each transcript's settings beside it: what it spent, its model
		for _, f := range fs {
			if f.m().manifest != "" && !inside(f.m().manifest, out) {
				add(f.m().manifest)
			}
		}
	}
	if agent == "claude" {
		dir := claudeDirOf(fs[0].path)
		if fs[0].m().wsl != "" {
			// the distro's own ~/.claude
			if dir = wslHomeOf(fs[0].m().wsl); dir == "" {
				return out
			}
			dir = filepath.Join(dir, ".claude")
		}
		add(filepath.Join(dir, "file-history", id))
		add(filepath.Join(dir, "session-env", id))
		todos, _ := filepath.Glob(filepath.Join(dir, "todos", id+"-*.json"))
		for _, p := range todos {
			add(p)
		}
	}
	return out
}

// keepCallsIn keeps the numbers of the calls in the call sources that are
// paths or in them, tagged with trash, and gives the month files written.
func keepCallsIn(paths []string, trash string) ([]string, error) {
	var calls []Call
	for _, f := range callSources() {
		p := f.path
		if i := strings.LastIndex(p, "#"); i > 0 && !slices.Contains(paths, p) && !inside(p, paths) {
			p = p[:i] // a session's rows in a file of many (cursor_editor.go)
		}
		if !slices.Contains(paths, p) && !inside(p, paths) {
			continue
		}
		calls = append(calls, readCalls(f).Calls...)
	}
	return keepCallNumbers(calls, trash)
}

func inside(p string, dirs []string) bool {
	for _, d := range dirs {
		if strings.HasPrefix(p, d+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// recent says whether p, or anything in it, was written within ActiveWindow.
func recent(p string, now time.Time) bool {
	hot := false
	filepath.WalkDir(p, func(q string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		// Not d.Info(): on Windows that has the time a file held open had when
		// it was opened, and a session being written to read as left (#12048).
		if fi, err := os.Lstat(q); err == nil && now.Sub(fi.ModTime()) < ActiveWindow {
			hot = true
			return filepath.SkipAll
		}
		return nil
	})
	return hot
}

func sizeOf(p string) int64 {
	var n int64
	filepath.WalkDir(p, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

func writeManifest(dir string, t Trashed) error {
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, manifest+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, manifest))
}

// move renames a file or folder, or copies it and then removes it when the
// two are on different volumes.
func move(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	if _, err := os.Lstat(to); err == nil {
		return fmt.Errorf("%s is already there", to)
	}
	if err := os.Rename(from, to); err == nil {
		return nil
	} else if !errors.Is(err, crossDeviceErr) {
		return err
	}
	if err := copyAll(from, to); err != nil {
		os.RemoveAll(to)
		return err
	}
	return os.RemoveAll(from)
}

func copyAll(from, to string) error {
	return filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(dst, fi.Mode().Perm()|0o700)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return copySymlink(target, dst, fi)
		}
		if !fi.Mode().IsRegular() {
			return nil
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fi.Mode().Perm())
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			os.Chtimes(dst, fi.ModTime(), fi.ModTime())
		}
		return err
	})
}

// Trash is what is in magpie's session trash, the latest deleted first.
func Trash() []Trashed {
	out := []Trashed{}
	notes, _ := filepath.Glob(filepath.Join(TrashDir(), "*", "*", manifest))
	for _, p := range notes {
		var t Trashed
		b, err := os.ReadFile(p)
		if err != nil || json.Unmarshal(b, &t) != nil {
			continue
		}
		// gateway mode lists what the gateway kept, not this computer's
		// agents' sessions (OwnOff)
		if !t.Gateway && ownOff() {
			continue
		}
		dir := filepath.Dir(p)
		t.Key = filepath.Base(filepath.Dir(dir)) + "/" + filepath.Base(dir)
		if t.Gateway {
			// its text expires, or is cleared, while it waits here
			t.Size = sizeOf(filepath.Join(dir, "files"))
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Deleted.After(out[j].Deleted) })
	return out
}

// trashFolder is a trash key's folder, or "" for a key that isn't one.
func trashFolder(key string) string {
	agent, name, ok := strings.Cut(key, "/")
	if !ok || (!Deletable(agent) && agent != gatewayTrash) || name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return ""
	}
	return filepath.Join(TrashDir(), agent, name)
}

// Purge erases a trashed session for good: its folder in magpie's trash,
// files and note. Only when the reader asks for it (#487); nothing is ever
// erased by itself. A key that isn't a trashed session's, or whose folder
// (or its agent's) is a link that could lead out of the trash, is refused.
func Purge(key string) error {
	dir := trashFolder(key)
	if dir == "" {
		return errors.New("no such deleted session")
	}
	if !isGatewayKey(key) && ownOff() {
		return ErrNotRead
	}
	mu.Lock()
	defer mu.Unlock()
	for _, p := range []string{filepath.Dir(dir), dir} {
		if fi, err := os.Lstat(p); err != nil || !fi.IsDir() {
			return errors.New("no such deleted session")
		}
	}
	if fi, err := os.Lstat(filepath.Join(dir, manifest)); err != nil || !fi.Mode().IsRegular() {
		return errors.New("no such deleted session")
	}
	return os.RemoveAll(dir)
}

// Restore moves a trashed session's files back where they were. Nothing is
// moved when any of those places is taken again.
func Restore(key string) (Trashed, error) {
	dir := trashFolder(key)
	if dir == "" {
		return Trashed{}, errors.New("no such deleted session")
	}
	var t Trashed
	b, err := os.ReadFile(filepath.Join(dir, manifest))
	if err != nil || json.Unmarshal(b, &t) != nil {
		return Trashed{}, errors.New("no such deleted session")
	}
	t.Key = key
	if !isGatewayKey(key) && ownOff() {
		return Trashed{}, ErrNotRead
	}
	mu.Lock()
	defer mu.Unlock()
	if isGatewayKey(key) {
		// its items can only be this session's text folders in the store
		for _, m := range t.Items {
			if !t.Gateway || m.Name != filepath.Base(m.Name) || m.Name == "" || filepath.Base(m.From) != gatewayIdentity(t.Agent, t.ID) ||
				filepath.Dir(filepath.Dir(m.From)) != gatewayDir() {
				return Trashed{}, errors.New("the trash note is damaged")
			}
		}
		if !t.Gateway {
			return Trashed{}, errors.New("the trash note is damaged")
		}
		if err := restoreGateway(dir, t); err != nil {
			return Trashed{}, err
		}
		os.RemoveAll(dir)
		return t, nil
	}
	for _, m := range t.Items {
		if _, err := os.Lstat(m.From); err == nil {
			return Trashed{}, fmt.Errorf("%s is there again; nothing was restored", m.From)
		}
		if m.Name != filepath.Base(m.Name) || m.Name == "" {
			return Trashed{}, errors.New("the trash note is damaged")
		}
	}
	for i, m := range t.Items {
		if err := move(filepath.Join(dir, "files", m.Name), m.From); err != nil {
			// those put back go to the trash again, so it stays whole
			for _, back := range t.Items[:i] {
				move(back.From, filepath.Join(dir, "files", back.Name))
			}
			return Trashed{}, err
		}
	}
	// the Codex app lists it again: it wouldn't take in a thread that old
	// by itself
	if t.Agent == "codex" && len(t.CodexCatalog) > 0 {
		restoreCodexCatalog(t.CodexCatalog)
	}
	// Grok Build's search finds it again
	if t.Agent == "grok" {
		grokSearchPut(grokSearchKept(dir))
	}
	// its files count its calls again
	if err := unkeepTrash(t.Key, t.KeptCalls); err != nil {
		log.Printf("sessions: restoring %s: its kept calls stay: %v", key, err)
	}
	// its gateway records are its rows' again
	if err := unhideGateway(t.Hid); err != nil {
		log.Printf("sessions: restoring %s: its gateway record stays hidden: %v", key, err)
	}
	os.RemoveAll(dir)
	wslRelistNow(t.Items)
	back := make([]string, len(t.Items))
	for i, m := range t.Items {
		back[i] = m.From
	}
	forgetSessionListings(back)
	return t, nil
}

// claudeDirOf is the Claude Code folder a session file at path is kept in
// (claudeFolderOf), ClaudeDir for one elsewhere.
func claudeDirOf(path string) string {
	if dir := claudeFolderOf(path); dir != "" {
		return dir
	}
	return ClaudeDir()
}
