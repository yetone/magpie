package provider

import (
	"hash/maphash"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// The catalog is rebuilt from every provider's files on each Resolve (tens
// of milliseconds with a few hundred models), and a page of the GUI
// resolves a model for each row: /api/state and /api/groups took 4s and
// 7s with 24 providers. A request that only reads holds the catalog it
// built first for all its look-ups.
var held struct {
	sync.Mutex
	holds int
	gen   uint64
	// what was built, and when, by what it is
	built map[string]heldValue
	// env is the environment it was built in (environSum)
	env uint64
	// fgen is filememo's generation it was built in: a write that only
	// tells filememo (settings.Save, an account's file) has it built again
	fgen uint64
	// roots is the providers' and the settings' files as last looked at
	roots [2]rootStamp
	// stamp and stampEnv are StampNow's files and environment as a
	// request holding the catalog last looked at them, at stampAt
	// (stampNowFiles)
	stamp    [3]rootStamp
	stampEnv uint64
	stampAt  time.Time
}

// rootStamp is a file's time and size, or that it wasn't there.
type rootStamp struct {
	mod  time.Time
	size int64
	ok   bool
}

func stampOf(path string) rootStamp {
	fi, err := os.Stat(path)
	if err != nil {
		return rootStamp{}
	}
	return rootStamp{fi.ModTime(), fi.Size(), true}
}

// heldFreshLocked drops what is built when a file was written since, by
// this process (filememo.Gen) or, for the providers' and the settings'
// files, by another (the CLI's "magpie group add", seen by the next
// request, not a second later). Called with held held.
func heldFreshLocked(look bool) {
	if g := filememo.Gen(); g != held.fgen {
		held.built, held.fgen = nil, g
		heldSeq.Add(1)
	}
	if !look {
		return
	}
	for i, path := range [2]string{Path(), settings.Path()} {
		if st := stampOf(path); st != held.roots[i] {
			held.roots[i] = st
			held.built = nil
			heldSeq.Add(1)
			filememo.Look(path)
		}
	}
}

var environSeed = maphash.MakeSeed()

// environSum is a hash of this process's environment: the folders every
// file and account is read from are named by it (environ_*.go).

type heldValue struct {
	v  any
	at time.Time
}

func init() {
	catalog.Forget = Changed
	// a plugin's sign-in saved or renewed, a plugin added, and the models
	// a plugin lists once the host has answered: the catalog may be
	// another, so the model lists agents keep in their own files follow,
	// as for a provider saved (catalog.Changed). Dropping only what is
	// held left Pi's models.json without a plugin's models signed in to
	// after it was written (#2373).
	plugin.OnChange(catalog.Touched)
	plugin.OnListed(catalog.Touched)
	// and what a request holds goes at once: a SyncCatalog running holds
	// the plugins as they were before a sign-in, and a look at the
	// accounts right after it was given those for a second (#2449)
	plugin.OnChangeNow(dropHeld)
}

// heldFor is how long a held catalog is used before it is built again,
// while one request after another keeps it held.
var heldFor = time.Second

// Hold keeps the catalog built once until release is called, for a
// request that only reads; a write meanwhile (Changed) drops it.
func Hold() (release func()) {
	held.Lock()
	if held.holds == 0 {
		// what was built under another environment (a HOME or config
		// folder of its own: a test's) isn't this one's
		if env := environSum(); env != held.env {
			held.built, held.env = nil, env
		}
		heldFreshLocked(true)
		// a request's first StampNow looks at the files again
		held.stampAt = time.Time{}
	}
	held.holds++
	heldSeq.Add(1)
	held.Unlock()
	return sync.OnceFunc(func() {
		held.Lock()
		if held.holds--; held.holds == 0 {
			heldSeq.Add(1)
			// what is built stays for the next request within heldFor, as
			// it stays for one that overlaps this one: one request after
			// another, each built the catalog again from every provider's
			// files and accounts (a fifth of a request's CPU with 30
			// providers). Only what is past heldFor goes, for memory.
			for k, h := range held.built {
				if time.Since(h.at) >= heldFor {
					delete(held.built, k)
				}
			}
		}
		held.Unlock()
	})
}

// Changed drops what is held: a provider, an account, a plugin or a
// setting was written.
func Changed() {
	filememo.Forget()
	dropHeld()
}

// dropHeld is Changed for what is built on the plugins alone, which
// read their files afresh each time.
func dropHeld() {
	held.Lock()
	held.gen++
	held.built = nil
	heldSeq.Add(1)
	held.Unlock()
}

// Stamp marks what the catalog is built from, read without building it.
// Two equal stamps mean nothing magpie wrote or was told of came between
// them: no Changed (a provider, an account, a setting saved), no plugin's
// change, no catalog.Reset or Touched, no filememo.Forget, the same
// environment, and the providers', the settings' and the catalog's own
// files with the same time and size, as another process leaves them.
// What it can't see — another app rewriting an account's file, a model
// retired by its date — a caller that keeps what it built across stamps
// builds again now and then all the same.
type Stamp struct {
	gen, fgen, env uint64
	roots          [3]rootStamp
}

// StampNow is the Stamp as things are now.
func StampNow() Stamp {
	held.Lock()
	gen := held.gen
	held.Unlock()
	roots, env := stampNowFiles()
	return Stamp{gen: gen, fgen: filememo.Gen(), env: env, roots: roots}
}

// stampLooks counts StampNow's looks at its files, for a test.
var stampLooks atomic.Int64

// stampNowFiles is the files' part of StampNow: looked at once by a
// request holding the catalog and its overlapping ones, for heldFor at
// most, as what is held is. KeptListing takes a stamp for every
// provider, and its three stats a provider were most of what a
// Providers page poll spent (~600 of them a poll with 200 providers).
// Another process's write is seen by the next request, as Hold's look
// sees it. The environment's sum is taken with them: summing it copied
// the whole environment each time, ~6 MB of what a minute of polls
// allocated.
func stampNowFiles() ([3]rootStamp, uint64) {
	held.Lock()
	roots, env, fresh := held.stamp, held.stampEnv, held.holds > 0 && !held.stampAt.IsZero() && time.Since(held.stampAt) < heldFor
	held.Unlock()
	if fresh {
		return roots, env
	}
	stampLooks.Add(1)
	env = environSum()
	roots = [3]rootStamp{stampOf(Path()), stampOf(settings.Path()), stampOf(catalog.CachePath())}
	held.Lock()
	if held.holds > 0 {
		held.stamp, held.stampEnv, held.stampAt = roots, env, time.Now()
	}
	held.Unlock()
	return roots, env
}

// Held is what build gives, built once while a request holds it (Hold),
// for what each row of a page looks up: shared by them, so read only.
func Held[T any](key string, build func() T) T { return heldOf(key, build) }

// heldKeys are the keys a provider's held reads go under, prefix+id made
// once an id rather than on every look (~45 allocations a Providers
// refresh). Emptied at its cap: an id no longer used isn't kept for good.
var heldKeys struct {
	sync.RWMutex
	of map[[2]string]string
}

const heldKeysCap = 4096

func heldKey(prefix, id string) string {
	heldKeys.RLock()
	s, ok := heldKeys.of[[2]string{prefix, id}]
	heldKeys.RUnlock()
	if ok {
		return s
	}
	s = prefix + id
	heldKeys.Lock()
	if heldKeys.of == nil || len(heldKeys.of) >= heldKeysCap {
		heldKeys.of = make(map[[2]string]string)
	}
	// keyed by s's own bytes, never the caller's id: what id was cut
	// from isn't kept with it
	heldKeys.of[[2]string{s[:len(prefix)], s[len(prefix):]}] = s
	heldKeys.Unlock()
	return s
}

// heldCall is a build in flight, for the callers that miss it together.
type heldCall struct {
	// building ends with the build. heldFlight is the whole process's, so
	// its waiters can be outside a test's synctest bubble the build is in,
	// or in one it isn't: they wait through inFlight, not on a channel the
	// builder made (#8086).
	building *inFlight
	// v is what it built, and fresh says nothing was written meanwhile
	// (Changed, a plugin's change, filememo.Forget, another environment):
	// what a caller waiting on it would have built itself. Both are set
	// before building is unlocked.
	v     any
	fresh bool
}

// heldFlight is the builds in flight by key, held's lock guarding it. A
// write drops what is held, and every request then in flight missed
// together: each built again, one after another, each taking
// logins.json's lock when the one before it let go, 20 requests queued
// on it and the routing plan waiting past its 30s (#5104).
var heldFlight = map[string]*heldCall{}

// heldWait is how long a caller waits on another's build before it
// builds on its own, as each did before (#5104). A build waits on
// nothing of its waiters' today, but one that came to (a build asking,
// deep down, for what waits on it, or for a lock its waiter holds) is
// then a pause, not a request held for good.
var heldWait = 5 * time.Second

// heldRounds is how many builds in a row a caller waits on before it
// builds on its own: each one a write made stale, so that writes coming
// one after another can't keep a request waiting.
const heldRounds = 3

// heldOf is what build gives, built once while a request holds it.
// Callers that miss together build once: the first builds, the rest wait
// for it and take what it built, unless a write came while it was built;
// then one of them builds again (#5104). Outside a request every caller
// builds, as before.
func heldOf[T any](key string, build func() T) T {
	held.Lock()
	if held.holds == 0 {
		held.Unlock()
		return build()
	}
	for round := 0; ; round++ {
		heldFreshLocked(false)
		if h, ok := held.built[key]; ok && time.Since(h.at) < heldFor {
			held.Unlock()
			return h.v.(T)
		}
		c := heldFlight[key]
		if c == nil {
			break
		}
		held.Unlock()
		if round == heldRounds || !c.wait(heldWait) {
			return build()
		}
		if c.fresh {
			return c.v.(T)
		}
		held.Lock()
		if held.holds == 0 {
			held.Unlock()
			return build()
		}
	}
	c := &heldCall{building: newInFlight()}
	heldFlight[key] = c
	gen, fgen, env := held.gen, filememo.Gen(), held.env
	held.Unlock()
	// the build ends for its waiters however it ends: one that panics
	// leaves them to build on their own (fresh is false)
	defer func() {
		held.Lock()
		if heldFlight[key] == c {
			delete(heldFlight, key)
		}
		held.Unlock()
		c.building.end()
	}()
	v := build()
	held.Lock()
	// a filememo-only write (settings.Save) meanwhile is a write too: kept,
	// what was read before it would be given for a second after it
	c.v, c.fresh = v, held.gen == gen && filememo.Gen() == fgen && held.env == env
	if held.holds > 0 && c.fresh {
		if held.built == nil {
			held.built = map[string]heldValue{}
		}
		held.built[key] = heldValue{v, time.Now()}
		armStaleSweep()
	}
	delete(heldFlight, key)
	held.Unlock()
	return v
}

// HeldAll is Held for many keys at once: build is given the indexes of
// the keys not held, and gives their values in that order, so what
// builds them can build them together (DetectedIn's looks, one goroutine
// for every agent rather than one an agent). A key another caller is
// building is waited on as Held waits on it, once build has returned.
// The keys build is given aren't marked as being built: one asked for
// meanwhile, by another caller or by build itself, is built by its
// asker rather than waited on (an agent's look sees the same look out,
// and waits on that). Outside a request every key is built, as Held
// does.
func HeldAll[T any](keys []string, build func(miss []int) []T) []T {
	out := make([]T, len(keys))
	held.Lock()
	if held.holds == 0 {
		held.Unlock()
		all := make([]int, len(keys))
		for i := range all {
			all[i] = i
		}
		copy(out, build(all))
		return out
	}
	heldFreshLocked(false)
	var miss, other []int
	for i, key := range keys {
		if h, ok := held.built[key]; ok && time.Since(h.at) < heldFor {
			out[i] = h.v.(T)
		} else if heldFlight[key] != nil {
			other = append(other, i)
		} else {
			miss = append(miss, i)
		}
	}
	gen, fgen, env := held.gen, filememo.Gen(), held.env
	held.Unlock()
	if len(miss) > 0 {
		vs := build(miss)
		held.Lock()
		keep := held.holds > 0 && held.gen == gen && filememo.Gen() == fgen && held.env == env
		if keep && held.built == nil {
			held.built = map[string]heldValue{}
		}
		now := time.Now()
		for j, i := range miss {
			out[i] = vs[j]
			if keep {
				held.built[keys[i]] = heldValue{vs[j], now}
			}
		}
		if keep {
			armStaleSweep()
		}
		held.Unlock()
	}
	for _, i := range other {
		out[i] = heldOf(keys[i], func() T { return build([]int{i})[0] })
	}
	return out
}

// wait waits for the build to end, for d at most, and says whether it
// ended. A waiter in a synctest bubble waits on a lock (inFlight), which is
// never durably blocked: the bubble's clock stands still until the build
// ends, so d never runs out there, and synctest.Wait blocks until then.
func (c *heldCall) wait(d time.Duration) bool {
	ended, stop := c.building.ended()
	defer stop()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ended:
		return true
	case <-t.C:
		return false
	}
}

