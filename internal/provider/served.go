package provider

// When each subscription account, plan and key last answered a request
// through the gateway (#570): magpie quota --json and the gateway's GET
// /v1/magpie/quotas tell it as each Quota's lastServedAt, and mark the
// latest last, so a menu-bar widget can show the one in use — under
// routing Smart nobody is first for good. It is kept on disk (served.json,
// next to the providers), so the CLI, a process of its own, reads what the
// gateway noted, and a restart doesn't forget it.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// servedKeep is how long an answer is remembered: a key or account gone
// since is dropped from the file after it.
const servedKeep = 30 * 24 * time.Hour

var servedAt = struct {
	sync.Mutex
	m    map[string]time.Time // ServedID → when it last answered
	path string               // the file m goes with: another (a test's HOME) starts afresh
	// by: the ServedID that answered last for each provider (servedOf),
	// to tell OnServedMoved when that is another one
	by map[string]string
	// latest is the ServedID that answered last of all, at latestAt
	latest   string
	latestAt time.Time
	// moveDue is when the last write set for a move was due, for
	// servedMoveGap
	moveDue time.Time
}{m: map[string]time.Time{}, by: map[string]string{}}

// OnServedMoved sets what is told when a provider's requests are answered
// by another of its accounts or keys than the one that answered before, or
// when the user signs an agent in to another account (SwitchLogin): the
// menu bar following the account in use reads it again then, rather than
// minutes later (#1516). It is called after NoteServed lets go of its lock
// and must not block; nil tells nothing.
func OnServedMoved(f func()) {
	if f == nil {
		onServedMoved.Store(nil)
		return
	}
	onServedMoved.Store(&f)
}

var onServedMoved atomic.Pointer[func()]

func servedMoved() {
	if f := onServedMoved.Load(); f != nil {
		(*f)()
	}
}

// servedOf is the provider a ServedID is of: "codex" for "codex@a@b.c",
// "deepseek" for "deepseek#k1a2b3c".
func servedOf(id string) string {
	if i := strings.IndexAny(id, "@#"); i >= 0 {
		return id[:i]
	}
	return id
}

// ours is servedAt.m for the file at path. Called with servedAt held.
func ours(path string) map[string]time.Time {
	if servedAt.path != path {
		servedAt.path, servedAt.m, servedAt.by = path, map[string]time.Time{}, map[string]string{}
		servedAt.latest, servedAt.latestAt, servedAt.moveDue = "", time.Time{}, time.Time{}
		servedFlush.pending = false // what was noted for the other file isn't this one's
	}
	return servedAt.m
}

func servedPath() string { return filepath.Join(filepath.Dir(Path()), "served.json") }

// ServedID names who answers for p, as its Quota is found by: an account
// by its agent and user ("codex@a@b.c"), a plugin's account by the
// plugin's provider id ("minimax-code@u"), a key by its provider and the
// key's id ("deepseek#k1a2b3c"), else the provider.
func ServedID(p Provider) string {
	if a := p.Account; a != nil {
		who := loginProvider(Login{Agent: a.Agent})
		if p.IsPlugin() {
			// A plugin's accounts are all of the agent "plugin", so that
			// name finds no card: a plugin's card is its provider's id
			// (PluginID, which p.ID is while it serves), so its accounts
			// are named by it, and the menu bar's "account in use"
			// follows the one that answered last (#5330).
			who = p.ID
		}
		return who + "@" + strings.ToLower(a.User)
	}
	if p.Key != "" {
		return p.ID + "#" + KeyID(p.Key)
	}
	return p.ID
}

// servedFlushAfter is how long NoteServed waits before it writes the file
// when who answered last has changed: another account or key of a
// provider's, or another of all. What is noted meanwhile goes in the same
// write, so a gateway answering many requests a second writes it once in a
// while, not once a request (a read, a write and a rename on every
// answer). `magpie statusline`, a process of its own that Claude Code runs
// on every message, stars the account that answered last from the file,
// so a move is written within moments. A crash loses what was noted in
// that last moment; FlushServed, as the gateway ends, loses nothing. In a
// test binary it is 0, the file written at once, as it was: a write
// waiting outlived the test that noted it and wrote into its temp folder
// as the folder was being removed ("directory not empty").
var servedFlushAfter = writeBehind(2 * time.Second)

