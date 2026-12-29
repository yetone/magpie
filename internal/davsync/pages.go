package davsync

// The Artifacts pages (cheez_ai and Sn0wl3r0ker on X). With Config.Pages on,
// off unless the user turns it on, each computer puts its pages on the
// server, every version of them, and brings the others' in. Everything is
// sealed with the passphrase, as the shared usage is:
//
//	magpie/artifacts/lists/<computer>.magpie-pages  the computer's list
//	magpie/artifacts/<c>/<print>.magpie-page        a version, <c> the print's first letter
//	magpie/artifacts/<c>/<print>.<i>-<n>.magpie-part  part i of the n that hold a big one's files
//
// A list has the computer's pages, each as its line of versions, and what it
// knows of the pages removed and of the addresses given up; what the lists
// say together is what every page is, worked out by artifact.PlanLines. A
// computer writes its own list alone. A version's file is written once and
// never changed (artifact.VersionFile), whoever puts it, and is there before
// a list names it.
//
// A version with more than artifact.MaxCarried, which goes only where the
// user raised what a page may have (Config.PageMB), has its files in parts,
// put one by one, over as many rounds as it takes, and its own file last: so
// that is there only with every part. They come in the same way.
//
// Only what a list says counts. One that isn't there, or can't be read, says
// nothing: no page goes for it, and no file leaves the server while there is
// one. A page removed is said to be, by a line in every list from then on.
//
// A file no list needs is taken off the server a day after it was first seen
// so. Pages turned off on a computer, its list goes, and the files no other
// list needs with it; a computer that has versions others made keeps those
// files there by naming them.
//
// A computer that follows the server brings the others' in and puts nothing.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/usage"
)

const (
	pagesExt = ".magpie-pages"
	pageExt  = ".magpie-page"
	partExt  = ".magpie-part"

	pagesLists sub = "artifacts/lists"
	// pageLetters are what a print can begin with
	pageLetters = "abcdefghijklmnopqrstuvwxyz234567"
)

// pageFolder is the folder of the version print's file: a server that lists
// only the first few hundred files of a folder lists these whole.
func pageFolder(print string) sub { return sub("artifacts/" + print[:1]) }

func pageFile(name string) bool {
	return strings.HasSuffix(name, pagesExt) || strings.HasSuffix(name, pageExt) || strings.HasSuffix(name, partExt)
}

// partFile is part i, from 0, of the n of the version print.
func partFile(print string, i, n int) string {
	return fmt.Sprintf("%s.%d-%d%s", print, i+1, n, partExt)
}

// partOf is the version a part file is of, and how many parts it has.
func partOf(name string) (print string, n int, ok bool) {
	at, ok := strings.CutSuffix(name, partExt)
	if !ok {
		return "", 0, false
	}
	print, at, _ = strings.Cut(at, ".")
	i := 0
	if _, err := fmt.Sscanf(at, "%d-%d", &i, &n); err != nil || i < 1 || i > n || !artifact.ValidPrint(print) || name != partFile(print, i-1, n) {
		return "", 0, false
	}
	return print, n, true
}

// PageMBChoices are how big a version of a page may be to go to the server,
// in MB: the last is as big as a page gets here (artifact.MaxVersion).
var PageMBChoices = []int{32, 128, 512, 1024}

// pageMB is how big a version of a page may be to go, in MB.
func (c Config) pageMB() int {
	if c.PageMB == 0 {
		return PageMBChoices[0]
	}
	return c.PageMB
}

// pageMost is pageMB in bytes, 0 for what goes in one file.
func (c Config) pageMost() int64 {
	if c.PageMB == 0 {
		return 0
	}
	return int64(c.PageMB) << 20
}

// SetPageMB sets how big a version of a page may be to go to the server, one
// of PageMBChoices. The next sync puts the ones that were too big till now;
// one a list named already stays there when it is lowered.
func SetPageMB(mb int) error {
	if !slices.Contains(PageMBChoices, mb) {
		return fmt.Errorf("a page that syncs may have 32, 128, 512 or 1024 MB, not %d", mb)
	}
	return locked(func() error {
		c, ok := Load()
		if !ok {
			return ErrOff
		}
		if c.pageMB() == mb {
			return nil
		}
		raised := mb > c.pageMB()
		c.PageMB = mb
		if mb == PageMBChoices[0] {
			c.PageMB = 0
		}
		b, err := json.MarshalIndent(c, "", "  ")
		if err != nil {
			return err
		}
		if err := edit.WriteAtomic(path("sync.json"), b); err != nil {
			return err
		}
		if err := os.Chmod(path("sync.json"), 0o600); err != nil {
			return err
		}
		if st := loadState(); st.Pages != nil {
			st.Pages.More = true // the pages are looked at again
			if say := &st.Pages.Say; raised {
				say.Left += len(say.TooBig)
				say.TooBig = nil
			}
			saveState(st)
		}
		return nil
	})
}

