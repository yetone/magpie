package redact

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/fileid"
	"github.com/yetone/magpie/internal/steady"
)

// What sentSpans remembers is kept on disk too, so a text sent before a
// restart goes on as it went after it. Held in memory only, an update
// masked every earlier turn of a conversation going on with what was known
// and found at its first request: a value a rule had found in a later
// turn's tool output went masked in the system prompt it had gone in as
// written, and a value known from another conversation went as written
// where it had gone masked. The prefix changed at its first message, and
// the conversation was written to the vendor's cache whole again on every
// account it was on (unscientific-9 on Discord: after updating magpie, the
// conversation resumed read only ~640 tokens from the cache).
//
// The file holds what the memo does, nothing of a value: a keyed hash of
// the route, what was covered and the text (keyed by redact.key, so no one
// can confirm a guessed text against it), and the places masked in it.

// sentSaveAfter is how long a change to what is remembered waits to be
// written, so that a turn's many texts are one write.
const sentSaveAfter = 5 * time.Second

// sentMagic heads the file. A file of the first version, sentMagicV1,
// keyed each text by its whole hash; version 2 named kinds and finders by
// index; version 3 also keeps the rule pack category of a plugin span.
// Older files are read too, so an update goes on with what it remembered.
const (
	sentMagic   = "magpie-sent 3\n"
	sentMagicV2 = "magpie-sent 2\n"
	sentMagicV1 = "magpie-sent 1\n"
)

var sentFile struct {
	sync.Mutex // held after sentMemo's, when both are
	path       string
	loaded     bool // path's entries are in sentMemo
	dirty      bool // sentMemo has entries path hasn't
	timer      *time.Timer
	// fresh are the texts remembered since the last write, all the
	// next one adds to the file; lost is that more than a generation
	// were, or the memo was let go of, and the whole memo is written.
	fresh map[sentKey]struct{}
	lost  bool
	// read is the file as loadSent read it, for FlushSent to take into
	// sentDisk: loadSent holds sentMemo, which a write takes after
	// sentSaving.
	read *sentDiskState
}

// sentDisk is what saving knows is in the file at path, held under
// sentSaving: count entries in size bytes, the count written in width
// bytes after the magic, as this process read or wrote it last (info).
// A write adds the texts remembered since to its end and counts them in
// its head (addSent), rather than write the whole memo (some 1.5 MB, every
// 5s while requests came) for a turn's few new texts. path is "" when
// that isn't known, and the next write is the whole memo.
var sentDisk sentDiskState

type sentDiskState struct {
	path         string
	count, width int
	size         int64
	info         os.FileInfo
}

// sentCountWidth is the bytes a whole write gives the file's count: a
// uvarint padded with continuation bytes (binary.Uvarint reads it, as
// every magpie has), so the count can be written again in place as texts
// are added. Five hold 2^35, past the 2*sentEntries a file may hold.
const sentCountWidth = 5

// SetSentPath chooses where what was sent is remembered across restarts;
// "" keeps it in memory only. The gateway's owner sets it, beside
// SetKeyPath, before requests arrive.
//
// A save still waiting is not written to the old path: its timer stops,
// and what it held stays in memory for the next write, to the new path.
// Left armed, the timer wrote wherever the path pointed when it fired. In
// tests each gateway sets its own HOME's path, so a timer an earlier test
// armed fired inside a later one and wrote redact-sent into a folder its
// cleanup was removing (#9474, #9506). A write already under way is
// waited for (sentSaving), so none goes to the old path after this, and a
// timer that has fired and waits for its turn finds its path gone and
// writes nothing (flushSentAt).
func SetSentPath(path string) {
	sentSaving.Lock()
	defer sentSaving.Unlock()
	sentFile.Lock()
	defer sentFile.Unlock()
	if sentFile.path == path {
		return
	}
	if sentFile.timer != nil {
		sentFile.timer.Stop()
		sentFile.timer = nil
	}
	sentFile.path, sentFile.loaded, sentFile.read = path, false, nil
	sentDisk = sentDiskState{}
}

