package memdistill

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/memory"
)

// Dreaming is the nightly tidy: once a day, after DreamHour, a model is
// shown each scope's memories and names the ones that say the same thing
// (merged into one) and the ones no longer true (set aside); candidates
// distilled from conversations and left unreviewed for Unreviewed are set
// aside too. What the user wrote or pinned is never changed
// (memory.Tidy). What the last tidy did is kept in State.Changes, to be
// undone (Undo).

const (
	// DreamHour is the local hour a tidy is due from each day
	DreamHour = 3
	// Unreviewed is how long a distilled candidate waits for review before
	// a tidy sets it aside
	Unreviewed = 30 * 24 * time.Hour
	// nightAsks is how many requests a tidy makes at most when
	// distill.json doesn't say (SweepChunks)
	nightAsks = 20
)

// perAsk caps the memories one request is shown
var perAsk = 120

const (
	// replyPerNote is the reply a request may spend on each memory it
	// shows, thinking counted, which grows with how many there are to
	// compare: 120 took MiniMax's M3.1-Flash 15447 tokens at low, 14869 of
	// them thinking, 129 a memory (gzoldou, #10705).
	replyPerNote = 160
	// usualNote is how many bytes of text those memories had at most, on
	// average (9.7k to 14k tokens of prompt for 120, #10705). One of
	// memory.MaxText is read and compared like several of them.
	usualNote = 400
	// leastReply is the room of a tidy of few memories, for the thinking
	// that comes with any number of them. Nobody measured that: it is the
	// most a side call is asked for by default already.
	leastReply = 8192
)

// replyFor is the reply that notes memories, text bytes of them, need.
func replyFor(notes, text int) int {
	return max(notes*replyPerNote, text*replyPerNote/usualNote)
}

type replyRoomKey struct{}

// ReplyRoom is the reply limit a tidy's request needs for the memories it
// shows (replyFor, leastReply at least), 0 for a request that isn't a
// tidy's. It is room for a model that finishes, not what the model can
// write at most: one that thinks until it is stopped spends all of
// whatever it is given.
func ReplyRoom(ctx context.Context) int {
	n, _ := ctx.Value(replyRoomKey{}).(int)
	return n
}

type roundKey struct{}

// WithRound is ctx for the requests of one reading or one tidy, which a
// picked reasoning level is lowered for together (Lower).
func WithRound(ctx context.Context) context.Context {
	return context.WithValue(ctx, roundKey{}, new(atomic.Bool))
}

// Lower says that a request of ctx's round was cut at the reasoning level
// picked for memory and answered with thinking off: the round's later ones
// begin there. Each one asked at that level first spent a whole reply limit
// again, minutes at a time, before the same answer (JJasonSun, #11807). The
// next round begins at the picked level again.
func Lower(ctx context.Context) {
	if low, _ := ctx.Value(roundKey{}).(*atomic.Bool); low != nil {
		low.Store(true)
	}
}

// Lowered tells whether an earlier request of ctx's round was asked again
// with thinking off, and answered (Lower).
func Lowered(ctx context.Context) bool {
	low, _ := ctx.Value(roundKey{}).(*atomic.Bool)
	return low != nil && low.Load()
}

// Cut is why a request has no answer when the model spent the whole of
// its reply limit, or of the time it had, and said nothing. Asked again
// it would spend as much, so the nightly tidy leaves one that ends so
// longer each time (CutTidy).
type Cut struct{ Err error }

func (c Cut) Error() string { return c.Err.Error() }
func (c Cut) Unwrap() error { return c.Err }

// mostCut is how many requests of a tidy may be cut before it stops.
const mostCut = 2

// CutTidy is the last tidy that spent a whole reply limit and got nothing:
// of which model, level and memories, and how many in a row have.
type CutTidy struct {
	At     time.Time `json:"at"`
	Row    int       `json:"row"`
	Model  string    `json:"model"`
	Effort string    `json:"effort,omitempty"`
	Notes  []string  `json:"notes,omitempty"` // noteKeys
}

