package usage

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/yetone/magpie/internal/jsonread"
	"github.com/yetone/magpie/internal/sessions"
)

// Codex's effort before the last few days is kept as the heatmap's days
// are (heatSplit), in memory and in effort-v1.json beside the sessions
// cache. A start built it from a pairing of the whole history, every
// gateway call with its session row: after the heatmap's days were kept
// (heat-v1.json) that was the cold start's largest part, ~90 MB of a
// ~310 MB heap (#2278). Only the chunks of the days since cut are paired
// again, while what the effort before was counted of is the same.

// effortOld is the effort of the rows before cut, from a pairing of every
// chunk, named as heatOld is.
type effortOld struct {
	root    string
	cut     time.Time
	since   time.Time
	settled []uint64
	before  heatSum
	at      time.Time
	key     string
	sums    map[string][]sessions.ModelEffort
}

// effortOlds is each period's, under codexEffortBuilding.
var effortOlds = map[Period]*effortOld{}

// effortPairing, in tests, is told how many chunks an effort build pairs.
var effortPairing func(int)

func effortDiskPath() string {
	return filepath.Join(filepath.Dir(sessions.CachePath()), "effort-v1.json")
}

type effortDiskEntry struct {
	Key   string                            `json:"key"`
	Cut   time.Time                         `json:"cut,omitzero"`
	Since time.Time                         `json:"since,omitzero"`
	Sums  map[string][]sessions.ModelEffort `json:"sums"`
}

// effortDiskPeriods bounds the periods the file holds, the last written
// first. It held one: the Sessions list's All and the overview's period
// wrote over each other, so every start paired one of them a few days at
// a time again, ~100 MB of a warm start's live heap and seconds of CPU
// (#2278).
const effortDiskPeriods = 4

// effortHead is an entry of the file with its sums not read yet: they are
// megabytes each, and a reader wants those of one entry.
type effortHead struct {
	key        string
	cut, since time.Time
	entry      []byte // the entry as it is written
	sums       []byte // its sums as they are written
}

// effortDiskHeads is the file's entries; a file of one entry, as releases
// before wrote it, is that one.
func effortDiskHeads() []effortHead {
	b, err := os.ReadFile(effortDiskPath())
	if err != nil {
		return nil
	}
	if heads, ok := effortHeadsIn(b); ok {
		return heads
	}
	// not as effortDiskWrite writes it: what encoding/json makes of it
	var all []effortDiskEntry
	if json.Unmarshal(b, &all) != nil {
		var e effortDiskEntry
		if json.Unmarshal(b, &e) != nil {
			return nil
		}
		all = []effortDiskEntry{e}
	}
	var heads []effortHead
	for _, e := range all {
		if e.Sums == nil {
			continue
		}
		b, err := json.Marshal(e)
		if err != nil {
			return nil
		}
		if h, ok := effortHeadsIn(b); ok {
			heads = append(heads, h...)
		}
	}
	return heads
}

// effortHeadsIn is effortDiskHeads of b in one pass; false for a text that
// isn't entries as effortDiskWrite writes them.
func effortHeadsIn(b []byte) ([]effortHead, bool) {
	var heads []effortHead
	r := jsonread.Reader{B: b}
	one := func() bool {
		var h effortHead
		start := r.I
		ok := r.Object(func(name []byte) bool {
			at := r.I
			if h.sums != nil || !r.Skip() {
				return false
			}
			switch v := b[at:r.I]; string(name) {
			case "key":
				return json.Unmarshal(v, &h.key) == nil
			case "cut":
				return h.cut.UnmarshalJSON(v) == nil
			case "since":
				return h.since.UnmarshalJSON(v) == nil
			case "sums":
				h.sums = v
				return v[0] == '{'
			}
			return false
		})
		h.entry = b[start:r.I]
		heads = append(heads, h)
		return ok && h.sums != nil
	}
	r.Space()
	var ok bool
	if r.Peek() == '[' {
		ok = r.Array(one)
	} else {
		ok = one()
	}
	r.Space()
	return heads, ok && r.I == len(b)
}

// read is h's sums, nil when they can't be read. Their model and effort
// names are one string each, a few names over ~20k values on a long Codex
// history, and the sums are kept (#2278).
func (h effortHead) read() map[string][]sessions.ModelEffort {
	if sums, ok := effortSumsIn(h.sums); ok {
		return sums
	}
	var sums map[string][]sessions.ModelEffort
	if json.Unmarshal(h.sums, &sums) != nil {
		return nil
	}
	internEffortNames(sums)
	return sums
}

