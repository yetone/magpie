package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/beat"
	"github.com/yetone/magpie/internal/desktopdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// When Claude Desktop's two lists of sessions are kept the same
// (claudedesktop_sessions.go has what of them is).
//
// Desktop reads a list as it starts and writes its own copy back, so only
// the list of a side no Desktop runs on is written. With one Claude Desktop
// one of the two always is: it follows the other while that one is used
// (KeepDesktopSessions), and both are brought up to date between a
// Restart's quit and open (desktopSessionsQuit). Which side is open is
// looked at right before each record is written, never remembered, and
// where it can't be told nothing is written.
//
// What magpie writes can be taken back (UndoDesktopSessions): the record
// that was there is kept once, in magpie's own folder, as long as the one
// in its place is still as magpie wrote it. So there is at most one backup
// for each record in the lists.

// deskSide is one of Desktop's two: its name in magpie's own files, and its
// userData.
type deskSide struct{ key, root string }

// deskPlaces is where the lists are on this computer, and the rest of what
// keeping them the same reads and writes.
type deskPlaces struct {
	sides    [2]deskSide
	projects []string // Claude Code's folders of conversations
	own      string   // magpie's folder for the ledger and the backups
}

// deskManaged says an organization manages this computer's Desktop, by the
// preferences it reads for that (20.12914.0's index.pre.js). One whose
// user can't be told is taken for managed.
func deskManaged() bool {
	user := osUser()
	const plist = "com.anthropic.claudefordesktop.plist"
	return user == "" || slices.ContainsFunc([]string{"/Library/Managed Preferences/" + plist, "/Library/Managed Preferences/" + user + "/" + plist}, func(f string) bool {
		_, err := codexLook(f)
		return !errors.Is(err, fs.ErrNotExist)
	})
}

// deskPlacesHere are those of this computer; false where the lists aren't
// kept the same: only on a Mac, and not for a Desktop an organization
// manages.
func deskPlacesHere() (deskPlaces, bool) {
	home, err := os.UserHomeDir()
	if err != nil || desktopdir.OS != "darwin" || deskManaged() {
		return deskPlaces{}, false
	}
	d := desktopdir.Find(desktopdir.OS, home, appdir.Getenv)
	p := deskPlaces{
		sides:    [2]deskSide{{"anthropic", d.Data}, {"magpie", d.ThreeP}},
		projects: []string{filepath.Join(home, ".claude", "projects")},
		own:      filepath.Join(filepath.Dir(provider.Path()), "desktop-sessions"),
	}
	if dir := filepath.Join(appdir.ClaudeDir(), "projects"); dir != p.projects[0] {
		p.projects = append(p.projects, dir)
	}
	return p, true
}

// errDeskOpen is a look that couldn't tell on which folder a Desktop runs.
var errDeskOpen = errors.New("can't tell which folder Claude Desktop is running on")

// deskOpen is the userData of each Claude Desktop of this user's running
// now; a var for tests. An error says it can't be told, never that none
// runs.
var deskOpen = func() ([]string, error) {
	ps, err := proc.Programs("Claude")
	if err != nil {
		return nil, err
	}
	return deskOpenIn(ps)
}

// deskOpenIn reads that from a listing. Desktop's main process, Claude,
// names its folder only when it was started with one; the helpers it
// starts, Claude Helper and its kinds, always do (Chromium gives each
// --user-data-dir), on magpie Claude-3p. One just started has none yet, and
// can't be told. A script run on Desktop's executable as Node, as its
// extensions' servers are, has neither and is no Desktop.
func deskOpenIn(ps []proc.Program) ([]string, error) {
	var out []string
	told := map[int]bool{} // what started a helper
	for _, p := range ps {
		if dir := deskUserData(p.Args); dir != "" && strings.HasPrefix(p.Name, "Claude Helper") {
			told[p.PPID] = true
			if !slices.Contains(out, dir) {
				out = append(out, dir)
			}
		}
	}
	for _, p := range ps {
		if p.Name != "Claude" || told[p.PID] {
			continue
		}
		if dir := deskUserData(p.Args); dir != "" {
			out = append(out, dir)
		} else if !deskScript(p.Args) {
			return nil, errDeskOpen
		}
	}
	return out, nil
}