// nights is how many nights c is left before it is tried again: 1, 2, 4,
// then 7.
func (c *CutTidy) nights() int {
	if c.Row > 3 {
		return 7
	}
	return 1 << max(c.Row-1, 0)
}

// again is whether a tidy with model at effort that would show notes is
// c's over again. The memories are the same while half of the two together
// are: conversations being read add a few every day, which a model that
// couldn't finish the rest won't finish either.
func (c *CutTidy) again(model, effort string, notes []string) bool {
	if c.Model != model || c.Effort != effort {
		return false
	}
	both := 0
	for _, k := range notes {
		if slices.Contains(c.Notes, k) {
			both++
		}
	}
	return 2*both >= len(notes)+len(c.Notes)-both
}

// noteKeys names the memories, as they are written now, of the requests a
// tidy asks before it stops at mostCut.
func noteKeys(reqs [][]group) []string {
	var ks []string
	for _, req := range reqs[:min(len(reqs), mostCut)] {
		for _, g := range req {
			for _, m := range g.ms {
				h := fnv.New32a()
				io.WriteString(h, m.ID+"\x00"+m.Text)
				ks = append(ks, strconv.FormatUint(uint64(h.Sum32()), 36))
			}
		}
	}
	return ks
}

var dreaming atomic.Bool

// Dreaming says a tidy is going in this process (Running says so too).
func Dreaming() bool { return dreaming.Load() }

// SetDream switches the nightly tidy on or off. Switched on, the first is
// due at the next DreamHour; Tidy now does one at once.
func SetDream(on bool) (State, error) {
	return change(func(s *State) {
		if on && !s.Dream {
			s.DreamSince = now().UTC()
		}
		s.Dream = on
	})
}

// Dreams says a tidy is due at t: switched on, and none done since the
// last DreamHour passed (local time), nor since it was switched on. One
// that was cut is left for its nights (CutTidy).
func Dreams(s State, t time.Time) bool {
	if !s.Dream {
		return false
	}
	t = t.Local()
	at := time.Date(t.Year(), t.Month(), t.Day(), DreamHour, 0, 0, 0, time.Local)
	if t.Before(at) {
		at = at.AddDate(0, 0, -1)
	}
	if c := s.DreamCut; c != nil && !c.At.Before(at.AddDate(0, 0, 1-c.nights())) {
		return false
	}
	return s.Dreamt.Before(at) && s.DreamSince.Before(at)
}

// dreamDue is Dreams for the tidy there is to do at t: one cut more than
// a night ago isn't left any longer when it would be another now
// (CutTidy.again).
func dreamDue(s State, auto func() string, t time.Time) bool {
	c := s.DreamCut
	if Dreams(s, t) || c == nil {
		return Dreams(s, t)
	}
	s.DreamCut = &CutTidy{At: c.At}
	if !Dreams(s, t) {
		return false
	}
	model := s.Model
	if model == "" {
		model = auto()
	}
	reqs, _, err := dreamReqs(s.Tidied, s.asksCap())
	return err == nil && model != "" && !c.again(model, s.Effort, noteKeys(reqs))
}

// Dream tidies memory now, switched on or not, with the model picked or
// auto: the user's own Tidy now. A request that fails changes nothing; the
// error is kept and the nightly tidy is tried again on the next tick, or a
// night later when all it got was cut (Cut).
func Dream(ctx context.Context, auto string, complete Complete) ([]memory.Change, error) {
	return dream(ctx, auto, complete, true)
}

