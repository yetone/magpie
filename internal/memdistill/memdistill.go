// Package memdistill reads the agents' finished conversations and asks a
// model what in them is worth remembering: a preference the user stated,
// a rule learned from a correction, a fact of the project the code
// doesn't say. What it finds waits in memory as a candidate (To review)
// until the user keeps it or a second conversation proposes it again
// (memory.Save); nothing it proposes reaches an agent before. With Keep
// switched on, what it finds is in use at once.
//
// It runs when switched on (State.On), on sessions quiet for Quiet, each
// once for what it held when read: a session that goes on is read again
// later, whole. The hourly run reads at most PerRun; one the user asked
// for (ReadAll) reads every one due, and Stop ends it. The model is the one
// picked, else the caller's automatic choice. The request goes through
// magpie's own gateway (Complete), so masking and routing apply as to any
// agent's request.
package memdistill

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// Complete sends one request to model, asked to reason at effort ("" the
// model's own default): a system text and one user message, and returns
// the reply's text.
type Complete func(ctx context.Context, model, effort, system, user string) (string, error)

const (
	// Quiet is how long a session has had no turn before it is read: one
	// still going is read when it stops
	Quiet = 30 * time.Minute
	// PerRun caps the sessions an hourly run sends to the model: more
	// than a busy hour brings, so only a backlog waits for the next run.
	// A run the user asked for (ReadAll) reads every one due
	// (RealZeroP27 on X: at 10 an hour, 400 took 40 hours)
	PerRun = 30
	// Back is how far back a run looks the first time it is switched on,
	// when no range is picked (State.Days 0)
	Back = 7 * 24 * time.Hour
	// All is State.Days for every conversation listed: the latest
	// Listed, read at once when picked (ReadAll), else PerRun an hour
	All = -1
	// Listed is how many of the latest sessions a run looks through
	Listed = 400
	// MinTurns is the fewest things the user said for a session to be read
	MinTurns = 2
	// MaxPerSession caps what one session may propose
	MaxPerSession = 5
	// budget is the transcript's size sent, in characters
	budget = 24_000
	// keepMarks is how long a read session's mark is kept
	keepMarks = 30 * 24 * time.Hour
)

// Agent is the agent id the model requests are made as (gateway.TokenFor),
// so Usage counts them apart, and whose sessions are never read.
const Agent = "memory"

// State is distill.json.
type State struct {
	On bool `json:"on,omitempty"`
	// Model is the model picked; "" is the automatic choice
	Model string `json:"model,omitempty"`
	// Days is how far back reading looks, in days, from when it was
	// switched on or the range was picked: 0 is Back, All every
	// conversation listed (Ranges)
	Days int `json:"days,omitempty"`
	// Effort is the reasoning level the model is asked at, reading and
	// tidying, fitted to its own levels as it is sent; "" its default
	Effort string `json:"effort,omitempty"`
	// Keep saves what is found in use (active) at once, not To review;
	// still inferred, so the tidy and retention treat it as before (#8712)
	Keep bool `json:"keep,omitempty"`
	// Since is when it was switched on or the range picked, less the
	// range: older sessions aren't read. Zero with All
	Since time.Time `json:"since,omitzero"`
	// From is Since for each agent magpie learned to read later (later):
	// Since as switched on or ranged since, else Back from the first run
	// that could read it (startLater)
	From map[string]time.Time `json:"from,omitempty"`
	// Done is each read session's last turn when it was read, by
	// agent/id
	Done map[string]time.Time `json:"done,omitempty"`
	// Cursors is, by agent/id as Done, how far each session was read
	// when its model call went through: the next read sends only what
	// came after it (Cursor)
	Cursors map[string]Cursor `json:"cursors,omitempty"`
	// Skipped is how many of what the last run's model proposed were
	// left out as the same as a memory the user threw away, in other
	// words (nearDismissed)
	Skipped int `json:"skipped,omitempty"`
	// the last run: when, with which model, how many sessions read, how
	// many memories proposed, and what stopped it
	Last      time.Time `json:"last,omitzero"`
	LastModel string    `json:"lastModel,omitempty"`
	Read      int       `json:"read,omitempty"`
	Added     int       `json:"added,omitempty"`
	// Kept is the last run's Added saved in use (Keep was on), not To
	// review, so the row says which they were
	Kept  bool   `json:"kept,omitempty"`
	Error string `json:"error,omitempty"`
	// Left is how many were due and not read when the last run ended:
	// stopped, failed or past PerRun
	Left int `json:"left,omitempty"`
	// Reads is the reading the Done marks were made by (reads): marks
	// an older one made of an agent it read wrong are dropped
	Reads int `json:"reads,omitempty"`
	// Dream is the nightly tidy switched on (dream.go), DreamSince when
	Dream      bool      `json:"dream,omitempty"`
	DreamSince time.Time `json:"dreamSince,omitzero"`
	// the last tidy that went through: when, with which model, and what it
	// changed, undone or not; DreamError is what stopped the last one tried
	Dreamt     time.Time `json:"dreamt,omitzero"`
	DreamModel string    `json:"dreamModel,omitempty"`
	DreamError string    `json:"dreamError,omitempty"`
	// DreamSpent: DreamError is the model having said nothing (Cut), which
	// the page says in its own words. DreamCut is how long the nightly
	// tidy leaves such a one, nil once a tidy goes through
	DreamSpent bool            `json:"dreamSpent,omitempty"`
	DreamCut   *CutTidy        `json:"dreamCut,omitempty"`
	Changes    []memory.Change `json:"changes,omitempty"`
	Undone     bool            `json:"undone,omitempty"`
	// Tidied is when the model was last shown each group of memories
	// that may say the same thing (dream.go's groupKey), kept for the
	// groups there are now: a group is shown again when it changes or
	// is older than again (#8815)
	Tidied map[string]time.Time `json:"tidied,omitempty"`
	// SweepChunks caps the requests a tidy makes a night; 0 is nightAsks
	// (20). What is left is shown the next night
	SweepChunks int `json:"sweepChunks,omitempty"`
	// Marked is the pass over memories found before a program's words
	// were told from the user's (marks, mark.go) that ran last
	Marked int `json:"marked,omitempty"`
}

// Cursor is where a session's last read ended: the parts numbered below
// N were sent (sessions.TranscriptAfter's numbering), and Sum is the
// parts' from N-sumMax (0 at least) to N-1 (partsSum), so a session
// written again from its start, or shorter, or with its last part the
// same and another before it, is read again whole. At is when it was
// set: one of a session never marked done that is no longer listed goes
// once it is older than keepMarks (runUpTo).
type Cursor struct {
	N   int       `json:"n"`
	Sum string    `json:"sum"`
	At  time.Time `json:"at,omitzero"`
}