func heldEntries(build func() []Entry) []Entry {
	// clipped: a caller's append copies
	return heldOf("entries", func() []Entry {
		return keptOf("entries", func() []Entry {
			entriesBuilt.Add(1)
			return slices.Clip(build())
		})
	})
}

// entriesBuilt counts the catalogs built through heldEntries, for a test
// that counts them.
var entriesBuilt atomic.Int64

// EntriesBuilt is how many times the catalog was built from every
// provider's files, for another package's test that counts them.
func EntriesBuilt() int64 { return entriesBuilt.Load() }

// keptFor is how long what kept has is used while the Stamp stays the
// same: an account another program signed in to or out of, or a model
// retired by its date, moves no stamp, and is seen this long after.
var keptFor = time.Minute

// kept is what a request built from every provider's models (the catalog,
// the switched-off providers' models, the groups and their entries), for
// the requests after it while StampNow stays the same and keptFor hasn't
// gone by. Held for heldFor alone, an agent's requests a few seconds apart
// each built them all again from every provider's models and accounts
// (~725 MB of allocations in 300s of a gateway in use). What it gives is
// shared, as what heldOf gives: only for reading. Two requests building
// one at once each build it; none waits on another.
var kept struct {
	sync.Mutex
	stamp Stamp
	at    time.Time
	of    map[string]any
}

