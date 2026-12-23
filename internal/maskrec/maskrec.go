// Package maskrec keeps the record of what masking swapped for
// placeholders before a request went to a vendor, for Settings → Privacy & Security
// to show: which kinds, found by which finder, going to whom.
//
// A value itself is never written down. A record holds each value's
// placeholder, its kind, its finder, and a hint (its first character or a
// key's prefix, and its length). The value behind a placeholder is known
// only to the masker's memory while magpie runs (gwmw.Teller.Value), and
// the text around it as the vendor saw it is kept in memory only, for the
// latest records.
//
// A day is a file of its own, one request a line, under
// ~/.config/magpie/masking, kept keepDays days and keepBytes in all.
package maskrec

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"hash/maphash"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/klauspost/compress/zstd"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/zstdidle"
)

const (
	keepDays  = 30
	keepBytes = 100 << 20
	// keepSnips is how many of the latest records memory keeps, with the
	// text around their values
	keepSnips = 400
	// keepSent is how many of the latest requests memory keeps whole, as
	// the vendor got them, up to sentMax each: the 脱敏 page shows a
	// request's text from it, its values put back from the masker's
	// memory, and sentBudget in all, as stored: zstd, since a request is
	// JSON that repeats itself and a busy gateway held 64 MB of them
	// (#2278). A screenshot's base64 hardly compresses, so the budget is
	// half what it was whole.
	keepSent   = 100
	sentMax    = 4 << 20
	sentBudget = 32 << 20
	// sentBlock is the size a request is cut into, zstd each: the
	// requests of a conversation start the same, each the one before with
	// a turn added, so the latest requests share most of their blocks
	// and memory keeps one of each (sentChunk). Replayed real Claude Code
	// sessions kept their latest 100 requests in 8.6 MB, where one frame
	// each took 76 MB; 16 KiB blocks took 7.8 MB, 64 KiB 10.3 MB.
	sentBlock = 32 << 10
	dayForm   = "2006-01-02"
)

// Unread is a Value's Action for an image sent as written because its
// text couldn't be read (gwmw.Unread).
const Unread = "unread"

// SentMax is the longest request a record keeps as sent; a longer one is
// kept as nothing, so a caller need not copy it.
const SentMax = sentMax

// Value is one value a request had masked, as often as it had it.
type Value struct {
	Placeholder string `json:"p"`
	Kind        string `json:"k"`
	By          string `json:"b"`           // the finder: rule, yours, word, model or known
	Head        string `json:"h,omitempty"` // its first character, or a key's prefix
	Len         int    `json:"l"`           // its length in characters
	N           int    `json:"n"`           // the places the request had it
	// Action: "" masked, "warn" sent as written (the user asked to be
	// told only), "block" masked and the request held back, "unread" an
	// image sent as written, its text not read (Kind IMAGE, no
	// placeholder, N the images)
	Action string `json:"a,omitempty"`
	// Image: found in the text of an image the request carried, and
	// covered there, with its placeholder drawn in the box, which the
	// answer's restore puts back as it does a text one's (an older
	// magpie's record: a plain box, which nothing put back)
	Image bool `json:"img,omitempty"`
}

// Record is one request's masking.
type Record struct {
	Key      int64     `json:"key"` // unique, later records larger
	Time     time.Time `json:"t"`
	Route    int64     `json:"route,omitempty"` // its route in the trace, where it has one
	What     string    `json:"what"`            // chat, search, image, video, embeddings, audio, skydive, count
	Agent    string    `json:"agent,omitempty"`
	Session  string    `json:"session,omitempty"`
	Provider string    `json:"provider,omitempty"`
	Model    string    `json:"model,omitempty"`
	N        int       `json:"n"` // values swapped, each place counted
	Values   []Value   `json:"values,omitempty"`
	// Blocked: the request was held back, sent to no one, for a value
	// of a kind the user set to block
	Blocked bool `json:"blocked,omitempty"`
	// Snips: by placeholder, the text around its first place as the
	// vendor saw it; in memory only
	Snips map[string]string `json:"snips,omitempty"`
	// Took is how long masking the request took, in microseconds
	Took int64 `json:"took,omitempty"`
	// Back: by placeholder, the places the answer had it put back; in
	// memory only, told once the answer is done (Restored)
	Back map[string]int `json:"back,omitempty"`
	// Sent is the request as the vendor got it; in memory only, for the
	// latest keepSent, and never in a list (SentOf)
	Sent string `json:"-"`
}

// Dir is where the days are kept.
var Dir = func() string { return filepath.Join(appdir.Config(), "masking") }

