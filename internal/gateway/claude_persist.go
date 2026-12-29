package gateway

import (
	"context"
	"encoding/json"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/steady"
)

// The idle runs and the shelf survive the gateway's end (#6292, recih on
// X): a magpie that stops (an update, a restart) keeps the saved session
// of each Claude Code waiting for its conversation's next turn, and the
// gateway that starts next resumes it (--resume), told the turn alone,
// where a new Claude Code told the whole conversation wrote ~100k tokens
// to the cache again.
//
// The file is claude-shelf.json beside the settings. It is written once,
// as the gateway ends (abortAll), and read by the next gateway the first
// time a turn finds nothing on its shelf (the magpie a restart hands over
// to may start before the old one has written it); a read takes the file
// away, so a session that went on in a run is not resumed from a record of
// where it stood. A record is a hint: the file is unknown to the shelf
// until it parses whole, each session must still be on disk (unshelve's
// start checks the folder and the file again), and one that waited longer
// than a run would have is let go. Anything else falls back to the whole
// conversation told to a new Claude Code, as before.

// Version 2 invalidates sessions shelved when the bridge's MCP server was
// "magpie" and its work folder "magpie-claude-work*": resuming them would
// keep sending mcp__magpie__* and that folder in their transcripts.
const shelfFileVersion = 2

type shelfFile struct {
	Version int          `json:"version"`
	Saved   time.Time    `json:"saved"`
	Entries []shelfEntry `json:"entries"`
}

// shelfEntry is a savedSession as the file has it. Key is turnKey for a
// run waiting for its next turn. A run stopped in its turn uses
// run:<token>, as it is for branch or retry to find, not to resume. The
// folders are Claude Code's project folders under its config folder (HOME
// or CLAUDE_CONFIG_DIR) for the work folder, Owner the account.
type shelfEntry struct {
	Session    string          `json:"session"`
	Sessions   []string        `json:"sessions"`
	Owner      string          `json:"owner"`
	Conv       string          `json:"conv"`
	Key        string          `json:"key"`
	Behind     string          `json:"behind,omitempty"`
	BehindTurn string          `json:"behindTurn,omitempty"`
	BehindLine string          `json:"behindLine,omitempty"`
	BehindMsg  string          `json:"behindMsg,omitempty"`
	BackKey    string          `json:"backKey,omitempty"`
	BackLine   string          `json:"backLine,omitempty"`
	BackMsg    string          `json:"backMsg,omitempty"`
	Told       string          `json:"told,omitempty"`
	Under      string          `json:"under,omitempty"`
	Started    time.Time       `json:"started,omitzero"`
	Tools      []string        `json:"tools,omitempty"`
	At         time.Time       `json:"at"`
	Until      time.Time       `json:"until,omitzero"` // set for a session kept till a limit resets (keepForReset)
	TUI        bool            `json:"tui,omitempty"`
	Appended   bool            `json:"appended,omitempty"`
	Cache      shelfEntryCache `json:"cache"`
	Lean       bool            `json:"lean,omitempty"`
	OneOff     bool            `json:"oneOff,omitempty"` // a one-off ask's (shelveOneOff)
	// the calls whose lines the session has (savedSession.lines), and its
	// run's count of them; none in a file a magpie before them wrote: such
	// a session is resumed for its next turn as before, and a request
	// answering a call made in it is told whole to a new Claude Code
	Lines   []shelfEntryLine `json:"lines,omitempty"`
	LineSeq int              `json:"lineSeq,omitempty"`
}

// shelfEntryLine is a callLine as the file has it, by its call's id.
type shelfEntryLine struct {
	Call string `json:"call"`
	UUID string `json:"uuid"`
	Seq  int    `json:"seq"`
	Told string `json:"told,omitempty"`
	// Reply is callLine's; a file an older magpie wrote has none, and no
	// reply sent without its calls is found by such a line
	Reply string `json:"reply,omitempty"`
}

type shelfEntryCache struct {
	Count int    `json:"count"`
	Floor string `json:"floor"`
	TTL   string `json:"ttl,omitempty"`
}

func shelfPath() string { return filepath.Join(filepath.Dir(provider.Path()), "claude-shelf.json") }