// keptOf is what build gives, kept across requests (kept) while one holds
// the catalog, and built afresh outside one.
func keptOf[T any](key string, build func() T) T {
	return keptFit(key, func(any) bool { return true }, build)
}

// Kept is keptOf for another package's list made from the catalog: kept
// across requests while one holds the catalog, until the stamp moves or
// keptFor goes by, and built afresh outside one. What it gives is shared,
// only for reading.
func Kept[T any](key string, build func() T) T { return keptOf(key, build) }

// keptFit is keptOf, taking what is kept only where fits says it is
// still the one wanted.
func keptFit[T any](key string, fits func(any) bool, build func() T) T {
	if !holdingNow() {
		return build()
	}
	st := StampNow()
	kept.Lock()
	if kept.stamp != st || time.Since(kept.at) >= keptFor {
		kept.stamp, kept.at, kept.of = st, time.Now(), nil
	}
	if v, ok := kept.of[key]; ok && fits(v) {
		kept.Unlock()
		return v.(T)
	}
	kept.Unlock()
	// built from what is there after st was taken: never older than st,
	// and a write meanwhile moves the stamp the next look takes
	v := build()
	kept.Lock()
	if kept.stamp == st {
		if kept.of == nil {
			kept.of = map[string]any{}
		}
		kept.of[key] = v
		armStaleSweep()
	}
	kept.Unlock()
	return v
}

