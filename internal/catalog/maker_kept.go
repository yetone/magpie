package catalog

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lastgood"
)

// What a maker last charged for a model of its own.
//
// models.dev lists what a provider sells today. A lab that moves on from a
// release drops the id or points its entry at the next one, while the
// resellers go on listing it: DeepSeek's deepseek-flash was
// deepseek-v4.1-flash-1017 until 2026-12-14 and is -1214 since. The maker's
// own price for the id was then gone, and the next asked, a reseller,
// answered for it with nothing to say so: -1017 went from DeepSeek's
// $0.15/$0.60 to Mistral's $0.30/$1.20.
//
// So the rule of MakerPriced, a model is priced at its maker's own API
// before a reseller's, holds for an id its maker doesn't list any more too:
// it is priced at what that API was last known to charge for that very id.
// Another release's price, a later one's too, is never taken for it. Only
// an id no maker is known to have sold is left to the resellers. The one
// that serves a call comes before all of them: what it lists the model at
// is what the call costs (provider's listPriceBase).
//
// Two records of one form say what was charged:
//
//   - bundled/maker_prices.json, shipped: what each maker's API listed as
//     its own when the table was made, and every id before that dropped,
//     from models.dev's history;
//   - KeptPath, on this computer: what a fetch (Sync) finds dropped since.
//
// The one that saw the id listed last answers. An id that came and went
// between the shipped table and this computer's first fetch is in neither.

// keptPrice is what a provider last charged for a model of its own.
type keptPrice struct {
	// Seen is the day (UTC) the provider was last known to list it, the
	// file's Through when left out
	Seen string `json:"seen,omitempty"`
	Cost *Price `json:"cost"`
}

// keptModels are kept prices by the model's bare id and by who sold it.
type keptModels map[string]map[string]keptPrice

type keptFile struct {
	Through string     `json:"through"`
	Models  keptModels `json:"models"`
}

// To refresh the shipped table, after bundled/api.json.gz (bundled.go): it
// adds to the table and takes nothing out.
//
//go:generate sh -c "MAGPIE_KEPT_UPDATE=1 go test -count=1 -run TestShippedMakerPricesCoverTheCatalog ."

//go:embed bundled/maker_prices.json
var shippedKept []byte

// shippedKeptOn is whether the shipped table answers: off in a test binary,
// as the shipped catalog is (bundledOn).
var shippedKeptOn = !testing.Testing()

// KeptPath is where Sync records the models a maker's API stopped listing.
// It is with magpie's own state, not in the cache beside the catalog:
// models.dev doesn't say it again.
func KeptPath() string { return appdir.Join(appdir.Config(), "maker-prices.json") }

// readKept is the record at KeptPath, or its copy's when that doesn't read,
// and whether one of them did.
func readKept() (keptModels, bool) {
	for _, p := range []string{KeptPath(), lastgood.Bak(KeptPath())} {
		if b, err := os.ReadFile(p); err == nil {
			if m := parseKept(b); m != nil {
				return m, true
			}
		}
	}
	return nil, false
}

// parseKept is what b holds, each with the day it was seen, or nil when it
// isn't such a file.
func parseKept(b []byte) keptModels {
	var f keptFile
	if json.Unmarshal(b, &f) != nil || f.Through == "" {
		return nil
	}
	out := make(keptModels, len(f.Models))
	for id, by := range f.Models {
		for pid, k := range by {
			if k.Cost == nil || k.Cost.Same(Price{}) {
				continue
			}
			if k.Seen == "" {
				k.Seen = f.Through
			}
			OneHourFor(id, k.Cost)
			out.keep(id, pid, k)
		}
	}
	return out
}

// keep has k answer for id at pid unless one seen on a later day does already.
func (m keptModels) keep(id, pid string, k keptPrice) {
	by := m[id]
	if by == nil {
		by = map[string]keptPrice{}
		m[id] = by
	}
	if was, ok := by[pid]; !ok || was.Seen <= k.Seen {
		by[pid] = k
	}
}

// keptAll are the shipped table's prices and the recorded ones together.
func keptAll(recorded keptModels) keptModels {
	all := keptModels{}
	if shippedKeptOn {
		if m := parseKept(shippedKept); m != nil {
			all = m
		}
	}
	for id, by := range recorded {
		for pid, k := range by {
			all.keep(id, pid, k)
		}
	}
	return all
}

// keptBy are keptAll as they were first asked for the Reset count gen, and
// their ids with dots as dashes.
var keptBy struct {
	sync.Mutex
	gen    int
	by     keptModels
	dashed map[string]string
}

