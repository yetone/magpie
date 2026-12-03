package usage

// The request feed (rdsaltbo on X, #6060: a WakaToken plugin keeping its own
// ledger of what magpie reads). GET /v1/magpie/usage/requests?cursor= reads
// the ledger as changes, not as pages of a time-sorted list.
//
// Every row of the whole ledger (the gateway's calls, the calls read from
// the agents' session files, the ones clients reported, other computers'
// shared days) has an id made of what the record itself says and no figure
// that can be mended later (feedID), so it is the same on every read and
// after a restart. The feed keeps, for each id, a version of what a reader
// would want to upsert again (tokens, status, model, errors, the reported
// cost) and the sequence number of its last change. A read lists the ids
// changed after a cursor's sequence: the new ones, the mended ones, and the
// ones that went (a session call the gateway turned out to have served, a
// clear): as tombstones. A change is found by reading the ledger again, so
// a call a session file brings late, whatever its time, is just a new id.
//
// The state is a journal next to usage.jsonl (usage-feed.jsonl), appended
// to before a read answers, so a cursor never gets ahead of what is kept.
// Tombstones are kept FeedKeep; a cursor from before the oldest one pruned,
// from another journal (epoch) or from other filters is refused with a
// FeedError, never answered with a gap.

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// FeedKeep is how long a tombstone is kept, and so how long a client may be
// away and still resume. A var for the tests.
var FeedKeep = 30 * 24 * time.Hour

// Cursor words that are no cursor: Start reads the whole ledger as it is
// now, Now reads nothing and gives the cursor to read what comes after.
const (
	FeedStart = "start"
	FeedNow   = "now"
)

// FeedError is a cursor magpie can't resume from. Code is one of
// cursor_invalid, cursor_expired, cursor_reset and cursor_filter_changed.
type FeedError struct{ Code, Message string }

func (e *FeedError) Error() string { return e.Message }

// FeedRequest is one read.
type FeedRequest struct {
	Cursor string
	Limit  int // 100 when none, 500 at most
	Filter Filter
	// Key narrows the feed to one gateway key's calls, tombstones too
	Key string
}

// FeedItem is one change: the row as it is now, or, Gone, the id that no
// longer is a row.
type FeedItem struct {
	ID   string
	Seq  int64
	Gone bool
	Row  Row
}

// FeedPage is a read's answer.
type FeedPage struct {
	Items []FeedItem
	Next  string
	More  bool
}

type feedEntry struct {
	seq  int64
	ver  uint64
	gone bool
	key  string // the gateway key of the call
	at   int64  // unix seconds it went, for a tombstone
	t    int64  // the row's time, unix nanoseconds: known once the ledger was read since a start
}

type feedLine struct {
	Epoch string `json:"epoch,omitempty"`
	Floor int64  `json:"floor,omitempty"`
	Seq   int64  `json:"s,omitempty"`
	ID    string `json:"i,omitempty"`
	Ver   string `json:"v,omitempty"`
	Gone  bool   `json:"g,omitempty"`
	Key   string `json:"k,omitempty"`
	At    int64  `json:"t,omitempty"`
}

var feed struct {
	sync.Mutex
	loaded  bool
	epoch   string
	seq     int64
	floor   int64
	entries map[string]*feedEntry
	lines   int
	pruned  time.Time
	// the rows of the last read, for the pages that follow it
	memo    *feedMemo
	timer   *time.Timer
	failure error
	// scanned is the key of the state the last read of the ledger was of
	// (feedState), "" when none is known
	scanned string
	// base is what that read was of, for the next to read what changed
	// since (feed_window.go); nil until the whole ledger was read
	base *feedBase
	// byTime is the ids of every row there is, by the row's time: the
	// rows from a time on, which a read from then on finds gone or not
	byTime []feedTimed
	// order is the ids by the sequence of their last change, in the order
	// they were journaled: one whose entry has another sequence now (or
	// none) was changed again since, and is passed over
	order []feedSeq
}

type feedTimed struct {
	t  int64
	id string
}

type feedSeq struct {
	seq int64
	id  string
}

// feedMemo is the rows of a read that left more behind it, for the page
// that follows it and no other: a read anywhere else sees the ledger as it
// is, so a call made since is in it.
type feedMemo struct {
	at   time.Time
	rows map[string]*Row
	from int64 // rows holds every row from this time on (feedAll: all of them)
	next int64 // the sequence the page that follows is read from
}