// staleFor is heldFor and keptFor as the last arm read them, in the
// request that held or kept something (the sweep runs on a timer of its
// own and reads these rather than what a test may be setting meanwhile),
// and when the sweep armed soonest will run; zero: none is armed.
var staleFor struct {
	sync.Mutex
	held, kept time.Duration
	next       time.Time
}

// armStaleSweep arms the sweep, unless one is armed for as soon: what was
// held or kept past its time was dropped only when the next request
// looked, so the catalog the last request built (~7.5 MB with real
// accounts) stayed for the life of a magpie nobody asked again.
func armStaleSweep() {
	staleFor.Lock()
	defer staleFor.Unlock()
	staleFor.held, staleFor.kept = heldFor, keptFor
	staleArmLocked(min(heldFor, keptFor))
}

// staleArmLocked arms the sweep d from now, unless one is armed sooner.
// staleFor is held. A next already past is armed over: a sweep armed
// inside a test's synctest bubble is on the bubble's clock (from
// 2000-01-01) and never runs once the bubble ends, and its next, always
// before now outside it, would keep every later arm from arming.
func staleArmLocked(d time.Duration) {
	d = max(d, 10*time.Millisecond)
	now := time.Now()
	at := now.Add(d)
	if !staleFor.next.IsZero() && staleFor.next.After(now) && !at.Before(staleFor.next) {
		return
	}
	staleFor.next = at
	time.AfterFunc(d, sweepStale)
}

