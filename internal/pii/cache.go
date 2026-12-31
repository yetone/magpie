package pii

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/fileid"
	"github.com/yetone/magpie/internal/redact"
)

// What Find learned is kept on disk too, so that a restart doesn't ask the
// model about every history again: after one, each request's whole
// history was a miss, and on a CPU the requests queued for minutes behind
// each other (#3682). The file holds a text's sha256, and where in it the
// model found what, with the label: never the text. It is named for the
// model it came from, so another model's answers are never read as this
// one's, and lives with the model, in magpie's cache (Remove deletes it).

// cacheMagic starts the file; a file that doesn't start with it (or
// cacheMagic1), or ends part way, is read as empty.
const cacheMagic = "pfound02"

// cacheMagic1 starts a file written before a span kept its score, and
// only what was over the model's default threshold. Its spans are read
// as sure (score 1), masked at any threshold as they were before; a
// text not in it is asked about with its scores.
const cacheMagic1 = "pfound01"

func cachePath() string { return filepath.Join(dir(), "found-"+modelSHA[:12]+".bin") }

// saveAfter is how long after an answer the file is written: one write
// for a burst of requests.
var saveAfter = 2 * time.Second

// diskState is a backend's cache file: read once, written saveAfter
// after an answer.
type diskState struct {
	mu     sync.Mutex
	loaded string // the file read into cache, once
	timer  *time.Timer
	found  bool // the timer writes the cache file too (saveSoon)
	saving sync.Mutex
	// saves counts a timer's write from when it is set until it is
	// done, so a test's cleanup can wait for one under way.
	saves sync.WaitGroup

	// What saving knows is in the file at file, held under saving: it
	// holds count entries in size bytes, as this process read or wrote
	// it last (info). A write adds what was learnt since to its end and
	// counts it in the head (appendCache), rather than write the whole
	// cache (some 10 MB) again for a burst's few answers. file is "" when
	// that isn't known, and the next write is the whole cache.
	leftFile
	// sent is the same of the sent file (saveSent), and speed the model's
	// speed it holds; both held under saving
	sent  leftFile
	speed float64
}

// leftFile is a file as this process left it: its path ("" when not
// known), how many entries it holds, in how many bytes, and which file it
// is.
type leftFile struct {
	file  string
	count int
	size  int64
	info  os.FileInfo
}

// leave notes that the file at p holds count entries in size bytes, or
// that nothing is known when it isn't that long.
func (l *leftFile) leave(p string, count, size int) {
	*l = leftFile{}
	if info, err := fileid.Stat(p); err == nil && info.Size() == int64(size) {
		*l = leftFile{p, count, info.Size(), info}
	}
}

// The file is written whole again once it holds half as many entries
// again as the cache, so what is evicted from the cache doesn't stay in
// it for ever.
func (d *diskState) roomFor(c *lru, n int) bool { return d.count+n <= c.max+c.max/2 }

var disk diskState

