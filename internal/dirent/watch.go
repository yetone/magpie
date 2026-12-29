package dirent

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/appdir"
)

// Every 15 s Sessions poll lists every Codex day folder and Claude Code
// project again, ~18k files in a few hundred folders, and those listings
// were ~70% of the poll's CPU (~115 ms a poll on a real history) while
// nothing in them had changed. A folder under a root someone Watches is
// listed again only when the system said something in it changed since
// its last listing (FSEvents on macOS), and otherwise is its last listing,
// as it was. Where there is no such watch, every Stats lists the folder.
//
// The system's word comes a moment late, so Watch waits until every
// change made before it is heard: it writes a file of its own in a new
// folder the watch covers, and the system tells changes in the order they were
// made, so once that write is heard so is every one before it. It waits
// no longer than listing the folders takes: on a busy Mac the word came
// 0.2 s to over a second late, and a Requests page waited for it twice, a
// second each, to save listings of a few ms (#11900). Until the word
// comes, every Stats lists its folder; come late, it still vouches for
// what was listed before. Anything
// the watch can't vouch for (it dropped events, a root was moved or
// replaced, a volume came or went, it hasn't started) lists again, and so
// does a listing older than listedFor, should an event never come.
var watched struct {
	sync.Mutex
	roots   []watchRoot
	seq     uint64             // counts listings begun and changes heard
	all     uint64             // seq when everything last changed
	dirty   map[string]uint64  // a folder's seq when it last changed
	at      map[uintptr]listed // a listing's seq and time, by its array
	since   uint64             // seq when the watch last started
	active  bool
	tried   map[string]bool // roots asked for
	synced  time.Time       // when every change before was last heard
	vouched int             // the number of the last probe whose write was heard
	gaveUp  int             // the number of the last probe not waited for to the end
	late    bool            // the last wait gave up, and no word has come in time since
	probe   probe
}

type watchRoot struct {
	given, real string
	dev         uint64
	fi          os.FileInfo // the folder the watch began on
}

// probe is the folder Watch writes in to know every change before is
// heard, and the wait for that write's word.
type probe struct {
	dir, real string
	dev       uint64
	n         int
	sent      []sent // the writes whose word hasn't come, the oldest first
}

// sent is a write in the probe's folder whose word may still come.
type sent struct {
	n     int
	at    time.Time // before it was written
	want  string    // the folder whose word it is
	heard chan struct{}
}

// sentKept is how many writes a word is still looked for of: a stream
// that tells nothing leaves one more at each Watch.
const sentKept = 64

type listed struct {
	seq    uint64
	when   time.Time
	newest int64 // the newest Mod of its files
}

const (
	// listedFor is how long a folder's listing is trusted without listing
	// it again, in case a change was never heard: a write to a file held
	// open is heard only when the file is closed, and Codex holds its
	// rollout open for the whole session.
	listedFor = 2 * time.Minute
	// hotFor is how long after it was written a file is asked after on
	// every read of its folder: a session being written may hold its file
	// open, and nothing is heard of it until it closes.
	hotFor = 15 * time.Minute
)

// trustFor is how long after a Watch a listing is taken as current: a
// change made since may not have been heard yet.
var trustFor = 2 * time.Second

// probeWait is how long Watch waits for its own write to be heard. After
// a wait it gave up, Watch writes and doesn't wait, until a word comes
// within it again.
var probeWait = 100 * time.Millisecond

// Watch has dir and everything under it watched for changes, where the
// system can, and waits until every change made before the call is
// heard, or for probeWait: a reader calls it before each read of dir's
// folders, and Stats of a folder in it then skips listing one that hasn't
// changed. A Stats with no Watch of its root in the last trustFor, or
// after a wait that gave up, reads its folder.
func Watch(dir string) { WatchSince(dir, Mark()) }

// Mark is the point a WatchSince waits from: every change made before it.
func Mark() int {
	watched.Lock()
	defer watched.Unlock()
	return watched.probe.n
}