// sumMax is how many parts before a cursor its Sum covers.
const sumMax = 8

// partsSum is the fingerprint of the parts before a cursor: each's role,
// kind and text, each with its length, so no two lists run together.
func partsSum(ps []sessions.Part) string {
	h := sha256.New()
	for _, p := range ps {
		fmt.Fprintf(h, "%d:%s%d:%s%d:%s", len(p.Role), p.Role, len(p.Kind), p.Kind, len(p.Text), p.Text)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// Path is distill.json; a variable for tests.
var Path = func() string { return appdir.Join(appdir.Config(), "distill.json") }

var (
	now  = time.Now
	list = listed
	read = transcriptOf
	// readAfter reads s from the part after the first n (readFrom)
	readAfter = readFrom
	// running is held through a run in this process, and the file lock
	// across magpies
	running sync.Mutex
	busy    atomic.Bool
	// stop ends the run going (Stop), stopped says it was asked to
	stopMu  sync.Mutex
	stop    context.CancelFunc
	stopped atomic.Bool
	// doing and of are the run's progress: sessions gone through, of
	// how many
	doing, of atomic.Int64
)

// Running says a run is going in this process.
func Running() bool { return busy.Load() }

// Progress is how many sessions the run going has gone through, of how
// many it will, read or passed over; 0, 0 when none is going or it is
// still listing them.
func Progress() (int, int) { return int(doing.Load()), int(of.Load()) }

// Stop ends the run going in this process, if any: the request in flight
// is dropped and its session read next time. It isn't an error.
func Stop() {
	stopMu.Lock()
	defer stopMu.Unlock()
	if stop != nil {
		stopped.Store(true)
		stop()
	}
}

// ErrRunning is a run asked for while one is going.
var ErrRunning = errors.New("already reading conversations")

// Load reads distill.json; a missing file is the default (off). One that
// can't be read is an error, never the default: a run doesn't start, and
// a change isn't written over it.
func Load() (State, error) {
	var s State
	b, err := lastgood.Read(Path(), lastgood.Into[State])
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, err
	}
	return s, nil
}

func save(s State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		return err
	}
	return lastgood.Keep(p, lastgood.Into[State], 0o600)
}

// change applies fn to distill.json under its lock.
func change(fn func(*State)) (State, error) {
	unlock, held := filelock.Lock(Path()+".lock", 10*time.Second)
	if !held {
		return State{}, errors.New("distill.json is held by another magpie")
	}
	defer unlock()
	s, err := Load()
	if err != nil {
		return s, err
	}
	fn(&s)
	return s, save(s)
}

// Ranges are the ranges, in days, reading can be set to look back: Back's
// seven first, All last.
var Ranges = []int{7, 30, 90, 365, All}

// since is the oldest a session read may be when days is picked at t.
func since(days int, t time.Time) time.Time {
	switch days {
	case All:
		return time.Time{}
	case 0:
		return t.Add(-Back).UTC()
	}
	return t.Add(-time.Duration(days) * 24 * time.Hour).UTC()
}

// later are the agents whose conversations magpie read as text only after
// learning from them was there. Someone who had it on then agreed to it
// without them, and may have a year of their sessions: those aren't sent
// on an update. Such an agent starts as learning itself does, with the
// last Back, whatever range was picked before it; picking a range, or
// switching off and on, after it takes the older ones too.
var later = []string{"dsh", "cline", "droid", "alma", "teleagent"}

// start is reading switched on, or a range picked, now: every agent
// readable is looked back on as far as the range says.
func (s *State) start() {
	s.Since = since(s.Days, now())
	s.From = map[string]time.Time{}
	for _, a := range later {
		s.From[a] = s.Since
	}
}

// startLater gives each agent of later with no start of its own one, Back
// from now: s was switched on in a magpie that couldn't read it.
func (s *State) startLater() {
	for _, a := range later {
		if _, ok := s.From[a]; ok {
			continue
		}
		if s.From == nil {
			s.From = map[string]time.Time{}
		}
		s.From[a] = since(0, now())
	}
}

// from is the oldest a session of agent's read may be.
func (s State) from(agent string) time.Time {
	if at, ok := s.From[agent]; ok {
		return at
	}
	return s.Since
}

// Set switches distilling on or off and picks its model ("" automatic).
// Switched on from off, it looks back the range picked (Back by default)
// from now; switched off, the run going stops.
func Set(on bool, model string) (State, error) {
	if !on {
		Stop()
	}
	return change(func(s *State) {
		if on && !s.On {
			s.start()
		}
		s.On, s.Model = on, strings.TrimSpace(model)
	})
}

// SetRange picks how far back reading looks: one of Ranges, from now. A
// conversation read already isn't read again for a longer range; one
// older than a shorter range isn't read.
func SetRange(days int) (State, error) {
	if !slices.Contains(Ranges, days) {
		return State{}, fmt.Errorf("a range of %v days, not %d", Ranges, days)
	}
	return change(func(s *State) {
		if days == 7 {
			days = 0 // Back, kept as before a range could be picked
		}
		s.Days = days
		s.start()
	})
}

// SetEffort picks the reasoning level the model is asked at, "" for its
// own default. A level the model doesn't have is fitted to the nearest it
// has when sent.
func SetEffort(effort string) (State, error) {
	effort = strings.ToLower(strings.TrimSpace(effort))
	if effort != "" && !slices.Contains(efforts, effort) {
		return State{}, fmt.Errorf("a reasoning level of %v, not %q", efforts, effort)
	}
	return change(func(s *State) { s.Effort = effort })
}

// SetKeep picks whether what is found is in use at once (on) or waits
// To review until kept or proposed again from another conversation (off,
// the default). What waits already stays where it is.
func SetKeep(on bool) (State, error) {
	return change(func(s *State) { s.Keep = on })
}

// efforts are the levels SetEffort takes (gateway's effortRank).
var efforts = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// Result is what one run did.
type Result struct {
	Read  int
	Added int
}

// Run reads up to PerRun of the sessions due, if switched on, with auto
// when the state names no model. A model that fails stops the run: the
// sessions not read yet are read next time.
func Run(ctx context.Context, auto string, complete Complete) (Result, error) {
	return runUpTo(ctx, auto, complete, PerRun)
}

// ReadAll is Run over every session due, for a run the user asked for:
// switched on, a model or a longer range picked, Read now. Stop ends it.
func ReadAll(ctx context.Context, auto string, complete Complete) (Result, error) {
	return runUpTo(ctx, auto, complete, Listed)
}

