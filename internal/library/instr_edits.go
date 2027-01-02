package library

import (
	"errors"
	"fmt"
	"log"
	"os"
	pathpkg "path"
	"slices"
	"strings"
	"time"
)

// An agent writes down what it learned in the file it reads its
// instructions from: a line added to LESSONS.md in ~/.claude. That file is
// one agent's copy of a sub-rule, so the lesson reached no other agent and
// the next change of the library's text left the copy behind (#12087).
//
// A sub-rule's file magpie wrote and an agent changed is taken into the
// library by the next sync (takeInstrEdits), as an edit in a skill's copy
// is, and written into the other agents' files by the same sync. Edits of
// several agents, or one made while the library's text was changed too, are
// joined by lines (mergeEdits). Two that change the same lines are not: the
// newer stays in its file, and the sync says so. It stays on record too
// (syncOwnFiles), for a later sync to take what it has once it can.
//
// A file there with no record of magpie writing it is read by what it says:
// one that has the library's text and lines added to it is taken like the
// others, and one that is only an older copy of it is written again
// (unrecorded). Until then a file left once was never taken again, whatever
// was added to it (AXmake110 on X).
//
// Two are taken only when asked for (InstructionsChange.Take): an edit inside
// magpie's part of an agent's own file, which was always left there for
// that agent alone, and a sub-rule's file with no record that says something
// else than the library's, which may be someone's own.

// Why an agent's change to its file of a sub-rule isn't in the library
// (Library.subClash).
const (
	clashLines  = "has changes in the same lines as the library's text has"
	clashLost   = "was changed, and so was the library's text, and what both were before isn't kept any more"
	clashLinked = "was changed, and the library's text is a file of your own, which magpie never changes from an agent's copy"
	clashLocked = "was changed, and the library's text is locked"
)

// maxInstrEdit is the most of an agent's file read as an edit; a longer
// one isn't a rule somebody wrote.
const maxInstrEdit = 1 << 20

// instrSub is a sub-rule as one agent's file has it.
type instrSub struct {
	set, name string
	// render is a text of the sub-rule with its links as the agent's
	// folder needs them; back is the agent's text with the links as the
	// set has them. Neither adds nor drops a line.
	render, back func(string) string
}

// instrPiece is one text in an agent's part, in order; set is "" for one
// that is no set's: where the links start, the agent's own text, the
// memory.
type instrPiece struct {
	set, sub string // sub "" is the set's main rule
	text     string // as in the part
	back     func(string) string
}

// linksBack is a text of the agent's file from (a path from its folder)
// with the links as the pack's file n has them: base is the pack's folder
// there, entry the agent's own file, subs the pack's files.
func linksBack(text, from, n, base, entry string, subs []string) string {
	text, _ = relinkMD(text, pathpkg.Dir(from), n, func(vp string) (string, bool) {
		if vp == entry {
			return relTo(pathpkg.Dir(n), "AGENTS.md"), true
		}
		if rest, ok := strings.CutPrefix(vp, base+"/"); ok {
			if i := subIndex(subs, rest); i >= 0 {
				return relTo(pathpkg.Dir(n), subs[i]), true
			}
		}
		return "", false
	})
	return text
}

// sameSub is whether an agent's file says what the library's text does,
// for one magpie has no record of: the same but for its line ends, a
// blank line at the end, or links not written for its folder.
func (x *instrSub) sameSub(cur []byte, text string) bool {
	if len(cur) > maxInstrEdit {
		return false
	}
	c := cleanText(string(cur))
	return c != "" && (c == text || c == cleanText(x.render(text)) || x.back(c) == text)
}

// lineEdit puts lines in place of a text's lines at to end.
type lineEdit struct {
	at, end int
	lines   []string
}

func (e lineEdit) same(o lineEdit) bool {
	return e.at == o.at && e.end == o.end && slices.Equal(e.lines, o.lines)
}

