// Package memory keeps what a Skydive session leaves for the next one.
//
// ChatGPT's desktop model keeps nothing of its own: the client is told what
// to keep as a session goes, in updates it confirms one by one, and gives it
// all back when the next one opens. A Store is that, for one person on one
// account. Most of it is sealed by ChatGPT; what was asked is in the clear.
//
// Tasks (tasks.go) is the same for a model that has no such thing.
//
// Each has a file of its own, which is what is remembered: one that is
// taken away is forgotten.
package memory

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/steady"
)

const (
	// Days is how long what was asked is kept. ChatGPT says of each of its
	// own notes when that is over, a week for most.
	Days = 30
	// inline is how many of the tasks done an offer has in full. The rest
	// it counts, and they come with the history.
	inline = 10
	// most is how many bytes of notes a session begins with: the newest.
	most = 1 << 20
	// page is the most a page of the history holds, and piece the most of
	// a page, packed, that one message does.
	page  = 256 << 10
	piece = 32 << 10
	// stream is how the pages are packed, as ChatGPT names it.
	stream = "gzip-binary-v1"
	// biggest is the most a file, or an update sent in parts, may be.
	biggest = 64 << 20
)

// Store is one person's memory with one account.
type Store struct {
	path string

	mu     sync.Mutex
	st     *state   // as the owner has it, nil without one
	owner  *Session // the one that is remembered: the last to begin
	number int64    // sessions so far
}

// Open gives the memory kept in the file at path, which need not be there;
// "" keeps it as long as the Store.
func Open(path string) *Store { return &Store{path: path} }

// Mask is what what the user wrote goes through before ChatGPT has it
// again. Restore takes a JSON text that ChatGPT had masked back to what
// was written, for the file: a value is masked the same each time, but
// what it was is known only once it has been. Both are for what spoken
// finds and nothing else: a value put back anywhere else would go out as
// it is the next time.
type Mask struct {
	Mask    func([]string) ([]string, error)
	Restore func(string) string
}

// state is all there is to remember.
type state struct {
	head
	tasks map[int64]*task
	files map[string]*file
	items []*item // in the order they came
}

type head struct {
	Number   int64  `json:"number"`   // sessions so far
	Revision int64  `json:"revision"` // updates so far
	Last     string `json:"last"`     // the last one's id
	Next     int64  `json:"next"`     // the next task's
}

type task struct {
	ID         int64   `json:"id"`
	State      string  `json:"state"`
	Hidden     bool    `json:"hidden"`
	Created    float64 `json:"created"`
	Changed    float64 `json:"changed"`
	Used       float64 `json:"last_accessed"`
	Submission string  `json:"submission_id"`
	raw        json.RawMessage
}

func (t *task) used() float64 { return cmp.Or(t.Used, t.Changed, t.Created) }

type file struct {
	ID    string `json:"id"`
	Owner int64  `json:"owner_task_id"`
	raw   json.RawMessage
}

type item struct {
	ID      string  `json:"id"`
	Created float64 `json:"created"`
	Expires float64 `json:"expires_at"`
	raw     json.RawMessage
}

// update is what ChatGPT has the client keep.
type update struct {
	ID          string            `json:"update_id"`
	Base        int64             `json:"base_revision"`
	Next        int64             `json:"next_task_id"`
	Tasks       []json.RawMessage `json:"upsert_tasks"`
	Files       []json.RawMessage `json:"upsert_files"`
	Items       []json.RawMessage `json:"upsert_items"`
	DeleteTasks []int64           `json:"delete_task_ids"`
	DeleteFiles []string          `json:"delete_file_ids"`
}

func blank() *state {
	return &state{head: head{Next: 1}, tasks: map[int64]*task{}, files: map[string]*file{}}
}

func (s *state) clone() *state {
	return &state{head: s.head, tasks: maps.Clone(s.tasks), files: maps.Clone(s.files), items: slices.Clone(s.items)}
}

// squeezed is b as it goes out and is counted: without the spaces between.
func squeezed(b []byte) json.RawMessage {
	var out bytes.Buffer
	if json.Compact(&out, b) != nil {
		return nil
	}
	return out.Bytes()
}

func (s *state) putTask(b []byte) {
	t := &task{raw: squeezed(b)}
	if json.Unmarshal(b, t) == nil && t.ID > 0 {
		s.tasks[t.ID] = t
	}
}

func (s *state) putFile(b []byte) {
	f := &file{raw: squeezed(b)}
	if json.Unmarshal(b, f) == nil && f.ID != "" {
		s.files[f.ID] = f
	}
}

