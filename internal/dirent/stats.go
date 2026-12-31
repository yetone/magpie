package dirent

import (
	"cmp"
	"io/fs"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Stat is what a folder's listing says of one entry: its kind (Mode's type
// bits, 0 for a regular file), and a regular file's size and modification
// time, as os.Lstat gives them. Mod is unix nanoseconds, not a time.Time:
// what is kept of a history's listings is ~130k entries, and its 24 bytes
// made an entry 56 bytes where it is now 40 (#2278).
type Stat struct {
	Size         int64
	Mod          int64
	Mode         fs.FileMode
	changedDelta uint32 // whole seconds (rounded up) NTFS ChangeTime is past Mod; 0 otherwise
}

// ModTime is Mod as a time, as os.Lstat's ModTime has it.
func (s Stat) ModTime() time.Time { return time.Unix(0, s.Mod) }

// ChangedDelta is how many whole seconds (rounded up) the filesystem's
// metadata/content change time is past Mod, or 0 when Mod stands.
func (s Stat) ChangedDelta() uint32 { return s.changedDelta }

// ChangedTime is when the entry's contents or metadata last changed:
// ModTime everywhere, or NTFS ChangeTime rounded up to a second when
// Windows kept LastWriteTime behind it.
func (s Stat) ChangedTime() time.Time {
	if s.changedDelta == 0 {
		return s.ModTime()
	}
	return time.Unix(0, s.Mod).Add(time.Duration(s.changedDelta) * time.Second)
}

// ChangedDelta returns how many whole seconds (rounded up) path's NTFS
// ChangeTime is past mod, or 0 on systems where ModTime stands or when
// path cannot be queried.
func ChangedDelta(path string, mod time.Time) uint32 { return changedDeltaOfFile(path, mod) }

// Entry is one entry of a Listing.
type Entry struct {
	Name string
	Stat
}

// Listing is a folder's entries in name order. It is a slice, not a map:
// every 15 s Sessions poll lists every Codex day folder and Claude Code
// project again, and a map of each folder's entries was ~90 MB of the 2.3 GB
// eight polls allocated.
type Listing []Entry

// Get is name's entry.
func (l Listing) Get(name string) (Stat, bool) {
	if i, ok := slices.BinarySearchFunc(l, name, func(e Entry, name string) int { return cmp.Compare(e.Name, name) }); ok {
		return l[i].Stat, true
	}
	return Stat{}, false
}

// Stats is each entry of dir in name order, as os.Lstat gives it, read in
// a few calls for the whole folder where the system has them
// (getattrlistbulk on macOS), rather than one per entry. ok is false where
// the system has none or the folder couldn't be read, and the caller asks
// after each entry itself.
//
// A caller done reading the listing gives it back (Done) for the next.
func Stats(dir string) (Listing, bool) {
	old := lastOf(dir)
	if old != nil && current(dir, old) {
		leaveSpare(dir)
		return old, true
	}
	seq, began := begin(dir), time.Now()
	reads.Add(1)
	l, ok := stats(dir, roomFor(dir, len(old)), old)
	if old != nil {
		listings.Lock()
		keepSpare(dir, old)
		listings.Unlock()
	}
	if !ok {
		return nil, false
	}
	l = fitted(l)
	slices.SortFunc(l, func(a, b Entry) int { return cmp.Compare(a.Name, b.Name) })
	mark(l, seq, began)
	return l, true
}

// Each gives f each entry of dir as Stats has it, in the order the
// system lists them, with nothing made for an entry: name is valid only
// during the call, and f copies what it keeps of it. f returning false
// stops the listing. ok is false where Stats' is: the system has no such
// listing, or the folder or an entry couldn't be read (some entries may
// have been given f by then).
func Each(dir string, f func(name string, s Stat) bool) (ok bool) {
	return eachIn(dir, f)
}

// listings are Stats' answers given back: a listing made new for each
// folder, grown an entry at a time, and each entry's name copied again,
// was ~95 MB of a minute of the page's polls (#2278). A folder's last
// listing is kept, so the next read of it takes its names where they are
// the same, and the one before it is room for the next folder's. They are
// kept here, not in a sync.Pool: a poll collects garbage about twice a
// second, and each collection emptied the pool before the next folder was
// read. A Sessions read holds a listing of each Claude Code project at
// once, a few hundred, so what is kept is bounded by its entries,
// keptEntries in all (~7 MB, and the names). Each folder's last listing
// and the room of the one before are kept: 1<<16 kept little of a history
// of ~23k session files, and the listings were made new again.
var listings struct {
	sync.Mutex
	last    map[string]Listing // a folder's last listing
	spare   map[string]spare   // the one before it, cleared: room for its next
	room    []Listing          // cleared
	entries int                // the room of those kept
}

const keptEntries = 1 << 17

// keptRooms is how many rooms no folder has are kept.
const keptRooms = 8

// spare is the room for a folder's next listing, and when it was last
// needed.
type spare struct {
	room Listing
	at   time.Time
}

// spareFor is how long a folder's spare is kept once its listing is taken
// as it was, unread (current). A folder a session is written to is read at
// each poll and has use for one; the others, nearly all of a history's,
// each held room for a second listing as long as a page was open.
var spareFor = time.Minute

// reads counts the folders Stats has read, for the tests.
var reads atomic.Int64

// lastOf is dir's last listing, taken from what is kept, or none.
func lastOf(dir string) Listing {
	listings.Lock()
	defer listings.Unlock()
	old := listings.last[dir]
	if old != nil {
		delete(listings.last, dir)
		listings.entries -= cap(old)
	}
	return old
}

// roomFor is room for the next listing of dir, which had n entries, taken
// from what is kept, or none.
func roomFor(dir string, n int) Listing {
	listings.Lock()
	defer listings.Unlock()
	if s, ok := listings.spare[dir]; ok {
		delete(listings.spare, dir)
		listings.entries -= cap(s.room)
		return s.room
	}
	last := len(listings.room) - 1
	if last < 0 {
		return nil
	}
	at := last // room enough for dir as last listed, or the last given back
	for i, r := range listings.room {
		if cap(r) >= n {
			at = i
			break
		}
	}
	room := listings.room[at]
	listings.room[at] = listings.room[last]
	listings.room[last] = nil
	listings.room = listings.room[:last]
	listings.entries -= cap(room)
	return room
}

// leaveSpare lets dir's spare go once dir hasn't been read for spareFor.
func leaveSpare(dir string) {
	listings.Lock()
	defer listings.Unlock()
	if s, ok := listings.spare[dir]; ok && time.Since(s.at) > spareFor {
		delete(listings.spare, dir)
		listings.entries -= cap(s.room)
	}
}

// fitted is l in room of about its size. A folder first listed is read into
// room that doubles as it goes, or that a larger folder had, and it is held
// for as long as the folder stays as it is: l is copied then, and the room
// is the next folder's to be read into.
func fitted(l Listing) Listing {
	most := len(l) + len(l)/16 + 1 // some more, for files that come
	if cap(l) <= most+len(l)/16+1 {
		return l
	}
	fit := append(make(Listing, 0, most), l...)
	listings.Lock()
	keepRoom(l)
	listings.Unlock()
	return fit
}

// keepSpare keeps l, dir's listing before the one just read, cleared, as
// room for dir's next: the few rooms shared by every folder went from a
// small folder to a large one and were grown again, ~2 MB a poll (#2278).
// listings is held.
func keepSpare(dir string, l Listing) {
	clear(l[:cap(l)])
	if listings.entries+cap(l) > keptEntries {
		return
	}
	if prev, ok := listings.spare[dir]; ok { // read twice at once
		listings.entries -= cap(prev.room)
		keepRoom(prev.room)
	}
	if listings.spare == nil {
		listings.spare = map[string]spare{}
	}
	listings.spare[dir] = spare{l[:0], time.Now()}
	listings.entries += cap(l)
}

// keepRoom keeps l, cleared, as room for a next listing, while the kept
// have room. listings is held. What is past l's end is clear as it is: l
// was read into cleared room.
func keepRoom(l Listing) {
	clear(l)
	if len(listings.room) < keptRooms && cap(l) <= 1<<14 && listings.entries+cap(l) <= keptEntries {
		listings.room = append(listings.room, l[:0])
		listings.entries += cap(l)
	}
}

// Done gives l, dir's listing, back for the next Stats of dir: whoever had
// it reads it no more. A Get of it before is only a copy of its entry.
func (l Listing) Done(dir string) {
	if cap(l) == 0 || cap(l) > 1<<14 {
		return // none, or a folder of more files than are kept
	}
	listings.Lock()
	defer listings.Unlock()
	if prev := listings.last[dir]; prev != nil { // read twice at once
		delete(listings.last, dir)
		listings.entries -= cap(prev)
		keepRoom(prev)
	}
	if listings.entries+cap(l) > keptEntries {
		keepRoom(l)
		return
	}
	if listings.last == nil {
		listings.last = map[string]Listing{}
	}
	listings.last[dir] = l
	listings.entries += cap(l)
}

// Forget lets go of every listing kept for the next Stats, and the room
// kept for them: once the session folders go unread, the listings and
// their names were held for the life of the process (~4 MB for a real
// history). A listing given back later is kept again.
func Forget() {
	listings.Lock()
	listings.last, listings.spare, listings.room, listings.entries = nil, nil, nil, 0
	listings.Unlock()
	forgetListed()
}