// sweepStale drops what is held past heldFor and kept past keptFor, and
// looks again when the next of the rest will be, until nothing is left.
func sweepStale() {
	staleFor.Lock()
	heldFor, keptFor := staleFor.held, staleFor.kept
	// let go first: what is held or kept while this one looks arms its own
	staleFor.next = time.Time{}
	staleFor.Unlock()
	next := time.Duration(-1)
	soon := func(left time.Duration) {
		if next < 0 || left < next {
			next = left
		}
	}
	held.Lock()
	for k, h := range held.built {
		if left := heldFor - time.Since(h.at); left <= 0 {
			delete(held.built, k)
			heldSeq.Add(1)
		} else {
			soon(left)
		}
	}
	if len(held.built) == 0 {
		held.built = nil
	}
	held.Unlock()
	kept.Lock()
	if kept.of != nil {
		if left := keptFor - time.Since(kept.at); left <= 0 {
			kept.of = nil
		} else {
			soon(left)
		}
	}
	kept.Unlock()
	if next >= 0 {
		staleFor.Lock()
		staleArmLocked(next)
		staleFor.Unlock()
	}
}

// holdingNow is whether a request holds the catalog now.
func holdingNow() bool {
	held.Lock()
	defer held.Unlock()
	return held.holds > 0
}

// heldPlugins is plugin.Cached, which reads the plugins' list and
// sign-ins each time, and PluginOf asks for every model.
func heldPlugins() []plugin.Provider {
	return heldOf("plugins", func() []plugin.Provider {
		pluginsBuilt.Add(1)
		return slices.Clip(plugin.Cached())
	})
}

// pluginsBuilt counts the plugins' list built, for the test that a look at
// the accounts builds it once.
var pluginsBuilt atomic.Int64

// fromEntries is what was built from a catalog, and which catalog: its
// first entry and its length.
type fromEntries[T any] struct {
	at *Entry
	n  int
	v  T
}