// deskScript says a command line names a script for Node.
func deskScript(args string) bool {
	return slices.ContainsFunc(strings.Fields(args), func(f string) bool {
		return strings.HasSuffix(f, ".js") || strings.HasSuffix(f, ".cjs") || strings.HasSuffix(f, ".mjs")
	})
}

// deskUserData is the folder a command line's --user-data-dir names, which
// may have spaces in it; "" for none.
func deskUserData(args string) string {
	_, v, ok := strings.Cut(args, " --user-data-dir=")
	if !ok {
		return ""
	}
	v, _, _ = strings.Cut(v, " --")
	return strings.TrimSpace(v)
}

// openIn says one of dirs is the side's own folder, however it is written.
func (s deskSide) openIn(dirs []string) bool {
	mine, err := os.Stat(s.root)
	return slices.ContainsFunc(dirs, func(d string) bool {
		if filepath.Clean(d) == filepath.Clean(s.root) {
			return true
		}
		fi, e := os.Stat(d)
		return err == nil && e == nil && os.SameFile(fi, mine)
	})
}

// deskLedger is what magpie keeps of the lists, in its own folder.
type deskLedger struct {
	// Agreed is what two lists were alike in, by the two (another Anthropic
	// account's is another list).
	Agreed map[string]deskAgreed `json:"agreed,omitempty"`
	// Wrote is each record magpie wrote that is still as it wrote it, by
	// its side and its path there.
	Wrote map[string]deskWrote `json:"wrote,omitempty"`
	// Stopped is the file or folder the last round stopped at, "" when it
	// went through.
	Stopped string `json:"stopped,omitempty"`
}

// deskAgreed is, for each record both lists have had, by name, a digest of
// its deskTurn and of each of its deskGroups as both last had it, so the
// side that changed one since is told. A record one list lacks now was
// deleted there.
type deskAgreed map[string]map[string]string

// deskPair names two lists in the ledger.
func deskPair(lists [2]*deskList) string {
	return lists[0].dir + "\n" + lists[1].dir
}

// deskWrote is a record magpie wrote.
type deskWrote struct {
	// Sum is the digest of the record as magpie wrote it, and Was of the
	// one before that, "" for none: a write this was noted for and that
	// was never made left that one.
	Sum string `json:"sum"`
	Was string `json:"was,omitempty"`
	// Kept is the backup's name, of the record as Desktop had it; "" for
	// one magpie added.
	Kept string `json:"kept,omitempty"`
}

func (w deskWrote) still(sum string) bool { return sum == w.Sum || sum == w.Was }

func (p deskPlaces) ledger() string { return filepath.Join(p.own, "ledger.json") }

// readDeskLedger is the ledger at path; none yet is an empty one, and one
// that can't be read or parsed is an error: what magpie wrote and what
// was agreed are unknown then, so nothing is written.
func readDeskLedger(path string) (*deskLedger, error) {
	l := &deskLedger{}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, l)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, &deskUnread{path, err}
	}
	if l.Wrote == nil {
		l.Wrote = map[string]deskWrote{}
	}
	return l, nil
}

// save writes the ledger. A backup it no longer names goes only then, so
// one a ledger on disk names is there, whenever magpie ends.
func (l *deskLedger) save(p deskPlaces) error {
	b, err := json.Marshal(l)
	if err == nil {
		err = edit.WritePrivate(p.ledger(), b)
	}
	if err == nil {
		l.sweep(p)
	}
	return err
}