// clock is what day it is; a variable for the tests.
var clock = time.Now

var store struct {
	mu     sync.Mutex
	last   int64
	pruned time.Time
	days   map[string]*dayAgg // a day's file → what it holds, as of its size
	snips  []Record           // the latest records, with their snips
	sent   []kept             // the latest records' Sent, oldest first
	// chunks is every block of the kept Sents, by the hash of the request
	// up to its end (sentKey)
	chunks map[sentKey]*sentChunk
	// sentBytes is their bodies in all, as stored: each chunk once
	sentBytes int
	// first is each placeholder by the key of the first record that had
	// it, and firstRead whether the days on disk are in it (first.go)
	first     map[string]int64
	firstRead bool
}

// kept is a record's Sent: its whole sentBlocks, in order, then the rest
// of it, zstd.
type kept struct {
	key    int64
	chunks []*sentChunk
	tail   []byte
}

// sentChunk is a sentBlock of one or more kept Sents, zstd, and how many
// have it.
type sentChunk struct {
	key  sentKey
	z    []byte
	refs int
}

// sentKey is the hash of a request up to the end of one of its blocks,
// with two seeds: a block is shared only by requests the same from their
// first byte to its last, so a key never hands one request's text to
// another.
type sentKey struct{ a, b uint64 }

var sentSeeds = [2]maphash.Seed{maphash.MakeSeed(), maphash.MakeSeed()}

// sentKeys is the key of each whole sentBlock of body.
func sentKeys(body []byte) []sentKey {
	n := len(body) / sentBlock
	if n == 0 {
		return nil
	}
	keys := make([]sentKey, n)
	var a, b maphash.Hash
	a.SetSeed(sentSeeds[0])
	b.SetSeed(sentSeeds[1])
	for i := range keys {
		part := body[i*sentBlock : (i+1)*sentBlock]
		a.Write(part)
		b.Write(part)
		keys[i] = sentKey{a.Sum64(), b.Sum64()}
	}
	return keys
}

// keepSentLocked keeps body as the Sent of the record key, the blocks it
// shares with a kept one shared: z has, by index, the blocks it compressed
// that weren't kept when it looked (another request may have kept one since).
func keepSentLocked(key int64, body []byte, keys []sentKey, z map[int][]byte, tail []byte) {
	if store.chunks == nil {
		store.chunks = map[sentKey]*sentChunk{}
	}
	k := kept{key: key, chunks: make([]*sentChunk, len(keys)), tail: tail}
	for i, sk := range keys {
		c := store.chunks[sk]
		if c == nil {
			b, ok := z[i]
			if !ok {
				// let go by another request since it looked: rare, so
				// compressed here, under the lock
				b = sentEnc.EncodeAllCopy(body[i*sentBlock : (i+1)*sentBlock])
			}
			c = &sentChunk{key: sk, z: b}
			store.chunks[sk] = c
			store.sentBytes += len(c.z)
		}
		c.refs++
		k.chunks[i] = c
	}
	store.sentBytes += len(tail)
	store.sent = append(store.sent, k)
}

// dropSentLocked lets the oldest kept Sent go, and each of its blocks no
// other has.
func dropSentLocked() {
	k := store.sent[0]
	store.sent[0] = kept{}
	store.sent = store.sent[1:]
	store.sentBytes -= len(k.tail)
	for _, c := range k.chunks {
		if c.refs--; c.refs == 0 {
			store.sentBytes -= len(c.z)
			delete(store.chunks, c.key)
		}
	}
}

var (
	// sentEnc is let go a minute after the last record (zstdidle)
	sentEnc = zstdidle.New(time.Minute, func() *zstd.Encoder {
		e, _ := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithEncoderCRC(false),
			zstd.WithWindowSize(1<<20), zstd.WithEncoderConcurrency(2), zstd.WithLowerEncoderMem(true))
		return e
	})
	sentDec = sync.OnceValue(func() *zstd.Decoder {
		d, _ := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true),
			zstd.WithDecoderMaxMemory(sentMax))
		return d
	})
)

// inTest says Add writes nothing: in a test binary testenv isolated, a
// write still going as a test ends would put masking/ back into its
// temporary HOME (see the gateway's keepsRoutes).
func inTest() bool { return os.Getenv("MAGPIE_TEST_SANDBOX") != "" && !ownTest }

// ownTest is set by this package's tests, which read what they write.
var ownTest = false

