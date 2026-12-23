package sessions

import (
	"encoding/json"
	"maps"
	"slices"
	"sync/atomic"
	"time"
)

// claudeUsageState tracks message revisions while a source is live. It is
// kept on disk with the read it belongs to (MarshalJSON, writeCallRevisions);
// a changed source without one reconstructs it from its first line.
type claudeUsageState struct {
	// Messages are the contributions by their key, the first one made of
	// each: nearly every message has one, and one of several requests
	// links its others (claudeContribution.branch).
	Messages map[string]*claudeContribution
	// the least recently used contribution and the most, each linked to
	// the next (claudeContribution.newer)
	oldest, newest *claudeContribution
	entries        int
	// what finish evicted, for message to use again: a history's read
	// made a contribution and its lists for every message, and threw all
	// but the last few thousand away (~1.5 GB on a first start's read of
	// a 21 GB Claude Code history, #2278)
	free []*claudeContribution
	// weighed is weight()+1 once asked, 0 after a change: a usage build
	// trimmed the kept windows after every file it read, and walked each
	// window's maps again each time (0.86s of ~14s rebuilding the request
	// cache after an upgrade). message and finish, the only ways a line
	// changes the window, reset it.
	weighed atomic.Int64
}

// claudeFree is how many evicted contributions are kept to use again:
// one is evicted for each one made once the window is full.
const claudeFree = 16

// claudeFreeRoom is the most a list of an evicted contribution may have
// room for to be used again: one long message's would stay with a short
// one's.
const claudeFreeRoom = 64

// Each active file keeps a recent window even when the whole source exceeds
// the shared index budget. Older messages fall back to the original reader
// behavior; their complete replay history is not retained.
const claudeRevisionEntries = revisionEntries / revisionFiles

// A window holds hundreds of these, for the summary and again for the
// calls. Its tools and blocks are lists: a map of one tool took 1.1 KB, and
// a message's maps ~2 KB of the ~2.3 KB a message was held in.
type claudeContribution struct {
	key          string
	older, newer *claudeContribution // its neighbours in the eviction order
	branch       *claudeContribution // the same message's next, of another request
	weight       int
	Request      string               `json:"request,omitempty"`
	Usage        *claudeUsageVersion  `json:"usage,omitempty"`
	Updated      time.Time            `json:"updated"`
	Previous     []claudeUsageVersion `json:"previous,omitempty"`
	ReplyDay     string               `json:"reply_day,omitempty"`
	Replied      bool                 `json:"replied,omitempty"`
	held         bool                 // it is in the window's order, not evicted or never in one
	Tools        claudeTools          `json:"tools,omitempty"`
	Call         int                  `json:"call"`
	Began        time.Time            `json:"began"`
	Blocks       claudeBlockIDs       `json:"blocks,omitempty"`
}

// claudeTools are a message's tool calls in the order they were first
// seen, each id once. Kept in JSON as the map by id it was.
type claudeTools []claudeToolCall

type claudeToolCall struct {
	ID  string
	Use claudeToolUsage
}

func (t claudeTools) find(id string) *claudeToolUsage {
	for i := range t {
		if t[i].ID == id {
			return &t[i].Use
		}
	}
	return nil
}

func (t claudeTools) MarshalJSON() ([]byte, error) {
	m := make(map[string]claudeToolUsage, len(t))
	for _, e := range t {
		m[e.ID] = e.Use
	}
	return json.Marshal(m)
}

func (t *claudeTools) UnmarshalJSON(b []byte) error {
	var m map[string]claudeToolUsage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*t = claudeToolsOf(m)
	return nil
}

// claudeToolsOf is the tools an older magpie kept as a map.
func claudeToolsOf(m map[string]claudeToolUsage) claudeTools {
	if m == nil {
		return nil
	}
	t := make(claudeTools, 0, len(m))
	for _, id := range slices.Sorted(maps.Keys(m)) {
		t = append(t, claudeToolCall{id, m[id]})
	}
	return t
}

// claudeBlockIDs are the ids of a message's blocks seen, each once. Kept in
// JSON as the set by id it was.
type claudeBlockIDs []string

func (l claudeBlockIDs) MarshalJSON() ([]byte, error) {
	m := make(map[string]bool, len(l))
	for _, id := range l {
		m[id] = true
	}
	return json.Marshal(m)
}

func (l *claudeBlockIDs) UnmarshalJSON(b []byte) error {
	var m map[string]bool
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*l = claudeBlockIDsOf(m)
	return nil
}

