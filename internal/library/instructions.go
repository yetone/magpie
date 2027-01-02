package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/memory"
)

// The part of an agent's instructions file magpie writes sits between
// these two lines; the rest of the file is the user's.
const (
	blockBegin = "<!-- magpie:begin · written by magpie from its Library -->"
	blockEnd   = "<!-- magpie:end -->"
)

// defaultSet is the set magpie had before there were more: its text is
// where the one shared text always was.
const defaultSet = "default"

// setPath is where a set's text is kept.
func setPath(id string) string {
	if id == "" || id == defaultSet {
		return filepath.Join(Dir(), "instructions.md")
	}
	return filepath.Join(Dir(), "instruction-sets", id+".md")
}

// sets are the sets there are, the default first.
func (l *Library) sets() []InstrSet {
	out := []InstrSet{{ID: defaultSet}}
	for _, s := range l.Instructions.Sets {
		if s.ID == defaultSet {
			out[0] = s
		} else {
			out = append(out, s)
		}
	}
	return out
}

func (l *Library) instrSet(id string) *InstrSet {
	for i := range l.Instructions.Sets {
		if l.Instructions.Sets[i].ID == id {
			return &l.Instructions.Sets[i]
		}
	}
	return nil
}

func (l *Library) hasSet(id string) bool { return id == defaultSet || l.instrSet(id) != nil }

// each switches on, in a library or bundle from before each set had a
// switch of its own, the one set its agents got (Active) and no other,
// for every agent switched on: what each agent reads stays what it read,
// byte for byte.
func (in *Instructions) each() {
	if in.Each {
		return
	}
	in.Each = true
	act := in.Active
	if !slices.ContainsFunc(in.Sets, func(s InstrSet) bool { return s.ID == act }) {
		act = defaultSet
	}
	for i := range in.Sets {
		in.Sets[i].On, in.Sets[i].Agents, in.Sets[i].Picked = in.Sets[i].ID == act, nil, false
	}
	if act == defaultSet && !slices.ContainsFunc(in.Sets, func(s InstrSet) bool { return s.ID == defaultSet }) {
		in.Sets = append([]InstrSet{{ID: defaultSet, On: true}}, in.Sets...)
	}
}

// gives reports whether the set is on for the agent: switched on, for
// every agent or for this one among them. A set Picked with no agents is
// for none.
func (s InstrSet) gives(agent string) bool {
	return s.On && (slices.Contains(s.Agents, agent) || !s.Picked && len(s.Agents) == 0)
}

// forEvery reports whether the set is for every agent switched on, those
// switched on later too.
func (s InstrSet) forEvery() bool { return !s.Picked && len(s.Agents) == 0 }

// readBeside reports whether a set of on, other than id, gives text to an
// agent switched on: the agents read a set already.
func (l *Library) readBeside(id string, on []InstrSet) bool {
	return slices.ContainsFunc(on, func(s InstrSet) bool {
		return s.ID != id && slices.ContainsFunc(l.Instructions.Agents, s.gives) && setText(l.textPath(s.ID)) != ""
	})
}

// join gives the set to to the agent, and takes it out of every other set
// on that gives it: of the sets on, it reads that one alone. A set that
// was for every agent is kept for those that read it (was, the agents
// switched on before), so what they read stays the same.
func (l *Library) join(agent, to string, was []string) error {
	if !l.hasSet(to) {
		return fmt.Errorf("there is no set %q", to)
	}
	if err := checkAgent(agent); err != nil {
		return err
	}
	for i := range l.Instructions.Sets {
		o := &l.Instructions.Sets[i]
		if o.ID == to || !o.gives(agent) {
			continue
		}
		from := o.Agents
		if o.forEvery() {
			from = was
		}
		o.Agents = slices.DeleteFunc(slices.Clone(from), func(a string) bool { return a == agent })
		o.Picked = true
	}
	s := l.setFor(to)
	if !s.On {
		s.On, s.Agents, s.Picked = true, []string{agent}, true
	} else if !s.gives(agent) {
		s.Agents, s.Picked = set(slices.Clone(s.Agents), agent, true), true
	}
	return nil
}

// onSets are the sets switched on, in the list's order.
func (l *Library) onSets() []InstrSet {
	return slices.DeleteFunc(l.sets(), func(s InstrSet) bool { return !s.On })
}

// onText reports whether a set on has any text to give.
func (l *Library) onText() bool {
	return slices.ContainsFunc(l.onSets(), func(s InstrSet) bool { return setText(l.textPath(s.ID)) != "" })
}

// sharedSet is the set a single text is read from and written to (the
// TUI's and the CLI's Instructions, a profile, an import): the first set
// on, or the default one with none on.
func (l *Library) sharedSet() string {
	if on := l.onSets(); len(on) > 0 {
		return on[0].ID
	}
	return defaultSet
}

// firstOn is Active as a magpie from before Each reads it.
func (l *Library) firstOn() string {
	if id := l.sharedSet(); id != defaultSet {
		return id
	}
	return ""
}

// sharedPath is where sharedSet's text is kept.
func (l *Library) sharedPath() string { return l.textPath(l.sharedSet()) }

// setFor is the set id to change, the default one's entry added to the
// list first when it has none (it is there all the same, off).
func (l *Library) setFor(id string) *InstrSet {
	if s := l.instrSet(id); s != nil || id != defaultSet {
		return s
	}
	l.Instructions.Sets = append([]InstrSet{{ID: defaultSet}}, l.Instructions.Sets...)
	return &l.Instructions.Sets[0]
}

// onAlone switches set id on for every agent and the others off: the one
// set the agents read, as before each had a switch.
//
// Through the management API a set managed in magpie stays as it is
// (apiTakes refuses an Activate that would switch one off).
func (l *Library) onAlone(id string) {
	for i := range l.Instructions.Sets {
		if s := &l.Instructions.Sets[i]; !l.api || !l.managed(s.ID) {
			s.On = false
		}
	}
	s := l.setFor(id)
	s.On, s.Agents, s.Picked = true, nil, false
}

// textPath is where a set's text is kept: the user's own file, for a set
// linked to one, or setPath.
func (l *Library) textPath(id string) string {
	if s := l.instrSet(id); s != nil && s.File != "" {
		return s.File
	}
	return setPath(id)
}

// linked reports whether p is a file of the user's a set is linked to.
func (l *Library) linked(p string) bool {
	return slices.ContainsFunc(l.Instructions.Sets, func(s InstrSet) bool { return s.File != "" && s.File == p })
}

// putText writes a set's or an agent's text to p. A file of the user's a
// set is linked to is kept aside first and written, never removed: an
// emptied set leaves it empty, and a text it has already is no write.
func (l *Library) putText(p, text string) error {
	if l.api && (l.linked(p) || usersFile(p)) {
		return errManaged
	}
	if !l.linked(p) {
		return writeText(p, text)
	}
	text = strings.TrimSpace(text)
	if readText(p) == text {
		return nil
	}
	if l.kept == nil {
		l.kept = newBackups()
	}
	if err := l.kept.keep("library", p); err != nil {
		return err
	}
	if text != "" {
		text += "\n"
	}
	return edit.WriteAtomic(p, []byte(text))
}