// Add records r, its Values made from hits as they came: one for each
// placeholder, counted. It returns r as recorded. Errors are swallowed:
// keeping the record must never break a request.
func Add(r Record) Record {
	r, done := Hold(r)
	done("", "")
	return r
}

// Hold is Add for a request whose provider isn't known yet: a group's
// member that fails passes it to the next, so the one it is planned for
// may never get it (Max You and Linka on Discord: the records named the
// group's first member, which no request had reached). r is in memory at
// once, for its route's badge and the answer's Restored, and goes on disk,
// where the summary counts it, once done is told the provider and model
// that had it last ("" keeps r's). Only done's first call counts.
func Hold(r Record) (Record, func(provider, model string)) {
	if len(r.Values) == 0 && r.N == 0 {
		return r, func(string, string) {}
	}
	r.Values = merged(r.Values)
	if r.Time.IsZero() {
		r.Time = clock()
	}
	var body, tail []byte
	var keys []sentKey
	var blocks map[int][]byte
	if r.Sent != "" && len(r.Sent) <= sentMax {
		// read in place: only hashed and compressed here, never kept or
		// written, so the string's bytes needn't be copied first
		body = unsafe.Slice(unsafe.StringData(r.Sent), len(r.Sent))
		keys = sentKeys(body)
		// only the blocks not kept yet are compressed: a conversation's
		// next request is mostly the one before
		store.mu.Lock()
		for i, k := range keys {
			if store.chunks[k] == nil {
				if blocks == nil {
					blocks = map[int][]byte{}
				}
				blocks[i] = nil
			}
		}
		store.mu.Unlock()
		for i := range blocks {
			blocks[i] = sentEnc.EncodeAllCopy(body[i*sentBlock : (i+1)*sentBlock])
		}
		tail = sentEnc.EncodeAllCopy(body[len(keys)*sentBlock:])
	}
	r.Sent = ""
	store.mu.Lock()
	defer store.mu.Unlock()
	r.Key = r.Time.UnixNano()
	if r.Key <= store.last {
		r.Key = store.last + 1
	}
	store.last = r.Key
	if body != nil {
		keepSentLocked(r.Key, body, keys, blocks, tail)
	}
	for len(store.sent) > keepSent || store.sentBytes > sentBudget {
		dropSentLocked()
	}
	store.snips = append(store.snips, r)
	if store.first != nil {
		noteFirst(store.first, r)
	}
	if len(store.snips) > keepSnips {
		store.snips = append([]Record(nil), store.snips[len(store.snips)-keepSnips:]...)
	}
	var once sync.Once
	return r, func(provider, model string) { once.Do(func() { settle(r, provider, model) }) }
}