// feedMemoFor is how long one read's rows answer the next pages.
const feedMemoFor = 2 * time.Second

// FeedPath is the journal.
func FeedPath() string { return filepath.Join(filepath.Dir(provider.Path()), "usage-feed.jsonl") }

// ResetFeedForTest forgets what is loaded, as a restart does.
func ResetFeedForTest() {
	feed.Lock()
	defer feed.Unlock()
	feed.loaded, feed.entries, feed.memo = false, nil, nil
	feed.base, feed.byTime, feed.order = nil, nil, nil
}

// feedAgent is the agent that made a row's call, as its record had it
// before the user counted a client as another agent.
func feedAgent(r *Row) string {
	if r.Client != "" {
		return r.Client
	}
	return r.Agent
}

// feedKey is what a row's id is made of: where the call is from and what
// its record says that nobody mends. Not the model, provider or agent names
// (renamed by the user), not a token count, status or cost.
func feedKey(r *Row) string {
	var b strings.Builder
	w := func(s ...string) {
		for _, x := range s {
			b.WriteString(x)
			b.WriteByte(0)
		}
	}
	n := func(i int64) string { return strconv.FormatInt(i, 10) }
	if r.Source == "log" {
		// read from an agent's own file: when, whose, and the ids it gave
		w("n", feedAgent(r), n(r.Time.UnixNano()), r.Session, r.Subagent, r.RequestID, r.ResponseID, r.MessageID)
	} else {
		w("g", r.Computer, r.Source, feedAgent(r), n(r.Time.UnixNano()), n(r.RouteID), r.Operation, r.Session, n(r.Millis), r.Endpoint, r.RequestID, r.ResponseID, r.Via)
	}
	return b.String()
}

func feedID(key string, again int) string {
	if again > 0 {
		key += "\x01" + strconv.Itoa(again)
	}
	sum := sha256.Sum256([]byte(key))
	return "u_" + hex.EncodeToString(sum[:10])
}

// feedVersion is what a reader upserts again when it changes: the figures
// and the outcome, not the price (a catalog update would mend every row).
func feedVersion(r *Row) uint64 {
	h := fnv.New64a()
	w := func(s ...string) {
		for _, x := range s {
			h.Write([]byte(x))
			h.Write([]byte{0})
		}
	}
	n := func(i int) string { return strconv.Itoa(i) }
	w(n(r.Input), n(r.Output), n(r.CacheRead), n(r.CacheWrite), n(r.CacheWrite1h), n(r.Reasoning), n(r.Status),
		r.Error, r.ErrType, r.Model, r.Served, r.Requested, r.Provider, r.Account(), r.Agent, r.Source, r.CallerKeyID,
		strconv.FormatInt(r.Millis, 10), strconv.FormatInt(r.TTFT, 10), n(r.Tries), strconv.FormatBool(r.HandedOn),
		strconv.FormatBool(r.Rejected), r.Effort, r.Kind, r.SessionRole, r.NativeSession)
	if r.OwnCost != nil {
		w(strconv.FormatFloat(*r.OwnCost, 'g', -1, 64))
	}
	if r.Credits != nil {
		w(fmt.Sprint(*r.Credits))
	}
	if r.Compaction != nil {
		w(strconv.FormatBool(*r.Compaction))
	}
	return h.Sum64()
}

func hexOf(v uint64) string { return strconv.FormatUint(v, 16) }

// FeedRead answers one read of the feed.
func FeedRead(req FeedRequest) (FeedPage, error) {
	return FeedReadContext(context.Background(), req)
}

// Reads of the feed take turns, one at a time: each read the whole ledger
// under the feed's lock, and those waiting for it waited on with no end,
// past their reader's going too. feedWaiting may wait beside the one being
// answered; one past them is told magpie is busy (ErrQueryBusy).
const feedWaiting = 16

var (
	feedTurns   = make(chan struct{}, 1)
	feedWaiters atomic.Int32
)