// WatchSince is Watch, waiting only until every change made before mark
// is heard: a probe begun after mark, its own or another's, vouches for
// them. A Sessions poll watches each Claude Code and Codex folder in turn,
// and each Watch wrote, waited on and removed a probe of its own, ~1/6 of
// the poll's CPU (#2278); the poll marks once, and its first probe does
// for every folder after, one given up on included: the next would come
// no sooner, and its folders are listed.
func WatchSince(dir string, mark int) {
	dir = filepath.Clean(dir)
	starting.Lock()
	defer starting.Unlock()
	watched.Lock()
	tried := watched.tried[dir]
	covered := watched.active && max(watched.vouched, watched.gaveUp) > mark
	watched.Unlock()
	if tried && rootMoved(dir) {
		tried = false
	}
	if !tried {
		if !add(dir) {
			return
		}
		covered = false // a watch begun again hears only what comes after
	}
	if !covered {
		sync1()
	}
}

// rootMoved drops the watch of dir's root when the root is no longer the
// folder the watch began on, and is whether it did. FSEvents tells of a
// change in a folder under a root, not of the root itself renamed,
// removed or put back, so a tree moved in whole under the root's name is
// heard nowhere. starting is held.
func rootMoved(dir string) bool {
	watched.Lock()
	var r watchRoot
	for _, x := range watched.roots {
		if within(dir, x.given) {
			r = x
			break
		}
	}
	watched.Unlock()
	if r.fi == nil {
		return false
	}
	if fi, err := os.Stat(r.given); err == nil && os.SameFile(fi, r.fi) {
		return false
	}
	watched.Lock()
	defer watched.Unlock()
	watched.roots = slices.DeleteFunc(slices.Clone(watched.roots), func(x watchRoot) bool { return x.given == r.given })
	for d := range watched.tried {
		if within(d, r.given) {
			delete(watched.tried, d)
		}
	}
	watched.seq++
	watched.all = watched.seq
	return true
}

// starting is held while a watch is made or waited on, outside watched:
// stopping a stream waits for its word, which takes watched.
var starting sync.Mutex

// add has the watch cover dir too, and is whether dir can be watched now.
// starting is held.
func add(dir string) bool {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false // not there yet: tried again next time
	}
	fi, err := os.Stat(real)
	if err != nil {
		return false
	}
	watched.Lock()
	if watched.tried == nil {
		watched.tried = map[string]bool{}
	}
	watched.tried[dir] = true
	for _, r := range watched.roots {
		if within(dir, r.given) || within(real, r.real) {
			watched.Unlock()
			return true
		}
	}
	roots := append(slices.Clip(watched.roots), watchRoot{dir, real, devOf(fi), fi})
	p := watched.probe
	watched.active = false
	watched.Unlock()
	if p.dir == "" {
		d, err := appdir.MkdirTemp("", "magpie-watch-")
		if err != nil {
			return false
		}
		r, err := filepath.EvalSymlinks(d)
		pfi, err2 := os.Stat(d)
		if err != nil || err2 != nil {
			os.Remove(d)
			return false
		}
		p = probe{dir: d, real: r, dev: devOf(pfi)}
	}
	paths := []string{p.real}
	for _, r := range roots {
		paths = append(paths, r.real)
	}
	on := startWatch(paths)
	watched.Lock()
	defer watched.Unlock()
	watched.seq++
	watched.since, watched.all = watched.seq, watched.seq
	p.sent = nil // their word would be the stream's before
	watched.roots, watched.active, watched.probe = roots, on, p
	return true
}

