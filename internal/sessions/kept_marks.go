package sessions

import (
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"hash/maphash"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/steady"
)

// What was matched against the kept calls, kept across starts beside the
// packs it is of (keptMarksPath). A pack goes only with the last of its
// sessions, so the calls of a session file that went stay in it for weeks.
// Each start kept them again, each call that a live file has too was
// dropped again, and for that every live file of the session was read
// whole. The month file, written twice, was another source to the
// Requests page, which counted the whole history again: 12.5 s of CPU and
// a 1.35 GB peak on each start, where one with nothing gone took 4 s and
// 140 MB (#2278).
//
// The marks stand for the kept calls as this magpie left them (at). When
// something else changed them (a backup restored, another magpie), the
// packed sessions are kept again and the listed files matched again, as on
// a start without marks: a kept call lost comes back while its pack is
// there.

// keptMarks is guarded by keptMarksMu, which is held over no read or write
// of a file.
var (
	keptMarksMu sync.Mutex
	keptMarks   struct {
		loaded string // the calls dir they are of, "" before they are read
		at     uint64 // keptStamp after this magpie's last change, or as first seen
		// gone are the packed sessions whose calls are kept, by path: the
		// size of the section they were read from
		gone  map[string]int64
		dirty bool // gone has one the file hasn't
		// the marks last written, and when
		wrote   uint64
		wroteAt time.Time
	}
	keptMarksWrite sync.Mutex // one write of the file at a time, in order
)

// keptMarksRest is how long new marks of listed files wait to be written
// when nothing else is new: a session still in use that has kept calls is
// matched again each time it grew, every few seconds.
const keptMarksRest = 10 * time.Minute

// keptMarksDoc is the file.
type keptMarksDoc struct {
	Kept   uint64           `json:"kept"`
	Gone   map[string]int64 `json:"gone,omitempty"`
	Listed []byte           `json:"listed,omitempty"` // relisted.sum of each, 8 bytes
}

func keptMarksPath(root string) string { return filepath.Join(root, "kept-marks.json") }

// keptNow is keptStamp of the month files as they are.
func keptNow() uint64 { return keptStamp(keptMonthFiles()) }

// loadKeptMarks reads the marks of root's packs, once.
func loadKeptMarks(root string) {
	keptMarksMu.Lock()
	loaded := keptMarks.loaded == root
	keptMarksMu.Unlock()
	if loaded {
		return
	}
	var doc keptMarksDoc
	if b, err := os.ReadFile(keptMarksPath(root)); err != nil || json.Unmarshal(b, &doc) != nil {
		doc = keptMarksDoc{}
	}
	now := keptNow()
	keptMarksMu.Lock()
	defer keptMarksMu.Unlock()
	if keptMarks.loaded == root {
		return
	}
	keptMarks.loaded, keptMarks.at, keptMarks.gone = root, now, map[string]int64{}
	keptMarks.wrote, keptMarks.wroteAt, keptMarks.dirty = 0, time.Time{}, false
	if doc.Kept != now {
		return
	}
	keptMarks.wrote, keptMarks.wroteAt = now, time.Now()
	if doc.Gone != nil {
		keptMarks.gone = doc.Gone
	}
	relistedSeen.load(doc.Listed, now)
}

// forgetKeptMarks lets go of the marks read: another HOME's, or a Reset.
func forgetKeptMarks() {
	keptMarksMu.Lock()
	keptMarks.loaded, keptMarks.at, keptMarks.gone, keptMarks.dirty = "", 0, nil, false
	keptMarks.wrote, keptMarks.wroteAt = 0, time.Time{}
	keptMarksMu.Unlock()
}

// keptChanging is called with the month files held, before a change of
// them: the marks don't stand for what something else made of them.
func keptChanging() {
	now := keptNow()
	keptMarksMu.Lock()
	other := keptMarks.loaded != "" && keptMarks.at != now
	if other {
		keptMarks.at, keptMarks.gone = now, map[string]int64{}
	}
	keptMarksMu.Unlock()
	if other {
		forgetGoneSeen()
	}
}

// keptChanged is called with the month files held, after a change of them,
// and gives their stamp.
func keptChanged() uint64 {
	now := keptNow()
	keptMarksMu.Lock()
	if keptMarks.loaded != "" {
		keptMarks.at = now
	}
	keptMarksMu.Unlock()
	return now
}

// goneIsKept says whether the calls of the packed session at path, a
// section of size bytes, are kept.
func goneIsKept(path string, size int64) bool {
	keptMarksMu.Lock()
	defer keptMarksMu.Unlock()
	n, ok := keptMarks.gone[path]
	return ok && n == size
}

// unmarkGone takes the marks off the sessions listed (on) again: their
// calls are taken out of the kept ones as they are read, and are to be
// kept again when they go again.
func unmarkGone(on map[string]struct{}) {
	keptMarksMu.Lock()
	for p := range keptMarks.gone {
		if _, listed := on[p]; listed {
			delete(keptMarks.gone, p)
			keptMarks.dirty = true
		}
	}
	keptMarksMu.Unlock()
	goneMu.Lock()
	for p := range goneSeen {
		if _, listed := on[p]; listed {
			delete(goneSeen, p)
		}
	}
	goneMu.Unlock()
}

// pruneGoneMarks lets go of the marks of sessions no pack holds any more.
func pruneGoneMarks(packed map[string]*packRef) {
	keptMarksMu.Lock()
	defer keptMarksMu.Unlock()
	for p := range keptMarks.gone {
		if packed[p] == nil {
			delete(keptMarks.gone, p)
		}
	}
}

// markGoneKept marks the packed sessions in sizes as kept.
func markGoneKept(sizes map[string]int64) {
	keptMarksMu.Lock()
	if keptMarks.gone != nil {
		for p, n := range sizes {
			keptMarks.gone[p] = n
			keptMarks.dirty = true
		}
	}
	keptMarksMu.Unlock()
	writeKeptMarks()
}