// FeedReadContext is FeedRead for an asker that may go away (an HTTP
// request): it waits for its turn, and answers ctx's error, or
// ErrQueryBusy, without reading anything.
func FeedReadContext(ctx context.Context, req FeedRequest) (FeedPage, error) {
	let, err := takeTurn(ctx, feedTurns, &feedWaiters, feedWaiting)
	if err != nil {
		return FeedPage{}, err
	}
	defer let()
	feed.Lock()
	defer feed.Unlock()
	if !feed.loaded {
		feedLoad()
	}
	if feed.failure != nil {
		return FeedPage{}, feed.failure
	}
	var follows int64 = -1
	if _, seq, _, ok := feedParse(req.Cursor); ok {
		follows = seq
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 500)
	fp := feedFingerprint(req)
	// x_iucai (#6060's cursor): a reader that has read every change
	// polls with the cursor it was last given, and each poll read the
	// whole ledger again to find nothing. What the ledger is made of
	// is the request state's key, which the Requests page's cache trusts
	// too; while it is the key of the last read, nothing changed since,
	// and a cursor at the newest change (or now) is answered from the
	// journal alone. Once something changed, what changed is read
	// (feed_window.go), and the rows of the changes the page lists.
	st, stated := feedState()
	key := ""
	if stated {
		key = st.key
	}
	var rows map[string]*Row
	from := int64(feedNone)
	if key == "" || key != feed.scanned || !feedCaughtUp(req.Cursor) {
		if rows, from, err = feedRefresh(follows, st, stated, feedNeed(req, fp, limit, false)); err != nil {
			return FeedPage{}, err
		}
	} else {
		feedPrune(Clock())
	}
	var after int64
	switch req.Cursor {
	case FeedStart:
	case FeedNow:
		return FeedPage{Items: []FeedItem{}, Next: feedCursor(feed.seq, fp)}, nil
	default:
		epoch, seq, want, ok := feedParse(req.Cursor)
		switch {
		case !ok:
			return FeedPage{}, &FeedError{"cursor_invalid", "this cursor is not one magpie gave; start again with cursor=start, or cursor=now for what comes after this moment"}
		case epoch != feed.epoch:
			return FeedPage{}, &FeedError{"cursor_reset", "this cursor is of another feed (magpie's usage-feed.jsonl was lost or replaced); read the ledger again with cursor=start and drop what you hold of it"}
		case want != fp:
			return FeedPage{}, &FeedError{"cursor_filter_changed", "this cursor was given for other filters (or another key); a cursor is read with the filters it was given with, start again with cursor=start for new ones"}
		case seq < feed.floor:
			return FeedPage{}, &FeedError{"cursor_expired", "this cursor is older than the changes magpie keeps; read the ledger again with cursor=start and drop what you hold of it"}
		case seq > feed.seq:
			return FeedPage{}, &FeedError{"cursor_invalid", "this cursor is ahead of this magpie's feed; start again with cursor=start"}
		}
		after = seq
	}
	out, last, short := feedPage(req, after, limit, rows, from, true)
	if short {
		// a filter left out more rows than the page's first changes
		// held: the rows of every change after the cursor
		if rows, from, err = feedRefresh(-2, st, stated, feedNeed(req, fp, limit, true)); err != nil {
			return FeedPage{}, err
		}
		out, last, _ = feedPage(req, after, limit, rows, from, false)
	}
	if !out.More {
		// every change up to now was looked at, one a filter left out too
		last = feed.seq
	}
	out.Next = feedCursor(last, fp)
	if feed.memo != nil && feed.memo.rows != nil {
		feed.memo.next = -1
		if out.More {
			feed.memo.next = last
		}
	}
	return out, nil
}

// feedAfter is where the changes after cursor begin in feed.order.
func feedAfter(after int64) int {
	i, _ := slices.BinarySearchFunc(feed.order, after+1, func(x feedSeq, seq int64) int { return cmp.Compare(x.seq, seq) })
	return i
}

// feedNext calls fn with each change after the sequence after that req
// reads (its key's, and no tombstone when read from the start), until fn
// says to stop.
func feedNext(req FeedRequest, after int64, fn func(id string, e *feedEntry) bool) {
	for _, x := range feed.order[feedAfter(after):] {
		e := feed.entries[x.id]
		if e == nil || e.seq != x.seq {
			continue // changed again since, or pruned
		}
		if req.Key != "" && e.key != req.Key || e.gone && after == 0 {
			continue
		}
		if !fn(x.id, e) {
			return
		}
	}
}

