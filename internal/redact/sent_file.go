package redact

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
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

const sentMagic = "magpie-sent 1\n"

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
	m, err := decodeSent(b)
	if err != nil || len(m) == 0 {
		return
	}
	// the older generation: what is used again moves to the newer one
	// (sentSpans), and what isn't goes at the next turnover
	if sentMemo.old == nil {
		sentMemo.old = make(map[[32]byte][]span, len(m))
	}
	if sentMemo.cur == nil {
		// a nil newer generation is a turnover at the next sentAdd, which
		// would let go of what was just read
		sentMemo.cur = make(map[[32]byte][]span)
	}
	for k, sp := range m {
		if _, ok := sentMemo.cur[k]; ok {
			continue
		}
		if _, ok := sentMemo.old[k]; !ok {
			sentMemo.old[k] = sp
		}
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
	b := encodeSentGens(sentMemo.cur, sentMemo.old, sentSize)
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

func encodeSent(m map[[32]byte][]span) []byte { return encodeSentGens(m, nil, 0) }

// encodeSentGens encodes old and cur as one map, cur's entry winning for a
// key in both, without making that map, in one walk of each: the entries
// go after room for the file's head, and the head (magic, count) is put
// at the end of that room once the count is known. size is what the last
// write came to, the buffer's first guess.
func encodeSentGens(cur, old map[[32]byte][]span, size int) []byte {
	const room = len(sentMagic) + binary.MaxVarintLen64
	if size < room {
		size = room + 48*(len(cur)+len(old))
	}
	b := make([]byte, room, size+size/16)
	n := 0
	for k, sp := range old {
		if _, ok := cur[k]; !ok {
			b = appendSentEntry(b, &k, sp)
			n++
		}
	}
	for k, sp := range cur {
		b = appendSentEntry(b, &k, sp)
		n++
	}
	start := room - len(sentMagic) - uvarintLen(uint64(n))
	copy(b[start:], sentMagic)
	binary.PutUvarint(b[start+len(sentMagic):], uint64(n))
	return b[start:]
}

func appendSentEntry(b []byte, k *[32]byte, sp []span) []byte {
	b = append(b, k[:]...)
	b = binary.AppendUvarint(b, uint64(len(sp)))
	for _, s := range sp {
		b = binary.AppendUvarint(b, uint64(s.start))
		b = binary.AppendUvarint(b, uint64(s.end))
		b = binary.AppendUvarint(b, uint64(len(s.kind)))
		b = append(b, s.kind...)
		b = binary.AppendUvarint(b, uint64(len(s.by)))
		b = append(b, s.by...)
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(s.score))
		if s.bare {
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

func decodeSent(b []byte) (map[[32]byte][]span, error) {
	if !bytes.HasPrefix(b, []byte(sentMagic)) {
		return nil, errSentFile
	}
	r := bufio.NewReader(bytes.NewReader(b[len(sentMagic):]))
	num := func() (int, error) {
		n, err := binary.ReadUvarint(r)
		if err != nil {
			return 0, err
		}
		if n > maxSentField {
			return 0, errSentFile
		}
		return int(n), nil
	}
	str := func() (string, error) {
		n, err := num()
		if err != nil {
			return "", err
		}
		if n > len(b) {
			return "", errSentFile
		}
		s := make([]byte, n)
		if _, err := io.ReadFull(r, s); err != nil {
			return "", err
		}
		return string(s), nil
	}
	n, err := num()
	if err != nil {
		return nil, err
	}
	if n > 2*sentEntries {
		return nil, errSentFile
	}
	m := make(map[[32]byte][]span, n)
	for range n {
		var k [32]byte
		if _, err := io.ReadFull(r, k[:]); err != nil {
			return nil, err
		}
		c, err := num()
		if err != nil {
			return nil, err
		}
		if c > len(b) {
			return nil, errSentFile
		}
		sp := make([]span, 0, c)
		for range c {
			var s span
			if s.start, err = num(); err != nil {
				return nil, err
			}
			if s.end, err = num(); err != nil {
				return nil, err
			}
			if s.end < s.start {
				return nil, errSentFile
			}
			if s.kind, err = str(); err != nil {
				return nil, err
			}
			if s.by, err = str(); err != nil {
				return nil, err
			}
			var f [9]byte
			if _, err := io.ReadFull(r, f[:]); err != nil {
				return nil, err
			}
			s.score = math.Float64frombits(binary.LittleEndian.Uint64(f[:8]))
			s.bare = f[8] == 1
			sp = append(sp, s)
		}
		m[k] = sp
	}
	if _, err := r.ReadByte(); err != io.EOF {
		return nil, errSentFile // more than it says: not whole
	}
	return m, nil
}