// sweep removes the backups the ledger doesn't name.
func (l *deskLedger) sweep(p deskPlaces) {
	named := map[string]bool{filepath.Base(p.ledger()): true}
	for _, w := range l.Wrote {
		named[w.Kept] = true
	}
	files, _ := os.ReadDir(p.own)
	for _, f := range files {
		if name := f.Name(); strings.HasSuffix(name, ".json") && !named[name] {
			_ = os.Remove(filepath.Join(p.own, name))
		}
	}
}

// settle takes what the lists are now into the ledger: what both have
// alike is agreed, and a record of magpie's that Desktop has written since,
// or that is gone, is Desktop's own again, its backup no longer needed.
func (l *deskLedger) settle(p deskPlaces, lists [2]*deskList) {
	before, agreed := l.Agreed[deskPair(lists)], deskAgreed{}
	for name, was := range before {
		if lists[0].recs[name] != nil || lists[1].recs[name] != nil {
			agreed[name] = was
		}
	}
	for name, a := range lists[0].recs {
		b := lists[1].recs[name]
		if b == nil {
			continue
		}
		at := map[string]string{}
		for _, g := range append([]deskGroup{deskTurn}, deskGroups...) {
			if d := g.of(a); d == g.of(b) {
				at[g.name] = d
			} else if d := before[name][g.name]; d != "" {
				at[g.name] = d
			}
		}
		agreed[name] = at
	}
	if l.Agreed == nil {
		l.Agreed = map[string]deskAgreed{}
	}
	if l.Agreed[deskPair(lists)] = agreed; len(agreed) == 0 {
		delete(l.Agreed, deskPair(lists))
	}
	for key, w := range l.Wrote {
		for i, s := range p.sides {
			rel, mine := strings.CutPrefix(key, s.key+"/")
			if !mine || filepath.Dir(filepath.Join(s.root, rel)) != lists[i].dir {
				continue // another account's list, not read now
			}
			if r := lists[i].recs[filepath.Base(rel)]; r == nil || !w.still(r.sum) {
				delete(l.Wrote, key)
			}
		}
	}
}

// deskKeeper keeps the lists the same, a round at a time.
type deskKeeper struct {
	busy chan struct{} // held by whoever reads or writes the lists
	wake chan struct{}
	// what the last round left, for step to tell that nothing changed
	last    string
	waiting bool // changes wait for an open side to close
	again   time.Time
	said    string // the last error logged
	// what was read before, by path
	recs  map[string]deskSeen
	tied  map[string]deskJudged
	convs map[string]string // conversations by id, as of convsAt
	// when convs was read
	convsAt time.Time
}

type deskSeen struct {
	mod  time.Time
	size int64
	r    *deskRecord
}

// deskJudged is deskTied's answer for a conversation as long as it was.
type deskJudged struct {
	size int64
	org  string
	tied bool
}

var desk = newDeskKeeper()

func newDeskKeeper() *deskKeeper {
	return &deskKeeper{
		busy: make(chan struct{}, 1), wake: make(chan struct{}, 1),
		recs: map[string]deskSeen{}, tied: map[string]deskJudged{},
	}
}