// loadCache reads the file into cache, the first time Find is asked.
func (bk *backend) loadCache() {
	disk, cache := bk.disk, bk.cache
	disk.mu.Lock()
	defer disk.mu.Unlock()
	p := bk.path()
	if disk.loaded == p {
		return
	}
	disk.loaded = p
	bk.loadSent()
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	n, err := readEntries(b, func([32]byte, []redact.Found) {})
	if err != nil {
		return // a file cut short or not ours: nothing is kept, the model asked again
	}
	if bytes.HasPrefix(b, []byte(cacheMagic)) {
		if info, err := fileid.Stat(p); err == nil && info.Size() == int64(len(b)) {
			disk.saving.Lock()
			disk.file, disk.count, disk.size, disk.info = p, n, info.Size(), info
			disk.saving.Unlock()
		}
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	// What the cache holds already stays. A text written twice (its
	// answer added again) is read as its last.
	var had map[[32]byte]bool
	if cache.len() > 0 {
		had = make(map[[32]byte]bool, cache.len())
		cache.oldestFirst(func(s *slot) { had[s.k] = true })
	}
	cache.filed = 0
	var room []byte
	readEntries(b, func(k [32]byte, fs []redact.Found) {
		cache.filed++
		if !had[k] {
			room = cache.pack(room[:0], fs)
			cache.place(k, packed(room))
		}
	})
}

// saveSoon writes the file saveAfter from now, unless a write is due.
func (bk *backend) saveSoon() { bk.saveAfter(true) }

// saveSentSoon writes the sent file saveAfter from now, and the cache
// file only if saveSoon asked for it meanwhile: a request's mark, before
// the model read anything of it, doesn't write a cache file with
// nothing new in it.
func (bk *backend) saveSentSoon() { bk.saveAfter(false) }

func (bk *backend) saveAfter(found bool) {
	disk := bk.disk
	disk.mu.Lock()
	defer disk.mu.Unlock()
	disk.found = disk.found || found
	if disk.timer == nil {
		disk.saves.Add(1)
		disk.timer = time.AfterFunc(saveAfter, func() {
			defer disk.saves.Done()
			disk.mu.Lock()
			disk.timer = nil
			found := disk.found
			disk.found = false
			disk.mu.Unlock()
			if found {
				bk.saveCache()
			}
			bk.saveSent()
		})
	}
}

// saveCache adds what the cache learnt since the last write to the end
// of the file (appendCache), or writes what it holds, oldest first, to a
// file beside the old one and renames it over it: a reader never sees
// half of it.
func saveCache() error { return pf.saveCache() }

func (bk *backend) saveCache() error {
	disk, cache := bk.disk, bk.cache
	disk.saving.Lock()
	defer disk.saving.Unlock()
	p := bk.path()
	cache.mu.Lock()
	if !cache.lost && disk.file == p && disk.roomFor(cache, len(cache.fresh)) {
		var add []byte
		n := 0
		for k := range cache.fresh {
			if i, ok := cache.find(k); ok {
				add = cache.appendEntry(add, cache.slot(i))
				n++
			}
		}
		cache.fresh = nil
		cache.mu.Unlock()
		if n == 0 {
			return nil
		}
		if disk.appendCache(p, add, n) == nil {
			cache.mu.Lock()
			cache.filed += n
			cache.mu.Unlock()
			return nil
		}
		disk.file = "" // the file is not as it was: written whole
		cache.mu.Lock()
	}
	b := encodeCache(cache)
	n := cache.len()
	cache.fresh, cache.lost = nil, false
	cache.filedWhole()
	cache.mu.Unlock()
	err := writeWhole(p, b)
	if err != nil {
		disk.file = ""
		cache.mu.Lock()
		cache.fresh, cache.lost = nil, true // written whole next time
		cache.mu.Unlock()
		return err
	}
	disk.leave(p, n, len(b))
	return nil
}

// What a request sent without the model's reading (the backlog of the
// requests after it, backend.sent) and the model's speed of late
// (backend.speed) are kept beside the cache file too, and read with it.
// Before, a restart forgot both. Each conversation's history sent
// unread before it was then taken for text its next request adds, and
// waited for where the model would read it in time, though it goes as
// it went (redact's sentSpans, kept on disk); and the first requests,
// with no speed known, waited for every text they added with no plan,
// to their bound in the queue (MoChou on Discord, 12-19: every request
// that waited 1.8s or more of 138 came in the 8 minutes after a
// restart). The file holds sentMagic, the speed (a float64's bits), a
// count, and the hashes of what is still unread: never a text.
const sentMagic = "psent001"

// sentKept is how many hashes a write of the whole sent file holds at
// most. What is added to its end since may be half as many again; past
// that it is written whole.
const sentKept = 10000

// sentHead is how long the sent file is before its first hash.
const sentHead = len(sentMagic) + 12

// sentPath is where bk's sent file is: beside its cache file.
func (bk *backend) sentPath() string { return strings.TrimSuffix(bk.path(), ".bin") + ".sent" }

// loadSent reads the sent file, the first time Find is asked (with
// disk.mu held). A file cut short or not ours is read as empty.
func (bk *backend) loadSent() {
	p := bk.sentPath()
	b, err := os.ReadFile(p)
	if err != nil || len(b) < sentHead || string(b[:len(sentMagic)]) != sentMagic {
		return
	}
	v := math.Float64frombits(binary.LittleEndian.Uint64(b[len(sentMagic):]))
	count := int(binary.LittleEndian.Uint32(b[len(sentMagic)+8:]))
	if len(b) != sentHead+count*32 || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return
	}
	ks := make([][32]byte, count)
	for i := range ks {
		copy(ks[i][:], b[sentHead+i*32:])
	}
	bk.sent.keep(ks)
	bk.disk.saving.Lock()
	defer bk.disk.saving.Unlock()
	bk.disk.sent.leave(p, count, len(b))
	if v > 0 && bk.speed.CompareAndSwap(0, math.Float64bits(v)) {
		bk.disk.speed = v
	}
}