// servedQuietAfter is how long NoteServed waits when only the time of the
// one that answered last moved on (servedQuiet; 0 in a test binary).
var servedQuietAfter = writeBehind(servedQuiet)

// servedQuiet is how often served.json is written while the same account
// keeps answering. Each answer moves its time, so a busy gateway always
// had a write waiting, and at servedFlushAfter it wrote, fsynced and
// renamed the file 30 times a minute (abcd___1 on Discord: a `magpie
// serve` wrote 303 GB in 17 days). Another process reads the time an
// account last answered up to a minute late; who answered last it reads
// within servedFlushAfter.
const servedQuiet = time.Minute

// servedMoveGap is how far apart two writes for a move are at least: keys
// a provider rotates over (routing "rotate") take turns on every request,
// each a move, and were written every servedFlushAfter as before. A move
// after a quiet while is still written within servedFlushAfter.
var servedMoveGap = 10 * time.Second

// writeBehind is d, or 0 in a test binary: no timer outlives a test.
func writeBehind(d time.Duration) time.Duration {
	if testing.Testing() {
		return 0
	}
	return d
}

// servedFlush is the write NoteServed has waiting, and the one being made.
var servedFlush struct {
	sync.Mutex        // one write of the file at a time
	pending    bool   // a write is waiting (servedAt held to read or set it, and due and timer)
	writes     uint64 // the writes made, for tests
	// due is when the waiting write is set to run, by timer: a move
	// brings a later one forward
	due   time.Time
	timer *time.Timer
}

// NoteServed records that p just answered a request, at at. The file
// follows within servedFlushAfter when who answered last changed, else
// within servedQuietAfter (FlushServed): this process's LastServed has it
// at once.
func NoteServed(p Provider, at time.Time) {
	id := ServedID(p)
	path := servedPath()
	servedAt.Lock()
	moved, now := false, false
	defer func() {
		servedAt.Unlock()
		if now {
			flushServed(path)
		}
		if moved {
			servedMoved()
		}
	}()
	mine := ours(path)
	if at.Before(mine[id]) {
		return
	}
	mine[id] = at
	if of := servedOf(id); servedAt.by[of] != id {
		// the first this process sees too: the menu bar may have taken
		// another for the one in use until then
		moved = true
		servedAt.by[of] = id
	}
	// the one that answered last of all, which a status line stars
	latest := !at.Before(servedAt.latestAt)
	switched := latest && servedAt.latest != id
	if latest {
		servedAt.latest, servedAt.latestAt = id, at
	}
	wait := servedQuietAfter
	if moved || switched {
		wait = servedFlushAfter
	}
	if wait <= 0 {
		servedFlush.pending, now = true, true
		return
	}
	due := time.Now().Add(wait)
	if moved || switched {
		if gap := servedAt.moveDue.Add(servedMoveGap); due.Before(gap) {
			due, wait = gap, time.Until(gap)
		}
	}
	if servedFlush.pending && !due.Before(servedFlush.due) {
		return // the write set already takes this
	}
	if moved || switched {
		servedAt.moveDue = due
	}
	if servedFlush.timer != nil {
		servedFlush.timer.Stop() // brought forward: run or not, a write finds nothing more to do
	}
	servedFlush.pending, servedFlush.due = true, due
	servedFlush.timer = time.AfterFunc(wait, func() { flushServed(path) })
}

// FlushServed writes what NoteServed noted and hasn't written yet: the
// gateway calls it as it ends.
func FlushServed() { flushServed(servedPath()) }

// flushServed writes what this process noted to the file at path, merged
// with what the file holds (another gateway's), when path is still the one
// noted for: what a test noted under a HOME of its own isn't written into
// the next one's.
func flushServed(path string) {
	servedFlush.Lock()
	defer servedFlush.Unlock()
	servedAt.Lock()
	if !servedFlush.pending || servedAt.path != path {
		servedAt.Unlock()
		return
	}
	servedFlush.pending = false
	mine := make(map[string]time.Time, len(servedAt.m))
	for k, t := range servedAt.m {
		mine[k] = t
	}
	servedAt.Unlock()
	m := readServed(path)
	now := time.Now()
	for k, t := range mine {
		if t.After(m[k]) {
			m[k] = t
		}
	}
	for k, t := range m {
		if now.Sub(t) > servedKeep {
			delete(m, k)
		}
	}
	if b, err := json.Marshal(m); err == nil && os.MkdirAll(filepath.Dir(path), 0o700) == nil {
		writeFileAtomic(path, b)
		servedFlush.writes++
	}
}