// take has the lists to itself, among magpies too, until ctx ends.
func (k *deskKeeper) take(ctx context.Context, p deskPlaces) (give func(), err error) {
	select {
	case k.busy <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	unlock, held := filelock.Lock(filepath.Join(p.own, "lock"), filelock.Wait)
	give = func() { unlock(); <-k.busy }
	if !held {
		give()
		return nil, errors.New("another magpie is at Claude Desktop's sessions")
	}
	return give, nil
}

// known is readDeskList's: a record not changed since it was read.
func (k *deskKeeper) known(path string, fi fs.FileInfo) *deskRecord {
	if s, ok := k.recs[path]; ok && s.size == fi.Size() && s.mod.Equal(fi.ModTime()) {
		return s.r
	}
	return nil
}

// read is readDeskList with what it read kept for the next round.
func (k *deskKeeper) read(root string) (*deskList, error) {
	l, err := readDeskList(root, k.known)
	if err != nil {
		return nil, err
	}
	for name, r := range l.recs {
		path := filepath.Join(l.dir, name)
		if s, ok := k.recs[path]; ok && s.r == r {
			continue
		}
		// kept with the time the file has after it was read: one written
		// since is read again
		if fi, err := os.Stat(path); err == nil && time.Since(fi.ModTime()) > 2*time.Second {
			k.recs[path] = deskSeen{fi.ModTime(), fi.Size(), r}
		}
	}
	maps.DeleteFunc(k.recs, func(path string, _ deskSeen) bool {
		return filepath.Dir(path) == l.dir && l.recs[filepath.Base(path)] == nil
	})
	return l, nil
}

// conversation is the file of a record's conversation, "" for none here.
func (k *deskKeeper) conversation(p deskPlaces, r *deskRecord) string {
	isFile := func(path string) bool {
		fi, err := os.Stat(path)
		return err == nil && fi.Mode().IsRegular()
	}
	for _, dir := range p.projects {
		if f := deskTranscriptPath(dir, r); isFile(f) {
			return f
		}
	}
	// in another folder: a long one's name is cut, and a session moves. One
	// list of them all serves every record without one for a minute
	if time.Since(k.convsAt) > time.Minute {
		k.convs, k.convsAt = map[string]string{}, time.Now()
		for _, dir := range p.projects {
			all, _ := filepath.Glob(filepath.Join(dir, "*", "*.jsonl"))
			for _, f := range all {
				k.convs[strings.TrimSuffix(filepath.Base(f), ".jsonl")] = f
			}
		}
	}
	if f := k.convs[r.text("cliSessionId")]; f != "" && isFile(f) {
		return f
	}
	return ""
}

// free judges conversations for deskPlan. A tied one stays so, and a free
// one is read again only once it has grown.
func (k *deskKeeper) free(ctx context.Context, p deskPlaces) func(r *deskRecord, org string) (bool, error) {
	return func(r *deskRecord, org string) (bool, error) {
		path := k.conversation(p, r)
		fi, err := os.Stat(path)
		if err != nil {
			return false, nil // none here to go on with
		}
		if j, ok := k.tied[path]; ok && j.org == org && (j.tied || j.size == fi.Size()) {
			return !j.tied, nil
		}
		tied, err := deskTied(ctx, path, org)
		switch {
		case ctx.Err() != nil:
			return false, ctx.Err()
		case err != nil:
			return false, &deskUnread{path, err}
		}
		k.tied[path] = deskJudged{fi.Size(), org, tied}
		return !tied, nil
	}
}

// round brings the lists of the sides no Desktop runs on up to the other's.
// Everything is read and planned before the first write, so a record or a
// folder magpie can't go by stops it with nothing written. waiting says
// changes are left for a side that is open.
func (k *deskKeeper) round(ctx context.Context, p deskPlaces) (waiting bool, err error) {
	give, err := k.take(ctx, p)
	if err != nil {
		return true, err
	}
	defer give()
	if !settings.Ref().DesktopSessions {
		return false, nil // turned off while it waited
	}
	led, err := readDeskLedger(p.ledger())
	if err != nil {
		return false, err
	}
	was, _ := json.Marshal(led)
	defer func() {
		led.Stopped = ""
		if u := (*deskUnread)(nil); errors.As(err, &u) {
			led.Stopped = u.path
		}
		if now, _ := json.Marshal(led); string(now) != string(was) {
			err = errors.Join(err, led.save(p))
		}
	}()
	var lists [2]*deskList
	for i, s := range p.sides {
		if lists[i], err = k.read(s.root); err != nil {
			return false, err
		}
	}
	var plans [2][]*deskChange
	for i := range p.sides {
		if plans[i], err = deskPlan(lists[1-i], lists[i], led.Agreed[deskPair(lists)], k.free(ctx, p), time.Now()); err != nil {
			return false, err
		}
	}
	led.settle(p, lists)
	for i, s := range p.sides {
		if len(plans[i]) == 0 {
			continue
		}
		left, err := deskWrite(ctx, p, s, lists[i], plans[i], led)
		if err != nil {
			return true, err
		}
		waiting = waiting || left
	}
	led.settle(p, lists)
	return waiting, nil
}

// deskWrite writes the changes to a side's list. left says some are still to
// be made: the side is open, or it can't be told, now or by the time of
// one of them.
func deskWrite(ctx context.Context, p deskPlaces, s deskSide, l *deskList, changes []*deskChange, led *deskLedger) (left bool, err error) {
	closed := func() bool {
		dirs, err := deskOpen()
		return err == nil && !s.openIn(dirs)
	}
	if !closed() {
		return true, nil
	}
	type write struct {
		c         *deskChange
		key, path string
		data      []byte
		r         *deskRecord
		note      deskWrote
		before    deskWrote
		had       bool
	}
	var todo []write
	for _, c := range changes {
		w := write{c: c, path: filepath.Join(l.dir, c.name)}
		rel, err := filepath.Rel(s.root, w.path)
		if err != nil {
			return true, err
		}
		w.key = s.key + "/" + rel
		b, ok := deskAsPlanned(w.path, c)
		if !ok {
			left = true // written since it was read: for the next round
			continue
		}
		if w.data, err = c.bytes(b); err != nil {
			return true, &deskUnread{w.path, err}
		}
		if w.r, err = readDeskRecord(c.name, w.data); err != nil {
			return true, fmt.Errorf("%s as it was to be written: %w", c.name, err)
		}
		w.note.Sum = w.r.sum
		if w.before, w.had = led.Wrote[w.key]; w.had {
			w.note.Kept = w.before.Kept
		}
		if c.have != nil {
			if w.note.Was = c.have.sum; !w.had {
				w.note.Kept = strings.ReplaceAll(w.key, string(filepath.Separator), "_")
				if err := edit.WritePrivate(filepath.Join(p.own, w.note.Kept), b); err != nil {
					return true, err
				}
			}
		}
		todo = append(todo, w)
	}
	if len(todo) == 0 {
		return left, nil
	}
	// noted before any is written, with the records they replace kept: a
	// magpie that ends in between leaves nothing that can't be undone
	for _, w := range todo {
		led.Wrote[w.key] = w.note
	}
	if err := led.save(p); err != nil {
		return true, err
	}
	n, stop := 0, false
	for _, w := range todo {
		if stop = stop || ctx.Err() != nil || !closed(); !stop {
			if _, ok := deskAsPlanned(w.path, w.c); ok {
				if err = edit.WriteNewPrivate(w.path, w.data); err == nil {
					l.recs[w.c.name] = w.r
					n++
					continue
				}
				stop = true
			}
		}
		// not made: the ledger has what it had of it
		left = true
		if w.had {
			led.Wrote[w.key] = w.before
		} else {
			delete(led.Wrote, w.key)
		}
	}
	if n > 0 {
		log.Printf("claude desktop: sessions brought up to date in its %s list: %d", s.key, n)
	}
	return left, err
}

// deskAsPlanned reads the record a change is to, false when it isn't as it
// was planned on any more.
func deskAsPlanned(path string, c *deskChange) ([]byte, bool) {
	b, err := os.ReadFile(path)
	if c.have == nil {
		return nil, errors.Is(err, fs.ErrNotExist)
	}
	return b, err == nil && deskSum(b) == c.have.sum
}

// mark names the lists as they are: Desktop puts each record in place with
// a rename, which changes its folder's time.
func (p deskPlaces) mark() string {
	var b strings.Builder
	note := func(dir string) {
		if fi, err := os.Stat(dir); err == nil {
			fmt.Fprintf(&b, "%s %d;", dir, fi.ModTime().UnixNano())
		} else if !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(&b, "%s %v;", dir, err)
		}
	}
	for _, s := range p.sides {
		store := filepath.Join(s.root, deskStore)
		note(store)
		accounts, _ := deskFolders(store)
		for _, a := range accounts {
			note(a)
			orgs, _ := deskFolders(a)
			for _, o := range orgs {
				note(o)
			}
		}
	}
	return b.String()
}