// pagesEvery is how often a sync looks at the others' lists; a sync asked
// for, and one after a page changed here, looks whatever the time. A round
// begins no other version after pagesRound, and the next sync goes on.
// pagesSweep is how often the files are looked through, and pagesKept how
// long one that no list needs stays; partsKept is that of parts without
// their version's own file, which a computer may still be putting.
// pagesRetry is how long a page that couldn't be brought in waits.
var (
	pagesEvery = 15 * time.Minute
	pagesRound = time.Minute
	pagesSweep = 12 * time.Hour
	pagesKept  = 24 * time.Hour
	partsKept  = 7 * 24 * time.Hour
	pagesRetry = time.Hour
)

// pagesSkipped leaves them out of a sync, as agentsSkipped does the agents.
var pagesSkipped bool

// pagesState is what was put and read, kept with the sync's state.
type pagesState struct {
	At time.Time `json:"at,omitzero"`
	// Stamp is artifact.PagesStamp at the last look, and Seen the lists that
	// were there then (pagesSync.seen)
	Stamp string            `json:"stamp,omitempty"`
	Seen  map[string]string `json:"seen,omitempty"`
	// More is whether something is left for the next sync
	More bool `json:"more,omitempty"`
	// Sum is this computer's list as put, hashed
	Sum string `json:"sum,omitempty"`
	// Put are the versions, by print, whose file is on the server: true for
	// one put here or named by this computer's list since, false for one
	// only read, which its list has yet to keep there
	Put map[string]bool `json:"put,omitempty"`
	// Parts are the versions on their way there, by print, each with how
	// many of its parts are
	Parts map[string]int `json:"parts,omitempty"`
	// Tried are the pages that couldn't be brought in, by the last print
	// of the line
	Tried map[string]triedPage `json:"tried,omitempty"`
	// Swept is when the files were looked through last, and Unneeded the
	// versions no list needs, each since when
	Swept    time.Time            `json:"swept,omitzero"`
	Unneeded map[string]time.Time `json:"unneeded,omitempty"`
	// NotHere are the pages removed here while this computer follows the
	// server: no list ever says so
	NotHere []artifact.Line `json:"notHere,omitempty"`
	Say     Pages           `json:"say,omitzero"`
}

type triedPage struct {
	At  time.Time `json:"at"`
	Why string    `json:"why"`
}

// Pages is what Sync's status says of the pages: nothing when they are all
// as they should be.
type Pages struct {
	// TooBig are this computer's whose newest version stays here
	TooBig []string `json:"tooBig,omitempty"`
	// Left is how many are still on their way, here or to the server
	Left   int          `json:"left,omitempty"`
	Failed []PageFailed `json:"failed,omitempty"`
	// Error is why none could be synced
	Error string `json:"error,omitempty"`
}

type PageFailed struct {
	Title string `json:"title,omitempty"` // "" for one never read
	Why   string `json:"why"`
}

func (p Pages) none() bool {
	return len(p.TooBig)+p.Left+len(p.Failed) == 0 && p.Error == ""
}

// pageList is a computer's list.
type pageList struct {
	Computer string       `json:"computer"`
	Name     string       `json:"name"`
	Pages    []listedPage `json:"pages,omitempty"`
	// Gone are the pages removed and Marks the versions with an address of
	// their own, as far as the computer knows (artifact.PlanLines)
	Gone  []artifact.Line `json:"gone,omitempty"`
	Marks []string        `json:"marks,omitempty"`
}

type listedPage struct {
	artifact.Line
	// Gaps are the versions too big to be on the server
	Gaps []string          `json:"gaps,omitempty"`
	Meta artifact.PageMeta `json:"meta"`
	// Data is whether the page has data of its own on that computer
	Data bool `json:"data,omitempty"`
}

// check is whether l is a list of the computer id's that a magpie wrote.
func (l *pageList) check(id string) error {
	if l.Computer != id {
		return fmt.Errorf("it is of the computer %q", l.Computer)
	}
	line := func(l artifact.Line) error {
		seen := map[string]bool{}
		for _, p := range l.Prints {
			if !artifact.ValidPrint(p) || seen[p] {
				return fmt.Errorf("it names a version %q", p)
			}
			seen[p] = true
		}
		if !artifact.ValidID(l.Of) || len(seen) == 0 {
			return fmt.Errorf("it names a page %q", l.Of)
		}
		return nil
	}
	for _, p := range l.Pages {
		if err := line(p.Line); err != nil {
			return err
		}
		for _, g := range p.Gaps {
			if !slices.Contains(p.Prints[:len(p.Prints)-1], g) {
				return fmt.Errorf("it names a version %q", g)
			}
		}
	}
	for _, g := range l.Gone {
		if err := line(g); err != nil {
			return err
		}
	}
	for _, p := range l.Marks {
		if !artifact.ValidPrint(p) {
			return fmt.Errorf("it names a version %q", p)
		}
	}
	return nil
}