// keptOf is who sold the bare id b as their own, and for what, with the id
// it is kept by: a dot and a dash are the same.
func keptOf(at int, b string) (string, map[string]keptPrice) {
	keptBy.Lock()
	defer keptBy.Unlock()
	if keptBy.by == nil || keptBy.gen != at {
		rec, _ := readKept()
		by, dash := keptAll(rec), map[string]string{}
		for _, id := range slices.Sorted(maps.Keys(by)) {
			if _, ok := dash[dashed(id)]; !ok {
				dash[dashed(id)] = id
			}
		}
		keptBy.gen, keptBy.by, keptBy.dashed = at, by, dash
	}
	if by := keptBy.by[b]; by != nil {
		return b, by
	}
	id := keptBy.dashed[dashed(b)]
	return id, keptBy.by[id]
}

// keptPriced is the price of the bare id b at the maker's API that sold it
// (see above): what it lists for b now, by any spelling, else what it last
// did, and now says which. prefer says which of several is asked first, as
// in makerPriced. One that lists b at $0 now charges nothing magpie knows,
// and answers neither.
func keptPriced(all map[string]mdProvider, at int, prefer []string, b string) (pr Price, now, ok bool) {
	given := b // a Bedrock profile's price in its geography is its own
	if r, ok := unprofiled(b); ok {
		b = r
	}
	for _, want := range []string{given, b, cutAt(b, '('), cutAt(b, ':')} {
		if want != given && want != b && listed[b] {
			continue // a model of its own, as OpenRouter's …:free
		}
		id, by := keptOf(at, want)
		if by == nil {
			continue
		}
		pids := slices.Sorted(maps.Keys(by))
		slices.SortStableFunc(pids, func(x, y string) int { return rank(prefer, x) - rank(prefer, y) })
		var last *Price
		for _, pid := range pids {
			if pr, ok := sells(all, at, pid, id); ok {
				if !pr.Same(Price{}) {
					return pr, true, true
				}
				continue
			}
			if last == nil {
				last = by[pid].Cost
			}
		}
		if last != nil {
			return *last, false, true
		}
		return Price{}, false, false
	}
	return Price{}, false, false
}

// rank is pid's place in prefer, last when it isn't in it.
func rank(prefer []string, pid string) int {
	if i := slices.Index(prefer, pid); i >= 0 {
		return i
	}
	return len(prefer)
}

// sells is what pid lists for the bare id now, by any spelling of that id: a
// dot or a dash, or what an entry is said to be (canonicallyPriced). A tag is
// part of it, though PricedBy, finding no such entry, would answer with the
// model without one: Thinking Machines' inkling-small:peft:… had a price of
// its own.
func sells(all map[string]mdProvider, at int, pid, id string) (Price, bool) {
	x := priceIndexOf(all, at, pid)
	key, ok := x.bare[id]
	if !ok {
		key, ok = x.dashed[dashed(id)]
	}
	if ok {
		return *all[pid].Models[key].Cost, true
	}
	return canonicallyPriced(all, at, []string{pid}, id)
}

// LastCharged is what the provider pid was last known to charge for id, a
// model of its own it doesn't list any more, and the day (UTC, 2006-01-02)
// it was last known to list it.
func LastCharged(pid, id string) (pr Price, seen string, ok bool) {
	all, at := loadGen()
	b := bareID(id)
	if r, ok := unprofiled(b); ok {
		b = r
	}
	if kept, by := keptOf(at, b); by[pid].Cost != nil {
		if _, ok := sells(all, at, pid, kept); !ok {
			return *by[pid].Cost, by[pid].Seen, true
		}
	}
	return Price{}, "", false
}