// LastServed is when each ServedID last answered: what this process noted
// and what the file holds, whichever gateway wrote it.
func LastServed() map[string]time.Time {
	path := servedPath()
	m := readServed(path)
	servedAt.Lock()
	for k, t := range ours(path) {
		if t.After(m[k]) {
			m[k] = t
		}
	}
	servedAt.Unlock()
	for k, t := range m {
		if time.Since(t) > servedKeep {
			delete(m, k)
		}
	}
	return m
}

func readServed(path string) map[string]time.Time {
	m := map[string]time.Time{}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &m)
	}
	if m == nil {
		m = map[string]time.Time{}
	}
	return m
}

// withServed sets each quota's LastServedAt from served, and Last on the
// latest (on each of them, when a key's plan and balance tie).
func withServed(qs []Quota, served map[string]time.Time) []Quota {
	if len(served) == 0 {
		return qs
	}
	by := servedBy{served: served}
	var latest time.Time
	for i := range qs {
		q := &qs[i]
		if at := by.at(q.Provider, q.Kind, q.User); !at.IsZero() {
			t := at.UTC()
			q.LastServedAt = &t
			if at.After(latest) {
				latest = at
			}
		}
	}
	for i := range qs {
		if qs[i].LastServedAt != nil && qs[i].LastServedAt.Equal(latest) {
			qs[i].Last = true
		}
	}
	return qs
}

// servedBy finds when a card's account, plan or key last answered, in
// served (LastServed's map).
type servedBy struct {
	served map[string]time.Time
	keys   map[string][]KeyInfo // provider → its keys, read once, when a plan or balance asks
}

// at is when the card of provider's kind ("subscription", "plan" or
// "balance") told by user last answered; zero when it hasn't.
func (s *servedBy) at(provider, kind, user string) time.Time {
	var at time.Time
	latestOf := func(id string) {
		if t, ok := s.served[id]; ok && t.After(at) {
			at = t
		}
	}
	switch {
	case kind == "subscription" && user != "":
		latestOf(provider + "@" + strings.ToLower(user))
	case user == "":
		// the one account or key it has, or any of them: a balance
		// one account has whichever key asks
		for id, t := range s.served {
			if (id == provider || strings.HasPrefix(id, provider+"@") || strings.HasPrefix(id, provider+"#")) && t.After(at) {
				at = t
			}
		}
	default:
		// a plan's or balance's key, by the name or mask it is told by
		if s.keys == nil {
			s.keys = map[string][]KeyInfo{}
			for _, p := range All() {
				s.keys[p.ID] = p.KeyList()
			}
		}
		for _, k := range s.keys[provider] {
			if k.Name == user || k.Name == "" && k.Masked == user {
				latestOf(provider + "#" + k.ID)
			}
		}
	}
	return at
}

// cardsServed sets LastServedAt on the Usage page's cards, this
// computer's own (a remote magpie's answer there, not here), as
// withServed does on the gateway's: what the Usage page and the tray
// panel show in full, and what the menu bar's "account in use" follows,
// is the account that answered last. Each is a copy; the caches the
// cards come from are left as they were.
func cardsServed(subs, plans, balances []SubscriptionQuota, served map[string]time.Time) []SubscriptionQuota {
	out := make([]SubscriptionQuota, 0, len(subs)+len(plans)+len(balances))
	by := servedBy{served: served}
	for _, g := range []struct {
		kind string
		qs   []SubscriptionQuota
	}{{"subscription", subs}, {"plan", plans}, {"balance", balances}} {
		for _, q := range g.qs {
			if q.From == "" && len(served) > 0 {
				if at := by.at(q.Provider, g.kind, q.User); !at.IsZero() {
					t := at.UTC()
					q.LastServedAt = &t
				}
			}
			out = append(out, q)
		}
	}
	return out
}
