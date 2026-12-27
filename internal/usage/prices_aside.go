package usage

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

// The request index and the sums of finished days hold the prices they
// were counted at, and are counted again when the catalog, or the magpie
// that reads it (catalog.Build), answers one of them otherwise
// (catalog_asks.go). Both the ask and the count were done by the page that
// found the catalog changed: on a history of 390k calls 1,358 prices and
// then ~10 s of counting, at the first look after every update.
//
// So in a magpie that serves pages (PricesAside) they are done behind the
// page. The index keeps its name meanwhile (priceKey), so the figures
// shown are those from before; the prices are asked again a moment later,
// and only when one is answered otherwise everything is counted again
// beside them, under the new name, and shown once it is all there.
//
// What can't be read is no answer (pricesUnread): nothing is counted
// again, the build isn't taken as asked, and it is asked again later.
//
// While that is so the asks hold heldAsk, and with it the answers the rows
// from before were made of. It is written with them: quit halfway, the
// next start asks again and counts again. A magpie from before this file
// knows no such question, which is answered otherwise for it: it counts
// again once and drops it, as it does for a catalog that changed.

// heldAsk is the question that says a catalog is being asked: no question
// of a price or a listed name starts so.
const heldAsk = "held"

// heldAnswers is heldAsk's answer.
type heldAnswers struct {
	// Was are the answers the rows from before hold. The asks beside
	// heldAsk are those of the rows made since.
	Was map[string]string `json:"was,omitempty"`
	// Stale says a question had two answers already, so rows of both are
	// kept: they are counted again whatever is answered now.
	Stale bool `json:"stale,omitempty"`
}

func (h heldAnswers) String() string {
	b, _ := json.Marshal(h)
	return string(b)
}

var (
	pricesAside atomic.Bool
	// recounts is counted up once a count behind the page is shown, so
	// that an open page asks for it (pricesKey)
	recounts atomic.Int64

	// asideAfter is how long after a catalog was first seen its prices are
	// asked, so the page that saw it is out first; asideAgain, how long
	// after an ask that couldn't be read, or a count that was overtaken.
	// Each is doubled up to asideMost.
	asideAfter, asideAgain, asideMost = 2 * time.Second, 15 * time.Second, 10 * time.Minute

	// held is the ask under way in this process; asks is held for it.
	held *heldPrices

	// asking are the asks not over yet: one lets held go as soon as its
	// answers stand, and writes them only then. asks is held for it.
	asking = map[*heldPrices]bool{}

	// keyed is the home whose catalog was named in this process: the first
	// name of a start decides whether there is anything to hold it for.
	// asks is held for it.
	keyed string

	// recountHolds are the reads under way that a count behind the page
	// waits for (HoldRecounts).
	recountHolds struct {
		sync.Mutex
		n    int
		free chan struct{} // closed when n is back at 0
	}

	// asideStep, in tests, is told what the ask is about to do.
	asideStep func(step string)
)

// heldPrices is one ask of a catalog's prices behind the page.
type heldPrices struct {
	path  string // the asks' file
	stop  chan struct{}
	over  chan struct{}
	tries int // counts overtaken by a change to what else prices a call
}

func init() { catalog.KeyedBy(priceKey) }

// PricesAside has a new catalog's prices asked, and the days counted again,
// behind the page rather than by it, and returns what it was. A command
// that prints and ends does without: what it began would end with it.
func PricesAside(on bool) (was bool) {
	was = pricesAside.Swap(on)
	if was && !on {
		asks.Lock()
		if held != nil {
			close(held.stop)
			held = nil
		}
		asks.Unlock()
	}
	return was
}

// HoldRecounts has the asks behind the page wait until let is called: the
// app's warm-up reads the whole history, and a count of the same history
// beside it held both at once (~54 MB of 363 MB).
func HoldRecounts() (let func()) {
	recountHolds.Lock()
	defer recountHolds.Unlock()
	if recountHolds.n++; recountHolds.n == 1 {
		recountHolds.free = make(chan struct{})
	}
	return sync.OnceFunc(func() {
		recountHolds.Lock()
		defer recountHolds.Unlock()
		if recountHolds.n--; recountHolds.n == 0 {
			close(recountHolds.free)
		}
	})
}

// untilFree waits until nothing holds the counts behind the page, and is
// false when h was let go first.
func (h *heldPrices) untilFree() bool {
	for {
		recountHolds.Lock()
		n, free := recountHolds.n, recountHolds.free
		recountHolds.Unlock()
		if n == 0 {
			return true
		}
		select {
		case <-h.stop:
			return false
		case <-free:
		}
	}
}