// shelfRead is when the file was last read (its mtime), per path, so a
// turn that finds nothing looks at the file again only when it changed.
var shelfRead sync.Map

// keepShelf shelves the runs waiting for their next turn, the runs that
// ended in a turn, and the runs parked on tool results, then writes the
// shelf to the file for the next gateway (b.mu not held). Called as the
// gateway ends, before its runs are ended: a shelved run's session is left
// on disk when it ends.
func (b *subscriptionBridge) keepShelf() {
	b.mu.Lock()
	b.waitCancelled(context.Background(), "")
	for key, run := range b.idle {
		if run.idleKey == key {
			b.shelve(run, false)
		}
	}
	for run, ended := range b.ended {
		b.shelveStopped(run, ended.at, false)
	}
	for _, run := range b.runs {
		b.shelveStopped(run, time.Now(), true)
	}
	b.trimShelf()
	var entries []shelfEntry
	for _, s := range b.shelf {
		s.mu.Lock()
		gone := s.gone
		s.mu.Unlock()
		if gone || !s.saved() || !s.answered() || !time.Now().Before(s.expires()) {
			continue
		}
		e := shelfEntry{Session: s.session, Sessions: s.sessions, Owner: s.owner, Conv: s.conv, Key: s.key,
			Behind: s.behind, BehindTurn: s.behindTurn, BehindLine: s.behindLine, BehindMsg: s.behindMsg,
			BackKey: s.backKey, BackLine: s.backLine, BackMsg: s.backMsg, Told: s.told, Under: s.under, Started: s.started,
			At: s.at, Until: s.until, TUI: s.tui, Appended: s.appended, Lean: s.lean, OneOff: s.oneOff,
			Cache: shelfEntryCache{s.cachePrefix.count, s.cachePrefix.floor, s.cachePrefix.ttl}}
		lines, seq := s.savedLines()
		for id, l := range newestLines(lines, linesMost) {
			if l.uuid != "" { // a call whose line wasn't read has no place to cut at
				e.Lines = append(e.Lines, shelfEntryLine{Call: id, UUID: l.uuid, Seq: l.seq, Told: l.told, Reply: l.reply})
			}
		}
		if len(e.Lines) > 0 {
			e.LineSeq = seq
			slices.SortFunc(e.Lines, func(a, b shelfEntryLine) int { return a.Seq - b.Seq })
		}
		for name := range s.tools {
			e.Tools = append(e.Tools, name)
		}
		entries = append(entries, e)
	}
	b.mu.Unlock()
	if len(entries) == 0 {
		return
	}
	path := shelfPath()
	data, err := json.Marshal(shelfFile{Version: shelfFileVersion, Saved: time.Now(), Entries: entries})
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	if path, err = edit.Target(path); err != nil {
		return
	}
	tmp := path + ".magpie-tmp"
	if os.WriteFile(tmp, data, 0o600) != nil {
		return
	}
	if steady.Rename(tmp, path) != nil {
		os.Remove(tmp)
		return
	}
	log.Printf("claude: %d saved session(s) kept for the next start", len(entries))
}

// answered is whether s's session has its reply. A one-off's is shelved
// before Claude Code has written the reply's line (written), and ends with
// the gateway: resumed by the next one, it would be a session with the first
// ask and no answer (#10125), where its next turn told anew has both.
func (s *savedSession) answered() bool {
	if s.written == nil {
		return true
	}
	select {
	case <-s.written:
		return s.whole
	default:
		return false
	}
}

// loadShelf puts the saved sessions an earlier gateway left on the shelf,
// when the file changed since this one looked (b.mu not held: it is taken
// for the shelf only). A file that can't be read whole is unknown: nothing
// is taken from it.
func (b *subscriptionBridge) loadShelf() {
	// the file and the shelf change together for the sweep (keptSessions):
	// its entries are never in neither; b.mu is held only for the shelf,
	// not for the file's reads, as every Claude turn waits on it
	shelfFileMu.Lock()
	defer shelfFileMu.Unlock()
	path := shelfPath()
	fi, err := os.Stat(path)
	if err != nil {
		return
	}
	if last, ok := shelfRead.Load(path); ok && last.(time.Time).Equal(fi.ModTime()) {
		return
	}
	shelfRead.Store(path, fi.ModTime())
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var f shelfFile
	if json.Unmarshal(data, &f) != nil || f.Version != shelfFileVersion {
		return
	}
	var saved []*savedSession
	for _, e := range f.Entries {
		if s := e.saved(); s != nil {
			saved = append(saved, s)
		}
	}
	// taken away: what a run goes on with from here is not what it says
	if os.Remove(path) != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range saved {
		if b.shelf[s.key] != nil {
			continue
		}
		b.shelf[s.key] = s
		b.shelfTimer(s)
	}
}