// deskEvery is how often a change is looked for, and deskQuitMost how long
// a Restart waits for the lists before it opens Desktop again.
const (
	deskEvery    = 5 * time.Second
	deskQuitMost = 10 * time.Second
)

// deskAgain is how long after a round that stopped the next is tried with
// nothing changed; a var for tests.
var deskAgain = time.Minute

// KeepDesktopSessions keeps Claude Desktop's two lists of sessions the same
// while the user has that on.
func KeepDesktopSessions(ctx context.Context) {
	if desktopdir.OS != "darwin" {
		return
	}
	for {
		desk.step(ctx)
		select {
		case <-ctx.Done():
			return
		case <-desk.wake:
		case <-beat.Next(deskEvery):
		}
	}
}

// step is one look: a round when a list changed since the last, or a side
// its changes wait for was opened or closed.
func (k *deskKeeper) step(ctx context.Context) {
	if !settings.Ref().DesktopSessions || desktopIsolatedOn() {
		k.last = ""
		return
	}
	p, ok := deskPlacesHere()
	if !ok {
		return
	}
	now := p.mark()
	var open error
	if k.waiting {
		dirs, err := deskOpen()
		now, open = now+fmt.Sprint(dirs, err), err
	}
	if now == k.last && (k.again.IsZero() || time.Now().Before(k.again)) {
		return
	}
	var err error
	k.waiting, err = k.round(ctx, p)
	// as they were before it: what changed meanwhile, its own writes too, is looked at again
	k.last, k.again = now, time.Time{}
	if err != nil {
		k.again = time.Now().Add(deskAgain) // what stopped it may go with no folder's time changed
	}
	k.say(errors.Join(err, open))
}