func runUpTo(ctx context.Context, auto string, complete Complete, limit int) (Result, error) {
	if !running.TryLock() {
		return Result{}, ErrRunning
	}
	defer running.Unlock()
	busy.Store(true)
	defer busy.Store(false)
	unlock, held := filelock.Lock(Path()+".run", 0)
	if !held {
		return Result{}, ErrRunning
	}
	defer unlock()
	st, err := Load()
	if err != nil || !st.On {
		return Result{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	stopMu.Lock()
	stop = cancel
	stopped.Store(false)
	stopMu.Unlock()
	defer func() {
		stopMu.Lock()
		stop = nil
		stopMu.Unlock()
		cancel()
		doing.Store(0)
		of.Store(0)
	}()
	model := st.Model
	if model == "" {
		model = auto
	}
	reread(&st)
	st.startLater()
	var res ran
	var runErr error
	if model == "" {
		runErr = errors.New("no model to read conversations with: pick one")
	} else {
		res, runErr = run(ctx, st, model, st.Effort, complete, limit)
	}
	if stopped.Load() && errors.Is(runErr, context.Canceled) {
		runErr = nil
	}
	_, err = change(func(s *State) {
		s.Last, s.LastModel, s.Read, s.Added, s.Error, s.Left = now().UTC(), model, res.Read, res.Added, "", res.left
		s.Kept, s.Skipped = st.Keep, res.skipped
		if runErr != nil {
			s.Error = runErr.Error()
		}
		reread(s)
		s.startLater()
		if s.Done == nil {
			s.Done = map[string]time.Time{}
		}
		for k, at := range res.done {
			s.Done[k] = at
		}
		if len(res.cursors) > 0 && s.Cursors == nil {
			s.Cursors = map[string]Cursor{}
		}
		for k, c := range res.cursors {
			s.Cursors[k] = c
		}
		for k, at := range s.Done {
			if forget(at, res.oldest) {
				delete(s.Done, k)
				delete(s.Cursors, k)
			}
		}
		// a cursor of a session read in parts and never marked done: kept
		// while it is listed or younger than keepMarks
		for k, c := range s.Cursors {
			if _, done := s.Done[k]; !done && !res.listed[k] && !res.oldest.IsZero() && now().Sub(c.At) > keepMarks {
				delete(s.Cursors, k)
			}
		}
	})
	return res.Result, errors.Join(runErr, err)
}

type ran struct {
	Result
	done    map[string]time.Time
	cursors map[string]Cursor
	// skipped is what was left out as a rejected memory said again
	skipped int
	// oldest is the last turn of the oldest session listed, zero when
	// none was
	oldest time.Time
	// left is how many due weren't gone through
	left int
	// listed are the sessions listed, by key
	listed map[string]bool
}

// cursor sets k's cursor to c, from now.
func (r *ran) cursor(k string, c Cursor) {
	if r.cursors == nil {
		r.cursors = map[string]Cursor{}
	}
	c.At = now().UTC()
	r.cursors[k] = c
}

// listed are the latest Listed conversations as the Sessions page lists
// them: the agents' own files and the sessions only magpie's gateway
// recorded (WorkBuddy's, an agent's on another computer), each once
// (sessions.GatewayKeys). Reading only the files left every agent seen
// only through the gateway out of memory (bxgz233 on X: 1000+ WorkBuddy
// sessions, none read).
func listed() []sessions.Session {
	native := sessions.List(Listed)
	all := sessions.MergeExternal(native, usage.GatewayBeside(native, Listed).All())
	return all[:min(len(all), Listed)]
}

// transcriptOf reads s where it is kept: a gateway-only session from what
// the gateway recorded of it, any other from its agent's file.
func transcriptOf(s sessions.Session) (sessions.Transcript, error) {
	if s.Gateway {
		return sessions.GatewayTranscript(s.Agent, s.ID)
	}
	return sessions.TranscriptOf(s)
}

// forget says a read session's mark, its last turn at, can go: it is
// older than keepMarks and than every session listed (oldest), so the
// session was deleted or fell off the listing, which it comes back to
// only with a turn after the mark. A mark kept only keepMarks would have
// a session older than that, inside the range, read again every hour.
// One older than the range picked is kept: switched off and on, or the
// range made shorter and then longer again, a session read before isn't
// read again.
func forget(at, oldest time.Time) bool {
	return now().Sub(at) > keepMarks && !oldest.IsZero() && at.Before(oldest)
}

// readFrom is s from the part after the first n, numbered as
// sessions.TranscriptAfter numbers them. A session magpie reads from a
// file of its agent's is read from there, and one the gateway recorded
// from what it recorded (sessions.GatewayTranscriptAfter), so a part past
// the first read's transcriptMax is reached too; one with no file (read
// whole by read) is read whole and its first n parts left out. Its Cut
// and Tail are left as read: what they mean is readOn's.
func readFrom(s sessions.Session, n int) (sessions.Transcript, error) {
	if n > 0 && s.Gateway {
		return sessions.GatewayTranscriptAfter(s.Agent, s.ID, n)
	}
	if n > 0 && s.Path != "" {
		return sessions.TranscriptAfter(s, n)
	}
	t, err := read(s)
	if err != nil {
		return t, err
	}
	if n <= 0 {
		return t, nil
	}
	n = min(n, len(t.Parts))
	t.Parts, t.From = t.Parts[n:], t.From+n
	return t, nil
}

// due are the sessions to read now, the latest first, and the last turn
// of the oldest listed.
func due(st State, t time.Time) ([]sessions.Session, time.Time, map[string]bool) {
	var out []sessions.Session
	var oldest time.Time
	keys := map[string]bool{}
	for _, s := range list() {
		keys[key(s)] = true
		if oldest.IsZero() || s.Last.Before(oldest) {
			oldest = s.Last
		}
		switch {
		case s.Agent == Agent, !s.Transcript,
			s.ParentSession != "",
			t.Sub(s.Last) < Quiet, s.Last.Before(st.from(s.Agent)):
			continue
		}
		if at, ok := st.Done[key(s)]; ok && !s.Last.After(at) {
			continue
		}
		out = append(out, s)
	}
	out = allowed(out)
	slices.SortStableFunc(out, func(a, b sessions.Session) int { return b.Last.Compare(a.Last) })
	return out, oldest, keys
}

func key(s sessions.Session) string { return s.Agent + "/" + s.ID }

// reads is how sessions are read; each step names the agents read wrong
// before it, whose sessions are read again. 1: WorkBuddy's turns, each
// its context and the user's words in one block, were read as context
// whole, so every session had no turns and was marked done unread
// (bxgz233 on X).
const reads = 1

var rereadAgents = []string{"workbuddy", "workbuddy-ai", "codebuddy"}

// reread drops the Done marks a reading older than reads made of the
// agents it read wrong.
func reread(s *State) {
	if s.Reads >= reads {
		return
	}
	for k := range s.Done {
		agent, _, _ := strings.Cut(k, "/")
		if slices.Contains(rereadAgents, agent) {
			delete(s.Done, k)
			delete(s.Cursors, k)
		}
	}
	s.Reads = reads
}

// hops is how many parts of a long session with nothing the user said
// one run goes past without asking the model, before it leaves the rest
// for the next run.
const hops = 20

func run(ctx context.Context, st State, model, effort string, complete Complete, limit int) (ran, error) {
	ctx = WithRound(ctx)
	r := ran{done: map[string]time.Time{}}
	ss, oldest, keys := due(st, now())
	r.oldest, r.listed = oldest, keys
	r.left = len(ss)
	of.Store(int64(len(ss)))
	var failed []error
	for _, s := range ss {
		if r.Read >= limit {
			break
		}
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		r.left--
		doing.Add(1)
		k := key(s)
		c := st.Cursors[k]
		var sl slicedOf
		var text string
		var turns, used int
		var err error
		for hop := 0; ; hop++ {
			if sl, err = slice(s, c); err != nil {
				break
			}
			text, turns, used = upTo(sl.fresh)
			if used < len(sl.fresh) {
				sl.more = true // the rest didn't fit in what is sent
			}
			if turns > 0 || !sl.more || hop >= hops {
				break
			}
			// nothing the user said in this part of a longer session: on
			// past it, with no model asked
			c = sl.cursor(used)
		}
		if err != nil {
			if unreadable(err) {
				// one with nothing magpie can read (gone, or a kind it
				// doesn't read) is tried again when it changes
				r.done[k] = s.Last
				continue
			}
			// a read that failed now (in use, no access, a half-written
			// file) says nothing of the session: neither its mark nor
			// its cursor moves, and the next run reads it again
			log.Printf("memdistill: %s: can't be read now, tried again next run: %v", k, err)
			continue
		}
		if turns == 0 || !sl.more && !sl.on && turns < MinTurns {
			// nothing the user said since the last read (a line of the
			// agent's own, a time stamp), or a short session: no model is
			// asked. With more to read, the cursor moves past what was
			// gone through and the rest is read next run, never marked
			// done. At the end it is done: the cursor where the last read
			// ended, or past the end when this run went on past parts
			switch {
			case sl.more:
				r.cursor(k, sl.cursor(used))
			case c != st.Cursors[k]:
				r.cursor(k, sl.cursor(used))
				r.done[k] = s.Last
			default:
				r.done[k] = s.Last
			}
			continue
		}
		proj := memory.ProjectOf(s.Cwd)
		// who said what is all keep needs of the transcript: taken now,
		// the parts (megabytes for a long session) aren't held through
		// the model call. Only what is sent: a quote from what was read
		// before, or what is left for the next run, is no ground for a
		// memory
		w := said(sessions.Transcript{Parts: sl.fresh[:used]})
		earlier := context1(sl.before)
		next, more := sl.cursor(used), sl.more
		sl = slicedOf{} // the parts aren't held through the model call
		reply, err := complete(ctx, model, effort, prompt, request(text, known(proj), proj, earlier, rejected(proj)))
		if err != nil {
			r.left++ // read again next time
			if ctx.Err() != nil {
				return r, ctx.Err()
			}
			return r, fmt.Errorf("%s: %w", model, err)
		}
		r.Read++
		fs, err := parse(reply)
		if err == nil {
			var added, skipped int
			added, skipped, err = keep(fs, s, proj, w, st.Keep)
			r.Added += added
			r.skipped += skipped
		}
		if err != nil {
			// an answer that can't be read, or what it found not saved:
			// neither the cursor nor the mark moves, and the part is sent
			// again next run
			failed = append(failed, fmt.Errorf("%s: %w", k, err))
			continue
		}
		r.cursor(k, next)
		if !more {
			r.done[k] = s.Last
		}
	}
	return r, errors.Join(failed...)
}

// unreadable says a session's read failed for good, not for now: its
// file is gone, or it has no conversation magpie reads.
func unreadable(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, sessions.ErrNoTranscript) || errors.Is(err, sessions.ErrNotRead)
}

// lead is how many parts before a cursor are read again, to check the
// parts it ends at (sumMax of them) and what was said just before
const lead = sumMax

// slicedOf is a session as one run reads it: what is new since its
// cursor (fresh, all of it with none), numbered from from, and, before
// that, the parts read already that were read again with it. more says
// the session goes on past what was read (readOn), so it is read on from
// its cursor next run rather than marked done.
type slicedOf struct {
	on            bool
	before, fresh []sessions.Part
	from          int
	more          bool
}

// cursor is where the cursor goes once the first used of fresh are sent.
func (sl slicedOf) cursor(used int) Cursor {
	all := append(slices.Clip(sl.before), sl.fresh[:used]...)
	return Cursor{N: sl.from + used, Sum: partsSum(all[max(0, len(all)-sumMax):])}
}

// slice reads s from its cursor c when the parts c ends at are still the
// ones they were; else, or with no cursor, whole.
func slice(s sessions.Session, c Cursor) (slicedOf, error) {
	if c.N > 0 {
		t, err := readAfter(s, max(0, c.N-lead))
		i0, i1 := max(0, c.N-sumMax)-t.From, c.N-t.From
		if err == nil && i0 >= 0 && i1 > i0 && i1 <= len(t.Parts) && partsSum(t.Parts[i0:i1]) == c.Sum {
			return slicedOf{on: true, before: t.Parts[:i1], fresh: t.Parts[i1:], from: c.N, more: readOn(s, t, i1)}, nil
		}
		// shorter, or written again: read whole
	}
	t, err := readAfter(s, 0)
	if err != nil {
		return slicedOf{}, err
	}
	return slicedOf{fresh: t.Parts, from: t.From, more: readOn(s, t, 0)}, nil
}

// readOn says t, read from s, stops before s's end, so a read from where
// it ends gives more: a file's read cut at its size (Cut), a gateway
// session's at transcriptMax (Tail). The gateway's Cut alone is not
// that: its first turns dropped past the 128 it keeps, a turn cut as it
// was recorded, or a last line half-written all read the same again.
// Nothing new read (at) is never more, or a session would be read on
// forever.
func readOn(s sessions.Session, t sessions.Transcript, at int) bool {
	if s.Gateway {
		return t.Tail && len(t.Parts) > at
	}
	return t.Cut && len(t.Parts) > at
}

// context1 is the last two turns of what was read before, user and
// assistant text alone, for the model to know what the new part follows.
func context1(before []sessions.Part) string {
	var lines []string
	users := 0
	for i := len(before) - 1; i >= 0 && users < 2; i-- {
		p := before[i]
		if p.Kind != "text" || p.Role != "user" && p.Role != "assistant" {
			continue
		}
		who := "Assistant"
		if p.Role == "user" {
			who, users = "User", users+1
			if p.By != "" {
				who = "Operator"
			}
		}
		lines = append(lines, who+": "+cut(p.Text, 600))
	}
	slices.Reverse(lines)
	return strings.Join(lines, "\n\n")
}

const (
	// rejectedMax and rejectedRunes cap what of the memories the user
	// threw away the model is shown: the newest, each whole
	rejectedMax   = 40
	rejectedRunes = 3000
	// dismissedSimThreshold is how alike (nearDismissed) a memory found
	// and one the user threw away are to be taken for the same
	dismissedSimThreshold = 0.6
	// simMin is the fewest letters and digits each needs for a likeness
	// to count; shorter ones are compared whole (memory.Save)
	simMin = 8
)

// rejected are the newest rejectedMax of the memories the user threw away
// that are everyone's or proj's (memory.DismissedFor), newest first, within
// rejectedRunes. Another project's are never shown to a model reading
// this one's conversation.
//
// Neither is one that holds a secret, personal data or what the user has
// masked: it was thrown away, perhaps for that, and it is kept in lower
// case, where the gateway's masking wouldn't know it (redact.HoldsAnyCase).
// A finding alike one is still left out here (nearDismissed). With the
// settings unreadable what the user has masked isn't known: none is shown.
func rejected(proj *memory.Project) []string {
	ds, err := memory.DismissedFor(proj, 0)
	if err != nil || len(ds) == 0 {
		return nil
	}
	st, err := settings.RefChecked()
	if err != nil {
		return nil
	}
	holds := redact.HoldsAnyCase(redact.Options{Words: st.RedactWords, Rules: st.RedactRules, Kinds: st.RedactKinds})
	var out []string
	n := 0
	for i, seen := len(ds)-1, 0; i >= 0 && seen < rejectedMax; i-- {
		if holds(ds[i]) {
			continue
		}
		seen++
		l := "- " + oneLine(ds[i])
		c := utf8.RuneCountInString(l) + 1
		if n+c > rejectedRunes {
			continue
		}
		n += c
		out = append(out, l)
	}
	return out
}

// bigrams are s's pairs of neighbouring runes.
func bigrams(s string) map[string]bool {
	r := []rune(s)
	out := make(map[string]bool, len(r))
	for i := 0; i+1 < len(r); i++ {
		out[string(r[i:i+2])] = true
	}
	return out
}

// alike is how much of a's and b's pairs of runes they share (Jaccard).
func alike(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	both := 0
	for k := range a {
		if b[k] {
			both++
		}
	}
	return float64(both) / float64(len(a)+len(b)-both)
}

// thrownAway are the texts a finding of a conversation in proj (nil for
// none) is held against: those the user threw away (memory.Dismissed),
// and here, those of everyone's and of proj alone (memory.DismissedFor),
// where what an agent saved for proj and the user deleted is (#10452).
func thrownAway(proj *memory.Project) (all, here []string, err error) {
	if all, err = memory.Dismissed(0); err != nil {
		return nil, nil, err
	}
	here, err = memory.DismissedFor(proj, 0)
	return all, here, err
}

// sameAs says text is one of dismissed letter for letter: one too short
// for nearDismissed, which memory.Save knows only when it is in
// memory.Dismissed.
func sameAs(text string, dismissed []string) bool {
	t := bare(text)
	return t != "" && slices.ContainsFunc(dismissed, func(d string) bool { return bare(d) == t })
}

// nearDismissed says text says again, in other words, one of the
// memories the user threw away (dismissed, as memory keeps them). Only
// those: one alike a memory waiting or in use is proposed as before,
// which is what confirms it (memory.Save, #8712). Alike in rune pairs is
// not enough: the two must also say no as often, name the same numbers
// and the same side of each pair of opposites (guard), so "doesn't upload
// to the cloud drive" is never the "uploads to the cloud drive" thrown
// away, nor port 9090 port 8080, nor English Chinese.
func nearDismissed(text string, dismissed []string) bool {
	t := bare(text)
	if utf8.RuneCountInString(t) < simMin {
		return false
	}
	tb, tg := bigrams(t), guard(text)
	for _, d := range dismissed {
		db := bare(d)
		if utf8.RuneCountInString(db) < simMin {
			continue
		}
		if alike(tb, bigrams(db)) >= dismissedSimThreshold && guard(d) == tg && sameOrder(text, d) {
			return true
		}
	}
	return false
}

// negWords are the English words that say no, and negZh the Chinese.
var (
	negWords = []string{"not", "no", "never", "none", "nothing", "nobody", "nowhere", "neither", "nor", "without", "cannot", "dont", "doesnt", "didnt", "wont", "isnt", "arent", "cant", "shouldnt"}
	negZh    = []string{"不", "没", "别", "勿", "未", "无", "非", "莫"}
)

// opposites are sets of words of which a text naming one says otherwise
// than one naming another; each set's words are its classes, each class
// words that say the same.
var opposites = [][][]string{
	{{"中文", "汉语", "chinese"}, {"英文", "英语", "english"}, {"日文", "日语", "japanese"}, {"韩文", "韩语", "korean"}},
	{{"简体"}, {"繁体"}},
	{{"开启", "打开", "启用", "允许", "enable", "enabled", "allow", "always"}, {"关闭", "禁用", "禁止", "disable", "disabled", "forbid", "never"}},
	{{"上传", "upload", "uploads"}, {"下载", "download", "downloads"}},
	{{"添加", "增加", "add"}, {"删除", "移除", "remove", "delete"}},
	{{"tabs", "tab", "制表符"}, {"spaces", "space", "空格"}},
	{{"前端", "frontend"}, {"后端", "backend"}},
	{{"浅色", "亮色", "light"}, {"深色", "暗色", "dark"}},
	{{"大写", "uppercase"}, {"小写", "lowercase"}},
	{{"windows"}, {"macos", "mac"}, {"linux"}},
	{{"true"}, {"false"}},
}

// guard is what of s two texts alike in their rune pairs must share to
// say the same (nearDismissed): how often it says no, its numbers in
// order, and the class of each set of opposites it names, in the order
// they first come: "允许上传禁止下载" is never "禁止上传允许下载".
func guard(s string) string {
	s = strings.ToLower(s)
	words := strings.FieldsFunc(strings.ReplaceAll(s, "’", "'"), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	})
	latin := latinWords(s)
	// at is where w first comes in s, -1 when it doesn't: an English
	// word as a whole word, a Chinese one anywhere
	at := func(w string) int {
		if w[0] >= utf8.RuneSelf {
			return strings.Index(s, w)
		}
		for _, l := range latin {
			if l.w == w {
				return l.at
			}
		}
		return -1
	}
	no := 0
	for _, w := range words {
		if strings.HasSuffix(w, "n't") || slices.Contains(negWords, strings.ReplaceAll(w, "'", "")) {
			no++
		}
	}
	for _, w := range negZh {
		no += strings.Count(s, w)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d", no)
	for _, n := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsDigit(r) }) {
		b.WriteString(" " + strings.TrimLeft(n, "0"))
	}
	type named struct{ at, set, class int }
	var found []named
	for i, set := range opposites {
		for j, class := range set {
			first := -1
			for _, w := range class {
				if n := at(w); n >= 0 && (first < 0 || n < first) {
					first = n
				}
			}
			if first >= 0 {
				found = append(found, named{first, i, j})
			}
		}
	}
	slices.SortStableFunc(found, func(a, b named) int { return a.at - b.at })
	for _, f := range found {
		fmt.Fprintf(&b, " %d.%d", f.set, f.class)
	}
	return b.String()
}