// loadSent brings what the file remembers into sentMemo, once for its
// path. It is called with sentMemo held. What is remembered in memory
// already wins over the file: it is newer. A file that can't be read
// whole is not read at all: what it held is unknown, and the texts are
// masked as they were before the file was kept.
func loadSent() {
	sentFile.Lock()
	path, loaded := sentFile.path, sentFile.loaded
	sentFile.loaded = true
	sentFile.Unlock()
	if loaded || path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	g, used, err := decodeSentAt(b)
	if err != nil || g.texts.len() == 0 {
		return
	}
	if n, w, ok := sentHead(b); ok && used == len(b) {
		// added to from here (FlushSent). One with more after its
		// counted texts (an add cut off before it was counted) is
		// written whole.
		if info, err := fileid.Stat(path); err == nil && info.Size() == int64(len(b)) {
			sentFile.Lock()
			if sentFile.path == path {
				sentFile.read = &sentDiskState{path: path, count: n, width: w, size: info.Size(), info: info}
			}
			sentFile.Unlock()
		}
	}
	// the older generation: what is used again moves to the newer one
	// (sentSpans), and what isn't goes at the next turnover
	if sentMemo.old.texts.len() == 0 && sentMemo.cur.texts.len() == 0 {
		sentMemo.old = g // as read: nothing to merge it with
	} else {
		for k, v := range g.texts.all {
			if _, ok := sentMemo.cur.texts.get(k); ok {
				continue
			}
			if _, ok := sentMemo.old.texts.get(k); !ok {
				sentMemo.old.put(k, g.placesOf(v))
			}
		}
	}
}

// sentChanged says sentMemo has k, an entry the file hasn't; called
// with sentMemo held. The write comes sentSaveAfter later, off the
// request.
func sentChanged(k sentKey) {
	sentFile.Lock()
	defer sentFile.Unlock()
	if sentFile.path == "" {
		return
	}
	sentFile.dirty = true
	if !sentFile.lost {
		if len(sentFile.fresh) >= sentEntries {
			sentFile.fresh, sentFile.lost = nil, true
		} else {
			if sentFile.fresh == nil {
				sentFile.fresh = make(map[sentKey]struct{})
			}
			sentFile.fresh[k] = struct{}{}
		}
	}
	if sentFile.timer == nil {
		path := sentFile.path
		sentFile.timer = time.AfterFunc(sentSaveAfter, func() { flushSentAt(path) })
	}
}

// FlushSent writes what is remembered of the texts sent, if anything
// changed since the last write: the gateway calls it as it ends, for the
// next start.
func FlushSent() {
	sentSaving.Lock()
	defer sentSaving.Unlock()
	flushSentLocked()
}

// flushSentAt is the save sentChanged set for the file at path: one set
// for another writes nothing. Stopping its timer isn't enough: one that
// fired as the path changed waited for sentSaving, then wrote to the new
// path at once, 5s before a save of that path's was due.
func flushSentAt(path string) {
	sentSaving.Lock()
	defer sentSaving.Unlock()
	sentFile.Lock()
	still := sentFile.path == path // and stays so: SetSentPath takes sentSaving
	sentFile.Unlock()
	if still {
		flushSentLocked()
	}
}

// flushSentLocked is FlushSent, with sentSaving held.
func flushSentLocked() {
	sentFile.Lock()
	if sentFile.timer != nil {
		sentFile.timer.Stop()
		sentFile.timer = nil
	}
	path, dirty := sentFile.path, sentFile.dirty
	sentFile.dirty = false
	if sentFile.read != nil {
		sentDisk, sentFile.read = *sentFile.read, nil
	}
	sentFile.Unlock()
	if !dirty || path == "" {
		return
	}
	sentMemo.Lock()
	sentFile.Lock()
	fresh, lost := sentFile.fresh, sentFile.lost
	sentFile.fresh, sentFile.lost = nil, false
	sentFile.Unlock()
	if !lost && sentDisk.path == path && sentRoomFor(len(fresh)) {
		add := make([]byte, 0, 64*len(fresh))
		n := 0
		for k := range fresh {
			pl, ok := sentMemo.cur.get(k)
			if !ok {
				pl, ok = sentMemo.old.get(k)
			}
			if ok {
				add = appendSentEntry(add, k, pl)
				n++
			}
		}
		sentMemo.Unlock()
		if n == 0 {
			return
		}
		if addSent(path, add, n) == nil {
			return
		}
		sentDisk.path = "" // not as it was: written whole
		sentMemo.Lock()
	}
	// encoded straight from both generations, in one buffer of the
	// file's size: a merged copy of the memo and a buffer grown by
	// doubling were ~8 MB of garbage a write of a 2 MB file, every 5s
	// while requests came (2.5 GB of a live magpie's 10 hours)
	b, n := encodeSentGensN(&sentMemo.cur, &sentMemo.old, sentSize)
	sentMemo.Unlock()
	sentSize = len(b)
	sentDisk.path = ""
	if err := writeSent(path, b); err != nil {
		sentFile.Lock()
		sentFile.dirty, sentFile.lost = true, true // tried again, whole, at the next change or end
		sentFile.Unlock()
		return
	}
	if info, err := fileid.Stat(path); err == nil && info.Size() == int64(len(b)) {
		sentDisk.path, sentDisk.count, sentDisk.width, sentDisk.size, sentDisk.info = path, n, sentCountWidth, info.Size(), info
	}
}