// dream is Dream, by hand or the nightly one: each nightly tidy cut in a
// row is left longer than the one before (CutTidy).
func dream(ctx context.Context, auto string, complete Complete, byHand bool) ([]memory.Change, error) {
	if !running.TryLock() {
		return nil, ErrRunning
	}
	defer running.Unlock()
	busy.Store(true)
	defer busy.Store(false)
	dreaming.Store(true)
	defer dreaming.Store(false)
	unlock, held := filelock.Lock(Path()+".run", 0)
	if !held {
		return nil, ErrRunning
	}
	defer unlock()
	st, err := Load()
	if err != nil {
		return nil, err
	}
	model := st.Model
	if model == "" {
		model = auto
	}
	reqs, tidied, err := dreamReqs(st.Tidied, st.asksCap())
	var plan memory.Plan
	spent := 0
	if err == nil {
		plan, spent, err = ask(ctx, model, st.Effort, reqs, tidied, complete)
	}
	var cs []memory.Change
	if err == nil {
		plan.Before = now().Add(-Unreviewed)
		cs, err = memory.Tidy(plan)
	}
	_, serr := change(func(s *State) {
		if err == nil {
			s.Dreamt, s.DreamModel, s.DreamError, s.Changes, s.Undone, s.Tidied = now().UTC(), model, "", cs, false, tidied
			s.DreamSpent, s.DreamCut = false, nil
			return
		}
		s.DreamError, s.DreamSpent = err.Error(), errors.As(err, new(Cut))
		row, notes := 0, noteKeys(reqs)
		if c := s.DreamCut; c != nil && !byHand && c.again(model, st.Effort, notes) {
			row = c.Row
		}
		switch {
		case spent > 0:
			// ended by another failure after a cut: it cost a reply limit,
			// so not every hour, but it is not one more in the row
			if s.DreamSpent {
				row++
			}
			s.DreamCut = &CutTidy{At: now().UTC(), Row: max(row, 1), Model: model, Effort: st.Effort, Notes: notes}
		case byHand && s.DreamCut != nil:
			s.DreamCut.Row = 1
		}
	})
	return cs, errors.Join(err, serr)
}

// Undo puts back what the last tidy changed, as far as the user hasn't
// changed it since, once.
func Undo() (int, error) {
	if !running.TryLock() {
		return 0, ErrRunning
	}
	defer running.Unlock()
	st, err := Load()
	if err != nil || st.Undone || len(st.Changes) == 0 {
		return 0, err
	}
	n, err := memory.Untidy(st.Changes)
	if err != nil {
		return n, err
	}
	_, err = change(func(s *State) { s.Undone = true })
	return n, err
}

// again is how long the model's look at a group holds: a group shown to
// it, unchanged since, is shown again after again; a memory alone, once
// it is that old or was last shown that long ago (a date passes, a task
// is done).
const again = 30 * 24 * time.Hour

// group is memories of a scope that may say the same thing, shown to the
// model together.
type group struct {
	ms    []*memory.Memory
	key   string
	since time.Time // last shown, or written when never shown
}

// size is how many memories the group has, and the bytes of their text.
func (g group) size() (notes, text int) {
	for _, m := range g.ms {
		text += len(m.Text) + len(m.Why)
	}
	return len(g.ms), text
}