func (s *state) putItem(b []byte) {
	it := &item{raw: squeezed(b)}
	if json.Unmarshal(b, it) != nil || it.ID == "" {
		return
	}
	// one that is said again was said lately
	for i := len(s.items) - 1; i >= 0 && i >= len(s.items)-200; i-- {
		if s.items[i].ID == it.ID {
			s.items[i] = it
			return
		}
	}
	s.items = append(s.items, it)
}

func (s *state) apply(u update) {
	for _, b := range u.Tasks {
		s.putTask(b)
	}
	for _, b := range u.Files {
		s.putFile(b)
	}
	for _, b := range u.Items {
		s.putItem(b)
	}
	for _, id := range u.DeleteTasks {
		delete(s.tasks, id)
	}
	for _, id := range u.DeleteFiles {
		delete(s.files, id)
	}
	s.Revision, s.Last, s.Next = u.Base+1, u.ID, max(s.Next, u.Next)
}

// tidy lets go of what is too old or too much, and ends the tasks a
// session was left in the middle of: the next one doesn't take one up
// again until the user says so.
func (s *state) tidy(now time.Time) {
	at := float64(now.UnixMilli()) / 1000
	for id, t := range s.tasks {
		if t.used() < at-Days*24*60*60 {
			delete(s.tasks, id)
			continue
		}
		if t.State != "done" {
			if raw := with(t.raw, "state", []byte(`"done"`)); raw != nil {
				ended := *t
				ended.State, ended.raw = "done", raw
				s.tasks[id] = &ended
			}
		}
	}
	for id, f := range s.files {
		if f.Owner != 0 && s.tasks[f.Owner] == nil {
			delete(s.files, id)
		}
	}
	s.items = slices.DeleteFunc(s.items, func(it *item) bool { return it.Expires != 0 && it.Expires < at })
	n, from := 0, len(s.items)
	for from > 0 && n+len(s.items[from-1].raw) <= most {
		from--
		n += len(s.items[from].raw)
	}
	s.items = slices.Clone(s.items[from:])
}

// with is the object obj with its member name as val; nil when it has none.
func with(obj json.RawMessage, name string, val []byte) json.RawMessage {
	d := json.NewDecoder(bytes.NewReader(obj))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return nil
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil
		}
		if k == name {
			end := d.InputOffset()
			return slices.Concat(obj[:end-int64(len(v))], val, obj[end:])
		}
	}
	return nil
}

// row is a line of a Store's file: its head first, then all there is, then
// each update as it came.
type row struct {
	Head   *head           `json:"head,omitempty"`
	Task   json.RawMessage `json:"task,omitempty"`
	File   json.RawMessage `json:"file,omitempty"`
	Item   json.RawMessage `json:"item,omitempty"`
	Update *update         `json:"update,omitempty"`
}

// load reads the file. What can't be read of it is an error, and nothing is
// written over it.
func (s *Store) load() (*state, error) {
	st := blank()
	if s.path == "" {
		return st, nil
	}
	f, err := os.Open(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	in := bufio.NewReader(io.LimitReader(f, biggest))
	for {
		b, err := in.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return nil, err
		}
		var r row
		if err != nil || json.Unmarshal(b, &r) != nil {
			return st, nil // the end, or a line cut short as the computer went down
		}
		switch {
		case r.Head != nil:
			st.head = *r.Head
		case r.Task != nil:
			st.putTask(r.Task)
		case r.File != nil:
			st.putFile(r.File)
		case r.Item != nil:
			st.putItem(r.Item)
		case r.Update != nil:
			st.apply(*r.Update)
		}
	}
}

// now is what is remembered.
func (s *Store) now() (*state, error) {
	if s.st != nil {
		if s.path == "" {
			return s.st, nil
		}
		if _, err := os.Stat(s.path); err == nil {
			return s.st, nil
		}
		s.st, s.owner = nil, nil // forgotten
	}
	return s.load()
}

// Session is a session's part of a Store.
type Session struct {
	s      *Store
	number int64
	id     string
	mask   *Mask
	st     *state
	parts  map[string]*parts
	told   bool // an update came
	had    bool // there was something in the file as it began
	quit   bool // nothing more of it is kept (Quit)

	// as the session began, which is what the history is of
	history, snapshot json.RawMessage
	groups            [][]json.RawMessage
}

// parts are an update's that is sent in several messages.
type parts struct {
	have [][]byte
	left int
}

