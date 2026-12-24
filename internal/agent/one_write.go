package agent

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/edit"
)

// oneWrite is the agent on makes for its config at paths, each change it
// makes there one write of each file (once): on is run again for each
// change, on the files' text in memory, and what that agent does there is
// written as a whole, Disconnect's several fields too. Edit by edit,
// connecting Claude Code left it for a moment on magpie's address with
// none of the windows and lists that go with it, and an app that saves its
// settings then kept half a change (#11288). A file that names another
// comes after it in paths. ask is what a change does first, before the
// files are read: what may take its time (claudeAsk) isn't waited on in
// the middle of one.
//
// Follow and all that only reads stay as on made them: a poll's look costs
// no agent made for it, and a Follow with something to write goes through
// the field it sets.
func oneWrite(at place, ask func(), on func(at place, files []string) *Agent, paths ...string) *Agent {
	a := on(at, paths)
	change := func(do func(in *Agent) error) error {
		ask()
		return at.once(func(at place, files []string) error {
			in := on(at, files)
			in.ID = a.ID // the row's: a config folder's, a distro's
			return do(in)
		}, paths...)
	}
	for i := range a.Fields {
		key := a.Fields[i].Key
		a.Fields[i].Set = func(v string) error {
			return change(func(in *Agent) error { return in.Field(key).Set(v) })
		}
	}
	if a.Unwire != nil {
		a.Unwire = func() error { return change(func(in *Agent) error { return in.Unwire() }) }
	}
	if a.Sync != nil {
		a.Sync = func() error { return change(func(in *Agent) error { return in.Sync() }) }
	}
	if a.Join != nil {
		a.Join = func() (joined bool, err error) {
			err = change(func(in *Agent) error { joined, err = in.Join(); return err })
			return joined, err
		}
	}
	if a.EndFailover != nil {
		a.EndFailover = func() error { return change(func(in *Agent) error { return in.EndFailover() }) }
	}
	if a.TakeLeftovers != nil {
		a.TakeLeftovers = func() (took bool, err error) {
			err = change(func(in *Agent) error { took, err = in.TakeLeftovers(); return err })
			return took, err
		}
	}
	if a.move != nil {
		a.move = func(from, to string) error { return change(func(in *Agent) error { return in.move(from, to) }) }
	}
	a.whole = change
	return a
}

// inTurn is oneWrite for a config of several files, which on takes in the
// order of paths: the one another names first, as a connect writes them.
// What takes magpie out writes them the other way round, Disconnect and a
// field set to a value that isn't one of magpie's: never a default left on
// a provider the file before it has just lost.
func inTurn(at place, on func(at place, files []string) *Agent, paths ...string) *Agent {
	a := oneWrite(at, func() {}, on, paths...)
	back := slices.Clone(paths)
	slices.Reverse(back)
	out := func(do func(in *Agent) error) error {
		return at.once(func(at place, files []string) error {
			files = slices.Clone(files)
			slices.Reverse(files)
			in := on(at, files)
			in.ID = a.ID // as oneWrite's
			return do(in)
		}, back...)
	}
	a.whole = out
	if a.Unwire != nil {
		a.Unwire = func() error { return out(func(in *Agent) error { return in.Unwire() }) }
	}
	for i := range a.Fields {
		key, set := a.Fields[i].Key, a.Fields[i].Set
		a.Fields[i].Set = func(v string) error {
			if ref, _ := strings.CutPrefix(v, magpieID+"/"); v == magpieID || isMagpie(ref) {
				return set(v)
			}
			return out(func(in *Agent) error { return in.Field(key).Set(v) })
		}
	}
	return a
}

// changeTries is how often once makes a change on a file that is written
// by another meanwhile before it writes over that.
const changeTries = 3

// errWrittenMeanwhile ends a change once makes again.
var errWrittenMeanwhile = errors.New("the file was written meanwhile")