// feedNeed is the time from which a read of req needs the ledger's rows,
// feedNone for none: the earliest of the rows its page can list. With no
// filter that is the first limit rows after its cursor; all says (or a
// filter, which may leave rows out) every row after it.
func feedNeed(req FeedRequest, fp string, limit int, all bool) int64 {
	need := int64(feedNone)
	var after int64
	switch req.Cursor {
	case FeedStart:
	case FeedNow:
		return need
	default:
		epoch, seq, want, ok := feedParse(req.Cursor)
		if !ok || epoch != feed.epoch || want != fp {
			return need
		}
		after = seq
	}
	f := req.Filter
	f.Zone = nil
	all = all || f != (Filter{})
	n := 0
	feedNext(req, after, func(_ string, e *feedEntry) bool {
		if e.gone {
			return true
		}
		need = min(need, e.t)
		n++
		return all || n < limit
	})
	return need
}

// feedPage is the page of req's changes after the sequence after, with
// the rows' rows, which hold every row from from on. short says a change
// whose row is from before from was come to, strict, and the page ends
// there: rows must be read from further back. Not strict, such a change
// is passed over, as one whose row is no more.
func feedPage(req FeedRequest, after int64, limit int, rows map[string]*Row, from int64, strict bool) (out FeedPage, last int64, short bool) {
	out = FeedPage{Items: []FeedItem{}}
	last = after
	feedNext(req, after, func(id string, e *feedEntry) bool {
		if len(out.Items) == limit {
			out.More = true
			return false
		}
		last = e.seq
		if e.gone {
			out.Items = append(out.Items, FeedItem{ID: id, Seq: e.seq, Gone: true})
			return true
		}
		row := rows[id]
		if row == nil && e.t < from && strict {
			short = true
			return false
		}
		if row != nil && req.Filter.keepsRow(row) {
			out.Items = append(out.Items, FeedItem{ID: id, Seq: e.seq, Row: *row})
		}
		return true
	})
	return out, last, short
}

func feedFingerprint(req FeedRequest) string {
	f := req.Filter
	f.Zone = nil
	b, _ := json.Marshal(struct {
		F Filter
		K string
	}{f, req.Key})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:4])
}

func feedCursor(seq int64, fp string) string {
	return "c1." + base64.RawURLEncoding.EncodeToString([]byte(feed.epoch+"."+strconv.FormatInt(seq, 10)+"."+fp))
}

func feedParse(c string) (epoch string, seq int64, fp string, ok bool) {
	rest, found := strings.CutPrefix(c, "c1.")
	if !found {
		return
	}
	b, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil {
		return
	}
	parts := strings.Split(string(b), ".")
	if len(parts) != 3 {
		return
	}
	seq, err = strconv.ParseInt(parts[1], 10, 64)
	if err != nil || seq < 0 {
		return
	}
	return parts[0], seq, parts[2], true
}

// feedState is what the ledger is read from now (the gateway's log, the
// session files, other computers' days, the settings and names they are
// read under; readRequestState), and false when a reader of the tests
// stands in for the session files, which it doesn't know.
func feedState() (requestState, bool) {
	if LogCalls != nil {
		return requestState{}, false
	}
	return readRequestState(Clock()), true
}

// feedCaughtUp says a read of cursor needs no rows: it asks for what comes
// after now, or for the changes after the newest one there is.
func feedCaughtUp(cursor string) bool {
	if cursor == FeedNow {
		return true
	}
	_, seq, _, ok := feedParse(cursor)
	return ok && seq >= feed.seq
}

