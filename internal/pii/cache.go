package pii

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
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
	saving sync.Mutex
	// saves counts a timer's write from when it is set until it is
	// done, so a test's cleanup can wait for one under way.
	saves sync.WaitGroup
}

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
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	es, err := decodeCache(b)
	if err != nil {
		return // a file cut short or not ours: nothing is kept, the model asked again
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for _, e := range es {
		if _, ok := cache.m[e.k]; !ok {
			cache.put(e.k, e.fs)
		}
	}
}

// saveSoon writes the file saveAfter from now, unless a write is due.
func (bk *backend) saveSoon() {
	disk := bk.disk
	disk.mu.Lock()
	defer disk.mu.Unlock()
	if disk.timer == nil {
		disk.saves.Add(1)
		disk.timer = time.AfterFunc(saveAfter, func() {
			defer disk.saves.Done()
			disk.mu.Lock()
			disk.timer = nil
			disk.mu.Unlock()
			bk.saveCache()
		})
	}
}

// saveCache writes what cache holds, oldest first, to a file beside the
// old one and renames it over it: a reader never sees half of it.
func saveCache() error { return pf.saveCache() }

func (bk *backend) saveCache() error {
	disk, cache := bk.disk, bk.cache
	disk.saving.Lock()
	defer disk.saving.Unlock()
	cache.mu.Lock()
	b := encodeCache(cache)
	cache.mu.Unlock()
	p := bk.path()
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
	for e := c.ll.Back(); e != nil; e = e.Prev() {
		en := e.Value.(*entry)
		size += 34
		for _, f := range en.fs {
			size += 13 + min(len(f.Label), 255)
		}
	}
	b := make([]byte, 0, size)
	b = append(b, cacheMagic...)
	b = binary.LittleEndian.AppendUint32(b, uint32(c.ll.Len()))
	for e := c.ll.Back(); e != nil; e = e.Prev() {
		en := e.Value.(*entry)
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