// claudeBlockIDsOf is the blocks an older magpie kept as a set.
func claudeBlockIDsOf(m map[string]bool) claudeBlockIDs {
	if m == nil {
		return nil
	}
	l := make(claudeBlockIDs, 0, len(m))
	for _, id := range slices.Sorted(maps.Keys(m)) {
		if m[id] {
			l = append(l, id)
		}
	}
	return l
}

type claudeUsageVersion struct {
	At    time.Time `json:"at"`
	Model string    `json:"model"`
	Tokens
}

type claudeToolUsage struct {
	At          time.Time `json:"at"`
	Updated     time.Time `json:"updated"`
	Name, Skill string
	Previous    []claudeToolVersion `json:"previous,omitempty"`
}

type claudeToolVersion struct{ Name, Skill string }

// claudeWindowEntry is one contribution of a window, oldest first, as its
// eviction order has them.
type claudeWindowEntry struct {
	Key string              `json:"key"`
	M   *claudeContribution `json:"m"`
}

// window is r's contributions in their eviction order, to keep on disk.
func (r *claudeUsageState) window() []claudeWindowEntry {
	n := 0
	for m := r.oldest; m != nil; m = m.newer {
		n++
	}
	if n == 0 {
		return nil
	}
	out := make([]claudeWindowEntry, 0, n)
	for m := r.oldest; m != nil; m = m.newer {
		out = append(out, claudeWindowEntry{m.key, m})
	}
	return out
}

// push puts m at the end of the eviction order.
func (r *claudeUsageState) push(m *claudeContribution) {
	m.older, m.newer, m.held = r.newest, nil, true
	if r.newest != nil {
		r.newest.newer = m
	} else {
		r.oldest = m
	}
	r.newest = m
}

// unlink takes m out of the eviction order.
func (r *claudeUsageState) unlink(m *claudeContribution) {
	if m.older != nil {
		m.older.newer = m.newer
	} else {
		r.oldest = m.newer
	}
	if m.newer != nil {
		m.newer.older = m.older
	} else {
		r.newest = m.older
	}
	m.older, m.newer, m.held = nil, nil, false
}

// join files m under its key, whose contributions so far start at first.
func (r *claudeUsageState) join(first, m *claudeContribution) {
	m.branch = nil
	if first == nil {
		r.Messages[m.key] = m
		return
	}
	for first.branch != nil {
		first = first.branch
	}
	first.branch = m
}

// leave takes m out of its key's contributions.
func (r *claudeUsageState) leave(m *claudeContribution) {
	first := r.Messages[m.key]
	switch {
	case first != m:
		for b := first; b != nil; b = b.branch {
			if b.branch == m {
				b.branch = m.branch
				break
			}
		}
	case m.branch != nil:
		r.Messages[m.key] = m.branch
	default:
		delete(r.Messages, m.key)
	}
	m.branch = nil
}

// of is the contribution of request among first and its branches.
func (first *claudeContribution) of(request string) *claudeContribution {
	for m := first; m != nil; m = m.branch {
		if m.Request == request {
			return m
		}
	}
	return nil
}

// claudeWindowOf is the window kept as entries.
func claudeWindowOf(entries []claudeWindowEntry) *claudeUsageState {
	w := &claudeUsageState{}
	w.fill(entries)
	return w
}

func (r *claudeUsageState) fill(entries []claudeWindowEntry) {
	r.Messages = make(map[string]*claudeContribution, len(entries))
	for _, e := range entries {
		m := e.M
		if m == nil {
			continue
		}
		r.put(e.Key, m)
	}
}

// put adds m, a contribution kept on disk, under key as the newest.
func (r *claudeUsageState) put(key string, m *claudeContribution) {
	first := r.Messages[key]
	if first.of(m.Request) != nil {
		return // no window has a message's request twice
	}
	m.key = key
	if first != nil {
		m.key = first.key
	}
	m.weight = m.entryWeight()
	r.entries += m.weight
	r.push(m)
	r.join(first, m)
}

// A summary's window is kept in sessions.json with it, so a session that grew
// while magpie was not running is read on, not again from its first line: a
// live 2 GB one took seconds of the first Sessions list after every update
// (#3493). Only a few bounded windows are kept at once (trimSummaryRevisions).
func (r *claudeUsageState) MarshalJSON() ([]byte, error) { return r.appendJSON(nil) }