type latinWord struct {
	w  string
	at int
}

// latinWords are s's runs of ASCII letters and digits, in lower case,
// each with the byte it starts at.
func latinWords(s string) []latinWord {
	var out []latinWord
	start := -1
	for i := 0; i <= len(s); i++ {
		in := i < len(s) && ('a' <= s[i] && s[i] <= 'z' || 'A' <= s[i] && s[i] <= 'Z' || '0' <= s[i] && s[i] <= '9')
		if in && start < 0 {
			start = i
		}
		if !in && start >= 0 {
			out = append(out, latinWord{strings.ToLower(s[start:i]), start})
			start = -1
		}
	}
	return out
}

// sameOrder says the ASCII words each of a and b names once, and both
// name, come in the same order in both: "从D盘复制到E盘" is never
// "从E盘复制到D盘", nor "prefer tabs over spaces" "prefer spaces over
// tabs". A paraphrase that only reorders them is proposed again, which
// costs the user one more no; a reversal taken for the no would cost
// them the memory.
func sameOrder(a, b string) bool {
	once := func(s string) []string {
		ws := latinWords(s)
		n := map[string]int{}
		for _, w := range ws {
			n[w.w]++
		}
		var out []string
		for _, w := range ws {
			if n[w.w] == 1 {
				out = append(out, w.w)
			}
		}
		return out
	}
	wa, wb := once(a), once(b)
	shared := func(ws, other []string) []string {
		var out []string
		for _, w := range ws {
			if slices.Contains(other, w) {
				out = append(out, w)
			}
		}
		return out
	}
	return slices.Equal(shared(wa, wb), shared(wb, wa))
}