// sentRoomFor says the file can take n more texts and stay a file a
// magpie reads (2*sentEntries at most), and not hold a quarter more than
// the memo does: what a turnover let go of goes at the next whole
// write. Called with sentMemo held, and sentSaving.
func sentRoomFor(n int) bool {
	live := sentMemo.cur.texts.len() + sentMemo.old.texts.len()
	c := sentDisk.count + n
	return c <= 2*sentEntries && c <= live+live/4+256 && c < 1<<(7*sentDisk.width)
}

// addSent adds n entries, add, to the end of the file at path, then
// counts them in its head, each synced in turn: cut off before the count
// is, the file holds its texts as before with more after them, which
// loadSent reads as before and writes whole. A file this process didn't
// leave so (another wrote or moved it) isn't touched. Called with
// sentSaving held.
func addSent(path string, add []byte, n int) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, sentDisk.info) || info.Size() != sentDisk.size {
		return errSentMoved
	}
	if _, err := f.WriteAt(add, sentDisk.size); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	head := putSentCount(make([]byte, sentDisk.width), uint64(sentDisk.count+n))
	if _, err := f.WriteAt(head, int64(len(sentMagic))); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if info, err = f.Stat(); err != nil {
		return err
	}
	sentDisk.count += n
	sentDisk.size += int64(len(add))
	sentDisk.info = info
	return nil
}

var errSentMoved = errors.New("redact: the file of texts sent changed")

// putSentCount writes x into all of b as a uvarint, padded with
// continuation bytes; x must fit in 7*len(b) bits.
func putSentCount(b []byte, x uint64) []byte {
	for i := range b {
		c := byte(x & 0x7f)
		x >>= 7
		if i < len(b)-1 {
			c |= 0x80
		}
		b[i] = c
	}
	return b
}

// sentHead is the count a file of the current version gives, and the
// bytes it takes.
func sentHead(b []byte) (n, width int, ok bool) {
	if !bytes.HasPrefix(b, []byte(sentMagic)) {
		return 0, 0, false
	}
	x, w := binary.Uvarint(b[len(sentMagic):])
	if w <= 0 || x > 2*sentEntries {
		return 0, 0, false
	}
	return int(x), w, true
}

// sentSaving keeps two writes of the file from crossing.
var sentSaving sync.Mutex

// sentSize is what the last write came to, held under sentSaving.
var sentSize int

// writeSent writes b to path through a temp file renamed over it, so a
// reader never sees half of it. The folder is not made: it is magpie's,
// made with the key before anything is masked, and one gone since (a
// test's, removed as it ended) is not made again by a write after it.
func writeSent(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = steady.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// encodeSentGens encodes old and cur as one generation, cur's entry
// winning for a key in both, without making it, in one walk of each: the
// entries go after room for the file's head, and the head (magic, count)
// is put at the end of that room once the count is known. size is what
// the last write came to, the buffer's first guess. Called with sentMemo
// held.
func encodeSentGens(cur, old *sentGen, size int) []byte {
	b, _ := encodeSentGensN(cur, old, size)
	return b
}

// encodeSentGensN is encodeSentGens and the entries it wrote. The count
// takes sentCountWidth bytes, so texts added later count in place.
func encodeSentGensN(cur, old *sentGen, size int) ([]byte, int) {
	const room = len(sentMagic) + sentCountWidth
	if size < room {
		size = room + 20*(cur.texts.len()+old.texts.len()) + 40*(len(cur.places)+len(old.places))
	}
	b := make([]byte, room, size+size/16)
	n := 0
	for k, v := range old.texts.all {
		if _, ok := cur.texts.get(k); !ok {
			b = appendSentEntry(b, k, old.placesOf(v))
			n++
		}
	}
	for k, v := range cur.texts.all {
		b = appendSentEntry(b, k, cur.placesOf(v))
		n++
	}
	copy(b, sentMagic)
	putSentCount(b[len(sentMagic):room], uint64(n))
	return b, n
}

func appendSentEntry(b []byte, k sentKey, pl []sentPlace) []byte {
	b = append(b, k[:]...)
	b = binary.AppendUvarint(b, uint64(len(pl)))
	for _, p := range pl {
		b = binary.AppendUvarint(b, uint64(p.start))
		b = binary.AppendUvarint(b, uint64(p.end))
		kind, by, cat := sentNames.list[p.kind], sentNames.list[p.by], sentNames.list[p.cat]
		b = binary.AppendUvarint(b, uint64(len(kind)))
		b = append(b, kind...)
		b = binary.AppendUvarint(b, uint64(len(by)))
		b = append(b, by...)
		b = binary.AppendUvarint(b, uint64(len(cat)))
		b = append(b, cat...)
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(p.score))
		if p.bare {
			b = append(b, 1)
		} else {
			b = append(b, 0)
		}
	}
	return b
}