// writeKeptMarks writes the marks when they are of other kept calls than
// the file's, when a session's calls were kept since, or when listed files
// were matched since and it is keptMarksRest old.
func writeKeptMarks() {
	keptMarksWrite.Lock()
	defer keptMarksWrite.Unlock()
	keptMarksMu.Lock()
	root, at := keptMarks.loaded, keptMarks.at
	due := keptMarks.dirty || keptMarks.wrote != at || relistedSeen.fresh(at) && time.Since(keptMarks.wroteAt) >= keptMarksRest
	if root == "" || !due {
		keptMarksMu.Unlock()
		return
	}
	b, err := json.Marshal(keptMarksDoc{Kept: at, Gone: keptMarks.gone, Listed: relistedSeen.take(at)})
	keptMarks.dirty, keptMarks.wrote, keptMarks.wroteAt = false, at, time.Now()
	keptMarksMu.Unlock()
	if err != nil {
		return
	}
	if _, err := os.Stat(root); err != nil {
		return // no calls are cached there, so none is packed
	}
	_ = steady.WriteFile(keptMarksPath(root), b, 0o600) // not written, they are matched again on the next start
}

// relistedSeen is each listed file dropRelisted matched against the kept
// calls: a sum of its path, size and time then, while the kept month files
// are as they were (stamp). Every Requests page lists the call sources,
// and each listing read every such file's calls again, copied them and
// made a key of each call to look for: a session with calls kept from a
// file it was in before paid that on every page, and left its calls in the
// row cache beside Requests' own copy.
//
// Sums, and not the paths: a setup's kept sessions had 6,364 files, whose
// paths were 1.1 MB in the marks and in memory; their sums are 51 KB.
var relistedSeen relisted

type relisted struct {
	sync.Mutex
	stamp uint64
	files map[uint64]struct{}
	added bool // files has one the file of marks hasn't
	buf   []byte
}

var crcCastagnoli = crc32.MakeTable(crc32.Castagnoli)

// sum is f as it is, the same on every start. Its two halves are checksums
// of polynomials with nothing in common, made by the CPU's own
// instructions: a listing asks for thousands. r is locked.
func (r *relisted) sum(f *file) uint64 {
	b := binary.LittleEndian.AppendUint64(r.buf[:0], uint64(f.size))
	b = binary.LittleEndian.AppendUint64(b, uint64(f.mod.UnixNano()))
	b = append(b, f.path...)
	r.buf = b
	return uint64(crc32.Checksum(b, crcCastagnoli))<<32 | uint64(crc32.ChecksumIEEE(b))
}

func (r *relisted) has(f file, stamp uint64) bool {
	r.Lock()
	defer r.Unlock()
	if r.stamp != stamp || len(r.files) == 0 {
		return false
	}
	_, ok := r.files[r.sum(&f)]
	return ok
}

// mark marks fs, matched against the kept calls at stamp, which are now at
// left with nothing but calls taken out: what was matched stays so.
func (r *relisted) mark(fs []file, stamp, left uint64) {
	r.Lock()
	defer r.Unlock()
	if r.stamp != stamp || r.files == nil {
		r.files = map[uint64]struct{}{}
	}
	r.stamp = left
	for i := range fs {
		r.files[r.sum(&fs[i])] = struct{}{}
		r.added = true
	}
}

// prune lets go of the marks of files not in fs, the whole listing, or
// grown since, once they are more than those of the of files a mark is of.
func (r *relisted) prune(fs []file, of int) {
	r.Lock()
	defer r.Unlock()
	if len(r.files) <= 2*of+8 {
		return
	}
	left := make(map[uint64]struct{}, of)
	for i := range fs {
		s := r.sum(&fs[i])
		if _, ok := r.files[s]; ok {
			left[s] = struct{}{}
		}
	}
	r.files = left
}

func (r *relisted) forget() {
	r.Lock()
	r.stamp, r.files, r.added = 0, nil, false
	r.Unlock()
}

// load takes the sums of the files an earlier start matched at stamp.
func (r *relisted) load(sums []byte, stamp uint64) {
	r.Lock()
	defer r.Unlock()
	if r.files != nil || len(sums) == 0 || len(sums)%8 != 0 {
		return
	}
	r.stamp, r.files, r.added = stamp, make(map[uint64]struct{}, len(sums)/8), false
	for ; len(sums) > 0; sums = sums[8:] {
		r.files[binary.LittleEndian.Uint64(sums)] = struct{}{}
	}
}

// fresh says whether files were marked at stamp since take.
func (r *relisted) fresh(stamp uint64) bool {
	r.Lock()
	defer r.Unlock()
	return r.added && r.stamp == stamp
}

// take is the sums of the files marked at stamp, to be written.
func (r *relisted) take(stamp uint64) []byte {
	r.Lock()
	defer r.Unlock()
	if r.stamp != stamp {
		return nil
	}
	r.added = false
	sums := make([]byte, 0, 8*len(r.files))
	for s := range r.files {
		sums = binary.LittleEndian.AppendUint64(sums, s)
	}
	return sums
}

var keptSeed = maphash.MakeSeed()

// keptWanted are the sums of the kept calls' keys (keptKey), for a call to
// be looked up without a key made for it.
func keptWanted(months []keptListed) map[uint64]struct{} {
	want := map[uint64]struct{}{}
	var key []byte
	for _, m := range months {
		calls := keptLoad(m.path)
		for i := range calls {
			key = appendKeptKey(key[:0], &calls[i].Call)
			want[maphash.Bytes(keptSeed, key)] = struct{}{}
		}
	}
	return want
}