// Begin opens a session. mask is nil when nothing is masked.
func (s *Store) Begin(at time.Time, mask *Mask) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.now()
	if err != nil {
		return nil, err
	}
	st = st.clone()
	st.tidy(at)
	if mask != nil {
		if err := st.mask(mask.Mask); err != nil {
			return nil, err
		}
	}
	s.number = max(s.number, st.Number) + 1
	st.Number = s.number
	m := &Session{s: s, st: st, number: s.number, id: newID(), mask: mask, parts: map[string]*parts{}, had: st.Revision > 0}
	m.freeze()
	return m, nil
}

// spoken is where in the object obj its words in the clear are, each a
// string in JSON: what is masked as it goes out, and so all that the file
// has as it was written.
func spoken(obj json.RawMessage) (at [][2]int) {
	d := json.NewDecoder(bytes.NewReader(obj))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return nil
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil
		}
		switch k {
		case "title", "request", "reason", "text":
			if end := int(d.InputOffset()); v[0] == '"' {
				at = append(at, [2]int{end - len(v), end})
			}
		}
	}
	return at
}

// put is obj with vals, one for each of at, there.
func put(obj json.RawMessage, at [][2]int, vals [][]byte) json.RawMessage {
	var out []byte
	from := 0
	for i, p := range at {
		out = append(append(out, obj[from:p[0]]...), vals[i]...)
		from = p[1]
	}
	return append(out, obj[from:]...)
}

// mask has what is in the clear go through f.
func (s *state) mask(f func([]string) ([]string, error)) error {
	type place struct {
		raw *json.RawMessage
		at  [][2]int
	}
	var in []place
	var said []string
	find := func(raw *json.RawMessage) error {
		at := spoken(*raw)
		for _, p := range at {
			var v string
			if err := json.Unmarshal((*raw)[p[0]:p[1]], &v); err != nil {
				return err
			}
			said = append(said, v)
		}
		if len(at) > 0 {
			in = append(in, place{raw, at})
		}
		return nil
	}
	for id, t := range s.tasks {
		own := *t
		s.tasks[id] = &own
		if err := find(&own.raw); err != nil {
			return err
		}
	}
	for i, it := range s.items {
		own := *it
		s.items[i] = &own
		if err := find(&own.raw); err != nil {
			return err
		}
	}
	if len(said) == 0 {
		return nil
	}
	got, err := f(said)
	if err != nil {
		return err
	}
	if len(got) != len(said) {
		return errors.New("what was said before couldn't be masked")
	}
	n := 0
	for _, p := range in {
		vals := make([][]byte, len(p.at))
		for i, at := range p.at {
			if vals[i] = (*p.raw)[at[0]:at[1]]; got[n] != said[n] {
				vals[i] = quoted(got[n])
			}
			n++
		}
		*p.raw = put(*p.raw, p.at, vals)
	}
	return nil
}