// upTo is what of parts is sent: user and assistant text alone (no tool
// calls, results or thinking), each turn named, in order until budget is
// full. used is how many parts it went through, every one when all fit;
// one turn alone longer than budget is cut to it, so used is never 0 for
// parts that aren't. A user turn a program wrote (sessions.Part.By) is
// the Operator's, never the User's (#9006). turns counts the user turns
// sent, either's.
func upTo(parts []sessions.Part) (text string, turns, used int) {
	var b strings.Builder
	for i, p := range parts {
		if p.Kind != "text" || p.Role != "user" && p.Role != "assistant" {
			used = i + 1
			continue
		}
		who, max := "User", 4000
		switch {
		case p.Role == "assistant":
			who, max = "Assistant", 1200
		case p.By != "":
			who = "Operator"
		}
		line := who + ": " + cut(p.Text, max)
		if b.Len() > 0 {
			line = "\n\n" + line
		}
		if b.Len()+len(line) > budget {
			if b.Len() > 0 {
				return b.String(), turns, used
			}
			line = cutBytes(line[:budget])
		}
		b.WriteString(line)
		if p.Role == "user" {
			turns++
		}
		used = i + 1
	}
	return b.String(), turns, len(parts)
}

func cut(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max]) + "…"
}

func cutBytes(s string) string { return strings.ToValidUTF8(s, "") }