// maxLineCells is the largest table lineEdits compares two texts' changed
// middles with; past it the whole middle is one edit.
const maxLineCells = 4_000_000

// lineEdits is what makes now out of was, line by line, in order.
func lineEdits(was, now []string) []lineEdit {
	head := 0
	for head < len(was) && head < len(now) && was[head] == now[head] {
		head++
	}
	tail := 0
	for tail < len(was)-head && tail < len(now)-head && was[len(was)-1-tail] == now[len(now)-1-tail] {
		tail++
	}
	a, b := was[head:len(was)-tail], now[head:len(now)-tail]
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	if len(a) == 0 || len(b) == 0 || len(a)*len(b) > maxLineCells {
		return []lineEdit{{head, head + len(a), slices.Clone(b)}}
	}
	// common[i*w+j] is the most lines a[i:] and b[j:] have in common
	w := len(b) + 1
	common := make([]int32, (len(a)+1)*w)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				common[i*w+j] = common[(i+1)*w+j+1] + 1
			} else {
				common[i*w+j] = max(common[(i+1)*w+j], common[i*w+j+1])
			}
		}
	}
	var out []lineEdit
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		if i < len(a) && j < len(b) && a[i] == b[j] {
			i, j = i+1, j+1
			continue
		}
		si, sj := i, j
		for (i < len(a) || j < len(b)) && !(i < len(a) && j < len(b) && a[i] == b[j]) {
			if j == len(b) || i < len(a) && common[(i+1)*w+j] >= common[i*w+j+1] {
				i++
			} else {
				j++
			}
		}
		out = append(out, lineEdit{head + si, head + i, slices.Clone(b[sj:j])})
	}
	return out
}

