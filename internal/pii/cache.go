package pii

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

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
	// cache (some 2 MB) again for a burst's few answers. file is "" when
	// that isn't known, and the next write is the whole cache.
	file  string
	count int
	size  int64
	info  os.FileInfo
	// speed is the model's speed the sent file holds (saveSent), held
	// under saving
	speed float64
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
	es, err := decodeCache(b)
	if err != nil {
		return // a file cut short or not ours: nothing is kept, the model asked again
	}
	if bytes.HasPrefix(b, []byte(cacheMagic)) {
		if info, err := os.Stat(p); err == nil && info.Size() == int64(len(b)) {
			disk.saving.Lock()
			disk.file, disk.count, disk.size, disk.info = p, len(es), info.Size(), info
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
		for k := range cache.m {
			had[k] = true
		}
	}
	for _, e := range es {
		if !had[e.k] {
			cache.place(e.k, e.fs)
		}
	}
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
			if i, ok := cache.m[k]; ok {
				add = appendEntry(add, &cache.slots[i].entry)
				n++
			}
		}
		cache.fresh = nil
		cache.mu.Unlock()
		if n == 0 {
			return nil
		}
		if disk.appendCache(p, add, n) == nil {
			return nil
		}
		disk.file = "" // the file is not as it was: written whole
		cache.mu.Lock()
	}
	b := encodeCache(cache)
	n := cache.len()
	cache.fresh, cache.lost = nil, false
	cache.mu.Unlock()
	err := writeWhole(p, b)
	if err != nil {
		disk.file = ""
		cache.mu.Lock()
		cache.fresh, cache.lost = nil, true // written whole next time
		cache.mu.Unlock()
		return err
	}
	disk.file, disk.count, disk.size, disk.info = "", 0, 0, nil
	if info, err := os.Stat(p); err == nil && info.Size() == int64(len(b)) {
		disk.file, disk.count, disk.size, disk.info = p, n, info.Size(), info
	}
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

// sentKept is how many hashes the sent file holds at most.
const sentKept = 10000

// sentPath is where bk's sent file is: beside its cache file.
func (bk *backend) sentPath() string { return strings.TrimSuffix(bk.path(), ".bin") + ".sent" }

// loadSent reads the sent file, the first time Find is asked (with
// disk.mu held). A file cut short or not ours is read as empty.
func (bk *backend) loadSent() {
	b, err := os.ReadFile(bk.sentPath())
	n := len(sentMagic) + 12
	if err != nil || len(b) < n || string(b[:len(sentMagic)]) != sentMagic {
		return
	}
	v := math.Float64frombits(binary.LittleEndian.Uint64(b[len(sentMagic):]))
	count := int(binary.LittleEndian.Uint32(b[len(sentMagic)+8:]))
	if len(b) != n+count*32 || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return
	}
	ks := make([][32]byte, count)
	for i := range ks {
		copy(ks[i][:], b[n+i*32:])
	}
	bk.sent.keep(ks)
	if v > 0 && bk.speed.CompareAndSwap(0, math.Float64bits(v)) {
		bk.disk.saving.Lock()
		bk.disk.speed = v
		bk.disk.saving.Unlock()
	}
}

// saveSent writes the sent file when a hash was added to the set, or the
// speed moved by a tenth, since it was last written. What the cache
// holds (the model read it since) is left out.
func (bk *backend) saveSent() error {
	disk := bk.disk
	disk.saving.Lock()
	defer disk.saving.Unlock()
	v := math.Float64frombits(bk.speed.Load())
	moved := v > 0 && math.Abs(v-disk.speed) > disk.speed/10
	bk.cache.mu.Lock()
	ks, ok := bk.sent.take(func(k [32]byte) bool { _, read := bk.cache.m[k]; return read }, sentKept, moved)
	bk.cache.mu.Unlock()
	if !ok {
		return nil
	}
	b := make([]byte, 0, len(sentMagic)+12+len(ks)*32)
	b = append(b, sentMagic...)
	b = binary.LittleEndian.AppendUint64(b, math.Float64bits(v))
	b = binary.LittleEndian.AppendUint32(b, uint32(len(ks)))
	for _, k := range ks {
		b = append(b, k[:]...)
	}
	if err := writeWhole(bk.sentPath(), b); err != nil {
		bk.sent.again()
		return err
	}
	disk.speed = v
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
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, d.info) || info.Size() != d.size {
		return errNotOurs
	}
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
	if info, err = f.Stat(); err != nil {
		return err
	}
	d.count += n
	d.size += int64(len(add))
	d.info = info
	return nil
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
	c.oldestFirst(func(en *entry) {
		size += 34
		for _, f := range en.fs {
			size += 13 + min(len(f.Label), 255)
		}
	})
	b := make([]byte, 0, size)
	b = append(b, cacheMagic...)
	b = binary.LittleEndian.AppendUint32(b, uint32(c.len()))
	c.oldestFirst(func(en *entry) { b = appendEntry(b, en) })
	return b
}

// appendEntry is en as the file holds it: its hash, its spans' count and
// each span's start, end, score and label.
func appendEntry(b []byte, en *entry) []byte {
	b = append(b, en.k[:]...)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(en.fs)))
	for _, f := range en.fs {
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

// decodeCache reads what encodeCache wrote. The file holds a label for
// every span, from a handful of names: each name is made once, and every
// span with it shares it.
func decodeCache(b []byte) ([]entry, error) {
	scored := bytes.HasPrefix(b, []byte(cacheMagic))
	if !scored && !bytes.HasPrefix(b, []byte(cacheMagic1)) {
		return nil, errBadCache
	}
	p := b[len(cacheMagic):]
	if len(p) < 4 {
		return nil, io.ErrUnexpectedEOF
	}
	n := binary.LittleEndian.Uint32(p)
	p = p[4:]
	if n > uint32(len(b)/34) { // each entry is 34 bytes at least
		return nil, errBadCache
	}
	head := 8 // a span's start and end, then its score if scored
	if scored {
		head = 12
	}
	labels := map[string]string{}
	out := make([]entry, 0, n)
	for i := uint32(0); i < n; i++ {
		if len(p) < 34 {
			return nil, io.ErrUnexpectedEOF
		}
		var e entry
		copy(e.k[:], p)
		spans := int(binary.LittleEndian.Uint16(p[32:]))
		p = p[34:]
		if spans > len(p)/(head+1) {
			return nil, io.ErrUnexpectedEOF
		}
		if spans > 0 {
			e.fs = make([]redact.Found, 0, spans)
		}
		for j := 0; j < spans; j++ {
			if len(p) < head+1 {
				return nil, io.ErrUnexpectedEOF
			}
			start, end := binary.LittleEndian.Uint32(p), binary.LittleEndian.Uint32(p[4:])
			score := float32(1)
			if scored {
				score = math.Float32frombits(binary.LittleEndian.Uint32(p[8:]))
				if !(score >= 0 && score <= 1) {
					return nil, errBadCache
				}
			}
			l := int(p[head])
			p = p[head+1:]
			if len(p) < l {
				return nil, io.ErrUnexpectedEOF
			}
			name := p[:l]
			p = p[l:]
			if start >= end {
				return nil, errBadCache
			}
			label, ok := labels[string(name)]
			if !ok {
				label = string(name)
				labels[label] = label
			}
			e.fs = append(e.fs, redact.Found{Start: int(start), End: int(end), Label: label, Score: float64(score)})
		}
		out = append(out, e)
	}
	if len(p) > 0 {
		return nil, errBadCache // more than it said
	}
	return out, nil
}
