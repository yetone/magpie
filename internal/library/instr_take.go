package library

import (
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// With Instructions.TakeEdits on, what an agent changed in magpie's part of
// its own instructions file goes into the library's texts by itself, as the
// page's Take into the library does it on a click (takeFile), and every
// agent that reads the text gets it (AXmake110 on X). Off, which it is
// until the user turns it on, such a change waits for the click. An edit in
// a sub-rule's own file is taken either way (takeInstrEdits).

// mainEdit is what one agent changed in magpie's part of its file.
type mainEdit struct {
	agent string
	hash  string                   // of the part as magpie wrote it
	holds [][2]string              // the texts in the part, by set and sub-rule
	edits map[[2]string][]lineEdit // what it changed in each
	left  error                    // why it is left in the file, nil when it is taken
}

// mainEdits are the agents' changes, and the library's texts they are to.
type mainEdits struct {
	was map[[2]string]string
	all []*mainEdit
}

var (
	errTextCleared  = errors.New("it leaves a text empty")
	errTextManaged  = errors.New("the text is kept in a file of the user's own")
	errEditsClash   = errors.New("another change is to the same lines")
	errHeldElsewise = errors.New("a text it changes is in another agent's file too, whose own change can't be taken")
)

// readMainEdits is what the agents changed in magpie's part of their files
// since it was written, read before a change to the library is made: nil
// with TakeEdits off. An agent whose part isn't the library's texts of now
// is left out: the sync writes it again, its file kept aside, as ever.
func (l *Library) readMainEdits(all []*Target) *mainEdits {
	if !l.Instructions.TakeEdits || l.instructionsLost() {
		return nil
	}
	m := &mainEdits{was: map[[2]string]string{}}
	for _, t := range all {
		id := t.Agent.ID
		have, ok := l.partChanged(t)
		if !ok || !l.instrReader(t, all) {
			continue
		}
		p := l.plan(id, all)
		if p.part == "" || hash(p.part) != l.Applied[id].InstrHash {
			continue
		}
		e := &mainEdit{agent: id, hash: l.Applied[id].InstrHash, edits: map[[2]string][]lineEdit{}}
		m.all = append(m.all, e)
		for _, x := range p.pieces {
			if x.set != "" {
				e.holds = append(e.holds, [2]string{x.set, x.sub})
			}
		}
		if len(have) > maxInstrEdit {
			e.left = errors.New("it is too long")
			continue
		}
		next := map[[2]string]string{}
		if e.left = l.takePart(p, have, next); e.left != nil {
			continue
		}
		for k, text := range next {
			if e.left = l.takesText(k); e.left != nil {
				break
			}
			m.was[k] = l.instrTextOf(k)
			e.edits[k] = lineEdits(strings.Split(m.was[k], "\n"), strings.Split(text, "\n"))
		}
	}
	return m
}

// partChanged is magpie's part in the agent's file, and whether it was
// changed there since magpie wrote it.
func (l *Library) partChanged(t *Target) (string, bool) {
	a := l.Applied[t.Agent.ID]
	if a == nil || !a.Instructions || a.InstrHash == "" || t.Instructions == "" || t.Unreached != nil {
		return "", false
	}
	_, have, _, ok := split(instrText(t))
	return have, ok && hash(have) != a.InstrHash
}

// instrTextOf is a text of the library's: a set's, or its sub-rule's.
func (l *Library) instrTextOf(k [2]string) string {
	if k[1] != "" {
		return l.subText(k[0], k[1])
	}
	return l.mainText(k[0])
}

// takesText is why an agent's change to the text isn't taken by itself: the
// text is gone, in a file of the user's own, or locked against edits.
func (l *Library) takesText(k [2]string) error {
	s := l.instrSet(k[0])
	switch {
	case s == nil || k[1] != "" && !slices.Contains(s.Subs, k[1]):
		return errors.New("the library has no such text now")
	case l.managed(k[0]):
		return errTextManaged
	case k[1] != "" && slices.Contains(s.SubLocked, k[1]):
		return errors.New("the sub-rule is locked")
	}
	return nil
}

// putMainEdits writes the agents' changes into the library's texts, on top
// of what the change being saved did to them. Changes of several agents to
// one text are put together; those to the same lines are left in the files,
// none picked over another. Writing a text writes the file of every agent
// that reads it, so one that a file with such a change left in it holds is
// not written by this either: an agent's change is never lost to another's.
func (l *Library) putMainEdits(m *mainEdits, b *backups, res *Result) {
	if m == nil || len(m.all) == 0 {
		return
	}
	// one written again over the agent's change, or switched off, is settled
	all := slices.DeleteFunc(slices.Clone(m.all), func(e *mainEdit) bool {
		a := l.Applied[e.agent]
		return a == nil || a.InstrHash != e.hash || !slices.Contains(l.Instructions.Agents, e.agent)
	})
	now := map[[2]string]string{}
	for k := range m.was {
		now[k] = l.instrTextOf(k)
	}
	var next map[[2]string]string
	for again := true; again; {
		next, again = l.joinMainEdits(m, all, now)
	}
	for _, k := range sortedTexts(next) {
		if next[k] == now[k] {
			continue // taken already, by the button
		}
		path := l.textPath(k[0])
		if k[1] != "" {
			path = subPath(k[0], k[1])
			if l.subsWere == nil {
				l.rememberSubs() // for the change in another agent's own file of it
			}
		}
		err := b.keep("library", path)
		if err == nil && k[1] != "" {
			err = writeText(path, next[k])
		} else if err == nil {
			err = l.putText(path, next[k])
		}
		if err != nil {
			res.fail("", "instructions", err)
		}
	}
	for _, e := range all {
		if e.left != nil {
			log.Printf("library: what %s changed in magpie's part of its instructions stays there, to be taken in by hand on the Library page: %v", e.agent, e.left)
		} else {
			log.Printf("library: %s changed magpie's part of its instructions; the library takes it, and the other agents get it", e.agent)
		}
	}
}

// joinMainEdits is the texts with the changes that can be taken made to
// them, and whether one more was found that can't (its left is set), for
// the rest to be looked at again without it.
func (l *Library) joinMainEdits(m *mainEdits, all []*mainEdit, now map[[2]string]string) (map[[2]string]string, bool) {
	held := map[[2]string]bool{}
	for _, e := range all {
		if e.left != nil {
			for _, k := range e.holds {
				// one the change being saved is to is written anyway
				held[k] = held[k] || now[k] == m.was[k]
			}
		}
	}
	by := map[[2]string][]*mainEdit{}
	again := false
	for _, e := range all {
		if e.left != nil {
			continue
		}
		for k := range e.edits {
			if err := l.takesText(k); err != nil {
				e.left = err
			} else if held[k] {
				e.left = errHeldElsewise
			}
			by[k] = append(by[k], e)
		}
		again = again || e.left != nil
	}
	if again {
		return nil, true
	}
	next := map[[2]string]string{}
	for k, es := range by {
		was := strings.Split(m.was[k], "\n")
		var edits []lineEdit
		if now[k] != m.was[k] {
			edits = lineEdits(was, strings.Split(now[k], "\n"))
		}
		ok := true
		for _, e := range es {
			if edits, ok = mergeEdits(edits, e.edits[k]); !ok {
				break
			}
		}
		why := errEditsClash
		if ok {
			next[k] = cleanText(strings.Join(withEdits(was, edits), "\n"))
			ok, why = next[k] != "", errTextCleared
		}
		if !ok {
			for _, e := range es {
				e.left = why
			}
			return nil, true
		}
	}
	return next, false
}

func sortedTexts(m map[[2]string]string) []([2]string) {
	var out [][2]string
	for k := range m {
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b [2]string) int { return slices.Compare(a[:], b[:]) })
	return out
}