// sharePages puts this computer's pages on the server and brings the others'
// in. Its failure is kept apart from the sync's, as usage's is.
func sharePages(ctx context.Context, c Config, st *state, force bool) {
	if pagesSkipped || !c.Pages && st.Pages == nil {
		return
	}
	fs, _ := filesOf(c)
	at, ok := fs.(foldered)
	if !ok {
		return
	}
	if st.Pages == nil {
		st.Pages = &pagesState{}
	}
	p := st.Pages
	stamp := artifact.PagesStamp()
	if c.Pages && !force && !p.More && stamp == p.Stamp && time.Since(p.At) < pagesEvery {
		return
	}
	s := &pagesSync{pagesState: p, c: c, fs: at, force: force, until: time.Now().Add(pagesRound)}
	s.me, s.name = usage.Computer()
	if !c.Pages {
		if err := s.leave(ctx); err != nil { // tried again with the next sync
			log.Printf("davsync: taking this computer's pages off the server: %v", err)
			return
		}
		st.Pages = nil
		return
	}
	if err := s.run(ctx, stamp); err != nil {
		p.Say.Error, p.More = err.Error(), true
		return
	}
	p.Say.Error, p.At, p.Stamp = "", time.Now(), stamp
}

// off is what stays of p while Sync is off: the versions it knew on the
// server, each to be looked for again.
func (p *pagesState) off() *pagesState {
	if p == nil {
		return nil
	}
	o := &pagesState{Put: map[string]bool{}, NotHere: p.NotHere}
	for v := range p.Put {
		o.Put[v] = false
	}
	return o
}

// pagesSync is one round.
type pagesSync struct {
	*pagesState
	c     Config
	fs    foldered
	force bool
	until time.Time

	me, name string
	// lists are what the computers' say, this one's old one too, and
	// unread whether there is one that can't be read
	lists  []pageList
	unread bool
	marks  artifact.Marks
	gone   []artifact.Line
	// folders are the files of the version folders listed this round
	folders map[sub]map[string]string
	moved   int // how many versions were brought in or put this round
}

// errLater ends a round's work that is over its time.
var errLater = errors.New("later")

// late is whether the round is over its time. It isn't before it did
// something, or a slow server would never see it done.
func (s *pagesSync) late() bool {
	if s.moved > 0 && time.Now().After(s.until) {
		s.More = true
		return true
	}
	return false
}

func (s *pagesSync) failed(title string, err error) {
	if f := (PageFailed{Title: title, Why: err.Error()}); !slices.Contains(s.Say.Failed, f) {
		s.Say.Failed = append(s.Say.Failed, f)
	}
}

// seen are the lists there as Seen has them: the others' each at the version
// listed, this computer's as there. ok is whether each has one to go by.
func (s *pagesSync) seen(listed map[string]string) (seen map[string]string, ok bool) {
	seen, ok = map[string]string{}, true
	for f, v := range listed {
		if strings.HasSuffix(f, pagesExt) {
			if f == s.me+pagesExt {
				v = "own"
			}
			seen[f], ok = v, ok && v != ""
		}
	}
	return seen, ok
}

func (s *pagesSync) run(ctx context.Context, stamp string) error {
	listed, err := s.fs.in(pagesLists).list(ctx)
	if err != nil {
		return err
	}
	due := !s.c.FollowServer && time.Since(s.Swept) > pagesSweep
	seen, ok := s.seen(listed)
	if ok && !s.force && !due && !s.More && s.Stamp == stamp && len(s.Tried) == 0 && maps.Equal(seen, s.Seen) {
		return nil
	}
	s.Say, s.More = Pages{}, false
	if err := s.read(ctx, listed); err != nil {
		return err
	}
	if s.Put == nil {
		s.Put = map[string]bool{}
	}
	if _, there := listed[s.me+pagesExt]; !there && s.Sum != "" {
		// the server was emptied, or lost some of it: each file put there is
		// looked for now, not at the next sweep
		for v := range s.Put {
			s.Put[v] = false
		}
	}
	if s.marks, s.gone, err = artifact.CarryPages(true); err != nil {
		return err
	}
	if s.c.FollowServer {
		s.notHere()
	}
	for _, l := range s.lists {
		for _, p := range l.Marks {
			s.marks[p] = true
		}
		s.know(l.Gone)
	}
	here, err := s.plan(ctx)
	if err != nil {
		return err
	}
	if s.c.FollowServer {
		s.Seen = seen
		return nil
	}
	mine, err := s.put(ctx, here, listed)
	if err != nil {
		return err
	}
	if due && !s.unread {
		if err := s.sweep(ctx, mine); err != nil {
			return err
		}
	}
	if s.Sum != "" {
		seen[s.me+pagesExt] = "own"
	}
	s.Seen = seen
	return nil
}