// feedRefresh reads the ledger and journals what changed in it since the
// last read, answering the rows by id and the time from which they are
// every row. st is the state the ledger is read from (feedState; stated
// false for none), kept once what changed is journaled. What changed
// since the last read is read from the time it begins (feedChanged), or
// from need if that is earlier, the time from which a page needs rows.
func feedRefresh(follows int64, st requestState, stated bool, need int64) (map[string]*Row, int64, error) {
	if m := feed.memo; m != nil && m.next == follows && time.Since(m.at) < feedMemoFor {
		if m.from <= need {
			return m.rows, m.from, nil
		}
		// a reader paging back through what it hasn't read: each page
		// would read further back, so the rows of all of it are read once
		need = feedAll
	}
	now := Clock()
	ch := feedChange{whole: true}
	if stated {
		ch = feedChanged(feed.base, st)
	}
	from := int64(feedAll)
	if !ch.whole && need != feedAll {
		from = min(ch.since, need)
		if from != feedNone {
			from = max(from, feedAll+int64(feedSkew+feedMargin+24*time.Hour)) - int64(feedSkew)
		}
	}
	var rows []Row
	var logs []sessions.Call
	if from != feedNone {
		since, recsSince := time.Time{}, time.Time{}
		if from != feedAll {
			since = time.Unix(0, from-int64(feedMargin))
			recsSince = since.Add(-24 * time.Hour) // calls ending across since, as ledgerOfAt reads
		}
		readCleared() // the user's clears, which keepsRow leaves out
		snapshot := st.snapshot
		if snapshot == nil {
			snapshot = readLogSnapshot()
		}
		var recs []Record
		snapshot.visit(recsSince, func(r Record) { recs = append(recs, r) })
		reader := LogCalls
		if reader == nil {
			reader = sessions.Calls
		}
		logs = reader(since)
		rows, _, _, _ = ledgerWithShared(since, time.Time{}, Filter{}, recs, logs, sharedRecords(since))
	}
	byID := make(map[string]*Row, len(rows))
	seen := map[string]int{}
	var changes []feedLine
	var times []int64 // the rows' times of changes, by index
	timed := make([]feedTimed, 0, len(rows))
	next := feed.seq
	stamp := func(l feedLine, t int64) {
		next++
		l.Seq = next
		changes = append(changes, l)
		times = append(times, t)
	}
	for i := range rows {
		r := &rows[i]
		t := r.Time.UnixNano()
		if t < from {
			continue // the rows before are read only to be matched as the whole ledger matches them
		}
		k := feedKey(r)
		id := feedID(k, seen[k])
		seen[k]++
		byID[id] = r
		timed = append(timed, feedTimed{t, id})
		v := feedVersion(r)
		if e := feed.entries[id]; e != nil && !e.gone && e.ver == v {
			e.t = t // known now, if it was read from the journal
			continue
		}
		stamp(feedLine{ID: id, Ver: hexOf(v), Key: r.CallerKeyID}, t)
	}
	// those no more: of every row, or of those from the time read on
	at := now.Unix()
	cut := 0
	if from == feedAll {
		for id, e := range feed.entries {
			if !e.gone && byID[id] == nil {
				stamp(feedLine{ID: id, Gone: true, Key: e.key, At: at}, e.t)
			}
		}
	} else if from != feedNone {
		cut, _ = slices.BinarySearchFunc(feed.byTime, from, func(x feedTimed, t int64) int { return cmp.Compare(x.t, t) })
		for _, x := range feed.byTime[cut:] {
			if e := feed.entries[x.id]; e != nil && !e.gone && byID[x.id] == nil {
				stamp(feedLine{ID: x.id, Gone: true, Key: e.key, At: at}, e.t)
			}
		}
	}
	// the journal first, then the memory: a cursor never gets ahead of it
	if len(changes) > 0 {
		if err := feedAppend(changes); err != nil {
			return nil, 0, err
		}
		for i, l := range changes {
			v, _ := strconv.ParseUint(l.Ver, 16, 64)
			feed.entries[l.ID] = &feedEntry{seq: l.Seq, ver: v, gone: l.Gone, key: l.Key, at: l.At, t: times[i]}
			feed.order = append(feed.order, feedSeq{l.Seq, l.ID})
		}
		feed.seq = next
	}
	if from != feedNone {
		// the rows from the time read on, by time: they were newest first
		slices.Reverse(timed)
		if from == feedAll {
			feed.byTime = timed
		} else {
			feed.byTime = append(feed.byTime[:cut], timed...)
		}
	}
	switch {
	case !stated:
		feed.base = nil
	case ch.whole:
		feed.base = feedBaseOf(st, logs, rows)
	default:
		feed.base.moveTo(st, ch)
		feed.base.noteActors(rows, from)
	}
	feed.scanned = st.key
	feedPrune(now)
	feed.memo = &feedMemo{at: time.Now(), rows: byID, from: from, next: -1}
	if feed.timer != nil {
		feed.timer.Stop()
	}
	feed.timer = time.AfterFunc(2*feedMemoFor, func() {
		feed.Lock()
		defer feed.Unlock()
		if feed.memo != nil && time.Since(feed.memo.at) >= feedMemoFor {
			feed.memo = nil
		}
	})
	return byID, from, nil
}