// quoted is s in JSON, with no letter written as anything but itself that
// needn't be: what is counted is what is sent.
func quoted(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if e.Encode(v) != nil {
		return nil
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// freeze makes what the offer says of the memory, and the lists its history
// has when it is asked for: the tasks and files the offer only counts, and
// every note. An empty list has no page.
func (m *Session) freeze() {
	tasks := slices.SortedFunc(maps.Values(m.st.tasks), func(a, b *task) int { return cmp.Compare(b.ID, a.ID) })
	var full, rest []*task // the newest first
	for _, t := range tasks {
		if t.Hidden || len(full) == inline {
			rest = append(rest, t)
		} else {
			full = append(full, t)
		}
	}
	slices.Reverse(full)

	snap := map[string]any{"version": 1, "revision": m.st.Revision, "last_update_id": nil, "next_task_id": m.st.Next, "tasks": []any{}, "files": []any{}}
	if m.st.Last != "" {
		snap["last_update_id"] = m.st.Last
	}
	if len(full) > 0 {
		snap["tasks"] = raws(full, func(t *task) json.RawMessage { return t.raw })
	}
	late := map[int64]*task{}
	if len(rest) > 0 {
		ids, seen, size := []int64{}, 0, 0
		for _, t := range rest {
			ids, size, late[t.ID] = append(ids, t.ID), size+len(t.raw), t
			if !t.Hidden {
				seen++
			}
		}
		subs := []string{}
		for _, t := range slices.SortedStableFunc(slices.Values(rest), lately) {
			if t.Submission != "" {
				subs = append(subs, t.Submission)
			}
		}
		snap["deferred_tasks"] = map[string]any{"ids": ids, "submission_ids": subs, "visible_count": seen, "wire_bytes": size}
		m.groups = append(m.groups, raws(rest, func(t *task) json.RawMessage { return t.raw }))
	}

	var here, there []*file
	for _, f := range m.st.files {
		if late[f.Owner] != nil {
			there = append(there, f)
		} else {
			here = append(here, f)
		}
	}
	slices.SortFunc(here, func(a, b *file) int { return cmp.Or(cmp.Compare(a.Owner, b.Owner), cmp.Compare(a.ID, b.ID)) })
	slices.SortFunc(there, func(a, b *file) int {
		return cmp.Or(lately(late[a.Owner], late[b.Owner]), cmp.Compare(a.ID, b.ID))
	})
	if len(here) > 0 {
		snap["files"] = raws(here, func(f *file) json.RawMessage { return f.raw })
	}
	if len(there) > 0 {
		type owned struct {
			Task  int64 `json:"task_id"`
			Count int   `json:"count"`
			Size  int   `json:"wire_bytes"`
		}
		var by []owned
		for _, f := range there {
			if len(by) == 0 || by[len(by)-1].Task != f.Owner {
				by = append(by, owned{Task: f.Owner})
			}
			by[len(by)-1].Count++
			by[len(by)-1].Size += len(f.raw)
		}
		snap["deferred_files"] = by
		m.groups = append(m.groups, raws(there, func(f *file) json.RawMessage { return f.raw }))
	}

	if len(m.st.items) > 0 {
		items := slices.SortedStableFunc(slices.Values(m.st.items), func(a, b *item) int {
			return cmp.Or(cmp.Compare(b.Created, a.Created), cmp.Compare(a.ID, b.ID))
		})
		m.groups = append(m.groups, raws(items, func(it *item) json.RawMessage { return it.raw }))
	}
	m.history = quoted(map[string]any{"id": m.id, "number": m.number, "remaining_items": len(m.st.items), "resume": false, "retention_days": Days})
	m.snapshot = quoted(snap)
}

// lately puts the task that was used last first.
func lately(a, b *task) int { return cmp.Or(cmp.Compare(b.used(), a.used()), cmp.Compare(b.ID, a.ID)) }

func raws[T any](l []T, f func(T) json.RawMessage) []json.RawMessage {
	out := make([]json.RawMessage, len(l))
	for i, v := range l {
		out[i] = f(v)
	}
	return out
}

// Offer is what the session's offer says of the memory: its members
// history and state_snapshot.
func (m *Session) Offer() (history, snapshot json.RawMessage) { return m.history, m.snapshot }

// Take does what msg, ChatGPT's, asks of the memory. ok is false when it is
// about something else. answer is what ChatGPT is told at once, if anything,
// and pages are the messages of the history, when it asked for that.
func (m *Session) Take(msg []byte) (answer []byte, pages iter.Seq[[]byte], ok bool) {
	if !bytes.Contains(msg, []byte(`"memory.`)) {
		return nil, nil, false
	}
	var e struct {
		Type   string          `json:"type"`
		Update json.RawMessage `json:"update"`
		Chunk  *struct {
			ID    string `json:"update_id"`
			Index int    `json:"index"`
			Count int    `json:"count"`
			Data  []byte `json:"data"`
		} `json:"chunk"`
		Revision   int64           `json:"origin_revision"`
		Page       int             `json:"page_index"`
		Stream     string          `json:"stream"`
		Attachment json.RawMessage `json:"attachment_id"`
		Transfer   json.RawMessage `json:"transfer_id"`
	}
	if json.Unmarshal(msg, &e) != nil {
		return nil, nil, false
	}
	switch e.Type {
	case "memory.update":
		b := e.Update
		if e.Chunk != nil {
			b = m.part(e.Chunk.ID, e.Chunk.Index, e.Chunk.Count, e.Chunk.Data)
		}
		return m.keep(b), nil, true
	case "memory.history.request":
		if e.Page != 0 || e.Stream != stream {
			return nil, nil, true
		}
		return nil, m.pages(e.Revision), true
	case "memory.attachment.request":
		// it has never had one kept here
		f := map[string]any{"attachment_id": e.Attachment}
		if e.Transfer != nil {
			f["transfer_id"] = e.Transfer
		}
		return event("memory.attachment.unavailable", f), nil, true
	}
	return nil, nil, false
}

// part takes one of an update's parts, and gives the update with the last.
func (m *Session) part(id string, i, n int, data []byte) []byte {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	p := m.parts[id]
	if p == nil {
		if n < 1 || n > 4096 || len(m.parts) > 8 {
			return nil
		}
		p = &parts{have: make([][]byte, n), left: n}
		m.parts[id] = p
	}
	if i < 0 || i >= len(p.have) || p.have[i] != nil {
		return nil
	}
	p.have[i] = append([]byte{}, data...)
	if p.left--; p.left > 0 {
		return nil
	}
	delete(m.parts, id)
	return bytes.Join(p.have, nil)
}

// keep takes an update in, and gives what ChatGPT is told of it.
func (m *Session) keep(b []byte) []byte {
	var u update
	if len(b) == 0 || json.Unmarshal(b, &u) != nil || u.ID == "" {
		return nil
	}
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	if u.ID != m.st.Last {
		m.st.apply(u)
		if s := m.s; m.quit {
			// only ChatGPT goes by it
		} else if s.owner == m {
			m.write(u)
		} else if !m.told && (s.owner == nil || s.owner.number < m.number) {
			m.own()
		}
		m.told = true
	}
	return event("memory.updated", map[string]any{"update_id": u.ID, "revision": m.st.Revision, "outcome": "committed"})
}

// Quit has nothing more of the session be kept for a later one, for good:
// an update on top of one the file misses would be of nothing. ChatGPT is
// told each is kept all the same, or it would never be done, and m stays
// the one that is remembered, as far as it came.
func (m *Session) Quit() {
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	if m.quit = true; m.s.owner == m && m.s.path != "" {
		m.s.st = nil // what the file has, from now on
	}
}

// own has m be the session that is remembered, now that ChatGPT goes by
// what it was offered. One begun before it that still goes on is told what
// it says is kept, and it is, for as long as that session.
func (m *Session) own() {
	s := m.s
	if m.had && s.path != "" {
		if _, err := os.Stat(s.path); err != nil {
			return // forgotten since, and this has it all still
		}
	}
	s.owner, s.st = m, m.st
	if s.path == "" {
		return
	}
	var b bytes.Buffer
	line := func(name string, v []byte) { fmt.Fprintf(&b, "{%q:%s}\n", name, v) }
	line("head", quoted(m.st.head))
	for _, id := range slices.Sorted(maps.Keys(m.st.tasks)) {
		line("task", m.plain(m.st.tasks[id].raw))
	}
	for _, id := range slices.Sorted(maps.Keys(m.st.files)) {
		line("file", m.st.files[id].raw)
	}
	for _, it := range m.st.items {
		line("item", m.plain(it.raw))
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		log.Printf("skydive: what this session leaves isn't kept: %v", err)
	} else if err := steady.WriteFile(s.path, b.Bytes(), 0o600); err != nil {
		log.Printf("skydive: what this session leaves isn't kept: %v", err)
	}
}

// plain is obj, a task or an item, as the file has it.
func (m *Session) plain(obj json.RawMessage) json.RawMessage {
	if m.mask == nil {
		return obj
	}
	at := spoken(obj)
	vals := make([][]byte, len(at))
	for i, p := range at {
		vals[i] = obj[p[0]:p[1]]
		if v := []byte(m.mask.Restore(string(vals[i]))); json.Valid(v) {
			vals[i] = v
		}
	}
	return put(obj, at, vals)
}

// write adds an update to the file, if it is still there.
func (m *Session) write(u update) {
	if m.s.path == "" {
		return
	}
	f, err := os.OpenFile(m.s.path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return
	}
	defer f.Close()
	u.Tasks, u.Items = raws(u.Tasks, m.plain), raws(u.Items, m.plain)
	_, _ = f.Write(append(quoted(row{Update: &u}), '\n'))
}

// pages are the messages of the history as the session began: 24 bytes that
// say which part of which page this is, and that part.
func (m *Session) pages(revision int64) iter.Seq[[]byte] {
	groups := m.groups
	return func(yield func([]byte) bool) {
		n := uint64(0)
		for _, g := range groups {
			for len(g) > 0 {
				body := append([]byte{'['}, g[0]...)
				g = g[1:]
				for len(g) > 0 && len(body)+len(g[0])+2 <= page {
					body = append(append(body, ','), g[0]...)
					g = g[1:]
				}
				var z bytes.Buffer
				w, _ := gzip.NewWriterLevel(&z, gzip.BestSpeed)
				_, _ = w.Write(append(body, ']'))
				_ = w.Close()
				packed := slices.Collect(slices.Chunk(z.Bytes(), piece))
				for i, p := range packed {
					msg := make([]byte, 24, 24+len(p))
					binary.BigEndian.PutUint64(msg, uint64(revision))
					binary.BigEndian.PutUint64(msg[8:], n)
					binary.BigEndian.PutUint32(msg[16:], uint32(i))
					binary.BigEndian.PutUint32(msg[20:], uint32(len(packed)))
					if !yield(append(msg, p...)) {
						return
					}
				}
				n++
			}
		}
	}
}

func event(typ string, f map[string]any) []byte {
	f["type"], f["event_id"] = typ, newID()
	return quoted(f)
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
