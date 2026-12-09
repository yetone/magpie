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
// keyed each text by its whole hash; it is read too, its keys cut to the
// half the memo keeps, so an update goes on with what it remembered.
const (
	sentMagic   = "magpie-sent 2\n"
	sentMagicV1 = "magpie-sent 1\n"
)

var sentFile struct {
	sync.Mutex // held after sentMemo's, when both are
	path       string
	loaded     bool // path's entries are in sentMemo
	dirty      bool // sentMemo has entries path hasn't
	timer      *time.Timer
}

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
// waited for (sentSaving), so none goes to the old path after this.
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
	sentFile.path, sentFile.loaded = path, false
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
	g, err := decodeSent(b)
	if err != nil || len(g.texts) == 0 {
		return
	}
	// the older generation: what is used again moves to the newer one
	// (sentSpans), and what isn't goes at the next turnover
	if sentMemo.old.texts == nil && len(sentMemo.cur.texts) == 0 {
		sentMemo.old = g // as read: nothing to merge it with
	} else {
		for k, v := range g.texts {
			if _, ok := sentMemo.cur.texts[k]; ok {
				continue
			}
			if _, ok := sentMemo.old.texts[k]; !ok {
				sentMemo.old.put(k, g.placesOf(v))
			}
		}
	}
	if sentMemo.cur.texts == nil {
		// a nil newer generation is a turnover at the next sentAdd, which
		// would let go of what was just read
		sentMemo.cur.texts = make(map[sentKey]uint32)
	}
}

// sentChanged says sentMemo has an entry the file hasn't; called with
// sentMemo held. The write comes sentSaveAfter later, off the request.
func sentChanged() {
	sentFile.Lock()
	defer sentFile.Unlock()
	if sentFile.path == "" {
		return
	}
	sentFile.dirty = true
	if sentFile.timer == nil {
		sentFile.timer = time.AfterFunc(sentSaveAfter, func() { FlushSent() })
	}
}

// FlushSent writes what is remembered of the texts sent, if anything
// changed since the last write: the gateway calls it as it ends, for the
// next start.
func FlushSent() {
	sentSaving.Lock()
	defer sentSaving.Unlock()
	sentFile.Lock()
	if sentFile.timer != nil {
		sentFile.timer.Stop()
		sentFile.timer = nil
	}
	path, dirty := sentFile.path, sentFile.dirty
	sentFile.dirty = false
	sentFile.Unlock()
	if !dirty || path == "" {
		return
	}
	// encoded straight from both generations, in one buffer of the
	// file's size: a merged copy of the memo and a buffer grown by
	// doubling were ~8 MB of garbage a write of a 2 MB file, every 5s
	// while requests came (2.5 GB of a live magpie's 10 hours)
	sentMemo.Lock()
	b := encodeSentGens(&sentMemo.cur, &sentMemo.old, sentSize)
	sentMemo.Unlock()
	sentSize = len(b)
	if err := writeSent(path, b); err != nil {
		sentFile.Lock()
		sentFile.dirty = true // tried again at the next change or end
		sentFile.Unlock()
	}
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
	const room = len(sentMagic) + binary.MaxVarintLen64
	if size < room {
		size = room + 20*(len(cur.texts)+len(old.texts)) + 40*(len(cur.places)+len(old.places))
	}
	b := make([]byte, room, size+size/16)
	n := 0
	for k, v := range old.texts {
		if _, ok := cur.texts[k]; !ok {
			b = appendSentEntry(b, &k, old.placesOf(v))
			n++
		}
	}
	for k, v := range cur.texts {
		b = appendSentEntry(b, &k, cur.placesOf(v))
		n++
	}
	start := room - len(sentMagic) - uvarintLen(uint64(n))
	copy(b[start:], sentMagic)
	binary.PutUvarint(b[start+len(sentMagic):], uint64(n))
	return b[start:]
}

func appendSentEntry(b []byte, k *sentKey, pl []sentPlace) []byte {
	b = append(b, k[:]...)
	b = binary.AppendUvarint(b, uint64(len(pl)))
	for _, p := range pl {
		b = binary.AppendUvarint(b, uint64(p.start))
		b = binary.AppendUvarint(b, uint64(p.end))
		kind, by := sentNames.list[p.kind], sentNames.list[p.by]
		b = binary.AppendUvarint(b, uint64(len(kind)))
		b = append(b, kind...)
		b = binary.AppendUvarint(b, uint64(len(by)))
		b = append(b, by...)
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(p.score))
		if p.bare {
			b = append(b, 1)
		} else {
			b = append(b, 0)
		}
	}
	return b
}

// uvarintLen is how many bytes binary.AppendUvarint writes for x.
func uvarintLen(x uint64) int {
	n := 1
	for x >= 0x80 {
		x >>= 7
		n++
	}
	return n
}

var errSentFile = errors.New("redact: not a file of texts sent")

// maxSentField bounds a length read from the file: no span's place, kind
// or finder's name is near it.
const maxSentField = 1 << 30

// decodeSent reads a file of either version into a generation of its
// own, read in place: no reader, and a name a place gives is looked up,
// not made, unless it is new. A file that isn't whole is an error, and
// nothing of it is kept. Called with sentMemo held (sentNames).
func decodeSent(b []byte) (sentGen, error) {
	keyLen := 16
	switch {
	case bytes.HasPrefix(b, []byte(sentMagic)):
		b = b[len(sentMagic):]
	case bytes.HasPrefix(b, []byte(sentMagicV1)):
		b, keyLen = b[len(sentMagicV1):], 32
	default:
		return sentGen{}, errSentFile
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
	if bad || n > 2*sentEntries {
		return sentGen{}, errSentFile
	}
	g := sentGen{texts: make(map[sentKey]uint32, n)}
	var pl []sentPlace
	for range n {
		if len(b) < keyLen {
			return sentGen{}, errSentFile
		}
		k := sentKey(b[:16])
		b = b[keyLen:]
		c := num()
		if bad || c > len(b) {
			return sentGen{}, errSentFile
		}
		pl = pl[:0]
		for range c {
			start, end := num(), num()
			kind, by := name(), name()
			if bad || end < start || end > math.MaxUint32 || len(b) < 9 {
				return sentGen{}, errSentFile
			}
			pl = append(pl, sentPlace{start: uint32(start), end: uint32(end), kind: kind, by: by,
				score: math.Float64frombits(binary.LittleEndian.Uint64(b)), bare: b[8] == 1})
			b = b[9:]
		}
		if !g.put(k, pl) {
			return sentGen{}, errSentFile
		}
	}
	if len(b) != 0 {
		return sentGen{}, errSentFile // more than it says: not whole
	}
	// grown by doubling as read: held at its size
	if cap(g.places)-len(g.places) > len(g.places)/8 {
		g.places = slices.Clone(g.places)
		g.at = slices.Clone(g.at)
	}
	return g, nil
}