func (k *deskKeeper) say(err error) {
	said := ""
	if err != nil {
		said = err.Error()
	}
	if said != "" && said != k.said {
		log.Printf("claude desktop: its sessions aren't kept the same now: %v", err)
	}
	k.said = said
}

// desktopSessionsQuit brings both lists up to date once Desktop has quit
// for a Restart, before it opens on the other side or the same.
func desktopSessionsQuit() {
	if !settings.Ref().DesktopSessions || desktopIsolatedOn() {
		return
	}
	p, ok := deskPlacesHere()
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), deskQuitMost)
	defer cancel()
	if _, err := desk.round(ctx, p); err != nil {
		log.Printf("claude desktop: its sessions between its quit and open: %v", err)
	}
}

// DesktopSessions is the switch that keeps Claude Desktop's two lists the
// same, as its row shows it.
type DesktopSessions struct {
	On bool `json:"on"`
	// Apart: nothing is, while Desktop on magpie is an app of its own
	Apart bool `json:"apart,omitempty"`
	// Stopped is the file or folder that stopped it, "" while it goes on
	Stopped string `json:"stopped,omitempty"`
	// Undo: there is something of magpie's to take back
	Undo bool `json:"undo,omitempty"`
}

// DesktopSessionsHere is it on this computer; false where it can't be.
func DesktopSessionsHere() (DesktopSessions, bool) {
	p, ok := deskPlacesHere()
	if !ok || !settings.Ref().DesktopSessions {
		return DesktopSessions{}, ok
	}
	out := DesktopSessions{On: true, Apart: desktopIsolatedOn()}
	led, err := filememo.Read("desktop-sessions", p.ledger(), func(b []byte) (deskLedger, error) {
		var l deskLedger
		return l, json.Unmarshal(b, &l)
	})
	switch {
	case err == nil:
		out.Stopped, out.Undo = led.Stopped, len(led.Wrote) > 0
	case !errors.Is(err, fs.ErrNotExist):
		out.Stopped = p.ledger()
	}
	if home, err := os.UserHomeDir(); err == nil && out.Stopped != "" {
		if rel, ok := strings.CutPrefix(out.Stopped, home+string(filepath.Separator)); ok {
			out.Stopped = filepath.Join("~", rel)
		}
	}
	return out, true
}