// settle gives r the provider and model that had it, in memory, and
// writes it to its day.
func settle(r Record, provider, model string) {
	r.Provider, r.Model = cmp.Or(provider, r.Provider), cmp.Or(model, r.Model)
	store.mu.Lock()
	defer store.mu.Unlock()
	if i := at(r.Key); i >= 0 {
		store.snips[i].Provider, store.snips[i].Model = r.Provider, r.Model
	}
	if inTest() {
		return
	}
	disk := r
	disk.Snips, disk.Back = nil, nil
	b, err := json.Marshal(disk)
	if err != nil {
		return
	}
	dir := Dir()
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	path := filepath.Join(dir, r.Time.Local().Format(dayForm)+".jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	before, _ := f.Seek(0, 2)
	_, err = f.Write(append(b, '\n'))
	f.Close()
	// a day already read takes the record as it is written, rather than
	// being read again
	if a := store.days[path]; err == nil && a != nil && a.size == before {
		a.add(disk)
		a.size += int64(len(b) + 1)
	}
	if now := clock(); now.Sub(store.pruned) > time.Hour {
		store.pruned = now
		prune(dir, now)
	}
}

// Clear deletes every record kept: each day's file, and what memory has
// of them (their snips, the requests' text), and each agent's counts of
// turns looked over (checked.go). A day goes whole, never
// rewritten, so nothing is left half-cleared for a reader; a request still
// going is written to a new day's file once it is done. A day that can't
// be removed stays, and is named in the error. What a placeholder stood
// for is the masker's, in memory alone, and stays there for the answers
// still to come.
func Clear() error {
	store.mu.Lock()
	defer store.mu.Unlock()
	var errs []error
	for _, d := range files(Dir()) {
		if err := os.Remove(d.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		delete(store.days, d.path)
	}
	store.snips, store.sent, store.chunks, store.sentBytes = nil, nil, nil, 0
	errs = append(errs, clearChecked()...)
	return errors.Join(errs...)
}

// ForgetText lets go of what memory keeps of the requests' text: each
// record's snips and the requests as sent. The records stay, with their
// values' kinds, places and counts (Show request content off,
// gateway.HidesRequestText).
func ForgetText() {
	store.mu.Lock()
	defer store.mu.Unlock()
	for i := range store.snips {
		store.snips[i].Snips = nil
	}
	store.sent, store.chunks, store.sentBytes = nil, nil, 0
}

// merged is vs with one Value for each placeholder, its N the sum, in the
// order they first came. A value found by a finder and later only known
// (masked before) keeps the finder that found it.
func merged(vs []Value) []Value {
	at := map[string]int{}
	var out []Value
	for _, v := range vs {
		if v.N == 0 {
			v.N = 1
		}
		if i, ok := at[v.Placeholder]; ok {
			out[i].N += v.N
			if out[i].By == "known" && v.By != "known" {
				out[i].By = v.By
			}
			if v.Action == "block" {
				out[i].Action = v.Action
			}
			out[i].Image = out[i].Image || v.Image
			continue
		}
		at[v.Placeholder] = len(out)
		out = append(out, v)
	}
	return out
}

type dayFile struct{ day, path string }

// files are the days kept, oldest first.
func files(dir string) []dayFile {
	es, _ := os.ReadDir(dir)
	var out []dayFile
	for _, e := range es {
		n := e.Name()
		if day, ok := strings.CutSuffix(n, ".jsonl"); ok {
			if _, err := time.Parse(dayForm, day); err == nil {
				out = append(out, dayFile{day, filepath.Join(dir, n)})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].day < out[j].day })
	return out
}

// prune drops the days older than keepDays, then the oldest until what is
// left fits keepBytes.
func prune(dir string, now time.Time) {
	oldest := now.Local().AddDate(0, 0, -keepDays).Format(dayForm)
	fs := files(dir)
	var total int64
	sizes := make([]int64, len(fs))
	for i, d := range fs {
		if fi, err := os.Stat(d.path); err == nil {
			sizes[i] = fi.Size()
			total += sizes[i]
		}
	}
	for i, d := range fs {
		if d.day >= oldest && total <= keepBytes {
			break
		}
		if os.Remove(d.path) == nil {
			total -= sizes[i]
			delete(store.days, d.path)
		}
	}
}

// read calls each with the records of path, in the order written; a line
// that doesn't parse, one half-written by another magpie, is skipped.
func read(path string, each func(Record)) int64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	var size int64
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		line := sc.Bytes()
		size += int64(len(line) + 1)
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var r Record
		if json.Unmarshal(line, &r) == nil {
			each(r)
		}
	}
	return size
}

// at is where memory has the record of key, -1 where it hasn't.
func at(key int64) int {
	i := sort.Search(len(store.snips), func(i int) bool { return store.snips[i].Key >= key })
	if i < len(store.snips) && store.snips[i].Key == key {
		return i
	}
	return -1
}

// withSnips is r with what memory has for it: its snips and what the
// answer put back.
func withSnips(r Record) Record {
	if i := at(r.Key); i >= 0 {
		r.Snips, r.Back = store.snips[i].Snips, store.snips[i].Back
	}
	return r
}

// Restored tells the record of key what its answer put back: by
// placeholder, the places, and how many placeholders had no value left to
// put back. The map stays in memory with the snips; the two totals are
// added to the day's checked counts, which keep them for the summary.
func Restored(key int64, put map[string]int, notPut int) {
	if key == 0 || len(put) == 0 && notPut == 0 {
		return
	}
	store.mu.Lock()
	var agent string
	var when time.Time
	total := 0
	if i := at(key); i >= 0 {
		back := map[string]int{}
		for p, n := range store.snips[i].Back {
			back[p] = n
		}
		for p, n := range put {
			back[p] += n
			total += n
		}
		store.snips[i].Back = back
		agent, when = store.snips[i].Agent, store.snips[i].Time
	}
	store.mu.Unlock()
	if !when.IsZero() {
		countDay(when.Local().Format(dayForm), agent, func(c *tally) {
			c.PutBack += total
			c.NotPutBack += notPut
		})
	}
}