// saved is the entry as a savedSession, nil where it is not one to trust:
// a session that isn't a plain name, a folder that isn't a project folder
// of Claude Code's, no session file there, or one waiting longer than a run
// would have.
func (e shelfEntry) saved() *savedSession {
	// a limit's reset further off than quotaShelfLongest is a misreading
	if e.Session == "" || e.Key == "" || len(e.Sessions) == 0 || strings.ContainsAny(e.Session, `/\`) || strings.Contains(e.Session, "..") ||
		e.Until.After(e.At.Add(quotaShelfLongest)) {
		return nil
	}
	for _, dir := range e.Sessions {
		if !filepath.IsAbs(dir) || filepath.Base(filepath.Dir(dir)) != "projects" {
			return nil
		}
	}
	s := &savedSession{session: e.Session, sessions: e.Sessions, owner: e.Owner, conv: e.Conv, key: e.Key,
		behind: e.Behind, behindTurn: e.BehindTurn, behindLine: e.BehindLine, behindMsg: e.BehindMsg,
		backKey: e.BackKey, backLine: e.BackLine, backMsg: e.BackMsg, told: e.Told, under: e.Under, started: e.Started,
		at: e.At, until: e.Until, tui: e.TUI, appended: e.Appended, lean: e.Lean, oneOff: e.OneOff, cachePrefix: cachePrefix{e.Cache.Count, e.Cache.Floor, e.Cache.TTL}}
	// a line with no uuid has no place to cut at, and a count below its
	// lines' is a misreading: neither is taken
	for _, l := range e.Lines {
		if l.Call == "" || l.UUID == "" || l.Seq <= 0 || l.Seq > e.LineSeq || len(s.lines) >= linesMost {
			continue
		}
		if s.lines == nil {
			s.lines = map[string]callLine{}
		}
		s.lines[l.Call] = callLine{uuid: l.UUID, seq: l.Seq, told: l.Told, reply: l.Reply}
	}
	if s.lines != nil {
		s.lineSeq = e.LineSeq
	}
	if len(e.Tools) > 0 {
		s.tools = map[string]bool{}
		for _, name := range e.Tools {
			s.tools[name] = true
		}
	}
	if !time.Now().Before(s.expires()) || !s.saved() {
		return nil
	}
	return s
}

// A turn Anthropic refuses for the account's limit (a 429 before any of
// the reply: "You've hit your 5-hour limit · resets 9pm") ends its run,
// and the conversation's session went with it: the turn asked again once
// the limit reset, hours later, found no run and no saved session, and a
// new Claude Code was told the whole conversation, 354,900 tokens written
// to the cache again (#6292, recih). The session is kept on the shelf
// instead, as it stood before the refused turn, until the limit resets
// and quotaShelfMargin after, quotaShelfLongest at most.
const (
	// quotaShelfMargin is how long past the reset the session waits: a
	// client asks again when its user comes back, not on the minute
	quotaShelfMargin = time.Hour
	// quotaShelfUnsaid is the reset taken when neither the refusal nor
	// the account's kept limits say when: Claude's shortest window
	quotaShelfUnsaid = 5 * time.Hour
	// quotaShelfLongest bounds the wait: a week's window, and a day over,
	// as long as an account out of quota sits out (longestQuota)
	quotaShelfLongest = longestQuota
)

// quotaShelfFor is how long a session kept past a turn refused for the
// limit of owner's account waits, msg the refusal's words: until the
// reset msg names, else the latest reset of the account's windows that
// are used up, else quotaShelfUnsaid; quotaShelfMargin over, and never
// less than a run would have waited (idleLongest).
func quotaShelfFor(owner, msg string, now time.Time) time.Duration {
	d := resetsAt([]byte(msg), now)
	if d <= 0 {
		if user, _ := ownerAccount(owner); user != "" {
			for _, l := range provider.KeptClaudeLimits(user) {
				if w := time.Unix(l.ResetsAt, 0).Sub(now); l.Used >= 1 && w > d {
					d = w
				}
			}
		}
	}
	if d <= 0 {
		d = quotaShelfUnsaid
	}
	return min(max(d+quotaShelfMargin, idleLongest), quotaShelfLongest)
}

// A replacement request can arrive while the cancelled request is still
// cutting its transcript or rewinding its process. Only requests for the
// same history wait; shutdown waits for all cancellations already observed.
type cancelTurn struct {
	ctx  context.Context
	key  string
	done chan struct{}
}

func (b *subscriptionBridge) watchCancel(ctx context.Context, key string) (*cancelTurn, error) {
	if key == "" {
		return nil, ctx.Err()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.waitCancelled(ctx, key); err != nil {
		return nil, err
	}
	c := &cancelTurn{ctx: ctx, key: key, done: make(chan struct{})}
	if b.cancelTurns == nil {
		b.cancelTurns = make(map[*cancelTurn]struct{})
	}
	b.cancelTurns[c] = struct{}{}
	return c, nil
}

func (b *subscriptionBridge) finishCancel(c *cancelTurn) {
	if c != nil {
		b.mu.Lock()
		delete(b.cancelTurns, c)
		close(c.done)
		b.mu.Unlock()
	}
}

// waitCancelled is called with b.mu held and returns with it held.
func (b *subscriptionBridge) waitCancelled(ctx context.Context, key string) error {
	for ctx.Err() == nil {
		var wait chan struct{}
		for c := range b.cancelTurns {
			if (key == "" || c.key == key) && c.ctx.Err() != nil {
				wait = c.done
				break
			}
		}
		if wait == nil {
			break
		}
		b.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
		}
		b.mu.Lock()
	}
	return ctx.Err()
}

// keepForReset shelves the session of run, whose turn of req was refused
// for the limit of owner's account before any of its reply (relay, msg
// the refusal's words), as the conversation stood before that turn: a
// copy cut where the turn began, so the refused turn, its user message
// and Claude Code's error line, is in none of it, and the turn asked
// again resumes it told the turn alone, as it would have been. Where
// that is the run knows when it was started from a saved session and
// has answered no turn since (fromLen, the file's length then), or by
// the line and the reply it had heard as the turn began (backLine,
// backMsg). Called before the run ends, which removes its own file.
// Nothing is kept for a run started for the turn (there is no
// conversation before it in its session), a conversation taken back
// (rewound) and not gone on with since, or one with the client's own
// cache marks, as no branch is cut of one.
func (b *subscriptionBridge) keepForReset(run *subscriptionRun, req *Request, owner, msg string) {
	b.keepBeforeTurn(run, req, owner, msg, "")
}

// keepBeforeTurn saves a separate transcript ending before the request.
// A cancellation needs the ordinary shelf lifetime and a verified cut.
func (b *subscriptionBridge) keepBeforeTurn(run *subscriptionRun, req *Request, owner, msg, cancelledKey string) {
	if key, _ := nextTurn(req, owner); key == "" || cancelledKey != "" && key != cancelledKey {
		return
	}
	run.mu.Lock()
	sid, sessions, tools := run.sessionID, slices.Clone(run.sessions), maps.Clone(run.tools)
	skip := run.closed || run.rewound && !run.replied || run.clientMarks || run.rewinding != nil
	skip = skip || cancelledKey != "" && cancelledKey != run.backKey
	fromLen, backLine, backMsg := run.fromLen, run.backLine, run.backMsg
	fromKey, backKey := run.fromKey, run.backKey
	tui, appended, prefix, lean := run.tui, run.appended, run.cachePrefix, run.lean
	run.mu.Unlock()
	if skip || sid == "" || len(sessions) == 0 {
		return
	}
	var cut, took string
	var err error
	switch {
	case fromLen > 0:
		// the lines it was started from, whole: what it wrote since is
		// the refused turn
		cut, err = cutSessionWhere(sessions, sid, "the saved session's end", func(b []byte, _ bool) int {
			if int64(len(b)) < fromLen || b[fromLen-1] != '\n' {
				return -1
			}
			return int(fromLen)
		})
		took = fromKey
	case cancelledKey != "":
		// The TUI pastes the prompt, so its native user row doesn't carry
		// the bridge UUID. Only the completed preceding reply proves H.
		if backMsg == "" {
			return
		}
		cut, err = cutSessionWhere(sessions, sid, "completed reply "+backMsg, func(b []byte, _ bool) int {
			return cutAfterReply(b, backMsg, true)
		})
		took = backKey
	case backLine != "" || backMsg != "":
		cut, err = cutReply(sessions, sid, backLine, backMsg)
		took = backKey
	default:
		return
	}
	if err != nil {
		log.Printf("claude: the session couldn't be cut before the interrupted turn (%v); the turn asked again is told the whole conversation", err)
		return
	}
	// the turn as the run took it: past Claude Code's local reply, a
	// cancelled user message is in it, and the turn asked again is told it
	// (#3808)
	key, since := turnFrom(req, owner, took)
	conv := ""
	if keys := conversationKeys(owner, req.Messages[:len(req.Messages)-len(since)]); len(keys) > 0 {
		conv = keys[len(keys)-1]
	}
	now := time.Now()
	s := &savedSession{session: cut, sessions: sessions, owner: owner, conv: conv, key: key, tools: tools,
		at: now, tui: tui, appended: appended, cachePrefix: prefix, lean: lean}
	// the calls whose lines the copy has: the turn's own were cut off
	if lines, seq := run.keptLines(); len(lines) > 0 {
		s.lines, s.lineSeq = linesIn(lines, sessions, cut), seq
	}
	if cancelledKey == "" {
		s.until = onWall(now.Add(quotaShelfFor(owner, msg, now)))
	}
	b.mu.Lock()
	if cancelledKey != "" && (run.handed || b.stopping) {
		b.mu.Unlock()
		s.discard()
		return
	}
	if old := b.shelf[key]; old != nil {
		go old.discard()
	}
	b.shelf[key] = s
	b.shelfTimer(s)
	b.trimShelf()
	b.mu.Unlock()
	if cancelledKey != "" {
		log.Printf("claude: the cancelled turn left its session cut before the turn for a replacement request")
		return
	}
	log.Printf("claude: a turn refused for the account's limit leaves its conversation's session, cut before the turn, for the turn asked again until %s", heldClock(s.until, now))
}

// shelfFileMu is held while the shelf file is read for what it keeps
// (keptSessions) and while its entries move to the shelf (loadShelf).
var shelfFileMu sync.Mutex

// resumed ends the protection while a saved session changes owners.
func (b *subscriptionBridge) resumed(s *savedSession) {
	b.mu.Lock()
	delete(b.resuming, s)
	b.mu.Unlock()
}

// keptSessions includes sessions waiting for quota resets, even if their
// transcripts have not changed for hours. An unreadable shelf is unknown:
// leave the files alone rather than destroy the only resumable history.
func (b *subscriptionBridge) keptSessions() (map[string]bool, bool) {
	shelfFileMu.Lock() // loadShelf moves none from the file to the shelf meanwhile
	defer shelfFileMu.Unlock()
	kept := make(map[string]bool)
	add := func(dirs []string, session string) {
		for _, dir := range dirs {
			kept[filepath.Join(dir, session+".jsonl")] = true
		}
	}
	data, err := os.ReadFile(shelfPath())
	if err != nil && !os.IsNotExist(err) {
		return nil, false
	}
	if err == nil {
		var f shelfFile
		if json.Unmarshal(data, &f) != nil || f.Version != shelfFileVersion {
			return nil, false
		}
		for _, entry := range f.Entries {
			if s := entry.saved(); s != nil {
				add(s.sessions, s.session)
			}
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	save := func(s *savedSession) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.gone {
			add(s.sessions, s.session)
		}
	}
	for _, s := range b.shelf {
		save(s)
	}
	for s := range b.resuming {
		// taken marks it gone just before the run publishes its session id.
		// The transfer owns the file until resumed releases this pin.
		s.mu.Lock()
		add(s.sessions, s.session)
		s.mu.Unlock()
	}
	for _, r := range b.runs {
		r.mu.Lock()
		add(r.sessions, r.sessionID)
		r.mu.Unlock()
	}
	return kept, true
}