// saveSent saves the hashes added to the set since it was last saved, and
// the speed once it moved by a tenth. What the cache holds (the model read
// it since) is left out, so a request read in time writes nothing. The
// rest goes to the end of the file: the whole of it, up to 320 KB, was
// written again and synced after every request with a new text, most often
// with the bytes it held. The file is written whole when it isn't as this
// process left it, or is full.
func (bk *backend) saveSent() error {
	disk := bk.disk
	disk.saving.Lock()
	defer disk.saving.Unlock()
	v := math.Float64frombits(bk.speed.Load())
	moved := v > 0 && math.Abs(v-disk.speed) > disk.speed/10
	read := func(k [32]byte) bool { _, ok := bk.cache.find(k); return ok }
	p := bk.sentPath()
	bk.cache.mu.Lock()
	ks, whole := bk.sent.takeFresh(read)
	bk.cache.mu.Unlock()
	if !whole && len(ks) == 0 && !moved {
		return nil
	}
	if !whole && disk.sent.file == p && disk.sent.count+len(ks) <= sentKept+sentKept/2 {
		head := appendSentHead(nil, v, disk.sent.count+len(ks))
		if disk.sent.add(appendHashes(nil, ks), len(ks), head) == nil {
			disk.speed = v
			return nil
		}
	}
	bk.cache.mu.Lock()
	ks = bk.sent.take(read, sentKept)
	bk.cache.mu.Unlock()
	b := appendHashes(appendSentHead(make([]byte, 0, sentHead+len(ks)*32), v, len(ks)), ks)
	disk.sent = leftFile{}
	if err := writeWhole(p, b); err != nil {
		bk.sent.again()
		return err
	}
	disk.sent.leave(p, len(ks), len(b))
	disk.speed = v
	return nil
}

// appendSentHead adds the head of a sent file of n hashes to b.
func appendSentHead(b []byte, speed float64, n int) []byte {
	b = append(b, sentMagic...)
	b = binary.LittleEndian.AppendUint64(b, math.Float64bits(speed))
	return binary.LittleEndian.AppendUint32(b, uint32(n))
}

func appendHashes(b []byte, ks [][32]byte) []byte {
	b = slices.Grow(b, len(ks)*32)
	for i := range ks {
		b = append(b, ks[i][:]...)
	}
	return b
}

// add writes n entries, b, to the end of the file, then head, which
// counts them, over its start. It isn't synced: a power cut may lose the
// hashes last added, or leave a file whose length and count disagree,
// which is read as empty. A file this process didn't leave so isn't
// touched.
func (l *leftFile) add(b []byte, n int, head []byte) error {
	f, err := l.open(l.file)
	if err != nil {
		return err
	}
	defer f.Close()
	if len(b) > 0 {
		if _, err := f.WriteAt(b, l.size); err != nil {
			return err
		}
	}
	if _, err := f.WriteAt(head, 0); err != nil {
		return err
	}
	return l.added(f, n, len(b))
}