// dreamReqs finds, in code, the memories of each scope that may say the same
// thing (memory.Alike), and puts the groups a tidy shows the model in
// requests: a group of two or more not shown since it last changed, or
// more than again ago, and a memory alone that was written or last shown
// more than again ago. A group of the user's own only, or a scope with
// fewer than two memories or only the user's own, isn't shown. Groups go
// perAsk memories a request at most, fewer when they are longer than
// usual (replyFor), never split, those of two or more first, and a night
// asks asks requests at most: what is left is due the next night. tidied
// is when each group (by groupKey) was last shown; it is returned for the
// groups there are now.
func dreamReqs(tidied map[string]time.Time, asks int) ([][]group, map[string]time.Time, error) {
	all, _, err := memory.All()
	if err != nil {
		return nil, tidied, err
	}
	scopes := map[string][]*memory.Memory{}
	var order []string
	for _, m := range all {
		if m.Status != memory.Active && m.Status != memory.Candidate {
			continue
		}
		if _, ok := scopes[m.Scope]; !ok {
			order = append(order, m.Scope)
		}
		scopes[m.Scope] = append(scopes[m.Scope], m)
	}
	t := now()
	next := map[string]time.Time{}
	var many, alone []group
	for _, sc := range order {
		ms := scopes[sc]
		if len(ms) < 2 || !slices.ContainsFunc(ms, func(m *memory.Memory) bool { return !memory.Fixed(m) }) {
			continue
		}
		byKind(ms)
		for _, g := range memory.Alike(ms) {
			k := groupKey(g)
			at, shown := tidied[k]
			if shown {
				next[k] = at
			}
			if !slices.ContainsFunc(g, func(m *memory.Memory) bool { return !memory.Fixed(m) }) {
				continue
			}
			if len(g) > 1 {
				if !shown || t.Sub(at) >= again {
					many = append(many, group{g, k, at})
				}
				continue
			}
			if !shown {
				at = g[0].Updated
				if g[0].Created.After(at) {
					at = g[0].Created
				}
			}
			if t.Sub(at) >= again {
				alone = append(alone, group{g, k, at})
			}
		}
	}
	// the memories alone the longest unseen first
	slices.SortStableFunc(alone, func(a, b group) int { return a.since.Compare(b.since) })
	var reqs [][]group
	notes, text := 0, 0
	for _, g := range append(many, alone...) {
		n, b := g.size()
		if len(reqs) == 0 || notes > 0 && replyFor(notes+n, text+b) > perAsk*replyPerNote {
			if len(reqs) == asks {
				break
			}
			reqs, notes, text = append(reqs, nil), 0, 0
		}
		reqs[len(reqs)-1] = append(reqs[len(reqs)-1], g)
		notes, text = notes+n, text+b
	}
	return reqs, next, nil
}

// ask shows the model each request's groups and gives what to do with
// them, marking in next the ones it answered as shown now. A reply with no
// answer in it (cut short) marks nothing. A request cut with nothing said
// (Cut) is left for the next night and the rest go on, so one the model
// can't finish neither throws away what was answered nor keeps the others
// waiting; mostCut ends the asking, as each costs a whole reply limit and
// a model may spend any. All of them cut is an error. spent is how many
// were.
func ask(ctx context.Context, model, effort string, reqs [][]group, next map[string]time.Time, complete Complete) (p memory.Plan, spent int, err error) {
	ctx = WithRound(ctx)
	t := now()
	var first error // the first request cut
	answered := 0
	for _, req := range reqs {
		if model == "" {
			return p, spent, errors.New("no model to tidy memory with: pick one")
		}
		if ctx.Err() != nil {
			return p, spent, ctx.Err()
		}
		var gs [][]*memory.Memory
		notes, text := 0, 0
		for _, g := range req {
			gs = append(gs, g.ms)
			n, b := g.size()
			notes, text = notes+n, text+b
		}
		// a group alone in a request can be over what one holds (MaxGroup
		// long ones); its reply gets no more than another's
		room := max(leastReply, min(replyFor(notes, text), perAsk*replyPerNote))
		reply, err := complete(context.WithValue(ctx, replyRoomKey{}, room), model, effort, dreamPrompt, listing(gs))
		if err != nil {
			err = fmt.Errorf("%s: %w", model, err)
			if !errors.As(err, new(Cut)) {
				return p, spent, err
			}
			if spent++; spent == 1 {
				first = err
			}
			if spent == mostCut {
				break
			}
			continue
		}
		answered++
		mg, st, ok := plan(reply, slices.Concat(gs...))
		p.Merges, p.Stale = append(p.Merges, mg...), append(p.Stale, st...)
		if ok {
			for _, g := range req {
				next[g.key] = t.UTC()
			}
		}
	}
	if answered == 0 {
		return p, spent, first
	}
	return p, spent, nil
}

// groupKey names a group as it is now: its memories and when each last
// changed, so a group with one more, one fewer or one edited is another.
func groupKey(ms []*memory.Memory) string {
	ks := make([]string, len(ms))
	for i, m := range ms {
		ks[i] = m.ID + "@" + strconv.FormatInt(m.Updated.UnixNano(), 36)
	}
	slices.Sort(ks)
	h := sha256.Sum256([]byte(strings.Join(ks, "\n")))
	return hex.EncodeToString(h[:8])
}