func (r *claudeUsageState) UnmarshalJSON(b []byte) error {
	var entries []claudeWindowEntry
	if err := json.Unmarshal(b, &entries); err != nil {
		return err
	}
	r.fill(entries)
	return nil
}

func ccUsageState(p **claudeUsageState) *claudeUsageState {
	if *p == nil {
		*p = &claudeUsageState{}
	}
	return *p
}

// message only joins identities with compatible request IDs. Missing request
// IDs can adopt the sole known branch; a conflict keeps a separate branch.
// With neither ID there is no evidence that two lines are the same call.
func (r *claudeUsageState) message(id, request string) *claudeContribution {
	if id == "" && request == "" {
		return &claudeContribution{Call: -1}
	}
	r.weighed.Store(0)
	// the key is looked up from a buffer and made a string only to be
	// kept: every line of a message looks it up, one keeps it
	var buf [96]byte
	kb := append(buf[:0], "message:"...)
	kb = append(kb, id...)
	if id == "" {
		kb = append(append(buf[:0], "request:"...), request...)
	}
	if r.Messages == nil {
		r.Messages = make(map[string]*claudeContribution)
	}
	first := r.Messages[string(kb)]
	if m := first.of(request); m != nil {
		return m
	}
	if first != nil && first.branch == nil {
		if request == "" {
			return first
		} else if first.Request == "" {
			first.Request = request
			return first
		}
	}
	var key string
	if first != nil {
		key = first.key // the same string, made once
	} else {
		key = string(kb)
	}
	var m *claudeContribution
	if n := len(r.free); n > 0 {
		m = r.free[n-1]
		r.free[n-1] = nil
		r.free = r.free[:n-1]
		m.Request, m.Call, m.key = request, -1, key
	} else {
		m = &claudeContribution{Request: request, Call: -1, key: key}
	}
	r.push(m)
	r.join(first, m)
	return m
}

// finish accounts for changes made by this line and evicts the least recently
// used contributions. It never throws away the file's append offset or the
// current message's usage. Weight includes nested revision, block and tool IDs.
func (r *claudeUsageState) finish(m *claudeContribution) {
	r.weighed.Store(0)
	if !m.held {
		return
	}
	n := m.entryWeight()
	if n > claudeRevisionEntries {
		// One exceptionally long message can fill the window by itself. Keep its
		// latest contribution (the original last-message rule), not its history.
		m.Previous, m.Tools, m.Blocks = nil, nil, nil
		n = m.entryWeight()
	}
	r.entries += n - m.weight
	m.weight = n
	if r.newest != m {
		r.unlink(m)
		r.push(m)
	}
	for r.entries > claudeRevisionEntries {
		old := r.oldest
		r.unlink(old)
		r.leave(old)
		r.entries -= old.weight
		if len(r.free) < claudeFree {
			r.free = append(r.free, old.reset())
		}
	}
}

// reset is m emptied to be used again, keeping its lists' room when they
// are small. Nothing else holds an evicted contribution: clone copies
// each, and window reads only those still in the window.
func (m *claudeContribution) reset() *claudeContribution {
	tools, blocks, previous := m.Tools, m.Blocks, m.Previous
	clear(tools)
	clear(blocks)
	clear(previous)
	*m = claudeContribution{Tools: freeRoom(tools), Blocks: freeRoom(blocks), Previous: freeRoom(previous)}
	return m
}

// freeRoom is l emptied, or nil when it has more room than is kept.
func freeRoom[S ~[]E, E any](l S) S {
	if cap(l) > claudeFreeRoom {
		return nil
	}
	return l[:0]
}

func (m *claudeContribution) entryWeight() int {
	n := 2 + len(m.Previous) + len(m.Tools) + len(m.Blocks)
	for i := range m.Tools {
		n += len(m.Tools[i].Use.Previous)
	}
	return n
}

// accept replaces a contribution only for an unseen, later revision. Exact
// replays keep their original date, and replayed old snapshots cannot undo a
// later block even when the replay was written with a new timestamp.
func (m *claudeContribution) accept(at time.Time, model string, tokens Tokens) (*claudeUsageVersion, bool) {
	old := m.Usage
	if old != nil {
		if old.Model == model && old.Tokens == tokens {
			// Later blocks often repeat the same usage. Their timestamps
			// still bound the revision order, even though the contribution
			// keeps its original date. A modified replay of one of these
			// blocks must not become a new revision merely by appearing later.
			if at.After(m.Updated) {
				m.Updated = at
			}
			return old, false
		}
		for _, v := range m.Previous {
			if v.Model == model && v.Tokens == tokens {
				return old, false
			}
		}
		if at.IsZero() || !m.Updated.IsZero() && !at.After(m.Updated) {
			return old, false
		}
		m.Previous = append(m.Previous, *old)
	}
	m.Usage = &claudeUsageVersion{At: at, Model: model, Tokens: tokens}
	m.Updated = at
	return old, true
}