// sync1 writes in the probe's folder and waits for the write to be heard,
// so every change before it is too, or gives up. starting is held.
func sync1() {
	watched.Lock()
	if !watched.active {
		watched.Unlock()
		return
	}
	// each write is in a folder of its own, so its word is known from an
	// earlier one's
	watched.probe.n++
	n := watched.probe.n
	name := strconv.Itoa(n)
	mine := sent{n, time.Now(), filepath.Join(watched.probe.real, name), make(chan struct{})}
	kept := watched.probe.sent
	watched.probe.sent = append(kept[max(0, len(kept)+1-sentKept):], mine)
	sub := filepath.Join(watched.probe.dir, name)
	wait := probeWait
	if watched.late {
		wait = 0
	}
	watched.Unlock()
	if os.Mkdir(sub, 0o700) == nil && os.WriteFile(filepath.Join(sub, "probe"), nil, 0o600) == nil && wait > 0 {
		t := time.NewTimer(wait)
		select {
		case <-mine.heard:
		case <-t.C:
		}
		t.Stop()
	}
	// the file, then its folder: RemoveAll's look, open and listing of the
	// folder were half of each wait's time, two a Sessions poll
	if os.Remove(filepath.Join(sub, "probe")) != nil || os.Remove(sub) != nil {
		os.RemoveAll(sub)
	}
	watched.Lock()
	defer watched.Unlock()
	if watched.vouched < n {
		watched.gaveUp, watched.late = n, true
	}
}

// told is the word of the probe's write s: every change before it is
// heard, and no word of an earlier write is needed. watched is held.
func told(s sent) {
	watched.vouched = max(watched.vouched, s.n)
	if s.at.After(watched.synced) {
		watched.synced = s.at
	}
	if time.Since(s.at) <= probeWait {
		watched.late = false
	}
	close(s.heard)
	watched.probe.sent = slices.DeleteFunc(watched.probe.sent, func(o sent) bool { return o.n <= s.n })
}

func within(dir, root string) bool {
	return dir == root || strings.HasPrefix(dir, root) && (strings.HasSuffix(root, string(filepath.Separator)) || dir[len(root)] == filepath.Separator)
}

// heard is the system's word that something in each folder of paths
// changed, or, with all, that anything may have.
func heard(paths []string, all bool) {
	watched.Lock()
	defer watched.Unlock()
	watched.seq++
	for _, s := range slices.Backward(watched.probe.sent) {
		if slices.Contains(paths, s.want) {
			told(s)
			break
		}
	}
	if all || len(watched.dirty) > 1<<14 {
		watched.all = watched.seq
		watched.dirty = nil
		if all {
			return
		}
	}
	if watched.dirty == nil {
		watched.dirty = map[string]uint64{}
	}
	for _, p := range paths {
		p = filepath.Clean(p)
		watched.dirty[p] = watched.seq
		for _, r := range watched.roots {
			if r.given != r.real && within(p, r.real) {
				watched.dirty[r.given+p[len(r.real):]] = watched.seq
			}
		}
	}
}

// begin is the seq of a listing of dir begun now, or 0 when dir isn't
// watched.
func begin(dir string) uint64 {
	watched.Lock()
	defer watched.Unlock()
	if !watched.active || !watchedDir(dir) {
		return 0
	}
	watched.seq++
	return watched.seq
}

func watchedDir(dir string) bool {
	for _, r := range watched.roots {
		if within(dir, r.given) || within(dir, r.real) {
			// the probe's word vouches for a change made on its own volume
			return r.dev == watched.probe.dev
		}
	}
	return false
}

// mark records l, a listing begun at seq and began, as current as of then, or, with
// seq 0, as nothing the watch vouches for. Every listing Stats makes is
// marked, so an array used again for another folder's listing, or freed
// and its address given to another, never keeps an earlier one's word:
// the address is kept, not the array.
func mark(l Listing, seq uint64, began time.Time) {
	if cap(l) == 0 {
		return
	}
	key := uintptr(unsafe.Pointer(unsafe.SliceData(l[:cap(l)])))
	watched.Lock()
	defer watched.Unlock()
	if seq == 0 {
		delete(watched.at, key)
		return
	}
	if watched.at == nil || len(watched.at) > 1<<14 {
		watched.at = map[uintptr]listed{}
	}
	var newest int64
	for _, e := range l {
		if e.Mode == 0 {
			newest = max(newest, e.Mod)
		}
	}
	watched.at[key] = listed{seq, began, newest}
}