// feedPrune lets go of tombstones older than FeedKeep (once an hour), and
// rewrites the journal then, or when it holds twice what it needs.
func feedPrune(now time.Time) {
	if len(feed.order) > 2*len(feed.entries)+10000 {
		feedOrder() // mostly changes changed again since
	}
	if now.Sub(feed.pruned) < time.Hour && feed.lines < 2*len(feed.entries)+10000 {
		return
	}
	feed.pruned = now
	cut := now.Add(-FeedKeep).Unix()
	for id, e := range feed.entries {
		if e.gone && e.at < cut {
			feed.floor = max(feed.floor, e.seq)
			delete(feed.entries, id)
		}
	}
	if err := feedRewrite(); err != nil {
		feed.pruned = time.Time{} // try again on the next read
	}
}

// feedOrder makes feed.order again of the entries' sequences.
func feedOrder() {
	feed.order = make([]feedSeq, 0, len(feed.entries))
	for id, e := range feed.entries {
		feed.order = append(feed.order, feedSeq{e.seq, id})
	}
	slices.SortFunc(feed.order, func(a, b feedSeq) int { return cmp.Compare(a.seq, b.seq) })
}

func feedOpen() (*os.File, error) {
	path := FeedPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
}

func feedAppend(ls []feedLine) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, l := range ls {
		enc.Encode(l)
	}
	f, err := feedOpen()
	if err != nil {
		return err
	}
	_, err = f.Write(buf.Bytes())
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		feed.lines += len(ls)
	}
	return err
}

func feedRewrite() error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.Encode(feedLine{Epoch: feed.epoch, Floor: feed.floor, Seq: feed.seq})
	for id, e := range feed.entries {
		enc.Encode(feedLine{Seq: e.seq, ID: id, Ver: hexOf(e.ver), Gone: e.gone, Key: e.key, At: e.at})
	}
	path := FeedPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".usage-feed-*.jsonl")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, err = out.Write(buf.Bytes())
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(out.Name(), path); err != nil {
		return err
	}
	feed.lines = len(feed.entries) + 1
	return nil
}

// feedLoad reads the journal. One that can't be read whole is another
// feed: a new epoch, so a client holding a cursor of the old is told.
func feedLoad() {
	feed.loaded = true
	feed.entries = map[string]*feedEntry{}
	feed.seq, feed.floor, feed.lines, feed.memo = 0, 0, 0, nil
	feed.failure, feed.scanned = nil, ""
	feed.base, feed.byTime, feed.order = nil, nil, nil
	defer feedOrder()
	// a journal read anew hasn't been pruned: when the last one was is
	// another journal's, and a clock behind it would hold this one's prune off
	feed.pruned = time.Time{}
	fresh := func() {
		feed.entries = map[string]*feedEntry{}
		feed.seq, feed.floor, feed.lines = 0, 0, 0
		b := make([]byte, 8)
		rand.Read(b)
		feed.epoch = hex.EncodeToString(b)
		if err := feedRewrite(); err != nil {
			feed.failure = err
		}
	}
	f, err := os.Open(FeedPath())
	if err != nil {
		fresh()
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<16), 1<<20)
	var torn bool
	n := 0
	for sc.Scan() {
		raw := bytes.TrimSpace(sc.Bytes())
		if len(raw) == 0 {
			continue
		}
		if torn { // a bad line with more after it is not a torn end
			fresh()
			return
		}
		var l feedLine
		if json.Unmarshal(raw, &l) != nil {
			torn = true
			continue
		}
		n++
		if n == 1 {
			if l.Epoch == "" {
				fresh()
				return
			}
			feed.epoch, feed.floor, feed.seq = l.Epoch, l.Floor, l.Seq
			continue
		}
		if l.ID == "" {
			fresh()
			return
		}
		v, _ := strconv.ParseUint(l.Ver, 16, 64)
		feed.entries[l.ID] = &feedEntry{seq: l.Seq, ver: v, gone: l.Gone, key: l.Key, at: l.At}
		feed.seq = max(feed.seq, l.Seq)
	}
	if sc.Err() != nil || n == 0 {
		fresh()
		return
	}
	feed.lines = n
	if torn {
		// keep what was whole, and write it without the torn end
		if err := feedRewrite(); err != nil {
			feed.failure = err
		}
	}
}