// clone is r for a read to go on with, sharing nothing it changes. Each
// append to a live session clones its window, so what the window's
// contributions hold is copied into one list of each kind, not one a
// contribution (2,334 allocations a window before).
func (r *claudeUsageState) clone() *claudeUsageState {
	if r == nil {
		return nil
	}
	c := &claudeUsageState{Messages: make(map[string]*claudeContribution, len(r.Messages)), entries: r.entries}
	var n, used, previous, tools, blocks int
	for m := r.oldest; m != nil; m = m.newer {
		n++
		if m.Usage != nil {
			used++
		}
		previous += len(m.Previous)
		tools += len(m.Tools)
		blocks += len(m.Blocks)
	}
	a := claudeArenas{
		ms: arena[claudeContribution]{make([]claudeContribution, 0, n)},
		us: arena[claudeUsageVersion]{make([]claudeUsageVersion, 0, used+previous)},
		ts: arena[claudeToolCall]{make([]claudeToolCall, 0, tools)},
		bs: arena[string]{make([]string, 0, blocks)},
	}
	// the few messages with a contribution of more than one request, whose
	// copies are linked as they were
	var branched map[*claudeContribution]*claudeContribution
	for m := r.oldest; m != nil; m = m.newer {
		o := &a.ms.add(*m)[0]
		if first := r.Messages[m.key]; first == m && m.branch == nil {
			c.Messages[m.key] = o
		} else {
			if branched == nil {
				branched = map[*claudeContribution]*claudeContribution{}
			}
			branched[m] = o
		}
		if m.Usage != nil {
			o.Usage = &a.us.add(*m.Usage)[0]
		}
		o.Previous = a.us.add(m.Previous...)
		o.Tools = a.ts.add(m.Tools...)
		o.Blocks = a.bs.add(m.Blocks...)
		for i := range o.Tools {
			o.Tools[i].Use.Previous = slices.Clone(o.Tools[i].Use.Previous)
		}
		c.push(o)
	}
	for m, o := range branched {
		o.branch = branched[m.branch]
		if r.Messages[m.key] == m {
			c.Messages[m.key] = o
		}
	}
	return c
}

func ccCount(s *state, m *claudeContribution, at time.Time, model string, tokens Tokens, main bool) {
	old, changed := m.accept(at, model, tokens)
	if changed {
		if old != nil {
			s.unuseAt(old.At, old.Model, old.Tokens)
		}
		s.useAt(at, model, tokens)
	}
	if main && !m.Replied {
		m.Replied, m.ReplyDay = true, dateOf(at)
		s.day(m.ReplyDay).Replies++
	}
}

// A later block can contain new tools even though its message usage repeats.
func ccTool(s *state, m *claudeContribution, at time.Time, id, name, skill string) {
	if isRouterSkill(skill) {
		skill = ""
	}
	if id == "" {
		s.tool(at, name, skill)
		return
	}
	old := m.Tools.find(id)
	var previous []claudeToolVersion
	if old != nil {
		if old.Name == name && old.Skill == skill {
			if at.After(old.Updated) {
				old.Updated = at
			}
			return
		}
		if at.IsZero() || !old.Updated.IsZero() && !at.After(old.Updated) {
			return
		}
		for _, v := range old.Previous {
			if v.Name == name && v.Skill == skill {
				return
			}
		}
		previous = append(append([]claudeToolVersion(nil), old.Previous...), claudeToolVersion{old.Name, old.Skill})
		d := s.day(dateOf(old.At))
		if old.Name != "" {
			*d.Tools.at(old.Name)--
		}
		if old.Skill != "" {
			*d.Skills.at(old.Skill)--
		}
	}
	used := claudeToolUsage{At: at, Updated: at, Name: name, Skill: skill, Previous: previous}
	if old != nil {
		*old = used
	} else {
		m.Tools = append(m.Tools, claudeToolCall{id, used})
	}
	s.tool(at, name, skill)
}