// byKind orders ms as the model is shown them: by kind, then oldest first.
func byKind(ms []*memory.Memory) {
	slices.SortStableFunc(ms, func(a, b *memory.Memory) int {
		if c := slices.Index(memory.Kinds, a.Kind) - slices.Index(memory.Kinds, b.Kind); c != 0 {
			return c
		}
		return a.Created.Compare(b.Created)
	})
}

// listing is the groups as the model is shown them, one memory a line,
// each under a short name (n1, n2…) in place of its id, numbered on
// across the groups, a blank line after each group.
func listing(gs [][]*memory.Memory) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Today: %s\n\nNotes:\n", now().Format("2006-01-02"))
	i := 0
	for k, ms := range gs {
		if k > 0 {
			b.WriteString("\n")
		}
		for _, m := range ms {
			i++
			fmt.Fprintf(&b, "n%d | %s | %s | used %d× | ", i, m.Kind, m.Created.In(time.Local).Format("2006-01-02"), m.Uses)
			if memory.Fixed(m) {
				b.WriteString("fixed | ")
			}
			b.WriteString(oneLine(m.Text))
			if m.Why != "" {
				b.WriteString(" — " + oneLine(m.Why))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// plan reads the reply's JSON object, its short names turned back into
// the memories' ids; a name not shown is left out. A reply without the
// object (cut short, or not an answer) is nothing to do, and not ok.
func plan(reply string, ms []*memory.Memory) ([]memory.Merge, []memory.Stale, bool) {
	i, j := strings.Index(reply, "{"), strings.LastIndex(reply, "}")
	if i < 0 || j < i {
		return nil, nil, false
	}
	var r struct {
		Merge []struct {
			IDs  []string `json:"ids"`
			Text string   `json:"text"`
			Kind string   `json:"kind"`
		} `json:"merge"`
		Stale []struct {
			ID  string `json:"id"`
			Why string `json:"why"`
		} `json:"stale"`
	}
	if json.Unmarshal([]byte(reply[i:j+1]), &r) != nil {
		return nil, nil, false
	}
	id := func(n string) string {
		var k int
		if _, err := fmt.Sscanf(strings.TrimSpace(n), "n%d", &k); err != nil || k < 1 || k > len(ms) || fmt.Sprintf("n%d", k) != strings.TrimSpace(n) {
			return ""
		}
		return ms[k-1].ID
	}
	var mg []memory.Merge
	for _, m := range r.Merge {
		var ids []string
		for _, n := range m.IDs {
			if x := id(n); x != "" {
				ids = append(ids, x)
			}
		}
		if len(ids) >= 2 {
			mg = append(mg, memory.Merge{IDs: ids, Text: m.Text, Kind: strings.ToLower(strings.TrimSpace(m.Kind))})
		}
	}
	var st []memory.Stale
	for _, s := range r.Stale {
		if x := id(s.ID); x != "" {
			st = append(st, memory.Stale{ID: x, Why: cut(strings.TrimSpace(s.Why), 200)})
		}
	}
	return mg, st, true
}

// dreamPrompt names neither the app nor any vendor: it goes to the
// model's vendor as written.
const dreamPrompt = `You tidy a list of notes kept about a user and their projects, for a coding assistant to read in later conversations. Each line is: name | kind | date written | how often it was used | "fixed" when the user wrote or pinned it | text — why.

Find two things:
- merge: notes that say the same thing, or where one says all another does. Give their names and one text that keeps everything they say, short, in the language they are written in, and its kind. A fixed note's words can't change: when one is in a merge, it is the note kept, and the others go into it.
- stale: notes no longer true: one a later note contradicts, one about a date that has passed, one about a one-off task that is done. A decision, a direction or a preference stays even when the work it came from is done. Never a fixed note.

When unsure, leave a note as it is. Most notes stay.

Answer with a JSON object alone:
{"merge": [{"ids": ["n1", "n4"], "text": "the merged note", "kind": "preference"}], "stale": [{"id": "n7", "why": "a few words"}]}
When there is nothing to do, answer {"merge": [], "stale": []}.`