// ownPrices are what each provider in all charges for the models it lists as
// its own, by bare id: an entry whose canonical_model_id names the provider
// as its maker (ownAPI), under its id, its canonical's and that without the
// date of a snapshot. An entry with no canonical_model_id is the provider's
// own where it lists no other lab's model (onlyOwn), or known has it as its
// own. A plan's catalog has none, nor does one at $0.
func ownPrices(all map[string]mdProvider, known keptModels) keptModels {
	out := keptModels{}
	for pid, p := range all {
		alone := onlyOwn(pid, p)
		// the entry's own id first, then what it is said to be, where a
		// provider's entries agree on the price
		var ids, canon, snap = map[string]*Price{}, map[string]*Price{}, map[string]*Price{}
		agree := func(by map[string]*Price, id string, pr *Price) {
			if was, ok := by[id]; ok && (was == nil || !was.Same(*pr)) {
				pr = nil
			}
			by[id] = pr
		}
		for _, key := range slices.Sorted(maps.Keys(p.Models)) {
			m, b := p.Models[key], bareID(key)
			if m.Cost == nil || m.Cost.Same(Price{}) {
				continue
			}
			maker, _, ok := strings.Cut(m.Canonical, "/")
			if ok && !ownAPI(pid, maker) || !ok && !alone && known[b][pid].Cost == nil {
				continue
			}
			if ids[b] == nil {
				ids[b] = m.Cost
			}
			if ok {
				c := bareID(m.Canonical)
				agree(canon, c, m.Cost)
				if s := snapshotOf(c); s != c {
					agree(snap, s, m.Cost)
				}
			}
		}
		for _, by := range []map[string]*Price{ids, canon, snap} {
			for id, pr := range by {
				if pr != nil && out[id][pid].Cost == nil {
					out.keep(id, pid, keptPrice{Cost: pr})
				}
			}
		}
	}
	return out
}

// onlyOwn is whether the provider pid is a lab's own API that lists no other
// lab's model, by those of its entries that say whose they are.
func onlyOwn(pid string, p mdProvider) bool {
	own := false
	for _, m := range p.Models {
		if maker, _, ok := strings.Cut(m.Canonical, "/"); ok {
			if !ownAPI(pid, maker) {
				return false
			}
			own = true
		}
	}
	return own
}

// keepDropped records at KeptPath the models a provider sold as its own in
// the catalog fetched before and doesn't in now, whose bytes are b, before b
// takes its place. syncCh is held. The record is there after it, with
// nothing in it at first, and written anew when neither it nor its copy
// reads: Unread would be true for good otherwise.
//
// Seed, which replaces a catalog older than the shipped one, needs none of
// this: the shipped table has what was dropped before it.
func keepDropped(now map[string]mdProvider, b []byte) {
	rec, ok := readKept()
	changed := !ok
	if rec == nil {
		rec = keptModels{}
	}
	if was, day := fetchedBefore(b); was != nil {
		known := keptAll(rec)
		sold := ownPrices(now, known)
		for id, by := range ownPrices(was, known) {
			for pid, k := range by {
				last := known[id][pid]
				if sold[id][pid].Cost == nil && (last.Seen < day || last.Seen == day && !last.Cost.Same(*k.Cost)) {
					rec.keep(id, pid, keptPrice{Seen: day, Cost: k.Cost})
					changed = true
				}
			}
		}
	}
	if !changed {
		return
	}
	if _, err := keepFetched(KeptPath(), keptJSON(time.Now().UTC().Format(time.DateOnly), rec)); err != nil {
		log.Println("catalog: keeping makers' last prices:", err)
	}
}

// fetchedBefore is the catalog at CachePath, or its copy when that doesn't
// read, and the day (UTC) models.dev last gave it; nil when it is b.
func fetchedBefore(b []byte) (map[string]mdProvider, string) {
	d := newCatalogReader(newShared())
	if st, err := os.Stat(CachePath()); err == nil {
		if old, err := os.ReadFile(CachePath()); err == nil {
			if bytes.Equal(old, b) {
				return nil, ""
			}
			if m := providersIn(d, old); len(m) > 0 {
				return m, st.ModTime().UTC().Format(time.DateOnly)
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, ""
	}
	if old, at := copyOf(CachePath()); old != nil && !bytes.Equal(old, b) {
		if m := providersIn(d, old); len(m) > 0 {
			return m, at.UTC().Format(time.DateOnly)
		}
	}
	return nil, ""
}

// keptJSON is a record's file, a model a line. One seen on the day through
// leaves the day out.
func keptJSON(through string, m keptModels) []byte {
	var b bytes.Buffer
	b.WriteString(`{"through":"` + through + `","models":{`)
	for i, id := range slices.Sorted(maps.Keys(m)) {
		if i > 0 {
			b.WriteByte(',')
		}
		by := maps.Clone(m[id])
		for pid, k := range by {
			if k.Seen == through {
				k.Seen = ""
				by[pid] = k
			}
		}
		key, _ := json.Marshal(id)
		val, _ := json.Marshal(by)
		b.WriteByte('\n')
		b.Write(key)
		b.WriteByte(':')
		b.Write(val)
	}
	b.WriteString("\n}}\n")
	return b.Bytes()
}