// mergeEdits is both edits of one text together, or false when they change
// the same lines, or lines next to each other. Lines both add at one place
// are all kept, a's first; what both did alike is there once.
func mergeEdits(a, b []lineEdit) ([]lineEdit, bool) {
	out := slices.Clone(a)
	for _, e := range b {
		add := true
		for i, o := range out {
			if e.same(o) {
				add = false
				break
			}
			switch eIn, oIn := e.at == e.end, o.at == o.end; {
			case eIn && oIn:
				if e.at != o.at {
					continue
				}
				// one that goes on where the other stopped
				if len(e.lines) >= len(o.lines) && slices.Equal(e.lines[:len(o.lines)], o.lines) {
					out[i] = e
					add = false
				} else if len(o.lines) > len(e.lines) && slices.Equal(o.lines[:len(e.lines)], e.lines) {
					add = false
				}
			case eIn:
				if e.at > o.at && e.at < o.end {
					return nil, false
				}
			case oIn:
				if o.at > e.at && o.at < e.end {
					return nil, false
				}
			default:
				if e.at <= o.end && o.at <= e.end {
					return nil, false
				}
			}
			if !add {
				break
			}
		}
		if add {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(x, y lineEdit) int {
		if x.at != y.at {
			return x.at - y.at
		}
		return x.end - y.end // lines added before a line go before its change
	})
	return out, true
}

// withEdits is the text with the edits made, which are in order.
func withEdits(text []string, edits []lineEdit) []string {
	var out []string
	at := 0
	for _, e := range edits {
		out = append(out, text[at:e.at]...)
		out = append(out, e.lines...)
		at = e.end
	}
	return append(out, text[at:]...)
}

// editsOf is what an agent did to a text of the library's, in the
// library's own lines: was is the text there as magpie wrote it, now as it
// is, back puts its links as the library has them. false when the lines
// can't be told apart.
func editsOf(was, now string, back func(string) string) ([]lineEdit, bool) {
	w, n := strings.Split(was, "\n"), strings.Split(now, "\n")
	own := strings.Split(back(now), "\n")
	if len(own) != len(n) {
		return nil, false
	}
	edits := lineEdits(w, n)
	// the same lines of the text with its links put back
	at, shift := 0, 0
	for i := range edits {
		e := &edits[i]
		at = e.at + shift
		size := len(e.lines)
		e.lines = slices.Clone(own[at : at+size])
		shift += size - (e.end - e.at)
	}
	return edits, true
}

// rememberSubs keeps the sub-rules' texts as they are before a change, for
// an agent's edit of the text of then to be told from the change.
func (l *Library) rememberSubs() {
	l.subsWere = map[string]string{}
	for _, s := range l.sets() {
		for _, n := range s.Subs {
			if t := readText(subPath(s.ID, n)); t != "" {
				l.subsWere[s.ID+"/"+n] = t
			}
		}
	}
}

// instrReader is whether t reads the library's instructions from a file of
// its own, which magpie writes for it and no other agent's sync does.
func (l *Library) instrReader(t *Target, all []*Target) bool {
	return t.Instructions != "" && slices.Contains(l.Instructions.Agents, t.Agent.ID) &&
		!l.isSetFile(t.Instructions) && l.instrOwner(t, all) == t.Agent.ID
}

// takeInstrEdits takes into the library what agents changed in the
// sub-rules' files magpie wrote for them.
func (l *Library) takeInstrEdits(all []*Target, b *backups, res *Result) {
	if l.instructionsLost() {
		return
	}
	l.subClash = map[string]string{}
	type taken struct {
		agent string
		path  string
		hash  string
		at    time.Time
		base  string // the library's text the edits are of
		edits []lineEdit
	}
	texts := map[string][]taken{}
	for _, t := range all {
		if !l.instrReader(t, all) {
			continue
		}
		var had []SubagentFile
		if a := l.Applied[t.Agent.ID]; a != nil {
			had = a.InstrFiles
		}
		if !slices.ContainsFunc(had, changedFile) && !l.lacksRecord(t, had) {
			continue
		}
		p := l.plan(t.Agent.ID, all)
		for _, w := range p.files {
			x := p.subs[w.name]
			i := slices.IndexFunc(had, func(f SubagentFile) bool { return f.Path == w.path })
			if x == nil || i >= 0 && (had[i].Name != w.name || !changedFile(had[i])) {
				continue
			}
			if !l.takesSub(x.set, x.name) {
				if i >= 0 {
					l.subClash[w.path] = clashLocked
					if l.managed(x.set) {
						l.subClash[w.path] = clashLinked
					}
				}
				continue
			}
			lib := l.subText(x.set, x.name)
			// the text of the library's this agent changed: the one of
			// now, or the one before the change being saved
			base := ""
			for _, was := range []string{lib, l.subsWere[w.name]} {
				if was != "" && (i < 0 || subagentHash([]byte(x.render(was)+"\n")) == had[i].Hash) {
					base = was
					break
				}
			}
			as := x.render(base) // as the agent's file had it
			if base == "" && i >= 0 {
				base, as = x.wroteLast(had[i].Hash, lib)
			}
			unsure := i < 0 || base == ""
			if base == "" {
				base, as = lib, x.render(lib) // both changed, and what it was is gone
			}
			if base == "" {
				continue
			}
			fi, err := os.Stat(w.path)
			if err != nil || fi.Size() > maxInstrEdit {
				continue
			}
			cur, err := os.ReadFile(w.path)
			if err != nil || cleanText(string(cur)) == "" {
				continue
			}
			edits, ok := editsOf(as, cleanText(string(cur)), x.back)
			if !ok {
				continue
			}
			if unsure {
				takes, older := unrecorded(edits, fi.ModTime(), subPath(x.set, x.name))
				if older && i < 0 {
					l.ownFiles(t.Agent.ID, p, map[string][]byte{w.path: cur})
					log.Printf("library: %s has an older copy of the sub-rule %s, written again from the library", t.Agent.ID, w.name)
				}
				if !takes {
					if i >= 0 {
						l.subClash[w.path] = clashLost
					}
					continue
				}
			}
			texts[w.name] = append(texts[w.name], taken{t.Agent.ID, w.path, subagentHash(cur), fi.ModTime(), base, edits})
		}
	}
	for _, name := range sortedKeys(texts) {
		id, n, _ := strings.Cut(name, "/")
		all := texts[name]
		slices.SortStableFunc(all, func(x, y taken) int { return x.at.Compare(y.at) })
		// each agent's edits are of the library's text it had, which isn't
		// always the same one: they go onto what the library says by now,
		// those of the agents before them in it
		now, base := l.subText(id, n), ""
		var edits []lineEdit // from base to now
		var took []taken
		for _, e := range all {
			if len(took) == 0 || e.base != base {
				edits, base = nil, e.base
				if base != now {
					edits = lineEdits(strings.Split(base, "\n"), strings.Split(now, "\n"))
				}
			}
			m, ok := mergeEdits(edits, e.edits)
			if !ok {
				if theirs := strings.Join(withEdits(strings.Split(e.base, "\n"), e.edits), "\n"); onlyAdds(e.base, now, theirs) {
					// put right by hand after a clash: an edit of the text of now
					m, ok = lineEdits(strings.Split(now, "\n"), strings.Split(theirs, "\n")), true
					base = now
				}
			}
			if !ok {
				l.subClash[e.path] = clashLines
				log.Printf("library: %s changed the same lines of the sub-rule %s as another change did; its file is left as it is", e.agent, name)
				continue
			}
			edits, took = m, append(took, e)
			now = cleanText(strings.Join(withEdits(strings.Split(base, "\n"), edits), "\n"))
		}
		if len(took) == 0 || now == "" {
			continue
		}
		if now != l.subText(id, n) {
			err := b.keep("library", subPath(id, n))
			if err == nil {
				err = writeText(subPath(id, n), now)
			}
			if err != nil {
				res.fail(took[0].agent, "subrule:"+name, err)
				continue
			}
		}
		for _, e := range took {
			// as magpie's again, to be written with the others' edits
			a := l.applied(e.agent)
			a.InstrFiles = slices.DeleteFunc(slices.Clone(a.InstrFiles), func(f SubagentFile) bool { return f.Path == e.path })
			a.InstrFiles = append(a.InstrFiles, SubagentFile{Name: name, Path: e.path, Hash: e.hash})
			log.Printf("library: %s changed the sub-rule %s in its file; the library takes it, and the other agents get it", e.agent, name)
		}
	}
}

// onlyAdds is whether theirs says all that now does and more, none of it a
// line that was in base and is gone from now: those the library took out.
func onlyAdds(base, now, theirs string) bool {
	had, has := strings.Split(base, "\n"), strings.Split(now, "\n")
	for _, e := range lineEdits(has, strings.Split(theirs, "\n")) {
		if e.end > e.at || slices.ContainsFunc(e.lines, func(s string) bool {
			return strings.TrimSpace(s) != "" && slices.Contains(had, s) && !slices.Contains(has, s)
		}) {
			return false
		}
	}
	return true
}

// lacksRecord is whether magpie has written the agent fewer sub-rules' files
// than it reads, so one may be there with no record of it.
func (l *Library) lacksRecord(t *Target, had []SubagentFile) bool {
	if !filesBeside(t) {
		return false
	}
	n := 0
	for _, s := range l.onSets() {
		if s.gives(t.Agent.ID) {
			n += len(s.Subs)
		}
	}
	return len(had) < n
}

// unrecorded is what to do with a sub-rule's file when what magpie last
// wrote there isn't known, which differs from the library's text, in the
// file lib, by edits: take them, when it is that text with lines added since
// it was last changed, or write the file again, when it is older than the
// text and has no line the text lacks (only with no record at all: with one,
// the lines it lacks may be ones the agent took out). Any other is left:
// which of its lines are older than the library's, and which are an
// agent's, can't be told.
func unrecorded(edits []lineEdit, at time.Time, lib string) (takes, older bool) {
	fi, err := os.Stat(lib)
	if err != nil || len(edits) == 0 {
		return false, false
	}
	if at.Before(fi.ModTime()) {
		return false, !slices.ContainsFunc(edits, func(e lineEdit) bool { return len(e.lines) > 0 })
	}
	return !slices.ContainsFunc(edits, func(e lineEdit) bool { return e.end > e.at }), false
}

// changedFile is whether a file magpie wrote is there and says something
// else now.
func changedFile(f SubagentFile) bool {
	cur, err := os.ReadFile(f.Path)
	return err == nil && subagentHash(cur) != f.Hash
}

// takesSub is whether an agent's edit of the sub-rule may go into the
// library: not one locked against edits, nor in a set that is managed.
func (l *Library) takesSub(id, name string) bool {
	s := l.instrSet(id)
	return s != nil && !l.managed(id) && !slices.Contains(s.SubLocked, name)
}

// instrEdited are the sub-rules' files an agent reads that say something
// else than the library's, which a sync leaves as they are.
func (l *Library) instrEdited(t *Target, all []*Target) []string {
	if !l.instrReader(t, all) {
		return nil
	}
	var out []string
	p := l.plan(t.Agent.ID, all)
	for _, w := range p.files {
		cur, err := os.ReadFile(w.path)
		if err != nil || string(cur) == string(w.body()) || w.same != nil && w.same(cur) {
			continue
		}
		if a := l.Applied[t.Agent.ID]; a != nil && slices.ContainsFunc(a.InstrFiles, func(f SubagentFile) bool { return f.Path == w.path && subagentHash(cur) == f.Hash }) {
			continue // magpie's own, to be written by the next sync
		}
		out = append(out, w.path)
	}
	return out
}

var errNotShared = errors.New("the change is in lines that are no shared text (its own text after it, the memory, or where the links start): copy it by hand")

// takeFile takes what is changed in one agent's files into the library:
// magpie's part of its own file, and the sub-rules' files beside it. Nothing
// is written when a part of it can't be taken.
func (l *Library) takeFile(agent string, all []*Target) error {
	i := slices.IndexFunc(all, func(t *Target) bool { return t.Agent.ID == agent })
	if i < 0 || !l.instrReader(all[i], all) {
		return fmt.Errorf("%s has no instructions of the library's in a file of its own", agent)
	}
	t := all[i]
	if l.instructionsLost() {
		return errors.New("the library's own texts can't be read, so nothing is taken into it")
	}
	if l.kept == nil {
		l.kept = newBackups()
	}
	p := l.plan(agent, all)
	next := map[[2]string]string{} // set and sub-rule → its new text
	if _, have, _, ok := split(instrText(t)); ok && p.part != "" && have != p.part {
		if len(have) > maxInstrEdit {
			return fmt.Errorf("%s is too long to be taken", t.Instructions)
		}
		if a := l.Applied[agent]; a == nil || a.InstrHash != hash(p.part) {
			return fmt.Errorf("the library's text has changed since it was written to %s: copy the edit by hand", t.Instructions)
		}
		if err := l.takePart(p, have, next); err != nil {
			return err
		}
	}
	files := map[string][]byte{}
	for _, w := range p.files {
		x := p.subs[w.name]
		cur, err := os.ReadFile(w.path)
		if os.IsNotExist(err) || x == nil || err == nil && string(cur) == string(w.body()) {
			continue
		}
		if err != nil {
			return err
		}
		if a := l.Applied[agent]; a != nil && slices.ContainsFunc(a.InstrFiles, func(f SubagentFile) bool { return f.Path == w.path && subagentHash(cur) == f.Hash }) {
			continue // as magpie wrote it: older than the library's text
		}
		c := cleanText(string(cur))
		if c == "" || len(cur) > maxInstrEdit {
			return fmt.Errorf("%s is empty or too long to be taken", w.path)
		}
		files[w.path] = cur
		if !x.sameSub(cur, l.subText(x.set, x.name)) {
			next[[2]string{x.set, x.name}] = x.back(c)
		}
	}
	if len(next) == 0 && len(files) == 0 {
		return fmt.Errorf("nothing is changed in %s's files", agent)
	}
	for k := range next {
		s := l.instrSet(k[0])
		switch {
		case s == nil:
			return fmt.Errorf("there is no set %q", k[0])
		case l.api && l.managed(k[0]):
			return fmt.Errorf("the set %q: %w", s.Name, errManaged)
		case k[1] != "" && slices.Contains(s.SubLocked, k[1]):
			return fmt.Errorf("sub-rule %q is locked", k[1])
		}
	}
	for k, text := range next {
		path := l.textPath(k[0])
		if k[1] != "" {
			path = subPath(k[0], k[1])
		}
		if err := l.kept.keep("library", path); err != nil {
			return err
		}
		if k[1] != "" {
			if err := writeText(path, text); err != nil {
				return err
			}
		} else if err := l.putText(path, text); err != nil {
			return err
		}
	}
	l.ownFiles(agent, p, files)
	return nil
}

// ownFiles records files in the agent's folder as magpie's to write again.
func (l *Library) ownFiles(agent string, p instrPlan, files map[string][]byte) {
	a := l.applied(agent)
	for _, w := range p.files {
		cur, ok := files[w.path]
		if !ok {
			continue
		}
		a.InstrFiles = slices.DeleteFunc(a.InstrFiles, func(f SubagentFile) bool { return f.Path == w.path })
		a.InstrFiles = append(a.InstrFiles, SubagentFile{Name: w.name, Path: w.path, Hash: subagentHash(cur)})
	}
}

// rewriteSubs lets the next sync write the library's sub-rules over the
// agent's changed files, each kept aside first.
func (l *Library) rewriteSubs(agent string, all []*Target) {
	i := slices.IndexFunc(all, func(t *Target) bool { return t.Agent.ID == agent })
	if i < 0 {
		return
	}
	files := map[string][]byte{}
	for _, path := range l.instrEdited(all[i], all) {
		if cur, err := os.ReadFile(path); err == nil {
			files[path] = cur
		}
	}
	l.ownFiles(agent, l.plan(agent, all), files)
}

// takePart adds to next the sets' texts as magpie's part of an agent's file
// has them now.
func (l *Library) takePart(p instrPlan, have string, next map[[2]string]string) error {
	var was []string
	type span struct{ at, end int }
	spans := make([]span, len(p.pieces))
	for i, x := range p.pieces {
		if i > 0 {
			was = append(was, "")
		}
		lines := strings.Split(x.text, "\n")
		spans[i] = span{len(was), len(was) + len(lines)}
		was = append(was, lines...)
	}
	if strings.Join(was, "\n") != p.part {
		return errNotShared // a marker of magpie's own in a text
	}
	now := strings.Split(have, "\n")
	edits := lineEdits(was, now)
	by := map[int][]lineEdit{}
	for _, e := range edits {
		// the blank line after a text goes with that text
		i := slices.IndexFunc(spans, func(s span) bool { return e.at >= s.at && e.end <= s.end })
		if i < 0 || p.pieces[i].set == "" {
			return errNotShared
		}
		by[i] = append(by[i], e)
	}
	for i, es := range by {
		x := p.pieces[i]
		for k := range es {
			es[k].at -= spans[i].at
			es[k].end -= spans[i].at
		}
		text := cleanText(strings.Join(withEdits(strings.Split(x.text, "\n"), es), "\n"))
		own := l.mainText(x.set)
		if x.sub != "" {
			own = l.subText(x.set, x.sub)
		}
		edits, ok := editsOf(x.text, text, x.back)
		if !ok || strings.Count(own, "\n") != strings.Count(x.text, "\n") {
			return errNotShared
		}
		next[[2]string{x.set, x.sub}] = cleanText(strings.Join(withEdits(strings.Split(own, "\n"), edits), "\n"))
	}
	return nil
}