// current is whether l, dir's last listing, is still what dir holds: the
// watch has heard of no change in dir since l was listed. l is the
// caller's alone: a file in it that may be held open is asked after by
// itself, and what it is now is put in l.
func current(dir string, l Listing) bool {
	if cap(l) == 0 {
		return false
	}
	key := uintptr(unsafe.Pointer(unsafe.SliceData(l[:cap(l)])))
	dir = filepath.Clean(dir)
	var held [8]string // the folders above dir, and dir, that may be others now
	moved := held[:0]
	watched.Lock()
	at, ok := watched.at[key]
	if !ok || !unheard(dir, at) {
		watched.Unlock()
		return false
	}
	// a change in a folder above dir may be word of a change in dir: a
	// folder renamed in whole under its name is heard only in the folder
	// that holds it
	for _, r := range watched.roots {
		for _, top := range [2]string{r.given, r.real} {
			if !within(dir, top) {
				continue
			}
			for p := dir; len(p) > len(top); p = filepath.Dir(p) {
				in := filepath.Dir(p)
				if watched.dirty[in] < at.seq {
					continue
				}
				// in the root itself it is taken as one: Codex appends
				// history.jsonl there at each prompt, while the rollout it
				// writes stays open and unheard
				if len(in) <= len(top) {
					watched.Unlock()
					return false
				}
				if !slices.Contains(moved, p) {
					moved = append(moved, p)
				}
			}
		}
	}
	watched.Unlock()
	// Anything else written in the folder above changed nothing here: a
	// session of a Claude Code project appended to had every folder under
	// the project listed again, each session's subagents among them, 6,366
	// files of one session on every Sessions poll (#2278). A folder renamed
	// or moved is one whose own change time moved.
	for _, p := range moved {
		if changedSince(p, at.when) {
			return false
		}
	}
	return hotStill(dir, l, key, at)
}

// unheard is whether a listing at of dir can be taken as it was, by what
// the watch has heard of dir itself: not while a change made before a
// write given up on may still be on its way. watched is held.
func unheard(dir string, at listed) bool {
	return watched.active && watched.gaveUp <= watched.vouched && watchedDir(dir) &&
		at.seq > watched.since && at.seq > watched.all && at.seq > watched.dirty[dir] &&
		time.Since(at.when) <= listedFor && time.Since(watched.synced) <= trustFor
}

// changedSince is whether folder p changed since at, a rename of it
// included, or can't be read.
func changedSince(p string, at time.Time) bool {
	fi, err := os.Lstat(p)
	if err != nil {
		return true
	}
	// a second either way: a file system may keep whole seconds
	return changeTime(fi).After(at.Add(-time.Second))
}

// hotStill asks after each file of l, dir's listing, written within
// hotFor, whose writes since may be unheard, and puts what it is now in l.
// It is false when dir is better listed again: so many of them are hot, or
// one can't be read. The others are as they were listed: the watch hears
// of a file that is closed.
func hotStill(dir string, l Listing, key uintptr, at listed) bool {
	hot := time.Now().Add(-hotFor).UnixNano()
	if at.newest <= hot {
		return true
	}
	n := 0
	for _, e := range l {
		if e.Mode == 0 && e.Mod > hot {
			n++
		}
	}
	if n > max(4, len(l)/4) {
		return false // listing it costs less than asking after each
	}
	newest := at.newest
	for i := range l {
		e := &l[i]
		if e.Mode != 0 || e.Mod <= hot {
			continue
		}
		fi, err := os.Lstat(dir + string(filepath.Separator) + e.Name)
		if err != nil || !fi.Mode().IsRegular() {
			return false
		}
		e.Size, e.Mod = fi.Size(), fi.ModTime().UnixNano()
		newest = max(newest, e.Mod)
	}
	if newest != at.newest {
		watched.Lock()
		if now, ok := watched.at[key]; ok && now == at {
			now.newest = newest
			watched.at[key] = now
		}
		watched.Unlock()
	}
	return true
}

// Changed says something in each of dirs changed, as the system's word
// would: a file magpie moved itself, which the watch can tell late or not
// at all. The next Stats of each lists it again; other folders' listings
// are kept.
func Changed(dirs ...string) {
	if len(dirs) > 0 {
		heard(dirs, false)
	}
}

// forget drops what the watch knows of listings let go.
func forgetListed() {
	watched.Lock()
	watched.at = nil
	watched.Unlock()
}