// SetDesktopSessions turns it on or off. Off, the lists stay as they are.
func SetDesktopSessions(on bool) error {
	if _, ok := deskPlacesHere(); on && !ok {
		return ErrDesktopSessionsOS
	}
	if err := settings.Edit(func(s *settings.Settings) error { s.DesktopSessions = on; return nil }); err != nil {
		return err
	}
	select {
	case desk.wake <- struct{}{}:
	default:
	}
	return nil
}

// Why the switch can't be turned on, or what it wrote not taken back now.
var (
	ErrDesktopSessionsOS   = errors.New("Claude Desktop's sessions are kept the same on macOS only, and not where an organization manages it")
	ErrDesktopSessionsOpen = errors.New("Quit Claude Desktop first: it writes its list of sessions back while it runs")
)

// UndoDesktopSessions turns it off and takes back what magpie wrote in both
// lists: a record it added goes, one it changed is again what it was. back
// counts those. One Desktop has written since is the user's, and stays.
// Both sides have to be closed.
func UndoDesktopSessions(ctx context.Context) (back int, err error) {
	p, ok := deskPlacesHere()
	if !ok {
		return 0, ErrDesktopSessionsOS
	}
	give, err := desk.take(ctx, p)
	if err != nil {
		return 0, err
	}
	defer give()
	closed := func(s deskSide) bool {
		dirs, err := deskOpen()
		return err == nil && !s.openIn(dirs)
	}
	if !closed(p.sides[0]) || !closed(p.sides[1]) {
		return 0, ErrDesktopSessionsOpen
	}
	led, err := readDeskLedger(p.ledger())
	if err != nil {
		return 0, err
	}
	// what both had is forgotten first: cut short, a session taken back is
	// one its list lacks when this is turned on again, not one deleted there
	led.Agreed = nil
	if err := led.save(p); err != nil {
		return 0, err
	}
	if err := settings.Edit(func(s *settings.Settings) error { s.DesktopSessions = false; return nil }); err != nil {
		return 0, err
	}
	for _, key := range slices.Sorted(maps.Keys(led.Wrote)) {
		side, rel, _ := strings.Cut(key, "/")
		i := slices.IndexFunc(p.sides[:], func(s deskSide) bool { return s.key == side })
		if i < 0 {
			continue
		}
		w, path := led.Wrote[key], filepath.Join(p.sides[i].root, rel)
		b, rerr := os.ReadFile(path)
		if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			err = errors.Join(err, rerr)
			continue
		}
		if rerr == nil && w.still(deskSum(b)) {
			if !closed(p.sides[i]) {
				err = ErrDesktopSessionsOpen
				break
			}
			switch uerr := w.undo(p, path); {
			case uerr == nil:
				back++
			case !errors.Is(uerr, fs.ErrNotExist): // its backup is gone: it stays as it is
				err = errors.Join(err, uerr)
				continue
			}
		}
		delete(led.Wrote, key)
	}
	if err != nil {
		// still on, as what is left of it shows with the switch
		on := settings.Edit(func(s *settings.Settings) error { s.DesktopSessions = true; return nil })
		return back, errors.Join(err, led.save(p), on)
	}
	if err := os.Remove(p.ledger()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return back, err
	}
	led.sweep(p)
	return back, nil
}

func (w deskWrote) undo(p deskPlaces, path string) error {
	if w.Kept == "" {
		return os.Remove(path)
	}
	b, err := os.ReadFile(filepath.Join(p.own, w.Kept))
	if err != nil {
		return err
	}
	return edit.WriteNewPrivate(path, b)
}