// once is edit.OnceEach for a change that keeps originals in the stash as
// well: fn makes it on files, the text of each of paths, with a place whose
// stash functions hold what it does to the stash. What it puts in is saved
// before the first file is written, so the user's own value is never gone
// from both, and what it takes out goes after the last, so a write that
// fails leaves the stash as it was (#4258).
//
// A file another wrote while fn ran, the agent itself or another change of
// magpie's, is not written over: fn runs again on what it says now, those
// written before it put back.
func (p place) once(fn func(at place, files []string) error, paths ...string) error {
	for try := 1; ; try++ {
		c := &heldStash{}
		p.held = c
		var texts []string
		still := func(i int) error {
			if try < changeTries && edit.WrittenSince(texts[i]) {
				return errWrittenMeanwhile
			}
			return nil
		}
		err := edit.OnceEach(paths, func(files []string) error {
			p.drafts, texts = map[string]string{}, files
			for i, file := range files {
				p.drafts[file] = paths[i]
			}
			if err := fn(p, files); err != nil {
				return err
			}
			if err := c.save(); err != nil {
				return err
			}
			for i := range paths {
				if err := still(i); err != nil {
					return err
				}
			}
			return nil
		}, still)
		if err == nil {
			return c.done()
		}
		if left := (*edit.LeftError)(nil); errors.As(err, &left) {
			c.over = true // part of the change stays, and so does what it replaced
		} else {
			c.undo()
		}
		if !errors.Is(err, errWrittenMeanwhile) {
			return err
		}
	}
}

// heldStash is what a change not written yet does to the stash (once).
type heldStash struct {
	set       map[string]string // put in; "" for one taken out
	only      map[string]string // taken out while it still says this (forgetValues)
	must      []mustStash       // what set must be saved for the change to be made (stashSave)
	after     []func() error    // run once the files are written (then)
	kept, was map[string]string // what save put in, and what was there
	over      bool              // written, or given up: nothing is held any more
}

// mustStash is a key of a change that fails unless the stash took it, and
// how it says so.
type mustStash struct {
	key  string
	fail func(error) error
}

// real is path, or the file the change going on writes where path is its
// text in memory.
func (p place) real(path string) string {
	if of := p.drafts[path]; of != "" {
		return of
	}
	return path
}

// then runs f once the change going on is written, whose error once
// answers then; at once with none.
func (p place) then(f func() error) error {
	if !p.holds() {
		return f()
	}
	p.held.after = append(p.held.after, f)
	return nil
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

// stashSave is stash for what a change can't be made without: one the stash
// can't be written with fails, with the error fail makes of the write's.
func (p place) stashSave(key, value string, fail func(error) error) error {
	if !p.holds() {
		if err := stashSave(map[string]string{key: value}); err != nil {
			return fail(err)
		}
		return nil
	}
	p.stash(map[string]string{key: value})
	p.held.must = append(p.held.must, mustStash{key, fail})
	return nil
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

// unstash is what key kept, taken out.
func (p place) unstash(key string) string {
	v := p.peek(key)[key]
	p.forget(key)
	return v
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

// save puts what the change puts in into the stash. It fails when what the
// change can't be made without (stashSave) couldn't be written; what else
// couldn't is as stash has it, the change made all the same.
func (h *heldStash) save() error {
	h.kept, h.was = map[string]string{}, map[string]string{}
	for k, v := range h.set {
		if v != "" {
			h.kept[k] = v
		}
	}
	if len(h.kept) == 0 {
		return nil
	}
	stashMu.Lock()
	defer stashMu.Unlock()
	m := stashLoad()
	for k, v := range h.kept {
		h.was[k] = m[k]
		m[k] = v
	}
	err := stashWrite(m)
	for _, must := range h.must {
		if err != nil && h.kept[must.key] != "" {
			return must.fail(err)
		}
	}
	return nil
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

// done takes out what the change takes out, its files written, and runs
// what waited for that.
func (h *heldStash) done() error {
	h.over = true
	var gone []string
	for k, v := range h.set {
		if v == "" {
			gone = append(gone, k)
		}
	}
	forget(gone...)
	forgetValues(h.only)
	var errs []error
	for _, f := range h.after {
		errs = append(errs, f())
	}
	return errors.Join(errs...)
}