// known are the memories the model is shown, so it proposes none of them
// again: the ones in use everyone has, and the project's. The ones waiting
// To review aren't shown: one proposed again from another conversation is
// what confirms it (memory.Save, #8712), and shown, it never was.
func known(proj *memory.Project) []string {
	ms, _, err := memory.All()
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range ms {
		if m.Status != memory.Active {
			continue
		}
		if m.Scope == memory.Global || proj != nil && m.Scope == "project:"+proj.Key {
			out = append(out, "- "+oneLine(m.Text))
		}
	}
	if len(out) > 80 {
		out = out[len(out)-80:]
	}
	return out
}

// words are what was written in a session's user turns, as letters and
// digits alone (bare), for telling whose a quote is: the user's, the
// program's that drove it (by, its sessions.Part.By), or no one's.
//
// once are the user's clauses that allow or ask something for one time
// alone ("仅这次允许发出样稿"), and rest is what the user wrote without
// them.
type words struct {
	user, program, by string
	once              []string
	rest              string
}

// said is what the user wrote in t, and apart, what a program did.
func said(t sessions.Transcript) words {
	var u, p, rest strings.Builder
	var w words
	for _, x := range t.Parts {
		if x.Kind != "text" || x.Role != "user" {
			continue
		}
		if x.By == "" {
			u.WriteString(bare(x.Text))
			once, other := onceIn(x.Text)
			w.once = append(w.once, once...)
			rest.WriteString(other)
			continue
		}
		p.WriteString(bare(x.Text))
		if w.by == "" {
			w.by = x.By
		}
	}
	w.user, w.program, w.rest = u.String(), p.String(), rest.String()
	return w
}

// onceOnly reports a quote (bare) the user wrote only of this one time: a
// piece of "仅这次允许发出样稿" is the user's own words, and "the user
// allows sending drafts" still isn't what they said (#10451). One the user
// also wrote outside such a clause, or that runs on past it, is theirs to
// keep.
func (w words) onceOnly(q string) bool {
	return !strings.Contains(w.rest, q) &&
		slices.ContainsFunc(w.once, func(c string) bool { return strings.Contains(c, q) })
}