// TakesInstrEdits is whether the agents' changes to the shared instructions
// in their own files are taken into the library by themselves.
func TakesInstrEdits() (bool, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return false, err
	}
	return l.Instructions.TakeEdits, nil
}

// SetTakeInstrEdits turns that on, taking what waits in the files now, or
// off.
func SetTakeInstrEdits(on bool) (*Result, error) {
	return SaveInstructions(InstructionsChange{TakeEdits: &on})
}

// takeSettle is how long an agent's file has to be left alone before
// keepTaken takes what was changed in it: not one edit of several, nor a
// file half written.
const takeSettle = 20 * time.Second

// takeLook is how long the agents found stand for keepTaken, as finding
// them takes seconds on Windows.
const takeLook = 30 * time.Minute

// takeSeen is, between keepTaken's looks, the agents' files and the change
// last taken, or left, in each: one that can't be taken is tried once, not
// every tick.
var takeSeen struct {
	sync.Mutex
	library string
	agents  []string
	targets []*Target
	at      time.Time
	tried   map[string]string
}

// keepTaken takes what an agent changed in its file while magpie runs,
// with TakeEdits on.
func keepTaken() {
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err != nil || !l.Instructions.TakeEdits {
		return
	}
	takeSeen.Lock()
	defer takeSeen.Unlock()
	if takeSeen.library != path() || !slices.Equal(takeSeen.agents, l.Instructions.Agents) || time.Since(takeSeen.at) > takeLook {
		if takeSeen.library != path() {
			takeSeen.tried = nil
		}
		takeSeen.library, takeSeen.agents = path(), slices.Clone(l.Instructions.Agents)
		takeSeen.targets, takeSeen.at = Targets(), time.Now()
	}
	edited := map[string]string{}
	for _, t := range takeSeen.targets {
		id := t.Agent.ID
		if !slices.Contains(l.Instructions.Agents, id) || AsleepIn(id) != "" {
			continue
		}
		if have, ok := l.partChanged(t); ok && settled(t.Instructions) {
			edited[t.Instructions] = hash(have) + l.Applied[id].InstrHash
		}
		var had []SubagentFile
		if a := l.Applied[id]; a != nil {
			had = a.InstrFiles
		}
		for _, f := range had {
			if changedFile(f) && settled(f.Path) {
				if b, err := os.ReadFile(f.Path); err == nil {
					edited[f.Path] = subagentHash(b) + f.Hash
				}
			}
		}
		if !l.lacksRecord(t, had) {
			continue
		}
		p := l.plan(id, takeSeen.targets)
		for _, w := range p.files {
			if p.subs[w.name] == nil || slices.ContainsFunc(had, func(f SubagentFile) bool { return f.Path == w.path }) || !settled(w.path) {
				continue
			}
			if b, err := os.ReadFile(w.path); err == nil {
				edited[w.path] = subagentHash(b)
			}
		}
	}
	changed := false
	for p, h := range edited {
		changed = changed || takeSeen.tried[p] != h
	}
	takeSeen.tried = edited
	if !changed {
		return
	}
	res, err := changeInstructions(func(*Library) error { return nil })
	if err != nil {
		log.Println("library: instructions changed in an agent's file:", err)
		return
	}
	for _, p := range res.Problems {
		log.Println("library: instructions changed in an agent's file:", p.Agent, p.What, p.Error)
	}
}

// settled is whether nothing has written the file for takeSettle. A time
// to come, as a folder shared from another system can give, says nothing.
func settled(path string) bool {
	fi, err := os.Stat(path)
	if err != nil {
		return false
	}
	d := time.Since(fi.ModTime())
	return d < 0 || d >= takeSettle
}