// open opens the file at p to add to it, if it is still as l has it.
func (l *leftFile) open(p string) (*os.File, error) {
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && (!os.SameFile(info, l.info) || info.Size() != l.size) {
		err = errNotOurs
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// added notes that f, l's file, holds n entries more in size bytes more.
func (l *leftFile) added(f *os.File, n, size int) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	l.count += n
	l.size += int64(size)
	l.info = info
	return nil
}

// errNotOurs is a cache file another process wrote, or moved, since this
// one read or wrote it.
var errNotOurs = errors.New("the cache file changed")

// appendCache adds n entries, add, to the end of the file at p, then
// counts them in its head. A file this process didn't leave so isn't
// touched. Cut off part way, the file's count and its length disagree,
// and it is read as empty, as a half-written file always was.
func (d *diskState) appendCache(p string, add []byte, n int) error {
	f, err := d.open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteAt(add, d.size); err != nil {
		return err
	}
	var head [4]byte
	binary.LittleEndian.PutUint32(head[:], uint32(d.count+n))
	if _, err := f.WriteAt(head[:], int64(len(cacheMagic))); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return d.added(f, n, len(add))
}

// writeWhole writes b to a file beside p and renames it over p.
func writeWhole(p string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(p), "found-*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// encodeCache is c, oldest first: the magic, a count, then each entry's
// hash, its spans' count and each span's start, end, score (a float32)
// and label.
func encodeCache(c *lru) []byte {
	size := len(cacheMagic) + 4
	c.oldestFirst(func(s *slot) {
		size += 34
		for f := range c.each(c.foundIn(s)) {
			size += 13 + min(len(f.Label), 255)
		}
	})
	b := make([]byte, 0, size)
	b = append(b, cacheMagic...)
	b = binary.LittleEndian.AppendUint32(b, uint32(c.len()))
	c.oldestFirst(func(s *slot) { b = c.appendEntry(b, s) })
	return b
}

// appendEntry is s's entry as the file holds it: its hash, its spans' count
// and each span's start, end, score and label.
func (c *lru) appendEntry(b []byte, s *slot) []byte {
	p := c.foundIn(s)
	b = append(b, s.k[:]...)
	b = binary.LittleEndian.AppendUint16(b, uint16(p.count()))
	for f := range c.each(p) {
		label := f.Label
		if len(label) > 255 {
			label = label[:255]
		}
		b = binary.LittleEndian.AppendUint32(b, uint32(f.Start))
		b = binary.LittleEndian.AppendUint32(b, uint32(f.End))
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(f.Score)))
		b = append(b, byte(len(label)))
		b = append(b, label...)
	}
	return b
}

var errBadCache = errors.New("not a cache file")

// readEntries reads what encodeCache wrote: it calls f with each entry's
// hash and spans, oldest first, and gives how many there are. fs is one
// slice, used again for the next entry: a file can hold 75,000, and all of
// them as slices of their own are twice the file's own size. The file holds
// a label for every span, from a handful of names: each name is made once.
// f has been called with what came before a part that can't be read, so a
// file is read once through with nothing kept before what it holds is.
func readEntries(b []byte, f func(k [32]byte, fs []redact.Found)) (int, error) {
	scored := bytes.HasPrefix(b, []byte(cacheMagic))
	if !scored && !bytes.HasPrefix(b, []byte(cacheMagic1)) {
		return 0, errBadCache
	}
	p := b[len(cacheMagic):]
	if len(p) < 4 {
		return 0, io.ErrUnexpectedEOF
	}
	n := binary.LittleEndian.Uint32(p)
	p = p[4:]
	if n > uint32(len(b)/34) { // each entry is 34 bytes at least
		return 0, errBadCache
	}
	head := 8 // a span's start and end, then its score if scored
	if scored {
		head = 12
	}
	labels := map[string]string{}
	var fs []redact.Found
	for range n {
		if len(p) < 34 {
			return 0, io.ErrUnexpectedEOF
		}
		k := [32]byte(p)
		spans := int(binary.LittleEndian.Uint16(p[32:]))
		p = p[34:]
		if spans > len(p)/(head+1) {
			return 0, io.ErrUnexpectedEOF
		}
		fs = fs[:0]
		for range spans {
			if len(p) < head+1 {
				return 0, io.ErrUnexpectedEOF
			}
			start, end := binary.LittleEndian.Uint32(p), binary.LittleEndian.Uint32(p[4:])
			score := float32(1)
			if scored {
				score = math.Float32frombits(binary.LittleEndian.Uint32(p[8:]))
				if !(score >= 0 && score <= 1) {
					return 0, errBadCache
				}
			}
			l := int(p[head])
			p = p[head+1:]
			if len(p) < l {
				return 0, io.ErrUnexpectedEOF
			}
			name := p[:l]
			p = p[l:]
			if start >= end {
				return 0, errBadCache
			}
			label, ok := labels[string(name)]
			if !ok {
				label = string(name)
				labels[label] = label
			}
			fs = append(fs, redact.Found{Start: int(start), End: int(end), Label: label, Score: float64(score)})
		}
		f(k, fs)
	}
	if len(p) > 0 {
		return 0, errBadCache // more than it said
	}
	return int(n), nil
}