// PricesAsked waits until no catalog's prices are being asked behind the
// page, and what they count again is shown and written.
func PricesAsked(ctx context.Context) error {
	for {
		var h *heldPrices
		asks.Lock()
		for h = range asking {
			break
		}
		asks.Unlock()
		if h == nil {
			return nil
		}
		select {
		case <-h.over:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// pricesKey names what a summary was priced by: the catalog on disk, and
// the last count behind the page.
func pricesKey() string { return fmt.Sprintf("%s|%d", catalog.DiskKey(), recounts.Load()) }

// priceKey names the catalog for the asks (catalog.KeyedBy): now, its own
// name, when every question they hold is answered the same by it, or none
// was asked under another; else the name they were last checked under, for
// as long as it is asked behind the page or can't be read. checking is
// held.
//
// A start whose rows on disk are another code's asks before its first page
// (rowsOfOtherCode). Holding the name shows the rows made before while the
// prices are asked, and that start has none it can show: it made every row
// of the history under the old name, and with one price changed, all of
// them again under the new one behind the page. On a real history that
// was 12 s of CPU and 54 MB beside the page's own build (#2278).
func priceKey(now string) string {
	asks.Lock()
	loadAsks()
	first := keyed != asks.path
	keyed = asks.path
	rs := catalog.Resets()
	st := asks.state
	_, holding := st.Asks[heldAsk]
	if st.Base == "" || !holding && now == st.Checked && rs == asks.resets && !asks.suspect {
		asks.Unlock()
		return now
	}
	aside := pricesAside.Load()
	if aside && first {
		asks.Unlock()
		aside = !rowsOfOtherCode() || pricesUnread(st.Base)
		asks.Lock()
		st = asks.state
	}
	if aside {
		key := holdAsks(rs)
		if held == nil || held.path != asks.path {
			held = &heldPrices{path: asks.path, stop: make(chan struct{}), over: make(chan struct{})}
			asking[held] = true
			go held.run()
		}
		asks.Unlock()
		saveAsks()
		return key
	}
	was, since := heldApart(st.Asks)
	stale := was.Stale || asks.suspect
	asks.Unlock()

	if pricesUnread(st.Base) {
		asks.Lock()
		key := holdAsks(rs)
		asks.Unlock()
		saveAsks()
		return key
	}
	same := !stale && answeredAs(was.Was, since)
	asks.Lock()
	if same && !asks.suspect {
		askedSame(now, rs, was.Was)
	} else {
		// catalogBase names the index anew. Until it has, the asks say
		// what they said, heldAsk too: quit in between, they are asked again
		asks.suspect = true
	}
	asks.Unlock()
	saveAsks()
	return now
}

// rowsOfOtherCode reports that the rows on disk were made by another
// version of the code that makes them, so that every one is made again
// whatever the prices say. A file that isn't there or can't be read says
// nothing.
func rowsOfOtherCode() bool {
	in, err := os.Open(requestDiskPath())
	if err != nil {
		return false
	}
	defer in.Close()
	header, ok := nextDiskEntry(bufio.NewReader(in))
	return ok && !bytes.HasPrefix(header, appendDiskString(appendDiskString(nil, requestDiskMagic), requestDiskBinary()))
}

// holdAsks keeps the index's name while the catalog is asked, and returns
// the name the asks are checked under until then. asks is held.
func holdAsks(rs int64) string {
	st := &asks.state
	mark, holding := st.Asks[heldAsk]
	switch {
	case !holding:
		h := heldAnswers{Was: st.Asks}
		if asks.suspect {
			h = heldAnswers{Stale: true}
		}
		st.Asks = map[string]string{heldAsk: h.String()}
		st.Checked = fmt.Sprintf("held:%d", time.Now().UnixNano())
		asks.dirty = true
	case asks.suspect:
		if stale := (heldAnswers{Stale: true}).String(); mark != stale {
			st.Asks[heldAsk] = stale
			asks.dirty = true
		}
	}
	asks.suspect, asks.resets = false, rs
	return st.Checked
}

// heldApart is the answers of the rows from before the catalog held now,
// and those of the rows since: all of them when none is held.
func heldApart(all map[string]string) (heldAnswers, map[string]string) {
	since := maps.Clone(all)
	mark, holding := since[heldAsk]
	if !holding {
		return heldAnswers{}, since
	}
	delete(since, heldAsk)
	var was heldAnswers
	if json.Unmarshal([]byte(mark), &was) != nil {
		was = heldAnswers{Stale: true}
	}
	return was, since
}

// askedSame takes the catalog called key as asked: every row's answers are
// its own, those from before (was) too. asks is held.
func askedSame(key string, rs int64, was map[string]string) {
	for q, a := range was {
		if _, ok := asks.state.Asks[q]; !ok {
			asks.state.Asks[q] = a
		}
	}
	delete(asks.state.Asks, heldAsk)
	asks.state.Checked = key
	asks.dirty, asks.resets = true, rs
}

// pricesUnread reports whether what a price is read from can't be read
// now, base being the catalog the kept answers were given by.
func pricesUnread(base string) bool {
	return provider.PricesUnread() || catalog.Unread(base)
}

// answeredAs reports whether each question is answered now as it was in
// both sets.
func answeredAs(sets ...map[string]string) bool {
	defer provider.Hold()()
	forgetListed() // a provider's list as the catalog has it now
	s := settings.Load()
	wires := s.Wires()
	answers := map[string]string{}
	for _, set := range sets {
		for q, was := range set {
			now, asked := answers[q]
			if !asked {
				var ok bool
				if now, ok = askNow(s, wires, q); !ok {
					return false
				}
				answers[q] = now
			}
			if now != was {
				return false
			}
		}
	}
	return true
}

// askNow is answerAsk, a service tier's price (tierPriced) too: asked of
// answerAsk, it is a question it doesn't know, so whoever had one call
// billed at a tier had every day counted again with each catalog.
func askNow(s settings.Settings, wires map[string]string, q string) (string, bool) {
	f := strings.Split(q, askSep)
	if f[0] != "t" {
		return answerAsk(s, wires, q)
	}
	if len(f) != 4 && len(f) != 5 {
		return "", false
	}
	model, tier := f[1], f[2]
	var at time.Time
	if len(f) == 5 {
		era, err := strconv.Atoi(f[4])
		if err != nil {
			return "", false
		}
		var ok bool
		if at, ok = catalog.TierEra(model, tier, era); !ok {
			return "", false
		}
	} else if _, era := catalog.TierTimes(model, tier, at); era >= 0 {
		return "", false // its rate has dates now: which one was the call's?
	}
	var std struct {
		P *catalog.Price `json:"p"`
	}
	if json.Unmarshal([]byte(f[3]), &std) != nil || std.P == nil {
		return "", false
	}
	tp, ok := catalog.TierPrice(*std.P, model, tier, at)
	if !ok {
		return "", true
	}
	return priceAnswer(&tp, nil), true
}

// asked is how an ask behind the page ended.
type asked int

const (
	askedAll    asked = iota // answered, and what changed is counted again
	askedUnread              // not all of it could be read
	askedAgain               // something changed meanwhile
)

// run asks the catalog's prices until all are answered.
func (h *heldPrices) run() {
	defer func() {
		asks.Lock()
		if held == h {
			held = nil
		}
		delete(asking, h)
		asks.Unlock()
		close(h.over)
	}()
	wait, next := asideAfter, asideAgain
	for {
		select {
		case <-h.stop:
			return
		case <-time.After(wait):
		}
		if !h.untilFree() || !h.current() || h.ask() == askedAll {
			return
		}
		wait, next = next, min(2*next, asideMost)
	}
}

// current reports whether h is still the ask of this home's prices.
func (h *heldPrices) current() bool {
	asks.Lock()
	defer asks.Unlock()
	return held == h && asks.path == h.path && catalogAsksPath() == h.path
}

func (h *heldPrices) ask() asked {
	key, rs := catalog.DiskKey(), catalog.Resets()
	asks.Lock()
	base := asks.state.Base
	was, since := heldApart(asks.state.Asks)
	stale := was.Stale || asks.suspect
	asks.Unlock()
	step("ask")
	if pricesUnread(base) {
		return askedUnread
	}
	same := !stale && answeredAs(was.Was, since)
	if !readSame(key, rs) {
		return askedAgain
	}
	if !same {
		return h.countAgain(base, key, rs)
	}
	checking.Lock()
	asks.Lock()
	// a row made meanwhile of another answer than the ones before
	ok := held == h && !asks.suspect
	for q, a := range was.Was {
		now, asked := asks.state.Asks[q]
		ok = ok && (!asked || now == a)
	}
	if ok {
		askedSame(key, rs, was.Was)
		held = nil
	}
	asks.Unlock()
	checking.Unlock()
	if !ok {
		return askedAgain
	}
	step("save")
	saveAsks()
	return askedAll
}

// readSame reports whether what was asked since key and rs were read is
// that catalog's, and could be read.
func readSame(key string, rs int64) bool {
	return !provider.PricesUnread() && catalog.DiskKey() == key && catalog.Resets() == rs
}

func step(s string) {
	if asideStep != nil {
		asideStep(s)
	}
}

// countAgain counts every day under the catalog called key, beside the
// index shown, and shows it once it is all there. Quit or overtaken before
// that, the asks still say the rows shown are of other answers, and what
// was written of the new ones is named by them: neither is taken for the
// other.
func (h *heldPrices) countAgain(base, key string, rs int64) asked {
	// the new rows' answers, not those of rows from before
	asks.Lock()
	if held != h {
		asks.Unlock()
		return askedAgain
	}
	asks.state.Asks = map[string]string{heldAsk: asks.state.Asks[heldAsk]}
	if asks.suspect {
		asks.state.Asks[heldAsk] = heldAnswers{Stale: true}.String()
	}
	asks.dirty, asks.suspect = true, false
	asks.Unlock()
	saveAsks()
	step("count")

	name := key
	if name == base {
		// the same files answered otherwise (a plugin's list, a question
		// with two answers): the old rows' name isn't the new ones'
		name += fmt.Sprintf("#%d", time.Now().UnixNano())
	}
	var (
		c      asideCount
		before string
		ok     bool
	)
	sessions.Warm(func() {
		if !h.current() { // quit: what is asked now would be asked by itself
			return
		}
		st := readRequestState(localNow())
		before = st.meta
		if st.meta, ok = renamedMeta(st.meta, base, name); ok {
			c.count(st, h)
		}
	})
	step("counted")
	if !ok || !h.current() {
		return askedAgain
	}
	// a session file, a call or a day more is nothing; what else prices or
	// names a call (settings, a provider's list) has the index shown
	// counted again by itself, and this one is of the old
	moved := readRequestState(localNow()).meta != before
	if !h.current() || !readSame(key, rs) {
		return askedAgain
	}
	if moved {
		// again beside it, but not for ever: a machine where it moves all
		// the time counts again all the time as it is
		if h.tries++; h.tries < 3 {
			return askedAgain
		}
		c.idx = nil
	}

	// the index is locked first: a page that asks under the new name finds
	// the new rows in it
	requestCache.Lock()
	checking.Lock()
	asks.Lock()
	ok = held == h && !asks.suspect
	if ok {
		asks.state.Base = name
		askedSame(key, rs, nil)
		held = nil
	}
	asks.Unlock()
	checking.Unlock()
	if ok {
		c.show(&requestCache)
	}
	requestCache.Unlock()
	if !ok {
		return askedAgain
	}
	step("save")
	saveAsks()
	recounts.Add(1)
	return askedAll
}

// renamedMeta is a request state's meta with the catalog called to in
// place of base.
func renamedMeta(meta, base, to string) (string, bool) {
	before, after, ok := strings.Cut(meta, "|asked:"+base+"|")
	return before + "|asked:" + to + "|" + after, ok
}

// asideCount is everything the pages show, counted beside them.
type asideCount struct {
	st     requestState
	idx    *requestIndex
	blocks requestBlocks // what it made of the whole history
	pairs  *pairMemo
}

// count counts the whole history, then the heatmap and what else is kept
// of the pages open: the sums of their finished days are written under
// st's name as they are.
func (c *asideCount) count(st requestState, h *heldPrices) {
	requestCache.Lock()
	tick := requestCache.tick + 1
	type page struct {
		p Period
		f Filter
	}
	pages := []page{{All, Filter{}}, {heatmapPeriod, Filter{}}}
	seen := map[page]bool{pages[0]: true, pages[1]: true}
	more := func(k partKey) {
		if q := (page{k.p, k.f}); !seen[q] {
			seen[q] = true
			pages = append(pages, q)
		}
	}
	for k := range requestCache.pageOld {
		more(k)
	}
	for k := range requestCache.heatOld {
		more(k)
	}
	requestCache.Unlock()

	c.st = st
	c.idx = &requestIndex{root: st.root, meta: st.meta, key: st.key, tick: tick, chunks: map[string]*rowChunk{}}
	for i, q := range pages {
		if i > 0 && !h.current() {
			return
		}
		b, pairs := c.page(q.p, q.f)
		if i == 0 {
			c.blocks, c.pairs = b, pairs
		}
	}
}

// page works out the page of p and f as queryPageOf does, for its rows and
// the sums it writes.
func (c *asideCount) page(p Period, f Filter) (requestBlocks, *pairMemo) {
	now := Clock().In(f.loc())
	cache := &partCache{next: map[uint64]*chunkPart{}, pairs: c.pairs, disk: heatDiskRef{root: c.st.root, meta: c.st.meta}}
	b := readRequestBlocks(c.idx, c.st, p, now, settledBefore(now), sessions.ReadCallSource, true)
	defer b.priced.release()
	var names map[string]string
	if c.st.someShared {
		names = sharedNames()
	}
	buildRequestBlocksIn(p, f, 0, 50, now, b.gateways, b.chunks, b.others, names, c.st.codexIdentities, cache)
	return requestBlocks{on: b.on, built: b.built}, cache.pairsNext
}

// show makes c's rows idx's. idx is locked.
func (c *asideCount) show(idx *requestIndex) {
	if c.idx == nil {
		return
	}
	idx.keepWhileAsked()
	idx.adopt(c.st)
	if !idx.keep(c.idx, c.blocks.on) {
		return
	}
	if c.pairs != nil {
		idx.keepPairs(All, c.pairs)
	}
	idx.noteBuilt(c.blocks)
	idx.trim(requestCacheBytes)
}
