package gui

import (
	"cmp"
	"encoding/binary"
	"encoding/json"
	"hash/maphash"
	"math"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// listRows are Usage › Sessions' rows, each made when it is read, in the
// one row there is: from the list, the gateway's sessions beside it and
// what the gateway sent, all read where they are. Every poll while an
// agent works made all ~6,600 rows and encoded each for its hash, ~19 MB
// of garbage for the one row that had changed.
type listRows struct {
	list   []sessions.Session // the listing's natives
	beside usage.Beside       // the sessions only the gateway saw
	names  map[string]string  // what an app calls those (sessions.ExternalNames)
	order  []int32            // the page's order (sessions.MergedOrder)
	effort map[string][]sessions.ModelEffort
	vias   usage.ViaIndex
	agents map[string]agent.Look
	labels labels.View

	row    sessionJSON
	models []sessions.Model
	ext    []sessions.ExternalModel
	sum    []byte
}

// newListRows are the newest n rows of list and the gateway's sessions it
// doesn't hold, the Codex ones with their effort when wantsEffort.
func newListRows(list []sessions.Session, n int, agents map[string]agent.Look, wantsEffort bool) *listRows {
	l := &listRows{list: list, beside: usage.GatewayBeside(list, n), agents: agents, models: []sessions.Model{}, sum: make([]byte, 0, 6<<10)}
	l.names = sessions.ExternalNames(l.beside.Len(), l.beside.Who)
	l.order = sessions.MergedOrder(list, l.beside.Len(), l.beside.Last, n)
	codex, since := false, time.Now()
	for _, k := range l.order {
		var id string
		var start time.Time
		if k < 0 {
			id, _ = l.beside.Who(int(^k))
			start = l.beside.Start(int(^k))
		} else {
			id, start = list[k].Agent, list[k].Start
		}
		codex = codex || id == "codex"
		if !start.IsZero() && start.Before(since) {
			since = start
		}
	}
	if codex && wantsEffort {
		l.effort = codexEffortNow(usage.All)
	}
	l.vias = usage.Vias(since.Add(-time.Minute))
	return l
}

func (l *listRows) Len() int { return len(l.order) }

// at is row i as the page draws it but for its path, which is the file's
// own. It is l's one row, written again by the next call, and what it
// points at is the listing's and the gateway's: read, never written.
func (l *listRows) at(i int) *sessionJSON {
	j := &l.row
	if k := l.order[i]; k < 0 {
		e := l.beside.External(int(^k), l.ext)
		*j = sessionJSON{Session: sessions.ExternalRow(e, l.names, l.models)}
		l.ext, l.models = e.Models, j.Models
	} else {
		*j = sessionJSON{Session: l.list[k]}
	}
	s := &j.Session
	seenCodexModelEffort(s, l.effort)
	// drawn as the agent it ran in: Claude Desktop's Code tab's
	// sessions are in Claude Code's folder (Session.App)
	j.Name, j.Icon, j.Via = s.Agent, "generic", l.vias.SeenOf(s)
	// plain claude's or claude-magpie's, by where its last turn went
	sessions.ClaudeSide(s, usage.LastVia(j.Via))
	if a, ok := l.agents[cmp.Or(s.App, s.Agent)]; ok {
		j.Name, j.Icon = a.Shared, a.Icon
	}
	j.Name = wslName(j.Name, *s)
	j.Labels = labelsOf(l.labels, s)
	return j
}

// Row is row i as the page gets it.
func (l *listRows) Row(i int) any {
	j := l.at(i)
	j.Path = tilde(j.Path)
	return j
}

// Sum is row i's sum (rowSum). Its path is summed as it is on disk: the
// home folder tilde shortens is one for as long as magpie runs.
func (l *listRows) Sum(i int) (sum uint64, err error) {
	sum, l.sum, err = sumRow(l.at(i), l.sum)
	return sum, err
}

// sumRow is j's sum, taken in room, which it gives back.
func sumRow(j *sessionJSON, room []byte) (uint64, []byte, error) {
	d := rowSum{b: room[:0]}
	d.session(j)
	if d.odd {
		// JSON may have no way to write it: ask, and say what it says
		if _, err := json.Marshal(j); err != nil {
			return 0, d.b, err
		}
	}
	return maphash.Bytes(rowSeed, d.b), d.b, nil
}

// rowSeed is this run's: a sum is only ever held against another this run
// made, and an answer's tag, made of them, is another after a restart.
var rowSeed = maphash.MakeSeed()

// rowSum gathers everything a row's JSON is made of, each value so that no
// two lists of them read alike: what Marshal wrote of every row, only to
// be hashed, was a tenth of a poll's CPU. A field JSON shows and session
// doesn't read would leave the page with the old one:
// TestRowSumSeesWhatJSONShows changes each in turn.
type rowSum struct {
	b   []byte
	odd bool // a number or a time JSON may not have
}

func (d *rowSum) int(n int) { d.b = binary.LittleEndian.AppendUint64(d.b, uint64(n)) }

func (d *rowSum) str(s string) {
	if len(d.b) > 4<<10 {
		// what is gathered so far, as its own sum: a session of a few
		// thousand subagents was ~1 MB gathered at every poll
		d.b = binary.LittleEndian.AppendUint64(d.b[:0], maphash.Bytes(rowSeed, d.b))
	}
	d.b = append(binary.AppendUvarint(d.b, uint64(len(s))), s...)
}

func (d *rowSum) bools(all ...bool) {
	for _, v := range all {
		if v {
			d.b = append(d.b, 1)
		} else {
			d.b = append(d.b, 0)
		}
	}
}

func (d *rowSum) float(f float64) {
	d.odd = d.odd || f-f != 0 // NaN, or an infinity
	d.b = binary.LittleEndian.AppendUint64(d.b, math.Float64bits(f))
}

func (d *rowSum) time(t time.Time) {
	// the years 1 to 9998, wherever it is told: JSON has 0 to 9999
	s := t.Unix()
	d.odd = d.odd || s < -62135596800 || s > 253370764800
	_, off := t.Zone()
	d.b = binary.LittleEndian.AppendUint64(d.b, uint64(s))
	d.b = binary.LittleEndian.AppendUint32(d.b, uint32(t.Nanosecond()))
	d.b = binary.LittleEndian.AppendUint32(d.b, uint32(off))
}

// list starts a list of n, null told from empty.
func (d *rowSum) list(null bool, n int) {
	if null {
		n = -1
	}
	d.b = binary.AppendUvarint(d.b, uint64(n+1))
}

func (d *rowSum) tokens(t *sessions.Tokens) {
	d.int(t.Input)
	d.int(t.Output)
	d.int(t.CacheRead)
	d.int(t.CacheWrite)
	d.int(t.CacheWrite1h)
}

func (d *rowSum) models(ms []sessions.Model) {
	d.list(ms == nil, len(ms))
	for i := range ms {
		m := &ms[i]
		d.str(m.Model)
		d.tokens(&m.Tokens)
		d.float(m.Cost)
		d.bools(m.Priced)
	}
}

func (d *rowSum) session(j *sessionJSON) {
	s := &j.Session
	d.bools(s.ReadOnly, s.Gateway, s.Transcript, s.Whole != nil)
	for _, v := range [...]string{j.Name, j.Icon, s.Agent, s.ID, s.Cwd, s.Title, s.Nickname, s.Role,
		s.ParentSession, s.RootSession, s.Resume, s.Path, s.App, s.WSL} {
		d.str(v)
	}
	d.list(j.Labels == nil, len(j.Labels))
	for _, l := range j.Labels {
		d.str(l)
	}
	d.time(s.Start)
	d.time(s.Last)
	d.list(s.ModelEffort == nil, len(s.ModelEffort))
	for i := range s.ModelEffort {
		m := &s.ModelEffort[i]
		d.str(m.Model)
		d.str(m.Effort)
		d.tokens(&m.Tokens)
		d.int(m.Reasoning)
		d.float(m.Cost)
		d.bools(m.Priced)
	}
	d.models(s.Models)
	d.tokens(&s.Tokens)
	d.float(s.Cost)
	d.int(s.Unpriced)
	d.list(s.Carry == nil, len(s.Carry))
	for i := range s.Carry {
		c := &s.Carry[i]
		d.str(c.Agent)
		d.str(c.Command)
		d.bools(c.Convert)
	}
	d.list(s.Subagents == nil, len(s.Subagents))
	for i := range s.Subagents {
		a := &s.Subagents[i]
		d.str(a.ID)
		d.str(a.Title)
		d.str(a.Kind)
		d.str(a.Parent)
		d.time(a.Start)
		d.time(a.Last)
	}
	if w := s.Whole; w != nil {
		d.tokens(&w.Tokens)
		d.float(w.Cost)
		d.int(w.Unpriced)
		d.models(w.Models)
		d.int(w.Subagents)
	}
	d.list(j.Via == nil, len(j.Via))
	for i := range j.Via {
		v := &j.Via[i]
		d.str(v.Provider)
		d.str(v.Model)
		d.str(v.Effort)
		d.int(v.Calls)
		d.int(v.Tokens)
		d.time(v.Last)
		d.float(v.Credits)
		d.int(v.Credited)
	}
}