// ExtraText is what the agent's own additions hold in the library, its
// twins' left out; "" for an agent magpie writes nothing for.
func ExtraText(agent string) string {
	if checkAgent(agent) != nil {
		return ""
	}
	return readText(extraPath(agent))
}

func extraPath(agent string) string {
	return filepath.Join(Dir(), "instructions", fileName(agent)+".md")
}

// setText is a set's text as kept at p. Magpie's part is left out of it:
// that part is what magpie wrote from the set, never the set. A set kept in
// the file an agent reads (instructions.md linked to ~/.claude/CLAUDE.md, or
// both linked to one file of the user's, #2349) has one, and read with it
// every write put the whole file into its own part again, so the file
// doubled at each one, to gigabytes.
func setText(p string) string { return own(readText(p)) }

// isSetFile reports whether p, links followed, is the file a set on is
// kept in.
func (l *Library) isSetFile(p string) bool {
	if p == "" {
		return false
	}
	r := realBelow(p)
	return slices.ContainsFunc(l.onSets(), func(s InstrSet) bool { return realBelow(l.textPath(s.ID)) == r })
}

func readText(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n"))
}

func writeText(path, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		if err := edit.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return edit.WriteAtomic(path, []byte(text+"\n"))
}

// wanted is what magpie writes into the agent's file: the main rule of
// each set on for it, in the list's order, the agent's own additions
// after them (extraFor: a twin's, when it has none), and memory's
// published digest for it last; "" for nothing. A set's sub-rules are
// files beside it (plan).
func (l *Library) wanted(agent string, all []*Target) string {
	return l.plan(agent, all).part
}

// extraFor is what the agent gets besides the shared text: its own
// additions, else those of an agent reading the very same file (a twin,
// oneRowAFile's Same). Antigravity's app, agy and Gemini CLI read one
// GEMINI.md, and
// the file holds the part of whichever is switched on: text kept for the
// one switched on before was lost when the other took the file over.
func (l *Library) extraFor(agent string, all []*Target) string {
	if x := readText(extraPath(agent)); x != "" {
		return x
	}
	for _, t := range l.twinsOf(agent, all) {
		if x := readText(extraPath(t)); x != "" {
			return x
		}
	}
	return ""
}

// twinsOf are the other agents in all whose instructions are the agent's
// very file (instrFile), in all's order.
func (l *Library) twinsOf(agent string, all []*Target) []string {
	i := slices.IndexFunc(all, func(t *Target) bool { return t.Agent.ID == agent && t.Instructions != "" })
	if i < 0 {
		return nil
	}
	me := all[i]
	k := l.instrFile(me.Instructions)
	var out []string
	for _, o := range all {
		if o.Agent.ID != agent && o.Instructions != "" && o.Field == me.Field && l.instrFile(o.Instructions) == k {
			out = append(out, o.Agent.ID)
		}
	}
	return out
}

// setPaths are where the texts of the sets on for the agent are kept.
func (l *Library) setPaths(agent string) []string {
	var out []string
	for _, s := range l.onSets() {
		if s.gives(agent) {
			out = append(out, l.textPath(s.ID))
		}
	}
	return out
}

// memoryDigest is memory's published digest for the agent, "" when
// NoMemory, or memory can't be read (syncInstructions writes nothing
// then: unknown, not empty).
func (l *Library) memoryDigest(id string) string {
	if l.Instructions.NoMemory {
		return ""
	}
	d, _ := memory.Digest(memoryAgent(id))
	return d
}

// memoryAgent is the agent an agent's memories are kept under: its id
// without where it runs (claude@wsl:Ubuntu is claude), as the gateway
// names the agents that save them.
func memoryAgent(id string) string {
	a, _, _ := strings.Cut(id, "@")
	return a
}

// PublishMemory makes what memory holds now the digest the agents are
// given (memory.Publish) and, when it changed, writes the instructions
// into them again: a change the user made to memory. due publishes only
// when the last was a day ago (memory.PublishDue), for what agents saved
// meanwhile. nil, nil when nothing changed.
func PublishMemory(due bool) (*Result, error) {
	publish := memory.Publish
	if due {
		publish = memory.PublishDue
	}
	changed, err := publish()
	if err != nil || !changed {
		return nil, err
	}
	return syncPublishedMemory()
}

// SetMemoryDigestOmitWhy sets whether published memory digests omit
// "(why: ...)" rationale suffixes (keeping each memory's Why stored) and
// rewrites ticked agents' instructions when the digest changes (#7780).
func SetMemoryDigestOmitWhy(omit bool) (*Result, error) {
	changed, err := memory.SetDigestOmitWhy(omit)
	if err != nil || !changed {
		return nil, err
	}
	return syncPublishedMemory()
}

func syncPublishedMemory() (*Result, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return nil, err
	}
	res := &Result{Changed: []string{}, Problems: []Problem{}}
	if len(l.Instructions.Agents) == 0 || l.Instructions.NoMemory {
		return res, nil
	}
	b := l.kept
	if b == nil {
		b = newBackups()
	}
	all := Targets()
	for _, t := range all {
		l.syncInstructions(t, all, b, res, true)
	}
	res.Backup = b.dir
	if b.dir != "" {
		pruneBackups()
	}
	return res, l.save()
}

// MemoryInInstructions is whether the agents ticked for instructions are
// given memory's digest, and those agents.
func MemoryInInstructions() (bool, []string, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return false, nil, err
	}
	return !l.Instructions.NoMemory, append([]string{}, l.Instructions.Agents...), nil
}

// SetMemoryInInstructions gives the agents ticked for instructions
// memory's digest, or takes it out of them, at once.
func SetMemoryInInstructions(on bool) (*Result, error) {
	return changeInstructions(func(l *Library) error {
		l.Instructions.NoMemory = !on
		return nil
	})
}

// split takes a file apart: what is before magpie's part, magpie's part,
// and what is after it. ok is false when magpie has no part in it.
func split(file string) (before, block, after string, ok bool) {
	i := strings.Index(file, blockBegin)
	if i < 0 {
		return file, "", "", false
	}
	rest := file[i+len(blockBegin):]
	j := strings.Index(rest, blockEnd)
	if j < 0 {
		return file, "", "", false
	}
	return file[:i], strings.TrimSpace(rest[:j]), rest[j+len(blockEnd):], true
}

// own is the file without magpie's part: the user's own instructions.
// Every part goes, and an end line left over: a part written into itself
// (#2349) holds others, each ended after the first end.
func own(file string) string {
	for {
		before, _, after, ok := split(file)
		if !ok {
			break
		}
		file = strings.TrimSpace(before) + "\n\n" + strings.TrimSpace(after)
	}
	if strings.Contains(file, blockEnd) {
		lines := strings.Split(file, "\n")
		lines = slices.DeleteFunc(lines, func(s string) bool { return strings.TrimSpace(s) == blockEnd })
		file = strings.Join(lines, "\n")
		if strings.Contains(file, "\n\n\n") {
			var b strings.Builder
			b.Grow(len(file))
			run := 0
			for i := range len(file) {
				if file[i] == '\n' {
					run++
					if run <= 2 {
						b.WriteByte('\n')
					}
				} else {
					run = 0
					b.WriteByte(file[i])
				}
			}
			file = b.String()
		}
	}
	return strings.TrimSpace(file)
}