// heldFrom is heldOf for what is built from entries: held while a request
// holds the catalog, and built again for another catalog than it was built
// from (providerEntries built afresh after heldFor, or one a caller made).
// A request asks for the groups' entries several times (Catalog, Served),
// and each built them from every member of every group again (the CPU a
// request to a group took at once, with many providers).
func heldFrom[T any](key string, entries []Entry, build func([]Entry) T) T {
	var at *Entry
	if len(entries) > 0 {
		at = &entries[0]
	}
	held.Lock()
	if held.holds == 0 {
		held.Unlock()
		return build(entries)
	}
	heldFreshLocked(false)
	if h, ok := held.built[key]; ok && time.Since(h.at) < heldFor {
		if f := h.v.(fromEntries[T]); f.at == at && f.n == len(entries) {
			held.Unlock()
			return f.v
		}
	}
	gen := held.gen
	held.Unlock()
	f := keptFit(key, func(v any) bool {
		f, ok := v.(fromEntries[T])
		return ok && f.at == at && f.n == len(entries)
	}, func() fromEntries[T] { return fromEntries[T]{at, len(entries), build(entries)} })
	v := f.v
	held.Lock()
	if held.holds > 0 && held.gen == gen {
		if held.built == nil {
			held.built = map[string]heldValue{}
		}
		held.built[key] = heldValue{f, time.Now()}
		armStaleSweep()
	}
	held.Unlock()
	return v
}

// heldSettings is the settings, read once while a request holds the
// catalog: a look at the agents asks them for every model of every agent.
// Only for reading — what it gives is shared by the request's look-ups.
func init() {
	// While a request holds the catalog (e.g. POST /api/settings right after
	// settings.Save writes settings.json), reuse the held settings' ModelSameAs
	// instead of re-reading an unsettled settings.json on every catalog lookup.
	catalog.UserSame = func(bare string) (string, bool) {
		if s := heldSettingsRef(); s != nil {
			return settings.SameAsBareIn(s.ModelSameAs, bare)
		}
		return settings.SameAsBare(bare)
	}
}

func heldSettings() settings.Settings {
	if s := heldSettingsRef(); s != nil {
		return *s
	}
	return settings.Shared()
}

// heldSettingsRef is the settings a request holds, as heldSettings gives
// them, but read in place: heldSettings copies their ~330 fields out for
// each look, twice while held (out of what is held, then to its caller),
// and the Providers page looked a few thousand times a poll, a sixth of
// its CPU with 40 relays. Nil outside a request, where there is no one
// copy to share (a copy made for the caller would be one on the heap).
// Read only.
//
// The one a request was last given is given again at once while nothing
// it was taken under moved (heldSeq, filememo.Gen): a look went through
// heldOf's lock, map and clock, ~18,000 times a Providers page poll with
// 40 relays of 30 models (OwnModelID's and UserSame's for each model).
func heldSettingsRef() *settings.Settings {
	if c := heldRefLast.Load(); c != nil && c.seq == heldSeq.Load() && c.fgen == filememo.Gen() {
		return c.s
	}
	seq, fgen := heldSeq.Load(), filememo.Gen()
	if !holdingNow() {
		return nil
	}
	s := heldOf("settings", sharedSettingsRef)
	if heldFor > 0 {
		heldRefLast.Store(&heldRef{s, seq, fgen})
	}
	return s
}

// heldSeq moves on with each Hold, the last release and each drop of
// what is held (a write, another process's, a value past heldFor): a
// value taken while it stood still is the held one.
var heldSeq atomic.Uint64

// heldRef is the settings heldSettingsRef gave last and what it was
// taken under.
type heldRef struct {
	s         *settings.Settings
	seq, fgen uint64
}

var heldRefLast atomic.Pointer[heldRef]

func sharedSettingsRef() *settings.Settings {
	s := settings.Shared()
	return &s
}

// HeldSettings is the settings as heldSettings reads them, for a look
// outside the package made many times in one request.
func HeldSettings() settings.Settings { return heldSettings() }
