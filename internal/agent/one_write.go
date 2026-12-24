package agent

import (
	"bytes"
	"errors"
	"maps"

	"github.com/yetone/magpie/internal/edit"
)

// oneWrite is the agent on makes for its config at path, each change it
// makes there one write of the file (once): on is run again for each
// change, on the file's text in memory, and what that agent does there is
// written as a whole, Disconnect's several fields too. Edit by edit,
// connecting Claude Code left it for a moment on magpie's address with
// none of the windows and lists that go with it, and an app that saves its
// settings then kept half a change (#11288). ask is what a change does
// first, before the file is read: what may take its time (claudeAsk) isn't
// waited on in the middle of one.
//
// Follow and all that only reads stay as on made them: a poll's look costs
// no agent made for it, and a Follow with something to write goes through
// the field it sets.
func oneWrite(at place, path string, ask func(), on func(at place, file string) *Agent) *Agent {
	a := on(at, path)
	change := func(do func(in *Agent) error) error {
		ask()
		return at.once(path, func(at place, file string) error {
			in := on(at, file)
			in.ID = a.ID // the row's: a config folder's, a distro's
			return do(in)
		})
	}
	for i := range a.Fields {
		key := a.Fields[i].Key
		a.Fields[i].Set = func(v string) error {
			return change(func(in *Agent) error { return in.Field(key).Set(v) })
		}
	}
	a.Unwire = func() error { return change(func(in *Agent) error { return in.Unwire() }) }
	a.Sync = func() error { return change(func(in *Agent) error { return in.Sync() }) }
	a.whole = change
	return a
}

// changeTries is how often once makes a change on a file that is written
// by another meanwhile before it writes over that.
const changeTries = 3

// errWrittenMeanwhile ends a change once makes again.
var errWrittenMeanwhile = errors.New("the file was written meanwhile")

// once is edit.Once for a change that keeps originals in the stash as well:
// fn makes it on file, with a place whose stash functions hold what it
// does to the stash. What it puts in is saved before the file is written,
// so the user's own value is never gone from both, and what it takes out
// goes after, so a write that fails leaves the stash as it was (#4258).
//
// A file another wrote while fn ran, the agent itself or another change of
// magpie's, is not written over: fn, which has written nothing yet, runs
// again on what it says now.
func (p place) once(path string, fn func(at place, file string) error) error {
	for try := 1; ; try++ {
		c := &heldStash{}
		p.held = c
		err := edit.Once(path, func(file string) error {
			was, _ := edit.Read(file)
			p.drafts = map[string]string{file: path}
			if err := fn(p, file); err != nil {
				return err
			}
			c.save()
			now, err := edit.Read(path)
			if try < changeTries && err == nil && !(bytes.Equal(was, now) && (was == nil) == (now == nil)) {
				return errWrittenMeanwhile
			}
			return nil
		})
		if err == nil {
			c.done()
			return nil
		}
		c.undo()
		if err != errWrittenMeanwhile {
			return err
		}
	}
}

// heldStash is what a change not written yet does to the stash (once).
type heldStash struct {
	set       map[string]string // put in; "" for one taken out
	only      map[string]string // taken out while it still says this (forgetValues)
	after     []func()          // run once the file is written (then)
	kept, was map[string]string // what save put in, and what was there
	over      bool              // written, or given up: nothing is held any more
}

// real is path, or the file the change going on writes where path is its
// text in memory.
func (p place) real(path string) string {
	if of := p.drafts[path]; of != "" {
		return of
	}
	return path
}

// then runs f once the change going on is written, at once with none.
func (p place) then(f func()) {
	if !p.holds() {
		f()
		return
	}
	p.held.after = append(p.held.after, f)
}

func (p place) holds() bool { return p.held != nil && !p.held.over }

// The stash functions (stash.go) for a change at the place: held while one
// is being made (once), and read as it leaves them.

func (p place) stash(kv map[string]string) {
	if !p.holds() {
		stash(kv)
		return
	}
	for k, v := range genStash(kv) {
		p.held.put(k, v)
	}
}

func (p place) forget(keys ...string) {
	if !p.holds() {
		forget(keys...)
		return
	}
	for _, k := range genForget(keys) {
		p.held.put(k, "")
	}
}

func (p place) forgetValues(peeked map[string]string) {
	if !p.holds() {
		forgetValues(peeked)
		return
	}
	h := p.held
	for k, v := range genForgetValues(peeked) {
		if now, put := h.set[k]; !put {
			if h.only == nil {
				h.only = map[string]string{}
			}
			h.only[k] = v
		} else if now == v {
			h.set[k] = ""
		}
	}
}

func (p place) peek(keys ...string) map[string]string {
	if !p.holds() {
		return peek(keys...)
	}
	return peekIn(p.stashLoad(), keys)
}

func (p place) stashShared() map[string]string {
	m := stashShared()
	if p.holds() && len(p.held.set)+len(p.held.only) > 0 {
		m = maps.Clone(m)
		p.held.into(&m)
	}
	return m
}

func (p place) stashLoad() map[string]string {
	m, _ := p.stashLoadChecked()
	return m
}

func (p place) stashLoadChecked() (map[string]string, error) {
	m, err := stashLoadChecked()
	if p.holds() {
		p.held.into(&m)
	}
	return m, err
}

func (h *heldStash) put(k, v string) {
	if h.set == nil {
		h.set = map[string]string{}
	}
	h.set[k] = v
	delete(h.only, k)
}

// into makes m, a stash of the caller's own, what the change leaves it.
func (h *heldStash) into(m *map[string]string) {
	if *m == nil {
		*m = map[string]string{}
	}
	for k, v := range h.set {
		if v == "" {
			delete(*m, k)
		} else {
			(*m)[k] = v
		}
	}
	for k, v := range h.only {
		if (*m)[k] == v {
			delete(*m, k)
		}
	}
}

// save puts what the change puts in into the stash.
func (h *heldStash) save() {
	h.kept, h.was = map[string]string{}, map[string]string{}
	for k, v := range h.set {
		if v != "" {
			h.kept[k] = v
		}
	}
	if len(h.kept) == 0 {
		return
	}
	stashMu.Lock()
	defer stashMu.Unlock()
	m := stashLoad()
	for k, v := range h.kept {
		h.was[k] = m[k]
		m[k] = v
	}
	stashWrite(m)
}

// undo takes back what save put in, a value written since left as it is.
func (h *heldStash) undo() {
	h.over = true
	if len(h.kept) == 0 {
		return
	}
	stashMu.Lock()
	defer stashMu.Unlock()
	m := stashLoad()
	for k, v := range h.kept {
		if m[k] != v {
			continue
		}
		if was := h.was[k]; was != "" {
			m[k] = was
		} else {
			delete(m, k)
		}
	}
	stashWrite(m)
}

// done takes out what the change takes out, its file written, and runs what
// waited for that.
func (h *heldStash) done() {
	h.over = true
	var gone []string
	for k, v := range h.set {
		if v == "" {
			gone = append(gone, k)
		}
	}
	forget(gone...)
	forgetValues(h.only)
	for _, f := range h.after {
		f()
	}
}