// markersOut is text with magpie's own begin and end lines made inert, so
// they can't end its part early. The part holds memory's digest, which an
// agent, a remote Memory key or a distilled conversation writes: an end
// line in a memory left the text after it outside magpie's part, read as
// the user's own instructions, kept after the memory was forgotten, and
// written again after it on every sync. wanted applies it too, so the
// part in the file is the text magpie compares it with, not an edit.
func markersOut(text string) string {
	return strings.ReplaceAll(text, "<!-- magpie:", "<!-- magpie :")
}

// withBlock is the file with magpie's part set to text, or taken out for "".
// A new part goes after what the user has written.
func withBlock(file, text string) string {
	file = strings.ReplaceAll(file, "\r\n", "\n")
	before, _, after, ok := split(file)
	before, after = strings.TrimRight(before, "\n"), strings.TrimLeft(after, "\n")
	block := ""
	if text != "" {
		block = blockBegin + "\n" + markersOut(text) + "\n" + blockEnd
	}
	if !ok {
		before, after = strings.TrimRight(file, "\n"), ""
	}
	var parts []string
	for _, p := range []string{before, block, strings.TrimRight(after, "\n")} {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n\n") + "\n"
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}

// unreadable is the error reading a text of the library's gives, nil
// when it reads or isn't there at all.
func unreadable(p string) error {
	if _, err := os.ReadFile(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// instructionsLost says whether the library has no instructions to give
// anyone: no agent ticked, or no text in any set on. To an automatic write that
// is a library that lost them, as an upgrade's reset leaves one, not a
// take-back the user asked for, which the page writes itself (#5709).
func (l *Library) instructionsLost() bool {
	return len(l.Instructions.Agents) == 0 || !l.onText()
}

// syncInstructions writes the agent's part as the library has it. A part
// the user edited in the file is left alone until the library's text for
// that agent changes; then it is replaced, the file kept aside first. An
// automatic write (auto: a sync, at a start or beside a change) that
// finds the library with nothing to give leaves a part where it is, and
// says so: a library reading empty has lost its instructions, not revoked
// them, and the parts out there are then the only copy left (#5709, where
// a start-up apply with an empty Library wiped nine agents' files). It is
// a write of the page — a take-back, made with the library as the user
// left it — that takes a part out. A file other agents in all read too is
// written for the one of them switched on (instrOwner), never emptied by
// another switched off.
func (l *Library) syncInstructions(t *Target, all []*Target, b *backups, res *Result, auto bool) {
	if res.unreached(t) {
		return
	}
	if t.Instructions == "" {
		return
	}
	id := t.Agent.ID
	former := l.formerOurs(t, all)
	if len(former) > 0 && !(auto && l.instructionsLost()) {
		// magpie's part in a file an older magpie wrote it into goes once
		// this one is written (instr_former.go); not while the library
		// reads empty, when that part may be the only copy left (#5709)
		before := len(res.Problems)
		defer func() {
			if !slices.ContainsFunc(res.Problems[before:], func(p Problem) bool { return p.Agent == id }) && l.formerDone(t, all) {
				leaveFormer(id, former, b, res)
			}
		}()
	} else {
		former = nil
	}
	a := l.applied(id)
	if o := l.instrOwner(t, all); o != "" && o != id {
		// the file is the part of another agent that reads it, switched
		// on: Antigravity's app, switched off, took agy's part out of
		// the file they both read, as soon as agy's was written
		// (vizmoe42 on X). Its sub-rules' files are the other's to write
		// now, at the same places: left as they are, but for those
		// beside a former file, whose part goes (instr_former.go)
		if len(former) > 0 {
			syncSubFiles(t, besideFormer(a.InstrFiles, former), nil, b, res)
		}
		a.Instructions, a.InstrHash, a.InstrFiles = false, "", nil
		return
	}
	if slices.Contains(l.Instructions.Agents, id) {
		// a text that can't be read is unknown, not empty: writing what
		// is left would take the agent's part out or cut it down (#5709)
		paths := append(l.setPaths(id), extraPath(id))
		for _, tw := range l.twinsOf(id, all) {
			paths = append(paths, extraPath(tw))
		}
		for _, p := range paths {
			if err := unreadable(p); err != nil {
				res.fail(id, "instructions", err)
				return
			}
		}
		if !l.Instructions.NoMemory {
			if _, err := memory.Digest(memoryAgent(id)); err != nil {
				res.fail(id, "instructions", fmt.Errorf("memory: %w", err))
				return
			}
		}
	}
	plan := l.plan(id, all)
	want := plan.part
	raw, err := instrRead(t)
	if err != nil {
		res.fail(id, "instructions", err)
		return
	}
	// the sub-rules' files beside the file go as the part does, written
	// or taken out, whatever of the part is written below; not when the
	// library reads empty (instructionsLost), as the part isn't
	files := plan.files
	subs := true
	defer func() {
		if subs {
			a.InstrFiles = syncSubFiles(t, a.InstrFiles, files, b, res)
			keepWritten(a.InstrFiles, files)
		}
	}()
	file := string(raw)
	if t.Identity && want != "" && own(strings.ReplaceAll(file, "\r\n", "\n")) == "" {
		// the agent reads a file with any text in it instead of its own
		// identity, and seeds that identity only into a missing one: magpie's
		// part alone would take it away for good (Hermes's SOUL.md, #7551),
		// so it waits for the agent's file, and a part there goes out
		want, files = "", nil
	}
	if l.isSetFile(t.Instructions) {
		// the agent reads the set's own file, so it has the text already:
		// magpie writes no part into it, and takes out one written before
		a.Instructions, a.InstrHash = false, ""
		files = nil
		file = strings.ReplaceAll(file, "\r\n", "\n")
		if !strings.Contains(file, blockBegin) && !strings.Contains(file, blockEnd) {
			return
		}
		if err := b.keep(id, t.Instructions); err != nil {
			res.fail(id, "instructions", err)
			return
		}
		next := own(file)
		if next != "" {
			next += "\n"
		}
		if err := edit.WriteAtomic(t.Instructions, []byte(next)); err != nil {
			res.fail(id, "instructions", err)
			return
		}
		res.changed(id)
		return
	}
	_, have, _, ok := split(file)
	if want == "" && !ok {
		a.Instructions, a.InstrHash = false, ""
		return
	}
	if ok && have == want {
		a.Instructions, a.InstrHash = want != "", hash(want)
		return
	}
	if auto && want == "" && ok && l.instructionsLost() {
		// An apply with nothing to give takes no part out (#5709): the
		// library's text itself gone, or no agent ticked, reads empty to
		// every agent at once, as an upgrade that lost them does (the
		// reporter's library.json had both), and the parts out there are
		// then the only copy of the instructions there is. A text the
		// library still holds with one agent unticked is another thing:
		// that take-back goes out as usual, and a write of the page — a
		// take-back, made with the library as the user left it — empties
		// a part as it goes. Left alone, and said so; the part comes back
		// with the library's next text.
		red := ""
		if a.InstrHash == hash("") {
			red = "; the last write on record hashes empty, a library reset under the agents"
		}
		log.Printf("library: %s: nothing to write, %s still holds magpie's part%s: left alone", id, t.Instructions, red)
		subs = false
		return
	}
	if ok && want != "" && a.InstrHash != "" && hash(have) != a.InstrHash && hash(want) == a.InstrHash {
		return // edited in the file since, and the library hasn't changed for it
	}
	next := withBlock(file, want)
	if err := b.keep(id, t.Instructions); err != nil {
		res.fail(id, "instructions", err)
		return
	}
	if strings.TrimSpace(next) == "" && len(raw) > 0 && own(file) == "" {
		// an identity file of magpie's part alone goes whole, so the
		// agent seeds its own identity into it again (#7551)
		if auto && !t.Identity {
			// an apply never takes a whole file away (#5709): what it
			// empties it empties in place, the file staying for the
			// agent that reads it
			err = instrEmpty(t)
		} else {
			err = instrSave(t, "")
		}
	} else if next != "" {
		err = instrSave(t, next)
	}
	if err != nil {
		res.fail(id, "instructions", err)
		return
	}
	a.Instructions, a.InstrHash = want != "", hash(want)
	res.changed(id)
}

// instrOwner is the agent whose part the file t's instructions are in
// holds when it is also the file of other agents in all: the first of
// them switched on, "" when none is. Antigravity's app, agy and Gemini
// CLI all read ~/.gemini/GEMINI.md; one switched off takes nothing out of the
// file the other is switched on for. A file is the same one through a
// link too (instrFile): ~/.claude/CLAUDE.md and ~/.codex/AGENTS.md linked
// to one ~/.agents/AGENTS.md had Codex, switched on, write its part and
// Claude Code, switched off, take it out in the same sync, so the file
// Codex reads was empty (孙笑川 on Discord).
func (l *Library) instrOwner(t *Target, all []*Target) string {
	p := l.instrFile(t.Instructions)
	for _, o := range all {
		if o.Instructions != "" && o.Field == t.Field && slices.Contains(l.Instructions.Agents, o.Agent.ID) && l.instrFile(o.Instructions) == p {
			return o.Agent.ID
		}
	}
	return ""
}

// instrFile is a key of the file an instructions path is, the same for
// every path that reaches it: a link to it, a hard link, or a link to a
// file not made yet. Looked up once a change, as every
// agent's owner is asked for in each sync; an agent's file in WSL is a
// round trip to the distro.
func (l *Library) instrFile(p string) string {
	p = filepath.Clean(p)
	if k, ok := l.instrFiles[p]; ok {
		return k
	}
	if l.instrFiles == nil {
		l.instrFiles = map[string]string{}
	}
	// links followed, a link to a file not there yet too, so a key found
	// before a write made the file is the one found after it
	r, err := edit.Target(p)
	if err != nil {
		r = p
	}
	k := realBelow(r)
	if st, err := os.Stat(p); err == nil {
		i := slices.IndexFunc(l.instrStats, func(s instrStat) bool { return os.SameFile(s.info, st) })
		if i >= 0 {
			k = l.instrStats[i].key // a hard link
		} else {
			l.instrStats = append(l.instrStats, instrStat{st, k})
		}
	}
	l.instrFiles[p] = k
	return k
}

// instrStat is a file instrFile found there, and its key.
type instrStat struct {
	info os.FileInfo
	key  string
}

// wantedIn is what the file t's instructions are in is to hold: the part
// of the agent switched on for it (instrOwner), else t's agent's own.
func (l *Library) wantedIn(t *Target, all []*Target) string {
	if o := l.instrOwner(t, all); o != "" {
		return l.wanted(o, all)
	}
	return l.wanted(t.Agent.ID, all)
}

// AgentInstructions is one agent's instructions file as the page shows it.
type AgentInstructions struct {
	Agent    string `json:"agent"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	Path     string `json:"path"`
	On       bool   `json:"on"`
	Extra    string `json:"extra"`              // what this agent gets besides
	Own      int    `json:"own"`                // lines of the user's own in the file
	Edited   bool   `json:"edited,omitempty"`   // magpie's part was changed in the file
	Override string `json:"override,omitempty"` // a file the agent reads instead
	Profile  bool   `json:"profile,omitempty"`  // the file is the user's profile to the agent (Target.Profile)
	// Asleep is the WSL distro, not running now, the agent is in: its row
	// is what magpie last knew of it (asleepInstructions), its file isn't
	// read, and a change is written there when the distro next runs.
	// Unseen: magpie never saw where it keeps its instructions
	Asleep string `json:"asleep,omitempty"`
	Unseen bool   `json:"unseen,omitempty"`
	// Elsewhere are the other computers it is on, not being on this one
	// (elsewhere.go): its row is what they told of it
	Elsewhere []string `json:"elsewhere,omitempty"`
	// Same are the other agents reading this very file (oneRowAFile):
	// Antigravity's app and agy, Claude Code and cc-haha. The row is
	// theirs too, named for all of them; Agent is the one whose part the
	// file holds (instrOwner), else the first.
	Same []string `json:"same,omitempty"`
	// SharedBy are the detected host agents that read this agent's shared
	// folder when the agent itself isn't installed (#10798).
	SharedBy []string `json:"sharedBy,omitempty"`
}

// InstructionsView is the Instructions page.
type InstructionsView struct {
	Shared string              `json:"shared"` // the first set on's text (sharedSet)
	Sets   []SetView           `json:"sets"`
	Agents []AgentInstructions `json:"agents"`
	// TakeEdits is Instructions.TakeEdits
	TakeEdits bool `json:"takeEdits"`
}

// SetView is one set of shared instructions as the page shows it.
type SetView struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Text   string   `json:"text"`
	On     bool     `json:"on,omitempty"`
	Agents []string `json:"agents,omitempty"` // the agents it is for; none is every one
	Picked bool     `json:"picked,omitempty"` // Agents alone, none being none (InstrSet.Picked)
	File   string   `json:"file,omitempty"`   // the user's own file it is kept in
	// Managed is a set kept in a file of the user's, as the management API
	// lists it (instr_api.go): by name, without its text, file or
	// sub-rules. The page's own view never has it.
	Managed bool `json:"managed,omitempty"`
	// Subs are its sub-rules (InstrSet.Subs), and Issues the links in its
	// files that lead nowhere
	Subs   []SubView   `json:"subs,omitempty"`
	Issues []LinkIssue `json:"issues,omitempty"`
}

// SubView is a sub-rule of a set: its path in the set, its text, and whether
// it is locked against accidental edits, moves or removal.
type SubView struct {
	Name   string `json:"name"`
	Text   string `json:"text"`
	Locked bool   `json:"locked,omitempty"`
}

// ReadInstructions is the shared text and each agent's file.
func ReadInstructions() (*InstructionsView, error) { return readInstructions(false) }

func readInstructions(api bool) (*InstructionsView, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return nil, err
	}
	l.api = api
	return l.instructionsView(targetsAsleep(false)), nil
}

// instructionsView is the Instructions page for these agents, and those in
// stopped WSL distros (asleep). They are passed in: finding them looks
// through every agent's folders, in WSL too, which one read of the Library
// did three times over (#1624).
func (l *Library) instructionsView(targets []*Target, asleep []*agent.Agent) *InstructionsView {
	v := &InstructionsView{Agents: []AgentInstructions{}, TakeEdits: l.Instructions.TakeEdits}
	if !l.api || !l.managed(l.sharedSet()) {
		v.Shared = setText(l.sharedPath())
	}
	for _, s := range l.sets() {
		if l.api && l.managed(s.ID) {
			v.Sets = append(v.Sets, SetView{ID: s.ID, Name: s.Name, On: s.On, Agents: slices.Clone(s.Agents), Picked: s.Picked, Managed: true})
			continue
		}
		sv := SetView{ID: s.ID, Name: s.Name, Text: setText(l.textPath(s.ID)), On: s.On, Agents: slices.Clone(s.Agents), Picked: s.Picked, File: s.File}
		for _, n := range s.Subs {
			sv.Subs = append(sv.Subs, SubView{Name: n, Text: readText(subPath(s.ID, n)), Locked: slices.Contains(s.SubLocked, n)})
		}
		sv.Issues = l.setIssues(s)
		v.Sets = append(v.Sets, sv)
	}
	var keys []string
	keyOf := map[string]string{}
	for _, t := range targets {
		if t.Instructions == "" {
			continue
		}
		keys = append(keys, l.instrFile(t.Instructions)+"\x00"+t.Field)
		keyOf[t.Agent.ID] = keys[len(keys)-1]
		id := t.Agent.ID
		ai := AgentInstructions{Agent: id, Name: t.Agent.Name, Icon: t.Agent.Icon, Path: t.Instructions,
			On: slices.Contains(l.Instructions.Agents, id), Extra: l.extraShown(id), Profile: t.Profile, SharedBy: t.SharedBy}
		file := instrText(t)
		if o, _ := rtkApart(own(file)); o != "" {
			ai.Own = strings.Count(o, "\n") + 1
		}
		if _, have, _, ok := split(file); ok && have != l.wantedIn(t, targets) && !l.isSetFile(t.Instructions) {
			ai.Edited = true
		} else if len(l.instrEdited(t, targets)) > 0 {
			ai.Edited = true
		}
		if t.Override != "" && readText(t.Override) != "" {
			ai.Override = t.Override
		}
		v.Agents = append(v.Agents, ai)
	}
	// a stopped WSL distro's agents, by what magpie last knew of them:
	// nothing of theirs is opened, which would start the distro (#3896)
	for _, a := range asleep {
		if ai, ok := l.asleepInstructions(a); ok {
			v.Agents = append(v.Agents, ai)
			keys = append(keys, "asleep\x00"+ai.Asleep+"\x00"+ai.Path)
		}
	}
	// an agent on another computer syncing this library (elsewhere.go);
	// one reading the file there of an agent listed here is that one's
	// row (twinsHere: the Mac's agy, the Antigravity listed here)
	here := onHere(targets, asleep)
	twins := awayHere(here)
	for _, ai := range l.elsewhereInstructions(here) {
		v.Agents = append(v.Agents, ai)
		k := "elsewhere\x00" + strings.Join(ai.Elsewhere, "\n") + "\x00" + ai.Path
		for _, id := range twins[ai.Agent] {
			if keyOf[id] != "" {
				k = keyOf[id]
				break
			}
		}
		keys = append(keys, k)
	}
	v.Agents = oneRowAFile(v.Agents, keys)
	return v
}

// oneRowAFile folds the rows of agents that read one file, keyed alike in
// keys, into one row named for all of them (ggbr on Discord: Antigravity
// and Antigravity CLI were two rows of one GEMINI.md). The
// file holds one part, the first agent's switched on (instrOwner, whose
// order rows have), so the row is that one's, with the others in Same;
// none on, the first's. Switching the row off takes them all off, and on
// switches its agent on, so the file is written once. A row whose file
// magpie never saw (Unseen, no path) is its own.
func oneRowAFile(rows []AgentInstructions, keys []string) []AgentInstructions {
	type folded struct {
		row     AgentInstructions
		members []AgentInstructions
	}
	var out []*folded
	at := map[string]*folded{}
	for i, r := range rows {
		k := keys[i]
		f := at[k]
		if f == nil || r.Path == "" {
			f = &folded{row: r, members: []AgentInstructions{r}}
			out = append(out, f)
			if r.Path != "" {
				at[k] = f
			}
			continue
		}
		f.members = append(f.members, r)
		if r.On && !f.row.On {
			f.row = r
		}
	}
	res := make([]AgentInstructions, 0, len(out))
	for _, f := range out {
		r := f.row
		if r.Extra == "" {
			// the text a twin has is the row's (extraFor)
			for _, m := range f.members {
				if m.Extra != "" {
					r.Extra = m.Extra
					break
				}
			}
		}
		if len(f.members) > 1 {
			ms := slices.Clone(f.members)
			// named shortest first, as the twins' chip is (Antigravity,
			// then Antigravity CLI), and drawn with its icon
			slices.SortStableFunc(ms, func(a, b AgentInstructions) int { return len(a.Name) - len(b.Name) })
			names := make([]string, len(ms))
			for i, m := range ms {
				names[i] = m.Name
			}
			r.Name, r.Icon = strings.Join(names, " · "), ms[0].Icon
			for _, m := range f.members {
				if m.Agent != r.Agent {
					r.Same = append(r.Same, m.Agent)
				}
			}
		}
		res = append(res, r)
	}
	return res
}

// InstructionsChange is what the page saves: the shared text, which agents
// get it, and what each gets besides. A nil field is left as it is.
type InstructionsChange struct {
	Shared *string            `json:"shared,omitempty"`
	Agents []string           `json:"agents,omitempty"`
	Extra  map[string]*string `json:"extra,omitempty"`
	// Rewrite writes magpie's part again into these agents' files, over
	// edits made there.
	Rewrite []string `json:"rewrite,omitempty"`
	// Take takes the edits made in these agents' files into the library's
	// texts, for every agent to get them.
	Take []string `json:"take,omitempty"`
	// TakeEdits is whether that is done by itself from now on
	// (Instructions.TakeEdits).
	TakeEdits *bool `json:"takeEdits,omitempty"`
	// The sets: texts by set, a set to switch on alone, one to add (id
	// and name), one to rename and one to remove; sets switched on or off,
	// and the agents a set is for (none, or every agent switched on, is
	// every one). Shared is the text of the first set on (sharedSet), as
	// it is after the rest.
	Texts     map[string]*string  `json:"texts,omitempty"`
	Activate  string              `json:"activate,omitempty"`
	Create    *InstrSet           `json:"create,omitempty"`
	Rename    *InstrSet           `json:"rename,omitempty"`
	Remove    string              `json:"remove,omitempty"`
	On        map[string]bool     `json:"setsOn,omitempty"`
	SetAgents map[string][]string `json:"setAgents,omitempty"`
	// Join is, for an agent switched on, the set it reads of those on
	// (join): the page asks which when more than one is on, rather than
	// giving it every set for every agent.
	Join map[string]string `json:"join,omitempty"`
	// The sub-rules (instr_pack.go): texts by set and path, saved after
	// Texts; then one locked/unlocked, added, moved (its links followed),
	// removed, or reordered.
	SubTexts  map[string]map[string]*string `json:"subTexts,omitempty"`
	SubLock   *SubLockChange                `json:"subLock,omitempty"`
	SubAdd    *SubChange                    `json:"subAdd,omitempty"`
	SubMove   *SubChange                    `json:"subMove,omitempty"`
	SubRemove *SubChange                    `json:"subRemove,omitempty"`
	SubOrder  *SubOrderChange               `json:"subOrder,omitempty"`
}

// changeInstructions is change for the instructions alone: it writes them
// into the agents and nothing else. Through change, a set made, saved or
// removed gave every agent its MCP servers and skills again too, looking
// through every skill folder, which took up to a minute a click on Windows
// (#1624, Hipple).
func changeInstructions(f func(l *Library) error) (*Result, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return nil, err
	}
	l.rememberSubs()
	// what the agents changed in their files is read before the change, as
	// the texts it is to are the ones of before it (instr_take.go)
	var all []*Target
	var edits *mainEdits
	if l.Instructions.TakeEdits {
		all = Targets()
		edits = l.readMainEdits(all)
	}
	if err := f(l); err != nil {
		return nil, err
	}
	if err := l.save(); err != nil {
		return nil, err
	}
	res := &Result{Changed: []string{}, Problems: []Problem{}}
	b := l.kept
	if b == nil {
		b = newBackups()
	}
	switch {
	case all == nil:
		all = Targets()
		edits = l.readMainEdits(all) // turned on by this change
	case !l.Instructions.TakeEdits:
		edits = nil // turned off by it
	}
	l.putMainEdits(edits, b, res)
	l.takeInstrEdits(all, b, res)
	for _, t := range all {
		l.syncInstructions(t, all, b, res, false)
	}
	l.pruneWritten()
	res.Backup = b.dir
	if b.dir != "" {
		pruneBackups()
	}
	return res, l.save()
}

// SaveInstructions saves the change and writes it into the agents.
func SaveInstructions(c InstructionsChange) (*Result, error) { return saveInstructions(c, false) }

func saveInstructions(c InstructionsChange, api bool) (*Result, error) {
	return changeInstructions(func(l *Library) error {
		if api {
			l.api = true
			if err := l.apiTakes(c); err != nil {
				return err
			}
		}
		if c.TakeEdits != nil {
			l.Instructions.TakeEdits = *c.TakeEdits
		}
		// the agents' own edits first, for what else the change does to be
		// done to the texts with them
		if len(c.Take) > 0 {
			all := Targets()
			for _, id := range c.Take {
				if err := l.takeFile(id, all); err != nil {
					return err
				}
			}
		}
		// what each twin's own text becomes is settled before anything is
		// written, so a refusal leaves every file as it was
		drop, err := l.twinExtrasToDrop(c)
		if err != nil {
			return err
		}
		was := slices.Clone(l.Instructions.Agents)
		if c.Agents != nil {
			l.Instructions.Agents = slices.Sorted(slices.Values(c.Agents))
		}
		if err := l.changeSets(c); err != nil {
			return err
		}
		for _, a := range slices.Sorted(maps.Keys(c.Join)) {
			if !slices.Contains(l.Instructions.Agents, a) {
				return fmt.Errorf("%s is not switched on to read the instructions", a)
			}
			if err := l.join(a, c.Join[a], was); err != nil {
				return err
			}
		}
		if c.Shared != nil {
			// with no set on, the text goes into the default one, which
			// is switched on to give it
			if len(l.onSets()) == 0 && strings.TrimSpace(*c.Shared) != "" {
				l.setFor(defaultSet).On = true
			}
			if err := l.putText(l.sharedPath(), *c.Shared); err != nil {
				return err
			}
		}
		for id, x := range c.Extra {
			if x == nil {
				continue
			}
			if err := checkAgent(id); err != nil {
				return err
			}
			if err := writeText(extraPath(id), *x); err != nil {
				return err
			}
		}
		// a twin's own text that only repeated the one just set is kept
		// aside, then taken out (twinExtrasToDrop)
		if len(drop) > 0 {
			if l.kept == nil {
				l.kept = newBackups()
			}
			for _, tw := range drop {
				if err := l.kept.keep(tw, extraPath(tw)); err != nil {
					return err
				}
				if err := writeText(extraPath(tw), ""); err != nil {
					return err
				}
			}
		}
		for _, id := range c.Rewrite {
			l.applied(id).InstrHash = ""
			l.rewriteSubs(id, Targets())
		}
		return nil
	})
}

// twinExtrasToDrop is, for each agent c sets a text for, which of its
// twins (agents reading the very same file) not set in c hold a text of
// their own that may be taken out: only one that is the new text again,
// in a plain file. A twin with a different text is never taken out
// unasked: with a new text that isn't empty, the change is refused, so
// the user merges them or clears the twin's first. A twin's file that is
// a link (symlink or hard link) is left as it is: emptying it would empty
// the file it shares too. With the text emptied, a twin's own text that
// the row stood in for (the agent had none of its own, or the same) goes
// with it, as the user emptied what they saw; one the row didn't show
// stays.
func (l *Library) twinExtrasToDrop(c InstructionsChange) ([]string, error) {
	var all []*Target
	var drop []string
	for _, id := range slices.Sorted(maps.Keys(c.Extra)) {
		if c.Extra[id] == nil {
			continue
		}
		if err := checkAgent(id); err != nil {
			return nil, err
		}
		if ep := extraPath(id); edit.IsLink(ep) || edit.IsHardLink(ep) {
			return nil, fmt.Errorf("%s is a link: magpie leaves it as it is rather than overwriting or emptying what it points to", ep)
		}
		if all == nil {
			all = Targets()
		}
		want := strings.TrimSpace(strings.ReplaceAll(*c.Extra[id], "\r\n", "\n"))
		mine := readText(extraPath(id))
		for _, tw := range l.twinsOf(id, all) {
			if _, named := c.Extra[tw]; named {
				continue
			}
			p := extraPath(tw)
			if l.api && usersFile(p) {
				return nil, fmt.Errorf("what %s, which reads the same file as %s, gets besides: %w", tw, id, errManaged)
			}
			theirs := readText(p)
			if theirs == "" {
				continue
			}
			linked := edit.IsLink(p) || edit.IsHardLink(p)
			switch {
			case theirs == want:
				if !linked {
					drop = append(drop, tw)
				}
			case want != "":
				return nil, fmt.Errorf("%s reads the same file as %s and has a different text of its own kept: nothing was changed. Merge the two, or take %s's out first (magpie library instructions extra %s none)", tw, id, tw, tw)
			case linked:
				// left as it is: emptying a link empties what it shares
			case mine == "" || mine == theirs:
				drop = append(drop, tw)
			}
		}
	}
	slices.Sort(drop)
	return slices.Compact(drop), nil
}

// ImportInstructions moves the user's own instructions out of an agent's
// file into the library: they are added to the first set on for the agent
// (or the first set, switched on for it), taken out of the file (which is
// kept aside first), and the agent gets that set from then on — so what
// it reads is what it read before. What rtk wrote into the file is not the
// user's and stays in it (rtkApart).
func ImportInstructions(id string) (*Result, error) { return ImportInstructionsInto(id, "", "") }

// ImportInstructionsInto is ImportInstructions into the set to, or into a
// new set named fresh given to the agent alone (CyberCaius on Discord),
// "" for both being the first set on for it. An agent not switched on
// before reads, of the sets on, that one alone (join), as it read its own
// text alone.
func ImportInstructionsInto(id, to, fresh string) (*Result, error) {
	fresh = strings.TrimSpace(fresh)
	t := targetByID(id)
	if t == nil || t.Instructions == "" {
		return nil, fmt.Errorf("%s has no instructions file magpie knows", id)
	}
	if t.Profile {
		// moved out, the profile would go into every agent's file, and the
		// agent would lose who its owner is (Alma's USER.md, #2315)
		return nil, fmt.Errorf("%s is %s's profile of its owner, not instructions alone: what is in it stays there", t.Instructions, t.Agent.Name)
	}
	return changeInstructions(func(l *Library) error {
		if l.isSetFile(t.Instructions) {
			return fmt.Errorf("%s is the file the instructions set is kept in already", t.Instructions)
		}
		raw, err := instrRead(t)
		if err != nil {
			return err
		}
		file := strings.ReplaceAll(string(raw), "\r\n", "\n")
		mine, rtk := rtkApart(own(file))
		if mine == "" {
			if rtk != "" {
				return fmt.Errorf("%s has only what RTK wrote in it, which stays there", t.Instructions)
			}
			return fmt.Errorf("%s has nothing of its own to import", t.Instructions)
		}
		was := slices.Clone(l.Instructions.Agents)
		alone := !slices.Contains(was, id)
		switch {
		case fresh != "":
			to = newSetID(l)
			l.Instructions.Sets = append(l.Instructions.Sets, InstrSet{ID: to, Name: fresh, On: true, Agents: []string{id}, Picked: true})
		case to != "":
			if !l.hasSet(to) {
				return fmt.Errorf("there is no set %q", to)
			}
		default:
			alone = false
			to = l.sharedSet()
			if i := slices.IndexFunc(l.onSets(), func(s InstrSet) bool { return s.gives(id) }); i >= 0 {
				to = l.onSets()[i].ID
			} else if s := l.setFor(to); s.On {
				s.Agents = set(s.Agents, id, true) // on for others alone: this one too
			} else {
				s.On, s.Agents = true, []string{id}
			}
		}
		if alone {
			if err := l.join(id, to, was); err != nil {
				return err
			}
		} else if s := l.setFor(to); !s.On {
			s.On, s.Agents, s.Picked = true, []string{id}, true
		} else if !s.gives(id) {
			s.Agents, s.Picked = set(slices.Clone(s.Agents), id, true), true
		}
		p := l.textPath(to)
		shared := setText(p)
		if !strings.Contains(shared, mine) {
			shared = strings.TrimSpace(shared + "\n\n" + mine)
		}
		if err := l.putText(p, shared); err != nil {
			return err
		}
		b := newBackups()
		if err := b.keep(id, t.Instructions); err != nil {
			return err
		}
		_, block, _, ok := split(file)
		if !ok {
			block = ""
		}
		err = instrSave(t, withBlock(rtk, block))
		if err != nil {
			return err
		}
		l.Instructions.Agents = set(l.Instructions.Agents, id, true)
		l.applied(id).InstrHash = "" // what's there now isn't what the library says
		return nil
	})
}

// changeSets adds, renames, fills, removes and switches the sets as c says.
func (l *Library) changeSets(c InstructionsChange) error {
	if x := c.Create; x != nil {
		if err := checkSet(x.ID); err != nil {
			return err
		}
		if l.hasSet(x.ID) {
			return fmt.Errorf("there is a set %q already", x.ID)
		}
		if strings.TrimSpace(x.Name) == "" {
			return errors.New("a new set needs a name")
		}
		file := ""
		if x.File != "" {
			var err error
			if file, err = l.linkable(x.File); err != nil {
				return err
			}
		}
		l.Instructions.Sets = append(l.Instructions.Sets, InstrSet{ID: x.ID, Name: strings.TrimSpace(x.Name), File: file})
	}
	if x := c.Rename; x != nil {
		if !l.hasSet(x.ID) {
			return fmt.Errorf("there is no set %q", x.ID)
		}
		if s := l.instrSet(x.ID); s != nil {
			s.Name = strings.TrimSpace(x.Name)
		} else {
			l.Instructions.Sets = append([]InstrSet{{ID: x.ID, Name: strings.TrimSpace(x.Name)}}, l.Instructions.Sets...)
		}
	}
	for id, text := range c.Texts {
		if text == nil {
			continue
		}
		if !l.hasSet(id) {
			return fmt.Errorf("there is no set %q", id)
		}
		if err := l.putText(l.textPath(id), *text); err != nil {
			return err
		}
	}
	if err := l.changeSubs(c); err != nil {
		return err
	}
	if id := c.Remove; id != "" {
		switch {
		case id == defaultSet:
			return errors.New("the first set can be renamed and emptied, not removed")
		case !l.hasSet(id):
			return fmt.Errorf("there is no set %q", id)
		}
		// a linked file is the user's: the set lets go of it, and it stays
		if l.instrSet(id).File == "" {
			if err := writeText(setPath(id), ""); err != nil {
				return err
			}
		}
		// its sub-rules go with it, kept aside first
		if s := l.instrSet(id); len(s.Subs) > 0 {
			if l.kept == nil {
				l.kept = newBackups()
			}
			for _, n := range s.Subs {
				if err := l.kept.keep("library", subPath(id, n)); err != nil {
					return err
				}
			}
		}
		if err := os.RemoveAll(subDir(id)); err != nil {
			return err
		}
		l.Instructions.Sets = slices.DeleteFunc(l.Instructions.Sets, func(s InstrSet) bool { return s.ID == id })
	}
	// empty sets on give the agents nothing, so a set added, or one given
	// text, takes their place (Fate on Discord: a new set was written into
	// no agent while the Default set read was empty)
	if c.Activate == "" && c.Shared == nil && c.On == nil && !l.onText() {
		to := ""
		if x := c.Create; x != nil {
			to = x.ID
		}
		for _, id := range slices.Sorted(maps.Keys(c.Texts)) {
			if x := c.Texts[id]; x != nil && strings.TrimSpace(*x) != "" && id != to {
				to = id
				break
			}
		}
		if to != "" {
			l.onAlone(to)
		}
	}
	if id := c.Activate; id != "" {
		if !l.hasSet(id) {
			return fmt.Errorf("there is no set %q", id)
		}
		l.onAlone(id)
	}
	// judged against the sets on before: two switched on together don't
	// decide each other by their ids' order
	before := l.onSets()
	for _, id := range slices.Sorted(maps.Keys(c.On)) {
		if !l.hasSet(id) {
			return fmt.Errorf("there is no set %q", id)
		}
		// switched on while the agents read another, a set for every
		// agent is for none of them until given some (CyberCaius on
		// Discord: each set switched on went to every agent)
		s := l.setFor(id)
		if c.On[id] && !s.On && s.forEvery() && l.readBeside(id, before) {
			s.Picked = true
		}
		s.On = c.On[id]
	}
	for _, id := range slices.Sorted(maps.Keys(c.SetAgents)) {
		if !l.hasSet(id) {
			return fmt.Errorf("there is no set %q", id)
		}
		to := slices.Compact(slices.Sorted(slices.Values(c.SetAgents[id])))
		for _, a := range to {
			if err := checkAgent(a); err != nil {
				return err
			}
		}
		s := l.setFor(id)
		every := !slices.ContainsFunc(l.Instructions.Agents, func(a string) bool { return !slices.Contains(to, a) })
		alone := !slices.ContainsFunc(l.onSets(), func(o InstrSet) bool { return o.ID != id })
		switch {
		case len(to) == 0 && !s.Picked, len(to) > 0 && every && alone:
			// every agent switched on, the only set on: every one, those
			// switched on later too
			to, s.Picked = nil, false
		default:
			// beside other sets, the agents given it are the ones it
			// is for, every one of them included: one switched on later
			// is asked which it reads
			s.Picked = true
		}
		s.Agents = to
	}
	return nil
}

// linkable is the file a new set can be linked to, made absolute, or why
// not: a file magpie writes into (an agent's own instructions, where the
// set would be read from the text written from it), one of the library's
// own, a folder, or one another set has.
func (l *Library) linkable(file string) (string, error) {
	file = strings.TrimSpace(file)
	if rest, ok := strings.CutPrefix(file, "~"); ok && (rest == "" || rest[0] == '/' || rest[0] == filepath.Separator) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		file = home + rest
	}
	if !filepath.IsAbs(file) {
		return "", fmt.Errorf("%s: give the file's full path", file)
	}
	file = filepath.Clean(file)
	real := realBelow(file)
	if st, err := os.Stat(file); err == nil && st.IsDir() {
		return "", fmt.Errorf("%s is a folder: give a file", file)
	}
	if strings.Contains(readText(file), blockBegin) {
		return "", fmt.Errorf("magpie writes its instructions into %s: a set can't be kept there too", file)
	}
	if lib := realBelow(Dir()); real == lib || strings.HasPrefix(real, lib+string(filepath.Separator)) || real == realBelow(path()) {
		return "", fmt.Errorf("%s is the library's own", file)
	}
	for _, s := range l.Instructions.Sets {
		if s.File != "" && realBelow(s.File) == real {
			return "", fmt.Errorf("the set %q is kept in %s already", s.Name, file)
		}
	}
	for _, t := range everyTarget() {
		for _, p := range []string{t.Instructions, t.Override} {
			if p != "" && realBelow(p) == real {
				return "", fmt.Errorf("%s is %s's own instructions, which magpie writes into: a set can't be kept there", file, t.Agent.Name)
			}
		}
	}
	return file, nil
}

// fileSeen is a linked file as SyncLinked last saw it.
type fileSeen struct {
	mod  time.Time
	size int64
}

// linkSeen are the linked files SyncLinked last looked at, as they were then.
var linkSeen struct {
	sync.Mutex
	files map[string]fileSeen
}

// SyncLinked writes the instructions into the agents again when a set on
// is kept in a file of the user's that changed since it was last looked
// at — edited by hand, or by another tool that keeps it — and not
// otherwise: nil, nil. The first look at a file only notes it.
func SyncLinked() (*Result, error) {
	mu.Lock()
	l, err := load()
	now := map[string]fileSeen{}
	if err == nil {
		for _, s := range l.onSets() {
			if s.File == "" {
				continue
			}
			seen := fileSeen{size: -1}
			if st, err := os.Stat(s.File); err == nil {
				seen = fileSeen{st.ModTime(), st.Size()}
			}
			now[s.File] = seen
		}
	}
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	linkSeen.Lock()
	changed := false
	for file, seen := range now {
		if was, ok := linkSeen.files[file]; ok && (!was.mod.Equal(seen.mod) || was.size != seen.size) {
			changed = true
		}
	}
	linkSeen.files = now
	linkSeen.Unlock()
	if !changed {
		return nil, nil
	}
	return changeInstructions(func(*Library) error { return nil })
}

// KeepLinked runs SyncLinked, Woken and a due PublishMemory every
// interval, until ctx ends:
// the app's backend, which ends once it has handed the gateway to the
// new version (gui/handover.go). Before, it ran for as long as the
// process did, and the copy an update left finishing its requests went
// on writing the agents' files beside the new one (#4938).
func KeepLinked(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for ctx.Err() == nil {
		if res, err := SyncLinked(); err != nil {
			log.Println("library: linked instructions:", err)
		} else if res != nil {
			for _, p := range res.Problems {
				log.Println("library: linked instructions:", p.Agent, p.What, p.Error)
			}
		}
		// what was ticked for a stopped WSL distro's agents, once it runs
		keepWoken()
		// Claude Desktop's remote servers, once it is on magpie's gateway
		keepDesktopManaged()
		// an edit made in a subagent's own file (subagent_file.go)
		keepSubagentFiles()
		keepTaken()
		// a git worktree made or removed beside a project follows it
		keepProjectTrees()
		// Claude Code's auto-compaction beside a bili plugin magpie
		// installed before it kept it on
		keepBiliCompact()
		// the router's entry in Codex, as an address or a command, after
		// a proxy was set or taken out (hubBridged)
		keepHubBridged()
		// rtk's folder in Codex's sandbox, for a Codex RTK was switched
		// on for before magpie gave it one (rtk_codex_roots.go)
		keepCodexRTKRoot()
		// the Node.js context-mode runs on, once an agent updated it or
		// that Node is gone (ctxmode_node.go)
		keepCtxNode()
		// bili start, while an agent goes through its /bili/ prefix
		keepBiliServe(ctx)
		// the skills and prompts of a Remote magpie's Library, when
		// switched on (borrow.go)
		keepBorrowed(ctx)
		// the models a Remote magpie's agents are on, for the agents
		// here still on them (agent/remote_picks.go)
		agent.FollowRemotePicks(ctx)
		// once a day, what agents saved to memory meanwhile
		if res, err := PublishMemory(true); err != nil {
			log.Println("library: memory:", err)
		} else if res != nil {
			for _, p := range res.Problems {
				log.Println("library: memory:", p.Agent, p.What, p.Error)
			}
		}
		select {
		case <-ctx.Done():
		case <-t.C:
		}
	}
}

// newSetID is an id no set has, made as the page makes one: "s" and the
// time in base 36.
func newSetID(l *Library) string {
	base := "s" + strconv.FormatInt(time.Now().UnixMilli(), 36)
	id := base
	for n := 2; l.hasSet(id); n++ {
		id = base + "-" + strconv.Itoa(n)
	}
	return id
}