// SentOf is the request of key as the vendor got it, while memory keeps
// it.
func SentOf(key int64) (string, bool) {
	var parts [][]byte
	store.mu.Lock()
	for _, k := range store.sent {
		if k.key == key {
			// a chunk let go after this keeps its bytes
			for _, c := range k.chunks {
				parts = append(parts, c.z)
			}
			parts = append(parts, k.tail)
			break
		}
	}
	store.mu.Unlock()
	if parts == nil {
		return "", false
	}
	b := make([]byte, 0, (len(parts)-1)*sentBlock)
	for _, z := range parts {
		if len(z) == 0 {
			continue // a tail of nothing: the request ended at a block's end
		}
		var err error
		if b, err = sentDec().DecodeAll(z, b); err != nil {
			return "", false
		}
	}
	return string(b), true
}

// Filter narrows List: by kind (one, or several split by commas), by
// finder, by agent or provider, "" is any; Blocked keeps only the requests
// masking held back. Value, where set, keeps a record only for a value it
// takes, one that also has the kind and finder asked for: the page's
// search, which asks the masker's memory what each placeholder stood for
// (a record holds no value). It is called under the store's lock, so it
// never calls back into this package.
type Filter struct {
	Kind, By, Agent, Provider string
	Blocked                   bool
	Value                     func(Value) bool
}

func (f Filter) takes(r Record) bool {
	if f.Agent != "" && r.Agent != f.Agent || f.Provider != "" && r.Provider != f.Provider || f.Blocked && !r.Blocked {
		return false
	}
	if f.Kind == "" && f.By == "" && f.Value == nil {
		return true
	}
	kinds := strings.Split(f.Kind, ",")
	for _, v := range r.Values {
		if (f.Kind == "" || slices.Contains(kinds, v.Kind)) && (f.By == "" || v.By == f.By) && (f.Value == nil || f.Value(v)) {
			return true
		}
	}
	return false
}

// List is up to limit records before key (0: the latest), newest first,
// that f takes, and whether there are more.
func List(before int64, limit int, f Filter) ([]Record, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if limit <= 0 {
		limit = 50
	}
	var out []Record
	fs := files(Dir())
	for i := len(fs) - 1; i >= 0; i-- {
		if before > 0 && time.Unix(0, before).Local().Format(dayForm) < fs[i].day {
			continue
		}
		var day []Record
		read(fs[i].path, func(r Record) {
			if (before == 0 || r.Key < before) && f.takes(r) {
				day = append(day, r)
			}
		})
		// a record goes on disk once its request is done (Hold), so a
		// long one comes after later ones: the list is in key order, as
		// the next page's before needs
		slices.SortStableFunc(day, func(a, b Record) int { return cmp.Compare(a.Key, b.Key) })
		for j := len(day) - 1; j >= 0; j-- {
			if len(out) == limit {
				return out, true
			}
			out = append(out, withSnips(day[j]))
		}
	}
	if inTest() {
		// nothing on disk: the records in memory
		for j := len(store.snips) - 1; j >= 0; j-- {
			r := store.snips[j]
			if (before == 0 || r.Key < before) && f.takes(r) {
				if len(out) == limit {
					return out, true
				}
				out = append(out, r)
			}
		}
	}
	return out, false
}

// Get is the record of key, with its snips while memory has them.
func Get(key int64) (Record, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if i := at(key); i >= 0 {
		return store.snips[i], true
	}
	day := time.Unix(0, key).Local().Format(dayForm)
	var got Record
	ok := false
	read(filepath.Join(Dir(), day+".jsonl"), func(r Record) {
		if r.Key == key {
			got, ok = r, true
		}
	})
	return got, ok
}

// Held says memory has the record of key: made since magpie last
// started, and among the latest it keeps. What its answer put back
// (Back) is known only for such a one.
func Held(key int64) bool {
	store.mu.Lock()
	defer store.mu.Unlock()
	return at(key) >= 0
}

// started is when this magpie began keeping records.
var started = time.Now()

// Started is when this magpie began keeping records. Memory has the text
// and the values of a record made since only while it is among the latest
// kept (keepSnips, keepSent, and the masker's own bound), so one made
// since can lose them with magpie still running; one made before lost
// them with the magpie that made it.
func Started() time.Time { return started }

// Before says r was made before this magpie started: what memory had of
// it, its text and what its values stood for, went with the magpie that
// made it, a restart's, an update's handover included. A record made
// since that memory lacks was let go for newer ones instead.
func Before(r Record) bool { return !r.Time.IsZero() && r.Time.Before(started) }

// OfRoute is the record of the trace's route id, while memory has it.
func OfRoute(id int64) (Record, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	for j := len(store.snips) - 1; j >= 0; j-- {
		if store.snips[j].Route == id {
			return store.snips[j], true
		}
	}
	return Record{}, false
}