// know adds the lines gone to what is known of the pages removed.
func (s *pagesSync) know(gone []artifact.Line) {
	for _, g := range gone {
		if !hasLine(s.gone, g) {
			s.gone = append(s.gone, g)
		}
	}
}

// read reads the lists. One that can't be fetched ends the round, as what
// it says isn't known; one that is no list to this computer, sealed with
// another passphrase or by a magpie to come, is said and passed over.
func (s *pagesSync) read(ctx context.Context, listed map[string]string) error {
	fs := s.fs.in(pagesLists)
	for _, f := range slices.Sorted(maps.Keys(listed)) {
		id, ok := strings.CutSuffix(f, pagesExt)
		if !ok || !usage.ValidComputer(id) {
			continue
		}
		sealed, err := fs.read(ctx, f)
		if err != nil {
			return err
		}
		var l pageList
		b, err := unseal(sealed, s.c.Passphrase)
		if err == nil {
			err = json.Unmarshal(b, &l)
		}
		if err == nil {
			err = l.check(id)
		}
		if err == nil {
			s.lists = append(s.lists, l)
			continue
		}
		if id == s.me { // it is put again
			s.Sum = ""
			continue
		}
		s.unread = true
		if errors.Is(err, backup.ErrPassphrase) {
			err = errors.New("another computer's pages are sealed with another passphrase")
		} else {
			err = fmt.Errorf("reading %s: %w", f, err)
		}
		s.failed("", err)
	}
	return nil
}

// lines are the pages listed.
func (s *pagesSync) lines() []artifact.Line {
	var out []artifact.Line
	for _, l := range s.lists {
		for _, p := range l.Pages {
			out = append(out, p.Line)
		}
	}
	return out
}