var (
	// clauseEnd is where one clause ends and the next may say something
	// else: "仅这次允许发出样稿，以后每次发送仍需我确认".
	clauseEnd = lazyre.New(`[。！？!?；;，,：:\n]+|\.(?:\s|$)|但是?|不过|(?i:\s(?:but|however)\s)`)
	// thisOnce says a clause holds for one time. "这次" alone doesn't:
	// "这次我再强调一下，今后都先给结论" is a lasting wish.
	thisOnce = lazyre.New(`[仅僅]{1,2}(?:限|限于|限於|在|有)?(?:这|這|本|此)一?次|只(?:限|在|有)?(?:这|這|本|此)一?次|就[这這]一次|下不为例|下不為例|今回(?:だけ|のみ|限り|に限り)|` +
		`(?i:\b(?:just|only)\s+(?:for\s+)?this\s+once\b|\b(?:(?:just|only)\s+(?:for\s+)?this(?:\s+one)?\s+time|this(?:\s+one)?\s+time\s+only)\W*$)`)
	// notOnce before it turns it round: "不仅这次", "not just this time".
	notOnce = lazyre.New(`(?:不|不是|并非|並非|(?i:\bnot))\s*$`)
)

// onceIn are the clauses of s that hold for one time alone, those beside
// each other as one, and the rest of s, each bare. One that says nothing
// but that ("just this once") is about the clause before it in its
// sentence, the next when it opens it, or the sentence before when it is
// one of its own.
func onceIn(s string) (once []string, rest string) {
	type clause struct {
		text string
		// once: it holds for one time; alone: it says nothing but that;
		// ends: it is the last of its sentence
		once, alone, ends bool
	}
	var cs []clause
	for from := 0; from < len(s); {
		to, next := len(s), len(s)
		if at := clauseEnd.FindStringIndex(s[from:]); at != nil {
			to, next = from+at[0], from+at[1]
		}
		c := s[from:to]
		if b := bare(c); b != "" {
			at := thisOnce.FindStringIndex(c)
			one := at != nil && !notOnce.MatchString(c[:at[0]])
			cs = append(cs, clause{
				text:  b,
				once:  one,
				alone: one && bare(c[at[0]:at[1]]) == b,
				ends:  strings.ContainsAny(s[to:next], "。！？!?；;\n.") || next == len(s),
			})
		}
		from = next
	}
	for i, c := range cs {
		switch {
		case !c.alone:
		case i > 0 && !cs[i-1].ends:
			cs[i-1].once = true
		case !c.ends && i+1 < len(cs):
			cs[i+1].once = true
		case i > 0:
			cs[i-1].once = true
		}
	}
	var b strings.Builder
	for i, c := range cs {
		switch {
		case !c.once:
			b.WriteString(c.text)
		case i > 0 && cs[i-1].once:
			once[len(once)-1] += c.text
		default:
			once = append(once, c.text)
		}
	}
	return once, b.String()
}

// whose is who wrote quote q (bare), "" the user; ok is false when no
// one in the session did. The user's words win where both wrote them.
func (w words) whose(q string) (by string, ok bool) {
	switch {
	case q == "":
		return "", false
	case strings.Contains(w.user, q):
		return "", true
	case strings.Contains(w.program, q):
		return w.by, true
	}
	return "", false
}

// programKinds are what a program's words may give: what was learned or
// decided about the project. Who the user is, what they prefer and the
// rules they set come from the user alone (#9006).
var programKinds = []string{memory.Fact, memory.Reference, memory.Procedure, memory.Episode}