// effortSumsIn is an entry's sums as effortDiskWrite writes them; false
// for a text encoding/json should read.
func effortSumsIn(b []byte) (map[string][]sessions.ModelEffort, bool) {
	r := jsonread.Reader{B: b}
	names := map[string]string{} // by the bytes between their quotes
	name := func(to *string) bool {
		if r.Peek() != '"' {
			return false
		}
		if end := bytes.IndexByte(b[r.I+1:], '"'); end >= 0 {
			if s, ok := names[string(b[r.I+1:r.I+1+end])]; ok {
				*to = s
				r.I += end + 2
				return true
			}
		}
		at := r.I + 1
		s, ok := r.String()
		if ok {
			names[string(b[at:r.I-1])] = s
			*to = s
		}
		return ok
	}
	count := func(to *int) bool {
		n, ok := r.Number()
		if !ok {
			return false
		}
		v, err := strconv.Atoi(string(n))
		*to = v
		return err == nil
	}
	sums := map[string][]sessions.ModelEffort{}
	var list []sessions.ModelEffort
	ok := r.Object(func(actor []byte) bool {
		list = list[:0]
		if !r.Array(func() bool {
			var m sessions.ModelEffort
			ok := r.Object(func(field []byte) bool {
				switch string(field) {
				case "model":
					return name(&m.Model)
				case "effort":
					return name(&m.Effort)
				case "input":
					return count(&m.Input)
				case "output":
					return count(&m.Output)
				case "cache_read":
					return count(&m.CacheRead)
				case "cache_write":
					return count(&m.CacheWrite)
				case "cache_write_1h":
					return count(&m.CacheWrite1h)
				case "reasoning":
					return count(&m.Reasoning)
				case "cost":
					n, ok := r.Number()
					if !ok {
						return false
					}
					v, err := strconv.ParseFloat(string(n), 64)
					m.Cost = v
					return err == nil
				case "priced":
					m.Priced = r.Peek() == 't'
					return r.Word("true") || r.Word("false")
				}
				return false
			})
			list = append(list, m)
			return ok
		}) {
			return false
		}
		sums[jsonread.Text(actor)] = append(make([]sessions.ModelEffort, 0, len(list)), list...)
		return true
	})
	r.Space()
	return sums, ok && r.I == len(b)
}

// effortDiskHas says the file has key's sums.
func effortDiskHas(key string) bool {
	return slices.ContainsFunc(effortDiskHeads(), func(h effortHead) bool { return h.key == key })
}

func effortDiskRead(key string) (map[string][]sessions.ModelEffort, bool) {
	for _, h := range effortDiskHeads() {
		if h.key == key {
			sums := h.read()
			return sums, sums != nil
		}
	}
	return nil, false
}

// internEffortNames makes the sums' model and effort names one string
// each: the JSON gave every entry its own copy, and the sums are kept, a
// few names over ~20k entries on a long Codex history (#2278).
func internEffortNames(sums map[string][]sessions.ModelEffort) {
	seen := map[string]string{}
	one := func(s string) string {
		if k, ok := seen[s]; ok {
			return k
		}
		seen[s] = s
		return s
	}
	for _, list := range sums {
		for i := range list {
			list[i].Model, list[i].Effort = one(list[i].Model), one(list[i].Effort)
		}
	}
}

// effortDiskWrite keeps sums under key, in place of the entry of the same
// since, through a file renamed over the last.
func effortDiskWrite(key string, cut, since time.Time, sums map[string][]sessions.ModelEffort) error {
	saveAsks() // the asks its rows were made of first (catalogBase)
	b, err := json.Marshal([]effortDiskEntry{{Key: key, Cut: cut, Since: since, Sums: sums}})
	if err != nil {
		return err
	}
	n := 1
	for _, o := range effortDiskHeads() {
		if o.key != key && !o.since.Equal(since) && n < effortDiskPeriods {
			b = append(append(b[:len(b)-1], ','), o.entry...) // as it was written
			b = append(b, ']')
			n++
		}
	}
	path := effortDiskPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".effort-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, err = out.Write(b)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(out.Name(), path)
}