// plan does what the lists ask of the pages here, and gives them as they
// are after.
func (s *pagesSync) plan(ctx context.Context) ([]artifact.PageHere, error) {
	here, err := s.here()
	if err != nil {
		return nil, err
	}
	p := artifact.PlanLines(lineHeres(here), s.lines(), s.gone, s.marks)
	s.marks = p.Marks
	if err := artifact.KnowPages(s.marks, s.gone); err != nil {
		return nil, err
	}
	titles := map[string]string{}
	for _, h := range here {
		titles[h.ID] = h.Meta.Title
	}
	stuck := map[string]bool{}
	for _, old := range slices.Sorted(maps.Keys(p.Moves)) {
		id := p.Moves[old]
		if err := artifact.MovePage(old, id, s.whose(old)); err != nil {
			stuck[old], stuck[id], s.More = true, true, true
			if !errors.Is(err, artifact.ErrPageBusy) {
				s.failed(titles[old], err)
			}
			continue
		}
		titles[id] = titles[old]
	}
	last := map[string]string{} // the newest version of each page here, by address
	for _, h := range here {
		if id := h.Line.ID(s.marks); len(h.Prints) > 0 {
			last[id] = h.Prints[len(h.Prints)-1]
		}
	}
	for _, id := range p.Away {
		if stuck[id] {
			continue
		}
		if err := s.changed(artifact.PageAway(id, last[id])); err != nil {
			s.failed(titles[id], err)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.Take)) {
		if !stuck[id] {
			s.take(ctx, id, p.Take[id])
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	wanted := map[string]bool{}
	for _, l := range p.Take {
		wanted[l.Prints[len(l.Prints)-1]] = true
	}
	maps.DeleteFunc(s.Tried, func(l string, _ triedPage) bool { return !wanted[l] })
	if !s.unread { // a list not read may want one that is partly here
		coming := map[string]bool{}
		for _, l := range p.Take {
			for _, v := range l.Prints {
				coming[v] = true
			}
		}
		if err := artifact.DropParts(func(print string) bool { return coming[print] }); err != nil {
			log.Printf("davsync: %v", err)
		}
	}
	if here, err = s.here(); err != nil {
		return nil, err
	}
	return here, s.describe(here)
}

// here is every page of this computer; the ones that can't be read are said.
func (s *pagesSync) here() ([]artifact.PageHere, error) {
	here, failed, err := artifact.PagesHere(s.c.pageMost())
	if err != nil {
		return nil, err
	}
	for _, f := range failed {
		if errors.Is(f.Err, artifact.ErrPageChanged) {
			s.More = true
			continue
		}
		s.failed(f.Title, f.Err)
	}
	return here, nil
}

func lineHeres(here []artifact.PageHere) []artifact.LineHere {
	out := make([]artifact.LineHere, len(here))
	for i, h := range here {
		out[i] = h.LineHere
	}
	return out
}

// changed is err but for a page that changed meanwhile, which the next sync
// looks at again.
func (s *pagesSync) changed(err error) error {
	if errors.Is(err, artifact.ErrPageChanged) || errors.Is(err, artifact.ErrNotFound) {
		s.More = true
		return nil
	}
	return err
}

// rows are what the others' lists have at the address id.
func (s *pagesSync) rows(id string) func(func(pageList, listedPage) bool) {
	return func(yield func(pageList, listedPage) bool) {
		for _, l := range s.lists {
			for _, p := range l.Pages {
				if l.Computer != s.me && p.Line.ID(s.marks) == id && !yield(l, p) {
					return
				}
			}
		}
	}
}

// whose is the computer that has a page at id, by its name.
func (s *pagesSync) whose(id string) string {
	for l := range s.rows(id) {
		return l.Name
	}
	return ""
}

// take brings the page at id, or its newer versions, here.
func (s *pagesSync) take(ctx context.Context, id string, l artifact.Line) {
	key := l.Prints[len(l.Prints)-1]
	meta, gaps := artifact.PageMeta{}, map[string]bool{}
	for _, list := range s.lists { // this computer's old one too
		for _, p := range list.Pages {
			if p.Line.ID(s.marks) != id {
				continue
			}
			if meta == (artifact.PageMeta{}) || p.Meta.Newer(meta) {
				meta = p.Meta
			}
			for _, g := range p.Gaps {
				gaps[g] = true
			}
		}
	}
	if was, ok := s.Tried[key]; ok && !s.force && time.Since(was.At) < pagesRetry {
		s.failed(meta.Title, errors.New(was.Why))
		return
	}
	_, err := artifact.TakePage(ctx, id, l, gaps, meta, func(ctx context.Context, print string) (v artifact.CarriedVersion, err error) {
		if s.late() {
			return v, errLater
		}
		f := print + pageExt
		sealed, err := s.fs.in(pageFolder(print)).read(ctx, f)
		if err != nil {
			return v, err
		}
		b, err := unseal(sealed, s.c.Passphrase)
		if err == nil {
			err = json.Unmarshal(b, &v)
		}
		if err != nil {
			return v, fmt.Errorf("reading %s: %w", f, err)
		}
		if v.Parts > 0 {
			if err := v.TakeParts(print, func(i int) ([]byte, error) { return s.part(ctx, print, i, v.Parts) }); err != nil {
				return v, err
			}
		}
		if !s.Put[print] {
			s.Put[print] = false
		}
		s.moved++
		return v, nil
	})
	if errors.Is(err, errLater) {
		s.Say.Left++
		return
	}
	if err = s.changed(err); err == nil {
		delete(s.Tried, key)
		return
	}
	if ctx.Err() != nil {
		return
	}
	if s.Tried == nil {
		s.Tried = map[string]triedPage{}
	}
	s.Tried[key] = triedPage{At: time.Now().UTC().Truncate(time.Second), Why: err.Error()}
	s.failed(meta.Title, err)
}

// part is part i of the n of the version print, off the server.
func (s *pagesSync) part(ctx context.Context, print string, i, n int) ([]byte, error) {
	if s.late() {
		return nil, errLater
	}
	f := partFile(print, i, n)
	sealed, err := s.fs.in(pageFolder(print)).read(ctx, f)
	if err != nil {
		return nil, err
	}
	b, err := unseal(sealed, s.c.Passphrase)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", f, err)
	}
	s.moved++
	return b, nil
}

// describe gives the pages here the newest title and the like that a list
// has, and notes which computer has the data of one that has none here.
func (s *pagesSync) describe(here []artifact.PageHere) error {
	for i := range here {
		h := &here[i]
		if h.Line.ID(s.marks) != h.ID { // yet to move: another page's rows
			continue
		}
		meta, at := h.Meta, ""
		for l, p := range s.rows(h.ID) {
			if p.Meta.Newer(meta) {
				meta = p.Meta
			}
			if p.Data && at == "" && !h.Data {
				at = l.Name
			}
		}
		if meta != h.Meta {
			if err := s.changed(artifact.TakeMeta(h.ID, meta)); err != nil {
				return err
			}
			h.Meta = meta
		}
		if at == "" && s.unread && !h.Data {
			at = h.DataAt // the list that said so may be the one not read
		}
		if at != h.DataAt {
			if err := s.changed(artifact.PageDataAt(h.ID, at)); err != nil {
				return err
			}
		}
	}
	return nil
}

// notHere keeps the pages removed here while this computer follows the
// server from being said to be, by a list it puts once it doesn't.
func (s *pagesSync) notHere() {
	for _, g := range s.gone {
		if !slices.ContainsFunc(s.lists, func(l pageList) bool { return hasLine(l.Gone, g) }) && !hasLine(s.NotHere, g) {
			s.NotHere = append(s.NotHere, g)
		}
	}
}

func sameLine(a, b artifact.Line) bool { return a.Of == b.Of && slices.Equal(a.Prints, b.Prints) }

func hasLine(ls []artifact.Line, l artifact.Line) bool {
	return slices.ContainsFunc(ls, func(g artifact.Line) bool { return sameLine(g, l) })
}

// starts is whether l begins with every version of g.
func starts(l, g artifact.Line) bool {
	return l.Of == g.Of && len(g.Prints) <= len(l.Prints) && slices.Equal(g.Prints, l.Prints[:len(g.Prints)])
}

// put puts what the server lacks of the pages here, then the list that names
// them, and gives that list.
func (s *pagesSync) put(ctx context.Context, here []artifact.PageHere, listed map[string]string) (pageList, error) {
	mine := pageList{Computer: s.me, Name: s.name}
	// published to while the others' came in: which line keeps the address
	// is worked out again, before any of it is offered
	marks := artifact.PlanLines(lineHeres(here), s.lines(), s.gone, s.marks).Marks
	if err := artifact.KnowPages(marks, nil); err != nil {
		return mine, err
	}
	s.marks = marks
	for _, h := range here {
		if h.Kept || len(h.Prints) == 0 {
			continue
		}
		if h.Goes < len(h.Prints) {
			s.Say.TooBig = append(s.Say.TooBig, h.Meta.Title)
		}
		// without its versions that are too big it is another page's
		if h.Goes == 0 || h.Listed().ID(marks) != h.Line.ID(marks) {
			continue
		}
		n, err := s.putPage(ctx, h)
		if errors.Is(err, errLater) {
			s.Say.Left++
		} else if err = s.changed(err); err != nil {
			return mine, err
		}
		if n > h.Offered {
			// before the list goes: it may get there though its answer doesn't
			if err := artifact.OfferPage(h.ID, n); err != nil {
				if err = s.changed(err); err != nil {
					return mine, err
				}
				n = h.Offered
			}
		}
		row := listedPage{Line: artifact.Line{Of: h.Of, Prints: h.Prints[:n]}, Meta: h.Meta, Data: h.Data}
		if n == 0 || row.Line.ID(marks) != h.Line.ID(marks) {
			continue
		}
		for _, p := range row.Prints {
			if h.Gaps[p] {
				row.Gaps = append(row.Gaps, p)
			}
		}
		mine.Pages = append(mine.Pages, row)
	}
	going := map[string]bool{}
	for _, h := range here {
		for _, p := range h.Prints {
			going[p] = going[p] || !h.Gaps[p]
		}
	}
	maps.DeleteFunc(s.Parts, func(p string, _ int) bool { return !going[p] })
	var err error
	if mine.Pages, err = s.awaited(ctx, mine.Pages, here); err != nil {
		return mine, err
	}
	slices.SortFunc(mine.Pages, func(a, b listedPage) int {
		return strings.Compare(a.Of+a.Prints[len(a.Prints)-1], b.Of+b.Prints[len(b.Prints)-1])
	})
	for _, g := range s.gone {
		if !hasLine(s.NotHere, g) && !hasLine(mine.Gone, g) {
			mine.Gone = append(mine.Gone, g)
		}
	}
	slices.SortFunc(mine.Gone, func(a, b artifact.Line) int {
		return strings.Compare(a.Of+strings.Join(a.Prints, ""), b.Of+strings.Join(b.Prints, ""))
	})
	mine.Marks = slices.Sorted(maps.Keys(marks))

	plain, err := json.Marshal(mine)
	if err != nil {
		return mine, err
	}
	f, h := s.me+pagesExt, sum(plain)
	_, there := listed[f]
	if there && s.Sum == h || !there && len(mine.Pages)+len(mine.Gone)+len(mine.Marks) == 0 {
		return mine, nil
	}
	b, err := sealedJSON(mine, s.c.Passphrase)
	if err != nil {
		return mine, err
	}
	if err := s.fs.in(pagesLists).write(ctx, f, b); err != nil {
		return mine, err
	}
	s.Sum = h
	return mine, nil
}

// awaited is pages, the ones of here to be listed, with what this computer's
// list on the server names and here lacks though nobody removed it: the
// store was lost or damaged, or an older one put back, and it is yet to come
// in again. In no list its files would leave the server. One without its
// files there never comes.
func (s *pagesSync) awaited(ctx context.Context, pages []listedPage, here []artifact.PageHere) ([]listedPage, error) {
	var own []listedPage
	var lines []artifact.Line
	for _, l := range s.lists {
		if l.Computer == s.me {
			own = l.Pages
		}
	}
	for _, p := range own {
		lines = append(lines, p.Line)
	}
	take := artifact.PlanLines(lineHeres(here), lines, s.gone, s.marks).Take
	for _, p := range own {
		id := p.Line.ID(s.marks)
		if !sameLine(take[id], p.Line) {
			continue
		}
		whole := true
		for _, v := range p.Prints {
			if slices.Contains(p.Gaps, v) {
				continue
			}
			names, err := s.folder(ctx, pageFolder(v))
			if err != nil {
				return nil, err
			}
			if !versionsIn(names)[v].whole() {
				whole = false
				break
			}
		}
		if !whole {
			continue
		}
		if i := slices.IndexFunc(pages, func(l listedPage) bool { return l.Line.ID(s.marks) == id }); i >= 0 {
			pages[i].Line, pages[i].Gaps = p.Line, p.Gaps
		} else {
			pages = append(pages, p)
		}
	}
	return pages, nil
}

// putPage sees that the versions of h are on the server, first to last, and
// is how many of them can be named: all, or the ones before what stopped it.
func (s *pagesSync) putPage(ctx context.Context, h artifact.PageHere) (n int, err error) {
	line := h.Listed()
	if _, ok := s.Put[line.Prints[len(line.Prints)-1]]; !ok && slices.ContainsFunc(s.gone, func(g artifact.Line) bool { return starts(line, g) }) {
		// it is back, with files that were nobody's meanwhile
		for _, p := range line.Prints {
			if s.Put[p] {
				s.Put[p] = false
			}
		}
	}
	for i, p := range line.Prints {
		if h.Gaps[p] {
			continue
		}
		if err := s.putVersion(ctx, h.ID, p); err != nil {
			return n, err
		}
		n = i + 1
	}
	return n, nil
}

func (s *pagesSync) putVersion(ctx context.Context, id, print string) error {
	sure, there := s.Put[print]
	if sure {
		return nil
	}
	f, fs := print+pageExt, s.fs.in(pageFolder(print))
	if there {
		names, err := s.folder(ctx, pageFolder(print))
		if err != nil {
			return err
		}
		if versionsIn(names)[print].whole() {
			s.Put[print] = true
			return nil
		}
	}
	if s.late() {
		return errLater
	}
	v, err := artifact.VersionFile(id, print)
	if err != nil {
		return err
	}
	if v.Parts > 0 {
		if err := s.putParts(ctx, id, print, v.Parts); err != nil {
			return err
		}
	}
	b, err := sealedJSON(v, s.c.Passphrase)
	if err != nil {
		return err
	}
	if err := fs.write(ctx, f, b); err != nil {
		return err
	}
	s.Put[print] = true
	delete(s.Parts, print)
	s.moved++
	return nil
}

// putParts puts the n parts of the version print, but for the ones an
// earlier round did.
func (s *pagesSync) putParts(ctx context.Context, id, print string, n int) error {
	did, names := s.Parts[print], map[string]string{}
	if did > 0 {
		var err error
		if names, err = s.folder(ctx, pageFolder(print)); err != nil {
			return err
		}
	}
	for i := range n {
		f := partFile(print, i, n)
		if _, there := names[f]; there && i < did {
			continue
		}
		if s.late() {
			return errLater
		}
		b, err := artifact.VersionPart(id, print, i)
		if err != nil {
			return err
		}
		if b, err = sealedBytes(b, s.c.Passphrase); err != nil {
			return err
		}
		if err := s.fs.in(pageFolder(print)).write(ctx, f, b); err != nil {
			return err
		}
		if s.Parts == nil {
			s.Parts = map[string]int{}
		}
		s.Parts[print] = max(s.Parts[print], i+1)
		s.moved++
	}
	return nil
}

// folder are the files of a version folder, listed once a round.
func (s *pagesSync) folder(ctx context.Context, f sub) (map[string]string, error) {
	if names, ok := s.folders[f]; ok {
		return names, nil
	}
	names, err := s.fs.in(f).list(ctx)
	if err != nil {
		return nil, err
	}
	if s.folders == nil {
		s.folders = map[sub]map[string]string{}
	}
	s.folders[f] = names
	return names, nil
}

// needed are the versions lists name, but for the ones of a page that is
// removed: a computer that still has it has its files itself.
func (s *pagesSync) needed(lists []pageList) map[string]bool {
	need := map[string]bool{}
	for _, l := range lists {
		for _, p := range l.Pages {
			if slices.ContainsFunc(s.gone, func(g artifact.Line) bool { return starts(g, p.Line) }) {
				continue
			}
			for _, v := range p.Prints {
				if !slices.Contains(p.Gaps, v) {
					need[v] = true
				}
			}
		}
	}
	return need
}

func (s *pagesSync) others() []pageList {
	return slices.DeleteFunc(slices.Clone(s.lists), func(l pageList) bool { return l.Computer == s.me })
}

// sweep looks through the files on the server: takes off the ones no list
// has needed for pagesKept, and has the next sync put the ones this
// computer's list, mine, names and that aren't there.
func (s *pagesSync) sweep(ctx context.Context, mine pageList) error {
	need := s.needed(append(s.others(), mine))
	now, found := time.Now().UTC().Truncate(time.Second), map[string]time.Time{}
	s.folders = nil // a file put since it was listed is there
	files, err := s.files(ctx)
	if err != nil {
		return err
	}
	for p, f := range files {
		if need[p] || s.Parts[p] > 0 {
			continue
		}
		since, was := s.Unneeded[p]
		if !was {
			since = now
		}
		kept := pagesKept
		if !f.page {
			kept = partsKept
		}
		if !was || now.Sub(since) < kept {
			found[p] = since
			continue
		}
		if err := s.takeOff(ctx, p, f); err != nil {
			return err
		}
		delete(s.Put, p)
	}
	for p := range s.needed([]pageList{mine}) {
		if !files[p].whole() {
			delete(s.Put, p)
			s.More = true
		}
	}
	s.Unneeded, s.Swept = found, now
	return nil
}

// versionFiles are what a folder has of a version: its own file, and its
// parts by how many they are to be.
type versionFiles struct {
	page  bool
	parts map[int][]string
}

// whole is whether the version can be read: its own file is put last, so
// parts are missing beside it only once the server lost some.
func (v versionFiles) whole() bool {
	if !v.page || len(v.parts) == 0 {
		return v.page
	}
	for n, fs := range v.parts {
		if len(fs) == n {
			return true
		}
	}
	return false
}

// versionsIn are the versions among the files names of a folder, by print.
func versionsIn(names map[string]string) map[string]versionFiles {
	out := map[string]versionFiles{}
	for f := range names {
		if p, ok := strings.CutSuffix(f, pageExt); ok && artifact.ValidPrint(p) {
			v := out[p]
			v.page = true
			out[p] = v
		} else if p, n, ok := partOf(f); ok {
			v := out[p]
			if v.parts == nil {
				v.parts = map[int][]string{}
			}
			v.parts[n] = append(v.parts[n], f)
			out[p] = v
		}
	}
	return out
}

// takeOff takes the files v of the version print off the server, its own
// first: without its parts it couldn't be read.
func (s *pagesSync) takeOff(ctx context.Context, print string, v versionFiles) error {
	fs := s.fs.in(pageFolder(print))
	if v.page {
		if err := fs.remove(ctx, print+pageExt); err != nil {
			return err
		}
	}
	for _, n := range slices.Sorted(maps.Keys(v.parts)) {
		for _, f := range slices.Sorted(slices.Values(v.parts[n])) {
			if err := fs.remove(ctx, f); err != nil {
				return err
			}
		}
	}
	return nil
}

// files are the versions on the server.
func (s *pagesSync) files(ctx context.Context) (map[string]versionFiles, error) {
	out := map[string]versionFiles{}
	for _, c := range pageLetters {
		names, err := s.folder(ctx, sub("artifacts/"+string(c)))
		if err != nil {
			return nil, err
		}
		maps.Copy(out, versionsIn(names))
	}
	return out, nil
}

// leave takes this computer's list off the server, and the files no other
// computer's list needs, once Pages is turned off here.
func (s *pagesSync) leave(ctx context.Context) error {
	if !s.c.FollowServer {
		lists := s.fs.in(pagesLists)
		listed, err := lists.list(ctx)
		if err != nil {
			return err
		}
		if err := s.read(ctx, listed); err != nil {
			return err
		}
		for _, l := range s.lists {
			s.know(l.Gone)
		}
		f := s.me + pagesExt
		if _, there := listed[f]; there {
			if err := lists.remove(ctx, f); err != nil {
				return err
			}
		}
		if !s.unread {
			need := s.needed(s.others())
			files, err := s.files(ctx)
			if err != nil {
				return err
			}
			last := len(s.others()) == 0 // what others left goes too
			for _, p := range slices.Sorted(maps.Keys(files)) {
				if _, put := s.Put[p]; need[p] || !last && !put && s.Parts[p] == 0 {
					continue
				}
				if err := s.takeOff(ctx, p, files[p]); err != nil {
					return err
				}
			}
		}
	}
	_, _, err := artifact.CarryPages(false)
	return err
}