var errSentFile = errors.New("redact: not a file of texts sent")

// maxSentField bounds a length read from the file: no span's place, kind
// or finder's name is near it.
const maxSentField = 1 << 30

// decodeSent reads a file of any version into a generation of its
// own, read in place: no reader, and a name a place gives is looked up,
// not made, unless it is new. A file that isn't whole is an error, and
// nothing of it is kept. Called with sentMemo held (sentNames).
func decodeSent(b []byte) (sentGen, error) {
	g, used, err := decodeSentAt(b)
	if err == nil && used != len(b) {
		return sentGen{}, errSentFile // more than it says: not whole
	}
	return g, err
}

// decodeSentAt is decodeSent and the bytes its counted texts take: what
// is after them (an add cut off before it was counted, addSent) is left
// for the caller to judge.
func decodeSentAt(whole []byte) (sentGen, int, error) {
	b := whole
	keyLen := 16
	version := 3
	switch {
	case bytes.HasPrefix(b, []byte(sentMagic)):
		b = b[len(sentMagic):]
	case bytes.HasPrefix(b, []byte(sentMagicV2)):
		b = b[len(sentMagicV2):]
		version = 2
	case bytes.HasPrefix(b, []byte(sentMagicV1)):
		b, keyLen = b[len(sentMagicV1):], 32
		version = 1
	default:
		return sentGen{}, 0, errSentFile
	}
	empty, ok := sentName("")
	if !ok {
		return sentGen{}, 0, errSentFile
	}
	bad := false
	num := func() int {
		n, w := binary.Uvarint(b)
		if w <= 0 || n > maxSentField {
			bad = true
			return 0
		}
		b = b[w:]
		return int(n)
	}
	name := func() uint16 {
		n := num()
		if bad || n > len(b) {
			bad = true
			return 0
		}
		i, ok := sentNames.at[string(b[:n])]
		if !ok {
			if i, ok = sentName(string(b[:n])); !ok {
				bad = true
			}
		}
		b = b[n:]
		return i
	}
	n := num()
	if bad || n > 2*sentEntries || uint64(len(whole)) > math.MaxUint32 {
		return sentGen{}, 0, errSentFile
	}
	var g sentGen
	// where each text's key is in the file, and its value: the keys are
	// taken from there into g's table at the end
	keyAt, vals := make([]uint32, 0, n), make([]uint32, 0, n)
	var pl []sentPlace
	for range n {
		if len(b) < keyLen {
			return sentGen{}, 0, errSentFile
		}
		keyAt = append(keyAt, uint32(len(whole)-len(b)))
		b = b[keyLen:]
		c := num()
		if bad || c > len(b) {
			return sentGen{}, 0, errSentFile
		}
		pl = pl[:0]
		for range c {
			start, end := num(), num()
			kind, by := name(), name()
			cat := empty
			if version >= 3 {
				cat = name()
			}
			if bad || end < start || end > math.MaxUint32 || len(b) < 9 {
				return sentGen{}, 0, errSentFile
			}
			pl = append(pl, sentPlace{start: uint32(start), end: uint32(end), kind: kind, by: by,
				cat: cat, score: math.Float64frombits(binary.LittleEndian.Uint64(b)), bare: b[8] == 1})
			b = b[9:]
		}
		v, ok := g.keep(pl)
		if !ok {
			return sentGen{}, 0, errSentFile
		}
		vals = append(vals, v)
	}
	g.texts = hashTableOf(vals, func(i uint32) *[16]byte { return (*[16]byte)(whole[keyAt[i]:]) })
	// grown by doubling as read: held at its size
	if cap(g.places)-len(g.places) > len(g.places)/8 {
		g.places = slices.Clone(g.places)
		g.at = slices.Clone(g.at)
	}
	return g, len(whole) - len(b), nil
}