// bare is s lower-cased with everything but letters and digits taken out.
func bare(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// prompt names neither the app reading nor any vendor: it goes to the
// model's vendor as written.
const prompt = `You read a conversation between a user and a coding assistant and write down what is worth remembering in later conversations, with this user or in this project.

Keep only what stays true beyond this conversation and that a later assistant couldn't learn by reading the code:
- profile: who the user is (role, languages they speak, what they know)
- preference: how the user wants things done, stated or shown by a correction
- rule: a rule learned from a mistake the user corrected, with why
- fact: something true of the project that the code doesn't say
- reference: where something is (a host, a dashboard, a URL, a document)
- procedure: steps that worked for a task likely to come again
- episode: a decision that was made, and why

Each item rests on words the user wrote in this conversation: quote them exactly. Leave out what only the assistant said, such as rules it follows from its own instructions or notes.

Turns marked "Operator:" were written by a program that runs the assistant (a scheduler, an orchestrator, a script), not by the user. They never show who the user is, what the user prefers or the user's rules. From them keep only a fact, reference, procedure or episode of this project, with scope "project", quoting the operator's words.

Keep the user's hedging in the text ("for now", "maybe", "I think") rather than turning a tentative remark into a firm rule.

A permission or an exception given for one time ("just this once", "only this time") is never kept, however often one is given. Keep only the lasting rule said beside it, and never write that the user allows more than the whole sentence does.

A rule or convention of one project belongs in the project's own instruction files and docs, which the user keeps up to date, not here: leave it out unless it is about how this user works everywhere. Never keep an item that disagrees with what the project's files say in the conversation.

Leave out: the task itself and its progress, anything about this conversation alone, code details visible in the repository, what the project's instruction files or docs say, secrets (keys, tokens, passwords), and anything already in "Already known" or in "Rejected", in its words or in others. Turns under "Earlier" were read before: they are there only to show what the conversation is about, and nothing is kept from them. When nothing is worth keeping, answer [].

Answer with a JSON array alone, at most 5 items:
[{"text": "one short sentence, in the language the user wrote in", "kind": "preference", "scope": "global or project", "why": "what in the conversation shows it", "quote": "the user's own words that show it, copied exactly, short"}]
scope is "project" when it holds only in this project, "global" when it holds for the user everywhere.`

// request is what the model is asked: the project, what is known, what
// the user threw away before (rejected), the last turns read before
// (earlier, "" for none) and the conversation's new part.
func request(text string, known []string, proj *memory.Project, earlier string, rejected []string) string {
	var b strings.Builder
	if proj != nil {
		fmt.Fprintf(&b, "Project: %s\n\n", proj.Name)
	}
	b.WriteString("Already known:\n")
	if len(known) == 0 {
		b.WriteString("(nothing)\n")
	}
	for _, k := range known {
		b.WriteString(k + "\n")
	}
	if len(rejected) > 0 {
		b.WriteString("\nRejected by the user before (never propose these or the same meaning in other words):\n")
		for _, r := range rejected {
			b.WriteString(r + "\n")
		}
	}
	if earlier != "" {
		b.WriteString("\nEarlier (already read, context only):\n" + earlier + "\n")
	}
	b.WriteString("\nConversation:\n\n")
	b.WriteString(text)
	return b.String()
}

// found is one memory the model proposed.
type found struct {
	Text  string `json:"text"`
	Kind  string `json:"kind"`
	Scope string `json:"scope"`
	Why   string `json:"why"`
	Quote string `json:"quote"`
}

// parse reads the reply's JSON array, in a code fence or after words. An
// array that is empty ([]) is nothing found; a reply with none, or one
// that doesn't read (cut short, not JSON), is an error, never nothing.
func parse(reply string) ([]found, error) {
	i, j := strings.Index(reply, "["), strings.LastIndex(reply, "]")
	if i < 0 || j < i {
		return nil, fmt.Errorf("the answer holds no JSON array: %.80q", reply)
	}
	var out []found
	if err := json.Unmarshal([]byte(reply[i:j+1]), &out); err != nil {
		return nil, fmt.Errorf("the answer's JSON doesn't read: %w", err)
	}
	return out, nil
}

// keep saves what was found as candidates, or in use at once with active
// (State.Keep), each from s, and counts the new ones. Each rests on words
// written in a user turn (their, as bare gives them): one without is the
// assistant's own instructions or notes said back, or made up, and is
// dropped. A kind not known is a fact; a project scope without a project
// folder is left out, never everyone's (#10450), and a scope not said is
// the kind's (memory.DefaultScope).
//
// One whose words a program wrote, not the user (#9006), is one of
// programKinds or dropped, and its project's whatever the model said, or
// dropped without one: a program's prompt is never the user's profile or
// rule, nor everyone's. It says what wrote it (Source.By), and memory
// tags it Automated while a program wrote every source of it.
//
// One that says again, in other words, what the user threw away before
// (nearDismissed) isn't saved either, and is counted in skipped.
//
// err is a save that failed, or the memories thrown away not read: not
// one memory.Save turned away as no memory (memory.IsInvalid), which is
// left out as the model's own mistake.
func keep(fs []found, s sessions.Session, proj *memory.Project, their words, active bool) (n, skipped int, err error) {
	var dismissed, here []string
	loaded := false
	for i, f := range fs {
		if i >= MaxPerSession {
			break
		}
		text := strings.TrimSpace(f.Text)
		if text == "" || utf8.RuneCountInString(text) > 400 {
			continue
		}
		by, ok := their.whose(bare(f.Quote))
		if !ok || by == "" && their.onceOnly(bare(f.Quote)) {
			continue
		}
		if !loaded {
			loaded = true
			if dismissed, here, err = thrownAway(proj); err != nil {
				return n, skipped, err
			}
		}
		// a secret isn't in what is kept of one thrown away
		clean := redact.Scrub(text)
		if nearDismissed(text, dismissed) || nearDismissed(text, here) ||
			clean != text && (nearDismissed(clean, dismissed) || nearDismissed(clean, here)) {
			skipped++
			continue
		}
		if sameAs(text, here) || sameAs(clean, here) {
			// not in other words: not counted, as Save's own refusal isn't
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(f.Kind))
		if !slices.Contains(memory.Kinds, kind) {
			kind = memory.Fact
		}
		if by != "" {
			if !slices.Contains(programKinds, kind) || proj == nil {
				continue
			}
			f.Scope = "project"
		}
		scope, p := memory.Global, (*memory.Project)(nil)
		switch strings.ToLower(strings.TrimSpace(f.Scope)) {
		case "global":
		case "project":
			if proj == nil {
				// no folder to keep it for: a project's memory isn't
				// everyone's (#10450)
				log.Printf("memdistill: %s/%s: a project memory has no project folder, left out", s.Agent, s.ID)
				continue
			}
			scope = "project:" + proj.Key
		default:
			// none said: by kind, as memory_save keeps it
			scope = memory.DefaultScope(kind, proj)
		}
		if scope != memory.Global {
			p = proj
		}
		why, status := cut(strings.TrimSpace(f.Why), 300), memory.Candidate
		if active {
			status = memory.Active
		}
		src := &memory.Source{Agent: s.Agent, Session: s.ID, Dir: s.Cwd, Quote: cut(strings.TrimSpace(f.Quote), 300), By: by}
		if proj != nil {
			src.Project = proj.Key
		}
		_, added, err := memory.Save(memory.Input{Text: &text, Kind: &kind, Scope: &scope, Why: &why, Status: &status}, memory.FromInferred, src, p)
		switch {
		case err != nil && !memory.IsInvalid(err):
			return n, skipped, err
		case err == nil && added:
			n++
		}
	}
	return n, skipped, nil
}

// Keep runs Run first after first, then every interval, until ctx ends,
// and Dream after it when one is due (Dreams); auto gives the automatic
// model at each run. Each tick applies memory's retention first
// (memory.Prune), distilling on or off. serves, when not nil, says
// whether complete can be sent anything now: a magpie beside the one
// serving the gateway leaves the reading and the tidy to that one, which
// runs Keep too, rather than writing its own failure into distill.json
// every hour (#7399).
func Keep(ctx context.Context, first, interval time.Duration, auto func() string, complete Complete, serves func() bool) {
	t := time.NewTimer(first)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		t.Reset(interval)
		// retention holds whether distilling is on or not: memories saved
		// by agents leave candidates and archived ones too
		if _, err := memory.Prune(); err != nil {
			log.Println("memory: retention:", err)
		}
		if serves != nil && !serves() {
			continue
		}
		// once, distilling on or off: what was found before is marked
		// for the user to look over (mark.go)
		if st, err := Load(); err == nil && st.Marked < marks {
			if n, err := Mark(); err != nil {
				log.Println("memory: marking what programs wrote:", err)
			} else if n > 0 {
				log.Printf("memory: %d memories found in what a program wrote, tagged %q", n, memory.Automated)
			}
		}
		// reading switched off (the default): nothing to read, nor a model
		// to ask. auto picks one from every provider's models, and that
		// loaded the whole catalog (3.6 MB) for a run that read nothing
		if st, err := Load(); err != nil || st.On {
			if _, err := Run(ctx, auto(), complete); err != nil && !errors.Is(err, ErrRunning) {
				log.Println("memory: reading conversations:", err) // and in the Memory tab
			}
		}
		// the tidy has a switch of its own, reading on or off
		if st, err := Load(); err == nil && dreamDue(st, auto, now()) {
			if _, err := dream(ctx, auto(), complete, false); err != nil && !errors.Is(err, ErrRunning) {
				log.Println("memory: tidying:", err)
			}
		}
	}
}

// asksCap is how many requests a tidy makes at most.
func (s State) asksCap() int {
	if s.SweepChunks > 0 {
		return s.SweepChunks
	}
	return nightAsks
}