// effortSplit adds p's Codex effort at now into sums, from the effort
// before cut that is kept and a pairing of the recent chunks. full is the
// pairing of every chunk, for when the kept effort doesn't stand. False:
// p can't be split so (it begins after cut, or its chunks can't be
// named), and nothing was added.
func effortSplit(sums effortSums, p Period, now time.Time, gateways, chunks, others []*rowChunk, identities map[string]sessions.CodexIdentity, disk heatDiskRef, full func() *pairedRows) bool {
	since, until := p.Since(now), p.Until(now)
	cut := time.Date(now.Year(), now.Month(), now.Day()-heatRecent, 0, 0, 0, 0, now.Location())
	if !cut.After(since) || disk.root == "" {
		return false
	}
	sets := [3][]*rowChunk{gateways, chunks, others}
	recent, settled := splitAt(cut, sets)
	serials, ok := pairSerials(settled[0], settled[1], settled[2])
	if !ok {
		return false
	}
	before := heatBefore(cut, recent)
	old := effortOlds[p]
	same := func(o *effortOld) bool {
		return o != nil && o.root == disk.root && o.cut.Equal(cut) && o.since.Equal(since) && o.before == before
	}
	kept := same(old) && slices.Equal(old.settled, serials) && time.Since(old.at) < heatOldFresh
	if !kept {
		key, named := heatSettledKey(disk, cut, since, Filter{}, identities, settled, before)
		if !named {
			return false
		}
		settledKey := key
		key = effortKeyOf(Filter{}, settledKey)
		switch {
		case same(old) && old.key == key:
			fresh := *old
			fresh.settled, fresh.at = serials, time.Now()
			old, kept = &fresh, true
		default:
			if s, found := effortDiskRead(key); found {
				old, kept = &effortOld{root: disk.root, cut: cut, since: since, settled: serials, before: before, at: time.Now(), key: key, sums: s}, true
			} else if s, found := effortAdvance(disk, cut, since, until, identities, sets, key); found {
				old, kept = &effortOld{root: disk.root, cut: cut, since: since, settled: serials, before: before, at: time.Now(), key: key, sums: s}, true
			} else if s, found := effortDays(disk, cut, since, until, identities, sets, key, newCellPass(p, Filter{}, now, true), settledKey); found {
				old, kept = &effortOld{root: disk.root, cut: cut, since: since, settled: serials, before: before, at: time.Now(), key: key, sums: s}, true
			} else if s, found := effortCold(cut, since, until, identities, sets, key, newCellPass(p, Filter{}, now, true), settledKey); found {
				old, kept = &effortOld{root: disk.root, cut: cut, since: since, settled: serials, before: before, at: time.Now(), key: key, sums: s}, true
			}
		}
		if !kept {
			if effortPairing != nil {
				effortPairing(len(gateways) + len(chunks) + len(others))
			}
			part := effortSums{}
			full().visitActors(func(r *Row) {
				sums.add(r)
				if r.Time.Before(cut) {
					part.add(r)
				}
			})
			next := &effortOld{root: disk.root, cut: cut, since: since, settled: serials, before: before, at: time.Now(), key: key, sums: part.values()}
			effortOlds[p] = next
			// not written, the effort is counted again on the next start
			_ = effortDiskWrite(key, cut, since, next.sums)
			return true
		}
	}
	effortOlds[p] = old
	for actor, values := range old.sums {
		for _, v := range values {
			sums.addValue(actor, v)
		}
	}
	if effortPairing != nil {
		effortPairing(chunksIn(recent))
	}
	pairRowsIn(cut, until, recent[0], recent[1], recent[2], identities).visitActors(func(r *Row) { sums.add(r) })
	return true
}

// effortCold is the effort from since to cut, of a pairing a few days
// at a time (coldSpans), written under key; or false. The cells before
// cut of the period's unfiltered page, read through pass, are counted of
// the same pairing and kept too, when the file doesn't have them: the
// warm-up's page of All paired the whole history again after (pageCold).
func effortCold(cut, since, until time.Time, identities map[string]sessions.CodexIdentity, sets [3][]*rowChunk, key string, pass *cellPass, settledKey string) (map[string][]sessions.ModelEffort, bool) {
	part := effortSums{}
	pageKey := pageKeyOf(until, pass, settledKey)
	var cells *chunkPart
	if _, found := pageDiskFind(pageKey); !found {
		cells = &chunkPart{}
	}
	if !coldSpans(since, cut, sets, func(from, to time.Time, span [3][]*rowChunk) {
		ps := pairRowsIn(from, to, span[0], span[1], span[2], identities)
		ps.visitActors(part.add)
		if cells != nil {
			cells = addCells(cells, ps.cellsBefore(pass, to))
		}
	}) {
		return nil, false
	}
	sums := part.values()
	_ = effortDiskWrite(key, cut, since, sums)
	if cells != nil {
		_ = pageDiskWrite(pageKey, cut, since, cells)
	}
	return sums, true
}

// effortAdvance is the effort before cut, from the file's effort before
// an earlier cut counted under the same key there and a pairing of the
// chunks of the days between, written under key; or false.
func effortAdvance(d heatDiskRef, cut, since, until time.Time, identities map[string]sessions.CodexIdentity, sets [3][]*rowChunk, key string) (map[string][]sessions.ModelEffort, bool) {
	heads := effortDiskHeads()
	n := slices.IndexFunc(heads, func(h effortHead) bool { return h.since.Equal(since) })
	if n < 0 || heads[n].cut.IsZero() || !heads[n].cut.Before(cut) {
		return nil, false
	}
	e := heads[n]
	at := e.cut.In(cut.Location())
	recent, k, ok := settledAt(d, at, since, Filter{}, identities, sets)
	if !ok || fmt.Sprintf("%x", sha256.Sum256([]byte("effort-v1\x00"+k))) != e.key {
		return nil, false
	}
	before := e.read()
	if before == nil {
		return nil, false
	}
	if effortPairing != nil {
		effortPairing(chunksIn(recent))
	}
	part := effortSums{}
	for actor, values := range before {
		for _, v := range values {
			part.addValue(actor, v)
		}
	}
	pairRowsIn(at, until, recent[0], recent[1], recent[2], identities).visitActors(func(r *Row) {
		if r.Time.Before(cut) {
			part.add(r)
		}
	})
	sums := part.values()
	_ = effortDiskWrite(key, cut, since, sums)
	return sums, true
}
