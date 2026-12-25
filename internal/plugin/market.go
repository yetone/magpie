package plugin

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/ghtoken"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/source"
	"github.com/yetone/magpie/internal/update"
)

// The plugin market: the plugins magpie suggests, from the community
// repo's registry.json (a copy is built in, for when GitHub can't be
// reached), each with what npm says of it now; and npm's search for the
// rest.

//go:embed market.json
var builtinMarket []byte

// builtinParsed is the built-in copy, parsed once; shared, so only read.
var builtinParsed = sync.OnceValue(func() []Listing {
	l, _ := parseMarket(builtinMarket)
	return l
})

// MarketURL is where the list is kept; MAGPIE_PLUGIN_MARKET moves it, and
// "off" keeps to the built-in copy.
const MarketURL = "https://raw.githubusercontent.com/magpie-community/plugins/main/registry.json"

// Listing is a plugin the market suggests. One not Community is an
// author's own package the list names, published from their repository
// (the owner on magpie-community/plugins#479: PinK, WispTerm): the page
// shows it to a search alone, under its publisher; it is never browsed,
// suggested as an agent or called by a short name.
type Listing struct {
	Package   string            `json:"package"`
	Name      string            `json:"name"`
	Icon      string            `json:"icon,omitempty"`
	Providers []string          `json:"providers,omitempty"` // OpenCode's ids of those it signs in to
	Community bool              `json:"community,omitempty"` // written by magpie's community; see Listing
	Replaces  string            `json:"replaces,omitempty"`  // the built-in subscription it does the work of
	Kind      string            `json:"kind,omitempty"`      // "middleware" for gateway middleware, "agent" for an agent, "tools" for tools alone, "page" for a page alone, "privacy" for a privacy model; none for a provider
	Summary   map[string]string `json:"summary,omitempty"`   // by language: en, zh
}

type registry struct {
	Plugins []Listing `json:"plugins"`
}

// NPM is what npm says of a package now.
type NPM struct {
	Version     string `json:"version,omitempty"` // latest; none when npm has no such package
	Description string `json:"description,omitempty"`
	Publisher   string `json:"publisher,omitempty"`
	License     string `json:"license,omitempty"`
	Homepage    string `json:"homepage,omitempty"`
	Repository  string `json:"repository,omitempty"`
	Weekly      int    `json:"weekly"` // downloads last week
	// Icon is the picture the package gives in package.json's
	// magpie.icon, as npm has it: magpie checks and keeps it before the
	// page shows it, as a GitHub-tagged plugin's (the GUI's listings)
	Icon string `json:"icon,omitempty"`
	// Needs is the lowest magpie the latest version runs on, from its
	// package.json's engines.magpie (needsOf): an update or install of it
	// waits for a magpie that new (tooNew)
	Needs string `json:"needs,omitempty"`
	// the ban risk its package.json declares, for the mark on its card
	// before it is installed
	BanRisk
}

// ownIcon is a picture a package.json's magpie.icon gives, as host.js's
// iconOf takes one: an https URL or a data:image URI, not too big; ""
// for anything else.
func ownIcon(said string) string {
	ic := strings.TrimSpace(said)
	if len(ic) > 3<<19 {
		return ""
	}
	if l := strings.ToLower(ic); strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "data:image/") {
		return ic
	}
	return ""
}

var (
	marketMu   sync.Mutex
	marketList []Listing
	// marketAt is when marketList was read, or a read last failed; zero
	// has the next ask wait for a read (RefreshMarket)
	marketAt  time.Time
	marketErr error // why marketList isn't a list just fetched; nil when it is
	// marketReading is closed when the read under way ends, nil when none is
	marketReading chan struct{}
	npmMu         sync.Mutex
	npmCache      map[string]npmEntry // nil until read from npmCacheFile
	// npmFailed is why npm's last ask of each package got no answer, and
	// when: the hourly update look's Last checked says why, as a Check
	// does (npmSaid). In memory only; npmMu held.
	npmFailed = map[string]npmFail{}
)

type npmFail struct {
	err error
	at  time.Time
}

// npmEntry is what npm said of a package, and when; kept on disk beside
// the market's copy, so a magpie just started shows it before npm answers.
type npmEntry struct {
	Info NPM       `json:"info"`
	At   time.Time `json:"at"`
	// WeeklyAt is when Info.Weekly was asked of npm's download counts:
	// asked again hourly, not with each ask of the version (npmKeep)
	WeeklyAt time.Time `json:"weeklyAt,omitzero"`
}

// npmKeep is how long what npm said of a package is the page's answer
// before it is asked again. It was an hour, and the answer then came only
// on the page's next look, so a version published that morning could be
// missing from the page all day (NG_shiyu on X). The download counts,
// which only order the page, are still asked hourly (npmEntry.WeeklyAt).
const npmKeep = 10 * time.Minute

// Where npm is asked, moved by tests; how many packages are asked at once;
// how long one is waited for, and all of them.
var (
	npmRegistry  = "https://registry.npmjs.org"
	npmDownloads = "https://api.npmjs.org"
	npmAtOnce    = 6
	npmEach      = 6 * time.Second
	npmAll       = 8 * time.Second
)

// npmAsks are the asks of npm under way, for the tests to wait on: one
// outlives the Info that started it when Info didn't wait for it, or
// stopped waiting at npmAll.
var npmAsks sync.WaitGroup

// npmAsking is each package npm is being asked of now, closed once its
// answer is kept; npmMu held. An Info that finds one under way waits on
// it, or not, as it would on an ask of its own, and doesn't ask again: the
// page's look and its return on focus asked twice at once.
var npmAsking = map[string]chan struct{}{}

func npmCacheFile() string { return filepath.Join(filepath.Dir(marketCache()), "plugin-npm.json") }

// npmCached is npmCache, read from disk the first time; npmMu held.
// Each use keeps it a while longer (dropNPM).
func npmCached() map[string]npmEntry {
	if npmCache == nil {
		npmCache = map[string]npmEntry{}
		if b, err := os.ReadFile(npmCacheFile()); err == nil {
			_ = json.Unmarshal(b, &npmCache)
		}
		// what is in memory is what the file holds, or there is none
		npmSaved = true
	}
	npmUsed = time.Now()
	if !npmDropArmed {
		npmDropArmed = true
		time.AfterFunc(npmDropAfter, dropNPM)
	}
	return npmCache
}

var (
	// npmSaved is whether plugin-npm.json holds npmCache as it is, so
	// it can be let go and read back from there; npmUsed is when it was
	// last used, and npmDropArmed whether a dropNPM is waiting. npmMu held.
	npmSaved     bool
	npmUsed      time.Time
	npmDropArmed bool
	// npmDropAfter is how long npmCache is kept after its last use;
	// moved by tests
	npmDropAfter = 5 * time.Minute
)

// dropNPM lets npmCache go once it has gone unused for npmDropAfter and
// the file holds it: the next ask reads it back from there, as after a
// restart. It is the file as parsed, ~0.8MB with every package's icon
// (most of them data URIs), and once the Plugins page or the hourly
// update look had read it, it stayed for as long as magpie ran.
func dropNPM() {
	npmMu.Lock()
	defer npmMu.Unlock()
	if npmCache == nil {
		npmDropArmed = false
		return
	}
	if left := npmDropAfter - time.Since(npmUsed); left > 0 {
		time.AfterFunc(left, dropNPM)
		return
	}
	npmDropArmed = false
	if npmSaved {
		npmCache = nil
	}
}

// ForgetInfo lets what npm said go from memory, as dropNPM does once it has
// gone unused for a while: the app's pages, which ask it, have gone. It says
// whether there was anything to let go.
func ForgetInfo() bool {
	npmMu.Lock()
	defer npmMu.Unlock()
	if npmCache == nil || !npmSaved {
		return false
	}
	npmCache = nil
	return true
}

// ReloadInfo forgets what npm said, as kept in memory: the next ask reads
// it from disk again, as a magpie just started does.
func ReloadInfo() {
	npmMu.Lock()
	npmCache = nil
	npmMu.Unlock()
	forgetNPMKinds()
}

// saveNPM writes npmCache to disk; npmMu held.
func saveNPM() {
	npmSaved = false
	b, err := json.Marshal(npmCache)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(npmCacheFile()), 0o755)
	tmp := npmCacheFile() + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		npmSaved = os.Rename(tmp, npmCacheFile()) == nil
	}
}

// InfoCached is what npm said last of each package it was asked of, however
// long ago, without asking again; a package never asked isn't in it.
func InfoCached(names []string) map[string]NPM {
	npmMu.Lock()
	defer npmMu.Unlock()
	c := npmCached()
	out := map[string]NPM{}
	for _, n := range names {
		if e, ok := c[n]; ok && !e.missingStale(time.Hour) {
			out[n] = e.Info
		}
	}
	return out
}

// missingStale is whether e is "not on npm" said over age ago: unknown
// now, not missing. A package only the community repo's dist branch has
// was kept as missing by builds before v0.1.2413 whenever the branch's
// read was cut off (zhudabao8433 on Discord: PowerContext, installable the
// day before, read Coming soon), and an ask that still can't read the
// branch leaves that answer standing; a page told "unknown" offers
// Install instead of a Coming soon nothing has confirmed.
func (e npmEntry) missingStale(age time.Duration) bool {
	return e.Info.Version == "" && time.Since(e.At) >= age
}

func marketCache() string { return filepath.Join(appdir.Cache(), "plugin-market.json") }

func parseMarket(b []byte) ([]Listing, error) {
	var r registry
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	out := r.Plugins[:0]
	for _, l := range r.Plugins {
		// an author's own package is kept too, marked as not the
		// community's (Community false): the page shows it to a search
		// alone, and only the community's are browsed, suggested as
		// agents or called by a short name (Community)
		if l.Package != "" && pkgName.MatchString(l.Package) {
			if l.Name == "" {
				l.Name = l.Package
			}
			out = append(out, l)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("the list has no plugins")
	}
	return out, nil
}

// Community is the listings of l magpie's community wrote, in l's order.
func Community(l []Listing) []Listing {
	out := []Listing{}
	for _, x := range l {
		if x.Community {
			out = append(out, x)
		}
	}
	return out
}

// Market is the list of plugins magpie suggests: the one read last, read
// again in the background once it is marketKeep old; else the copy kept
// on disk, else the one built in.
func Market(ctx context.Context) []Listing {
	l, _ := market(ctx)
	return l
}

var (
	// marketKeep is how long a list read is the answer before the next ask
	// reads it again. It was six hours, so a plugin added to registry.json
	// showed up to six hours later (NG_shiyu on X: an update published that
	// morning not on the page all day). The held list answers while the
	// next is read: no ask waits on GitHub for it.
	marketKeep = 10 * time.Minute
	// marketMirror is the copy of the list asked beside it, the 「国内镜像」
	// switch's jsDelivr, "" when none is (moved by tests)
	marketMirror = source.ChinaFirst
	// marketGrace is how much longer GitHub's own list is waited for once
	// the mirror's has come
	marketGrace = 3 * time.Second
)

// market is Market, and why the list it gives isn't one just read: the
// read's failure, when it is the copy read some time before or the one
// built in. A newer list may name a plugin neither does, so what one
// leaves out is unknown, not absent. A list held answers at once while a
// newer one is read; with none held, or after RefreshMarket, the read is
// waited for (as long as ctx allows).
func market(ctx context.Context) ([]Listing, error) {
	marketMu.Lock()
	if marketList != nil && time.Since(marketAt) < marketKeep {
		defer marketMu.Unlock()
		return marketList, marketErr
	}
	reading := marketReading
	if reading == nil {
		reading = make(chan struct{})
		marketReading = reading
		go readMarket(context.WithoutCancel(ctx), reading)
	}
	if marketList != nil && !marketAt.IsZero() {
		defer marketMu.Unlock()
		return marketList, marketErr
	}
	marketMu.Unlock()
	select {
	case <-reading:
	case <-ctx.Done():
	}
	marketMu.Lock()
	defer marketMu.Unlock()
	if marketList == nil {
		l, _ := parseMarket(builtinMarket)
		return l, fmt.Errorf("the list isn't read yet: %w", ctx.Err())
	}
	return marketList, marketErr
}

// MarketReading is whether the list is being read now: what Market gave
// may be older than the list that read brings.
func MarketReading() bool {
	marketMu.Lock()
	defer marketMu.Unlock()
	return marketReading != nil
}

// MarketWait is Market once the read under way, if one is, has ended (or
// ctx has).
func MarketWait(ctx context.Context) []Listing {
	marketMu.Lock()
	reading := marketReading
	marketMu.Unlock()
	if reading != nil {
		select {
		case <-reading:
		case <-ctx.Done():
		}
	}
	return Market(ctx)
}

var errMarketOff = errors.New("the list is off (MAGPIE_PLUGIN_MARKET=off)")

// readMarket reads the list into marketList, closing done when it has.
// One that fails is asked again in a minute; till then the list held
// stays, else the copy on disk, else the one built in. ctx gives it
// values only, not its time.
func readMarket(ctx context.Context, done chan struct{}) {
	src := os.Getenv("MAGPIE_PLUGIN_MARKET")
	if src == "" {
		src = MarketURL
	}
	var l []Listing
	var b []byte
	err := errMarketOff
	if src != "off" {
		c, cancel := context.WithTimeout(ctx, 6*time.Second)
		l, b, err = fetchMarket(c, src)
		cancel()
	}
	marketMu.Lock()
	defer func() {
		marketReading = nil
		marketMu.Unlock()
		close(done)
	}()
	if err == nil {
		marketList, marketAt, marketErr = l, time.Now(), nil
		_ = os.MkdirAll(filepath.Dir(marketCache()), 0o755)
		_ = os.WriteFile(marketCache(), b, 0o644)
		return
	}
	// tried again in a minute, not marketKeep
	again := time.Now().Add(-marketKeep + time.Minute)
	if src != "off" {
		if marketList == nil {
			if b, rerr := os.ReadFile(marketCache()); rerr == nil {
				marketList, _ = parseMarket(b)
			}
		}
		if marketList != nil {
			marketAt, marketErr = again, err
			return
		}
	}
	marketList, _ = parseMarket(builtinMarket)
	marketAt, marketErr = again, err
}

// fetchMarket reads the list at src. With the 「国内镜像」 switch on,
// jsDelivr's copy is asked beside it: a copy that is the branch as it was
// when the edge cached it, up to 12 hours before (s-maxage=43200; 164
// plugins while GitHub's had 167, 12-04). GitHub's own is the answer when
// it comes within marketGrace of the copy, the copy's when it doesn't
// (where GitHub can't be reached) or fails. Never a proxy: the list names
// the packages installed.
func fetchMarket(ctx context.Context, src string) ([]Listing, []byte, error) {
	type read struct {
		l   []Listing
		b   []byte
		err error
	}
	get := func(ctx context.Context, u string) read {
		b, err := fetchJSONFrom(ctx, u, 1<<20, source.DoOfficial)
		if err != nil {
			return read{err: err}
		}
		l, err := parseMarket(b)
		return read{l, b, err}
	}
	m := marketMirror(src)
	if m == "" {
		r := get(ctx, src)
		return r.l, r.b, r.err
	}
	octx, ocancel := context.WithCancel(ctx)
	defer ocancel()
	mctx, mcancel := context.WithCancel(ctx)
	defer mcancel()
	official, mirror := make(chan read, 1), make(chan read, 1)
	go func() { official <- get(octx, src) }()
	go func() { mirror <- get(mctx, m) }()
	var or, mr read
	select {
	case or = <-official:
		if or.err == nil {
			return or.l, or.b, nil
		}
		mr = <-mirror
	case mr = <-mirror:
		if mr.err != nil {
			or = <-official
			break
		}
		t := time.NewTimer(marketGrace)
		defer t.Stop()
		select {
		case or = <-official:
		case <-t.C:
			return mr.l, mr.b, nil
		}
	}
	switch {
	case or.err == nil:
		return or.l, or.b, nil
	case mr.err == nil:
		return mr.l, mr.b, nil
	}
	return nil, nil, errors.Join(or.err, mr.err)
}

// RefreshMarket has the next Market read the list again and wait for it,
// as with the 「国内镜像」 switch just turned on; the one held is kept till
// then.
func RefreshMarket() {
	marketMu.Lock()
	marketAt = time.Time{}
	marketMu.Unlock()
}

func fetchJSON(ctx context.Context, u string, limit int64) ([]byte, error) {
	return fetchJSONFrom(ctx, u, limit, source.Do)
}

func fetchJSONFaithful(ctx context.Context, u string, limit int64) ([]byte, error) {
	return fetchJSONFrom(ctx, u, limit, source.DoFaithful)
}

func fetchJSONFrom(ctx context.Context, u string, limit int64, do func(*http.Client, *http.Request) (*http.Response, error)) ([]byte, error) {
	// through plugin downloads' proxy, where Settings sets one
	ctx = netproxy.Downloads(ctx)
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "magpie")
	req.Header.Set("Accept", "application/json")
	// GitHub's API is asked with the user's GitHub token, as the
	// library's skills are: without one it answers an address 60
	// requests an hour, which a few git plugins' checks use up (#1942);
	// an environment token GitHub refuses is dropped for an anonymous
	// request (till on Discord)
	res, token, err := ghtoken.Do(req, githubAPI, func(r *http.Request) (*http.Response, error) {
		return do(http.DefaultClient, r)
	})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	if res.StatusCode != http.StatusOK && sameHost(u, githubAPI) {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		if e, ok := ghtoken.LimitedBy(res, body, token); ok {
			return nil, e
		}
		if res.StatusCode == http.StatusUnauthorized && token {
			return nil, ghtoken.Refused()
		}
	}
	if res.StatusCode != http.StatusOK {
		return nil, &statusError{URL: u, Code: res.StatusCode, Status: res.Status}
	}
	return io.ReadAll(io.LimitReader(res.Body, limit))
}

var errNotFound = errors.New("not found")

// sameHost is whether u is on base's host.
func sameHost(u, base string) bool {
	a, err1 := url.Parse(u)
	b, err2 := url.Parse(base)
	return err1 == nil && err2 == nil && a.Host != "" && strings.EqualFold(a.Host, b.Host)
}

// statusError is a server's answer other than 200 or 404.
type statusError struct {
	URL    string
	Code   int
	Status string
}

func (e *statusError) Error() string { return e.URL + ": " + e.Status }

// npmPath is a package's name as the registry's paths take it.
func npmPath(name string) string { return strings.Replace(url.PathEscape(name), "%40", "@", 1) }

// Info is what npm says of each package, asked at most every npmKeep: a
// few at a time, and for no longer than npmAll in all (or ctx). A package
// npm answered for before is what it said last, at once, while it is asked
// again; one it never answered for is waited on, and missing when it
// doesn't answer in time. An answer, when it comes, is kept for the next
// time. A package npm doesn't have has no Version.
func Info(ctx context.Context, names []string) map[string]NPM {
	out, _ := infoAsk(ctx, names, npmKeep, false)
	return out
}

// InfoPage is Info for the Plugins page, and whether npm is being asked
// again of a package it gave what npm said last of (asking): the page then
// asks again with wait, which waits for those asks too (up to npmAll), and
// redraws with npm's newer answers.
func InfoPage(ctx context.Context, names []string, wait bool) (map[string]NPM, bool) {
	return infoAsk(ctx, names, npmKeep, wait)
}

// infoWithin is Info asking npm of each package it last answered for over
// age ago; 0 asks of every one, and waits for every answer.
func infoWithin(ctx context.Context, names []string, age time.Duration) map[string]NPM {
	out, _ := infoAsk(ctx, names, age, false)
	return out
}

// infoAsk is infoWithin, waiting for every ask when wait is set, and
// whether an ask it didn't wait for is under way.
func infoAsk(ctx context.Context, names []string, age time.Duration, wait bool) (map[string]NPM, bool) {
	sem := make(chan struct{}, npmAtOnce)
	ctx, cancel := context.WithTimeout(ctx, npmAll)
	defer cancel()
	// asked apart from ctx: one that answers after the page stopped
	// waiting is still kept
	bg := context.WithoutCancel(ctx)
	asked := map[string]bool{}
	var waits []chan struct{}
	asking := false
	npmMu.Lock()
	cache := npmCached()
	for _, n := range names {
		if asked[n] || !pkgName.MatchString(n) {
			continue
		}
		asked[n] = true
		e, hit := cache[n]
		said := hit && !e.missingStale(time.Hour)
		// what it said last is the answer now, and npm's newer one is
		// kept for the next ask: Discover's week waited up to npmAll on
		// packages it already had an answer for (the owner, 11-27: 「这个
		// 加载特别慢」). The update check (age 0) still waits for npm.
		hold := !said || age == 0 || wait
		ch, under := npmAsking[n]
		if !under {
			if hit && time.Since(e.At) < age {
				continue
			}
			ch = make(chan struct{})
			npmAsking[n] = ch
			// the download counts at most hourly: they only order the page
			weekly := !hit || time.Since(e.WeeklyAt) >= time.Hour
			npmAsks.Add(1)
			go func(n string, prev npmEntry, weekly bool, done chan struct{}) {
				defer npmAsks.Done()
				sem <- struct{}{}
				c, cancel := context.WithTimeout(bg, npmEach)
				info, err := npmAskOf(c, n, weekly)
				cancel()
				<-sem
				npmMu.Lock()
				defer func() {
					delete(npmAsking, n)
					npmMu.Unlock()
					close(done)
				}()
				if err != nil && !errors.Is(err, errNotFound) {
					// npm didn't answer: what it said last, and why not
					npmFailed[n] = npmFail{err, time.Now()}
					return
				}
				// not on npm: known, and kept, as no version
				delete(npmFailed, n)
				now := time.Now()
				ne := npmEntry{Info: info, At: now, WeeklyAt: now}
				if !weekly {
					ne.Info.Weekly, ne.WeeklyAt = prev.Info.Weekly, prev.WeeklyAt
				}
				npmCached()[n] = ne
				saveNPM()
			}(n, e, weekly, ch)
		}
		if hold {
			waits = append(waits, ch)
		} else {
			asking = true
		}
	}
	npmMu.Unlock()
	for _, ch := range waits {
		select {
		case <-ch:
		case <-ctx.Done():
		}
	}
	npmMu.Lock()
	defer npmMu.Unlock()
	out := map[string]NPM{}
	cache = npmCached()
	for n := range asked {
		if e, ok := cache[n]; ok && !e.missingStale(time.Hour) {
			out[n] = e.Info
		}
		if _, under := npmAsking[n]; under {
			asking = true
		}
	}
	return out, asking
}

type npmLatest struct {
	Version     string `json:"version"`
	Description string `json:"description"`
	License     any    `json:"license"`
	Homepage    string `json:"homepage"`
	Repository  any    `json:"repository"`
	Author      any    `json:"author"`
	// Main and Exports are what importing it loads (pkgEntry)
	Main    string          `json:"main"`
	Exports json.RawMessage `json:"exports"`
	NPMUser struct {
		Name string `json:"name"`
	} `json:"_npmUser"`
	// Engines is read apart (engineMagpie): an old package's engines may
	// be a list, which mustn't fail reading the rest
	Engines json.RawMessage `json:"engines"`
	Magpie  struct {
		Icon    string          `json:"icon"`
		Name    string          `json:"name"`
		Summary json.RawMessage `json:"summary"`
		// Providers is read apart (banRisk): any shape
		Providers json.RawMessage `json:"providers"`
	} `json:"magpie"`
}

func person(v any) string {
	switch x := v.(type) {
	case string:
		if i := strings.IndexAny(x, "<("); i > 0 {
			return strings.TrimSpace(x[:i])
		}
		return x
	case map[string]any:
		s, _ := x["name"].(string)
		return s
	}
	return ""
}

// repoURL is a package.json repository as a web address.
func repoURL(v any) string {
	s, _ := v.(string)
	if m, ok := v.(map[string]any); ok {
		s, _ = m["url"].(string)
	}
	s = strings.TrimPrefix(s, "git+")
	s = strings.TrimSuffix(s, ".git")
	s = strings.Replace(s, "git://", "https://", 1)
	s = strings.Replace(s, "ssh://git@", "https://", 1)
	if strings.HasPrefix(s, "github:") {
		s = "https://github.com/" + strings.TrimPrefix(s, "github:")
	} else if !strings.Contains(s, "://") && strings.Count(s, "/") == 1 {
		s = "https://github.com/" + s
	}
	if !strings.HasPrefix(s, "https://") {
		return ""
	}
	return s
}

// npmAsk is what npm says of the package now, or why it said nothing:
// errNotFound when it has no such package.
func npmAsk(ctx context.Context, name string) (NPM, error) {
	return npmAskOf(ctx, name, true)
}

// npmAskOf is npmAsk, its download counts asked only when weekly is set.
//
// A @magpie-community package npm doesn't have yet, or has an older
// version of, is as the community repo's dist branch has it, which magpie
// installs it from (dist.go). The branch is asked beside npm: asked after
// it, an npm that takes the ask and never answers left the branch none of
// ctx's time, and Update found no newest version (Wayne90760587 on X).
// Once the branch has said, a silent npm is waited for npmGrace more and
// not to the end of ctx, unless a newer version is known to exist.
func npmAskOf(ctx context.Context, name string, askWeekly bool) (NPM, error) {
	type said struct {
		info NPM
		ok   bool // of the branch: whether it has the package
		err  error
	}
	nctx, cut := context.WithCancel(ctx)
	defer cut()
	npm, branch, weekly := make(chan said, 1), make(chan said, 1), make(chan int, 1)
	go func() {
		var l npmLatest
		b, err := fetchLatest(nctx, name, 1<<20)
		if err == nil {
			err = json.Unmarshal(b, &l)
		}
		if err != nil {
			npm <- said{err: err}
			return
		}
		npm <- said{info: npmOf(l)}
	}()
	go func() {
		d, ok, err := distInfo(ctx, name)
		branch <- said{d, ok, err}
	}()
	go func() {
		// npm's download counts are npm's own (api.npmjs.org): a registry
		// the user named has none, and a network that allows only it
		// warns of every request to npm (#8233), so they go unsaid
		if _, _, official := npmBase(name); !official || !askWeekly {
			weekly <- 0
			return
		}
		b, err := fetchJSON(nctx, npmDownloads+"/downloads/point/last-week/"+npmPath(name), 64<<10)
		var d struct{ Downloads int }
		if err != nil || json.Unmarshal(b, &d) != nil {
			d.Downloads = 0
		}
		weekly <- d.Downloads
	}()
	var n, d said
	select {
	case n = <-npm:
		d = <-branch
	case d = <-branch:
		if !d.ok || distBehind(name, d.info.Version) != nil || update.Newer(newestSaidLast(name), d.info.Version) {
			n = <-npm
			break
		}
		t := time.NewTimer(npmGrace)
		select {
		case n = <-npm:
		case <-t.C:
			cut()
			if n = <-npm; n.err != nil {
				n.err = context.DeadlineExceeded
			}
		}
		t.Stop()
	}
	switch {
	case !d.ok:
		// npm not having it is "missing" only once the dist branch has
		// said it hasn't either: the branch not read leaves it unknown, and
		// it is asked again, not kept as missing for an hour (ferock)
		if errors.Is(n.err, errNotFound) && d.err != nil {
			n.err = d.err
		}
	case n.err == nil && update.Newer(d.info.Version, n.info.Version), errors.Is(n.err, errNotFound):
		n = d
	case n.err != nil:
		// the branch's word alone: npm may well have a newer one, so it is
		// no reason to go back to one older than what is installed
		if err := distBehind(name, d.info.Version); err != nil {
			n.err = fmt.Errorf("%w; %w", n.err, err)
		} else {
			n = d
		}
	}
	n.info.Weekly = <-weekly
	if n.err != nil {
		return NPM{}, n.err
	}
	return n.info, nil
}

// newestSaidLast is the package's newest version as an earlier ask found
// it, "" when none has.
func newestSaidLast(name string) string {
	npmMu.Lock()
	defer npmMu.Unlock()
	return npmCached()[name].Info.Version
}

// distBehind is why the version the dist branch names as the package's
// newest is none to go to while npm doesn't say: it is older than the one
// installed, or that one can't be read. nil when it is one.
func distBehind(name, version string) error {
	have, known := installedVersion(name)
	switch {
	case !known:
		return errors.New("the version installed can't be read")
	case have != "" && update.Newer(have, version):
		return fmt.Errorf("the community repo's dist branch has %s, older than the %s installed", version, have)
	}
	return nil
}

var (
	// npmMirrorOf is the copy of npm's registry at u the 「国内镜像」 switch
	// asks, npmmirror, "" when none is (moved by tests)
	npmMirrorOf = source.ChinaFirst
	// npmGrace is how much longer npm's own answer is waited for once
	// the mirror's has come
	npmGrace = 3 * time.Second
)

// fetchLatest is the package's latest version's package.json, from the
// registry in use, as fetchNPM reads it. With the 「国内镜像」 switch on,
// npmmirror answered alone whenever it answered at all, and it copies a
// version some time after npm has it, days after at times
// (magpie-models-price 2.1.4, on npm from 11-30, still 2.1.3 on
// npmmirror on 12-04): the page and the update check said a plugin was
// up to date with a newer version out. So npm's own is asked beside it,
// and the newer of the two is the answer; npm's is waited for no longer
// than npmGrace after the mirror's has come, where npm can't be reached.
func fetchLatest(ctx context.Context, name string, limit int64) ([]byte, error) {
	suffix := "/" + npmPath(name) + "/latest"
	base, _, official := npmBase(name)
	m := ""
	if official {
		m = npmMirrorOf(base + suffix)
	}
	if m == "" {
		return fetchNPM(ctx, name, suffix, limit)
	}
	type read struct {
		b   []byte
		v   string
		err error
	}
	get := func(ctx context.Context, u string) read {
		b, err := fetchJSONFrom(ctx, u, limit, source.DoOfficial)
		if err != nil {
			return read{err: err}
		}
		var l struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(b, &l); err != nil {
			return read{err: err}
		}
		return read{b, l.Version, nil}
	}
	octx, ocancel := context.WithCancel(ctx)
	defer ocancel()
	mctx, mcancel := context.WithCancel(ctx)
	defer mcancel()
	own, mirror := make(chan read, 1), make(chan read, 1)
	go func() { own <- get(octx, base+suffix) }()
	go func() { mirror <- get(mctx, m) }()
	var or, mr read
	select {
	case or = <-own:
		if or.err == nil {
			// the mirror is never ahead of npm
			return or.b, nil
		}
		mr = <-mirror
	case mr = <-mirror:
		if mr.err != nil {
			or = <-own
			break
		}
		t := time.NewTimer(npmGrace)
		select {
		case or = <-own:
		case <-t.C:
			or.err = context.DeadlineExceeded
		}
		t.Stop()
	}
	switch {
	case or.err == nil && (mr.err != nil || !update.Newer(mr.v, or.v)):
		return or.b, nil
	case mr.err == nil:
		return mr.b, nil
	}
	// npm's own says why: not found is npm not having it
	return nil, or.err
}

// npmOf is what a version's package.json says, as NPM has it.
func npmOf(l npmLatest) NPM {
	info := NPM{Version: l.Version, Description: l.Description, Homepage: l.Homepage}
	info.License, _ = l.License.(string)
	info.Repository = repoURL(l.Repository)
	info.Publisher = person(l.Author)
	info.Icon = ownIcon(l.Magpie.Icon)
	info.Needs = needsOf(engineMagpie(l.Engines))
	info.BanRisk = banRisk(l.Magpie.Providers)
	if info.Publisher == "" {
		info.Publisher = l.NPMUser.Name
	}
	return info
}

// Hit is a package npm's search found. Kind is what its version's own
// package.json says it is, read as a tagged repository's is
// (manifestKind): "" a provider. KindUnknown is a package.json that
// couldn't be read, whose kind nobody knows.
type Hit struct {
	Package     string `json:"package"`
	Kind        string `json:"kind,omitempty"`
	KindUnknown bool   `json:"kindUnknown,omitempty"`
	// Malware is the advisory that calls the version found malware: its
	// install is refused (Stephen_Liam_ on X)
	Malware *Malware `json:"malware,omitempty"`
	NPM
}

// Search asks npm for plugins matching q: magpie's own plugins
// (magpieOnNPM), OpenCode plugins, and pi packages, which list
// "pi-package" among their keywords as pi's own gallery asks.
func Search(ctx context.Context, q string) ([]Hit, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []Hit{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var (
		wg            sync.WaitGroup
		mp, oc, pi    []Hit
		mpE, ocE, piE error
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		mp, mpE = searchMagpie(ctx, q)
	}()
	go func() {
		defer wg.Done()
		// a plugin, not a tool that mentions OpenCode: its name says so,
		// or its keywords name an OpenCode plugin
		oc, ocE = searchNPM(ctx, q+" opencode", func(text string, _ []string) bool {
			return strings.Contains(text, "opencode") && (strings.Contains(text, "auth") || strings.Contains(text, "plugin") || strings.Contains(text, "provider"))
		})
	}()
	go func() {
		defer wg.Done()
		// a pi package that signs in to a provider or brings one; one
		// that only adds pi a command or a tool has nothing for magpie
		pi, piE = searchNPM(ctx, "keywords:pi-package "+q, func(text string, kw []string) bool {
			return slices.Contains(kw, "pi-package") && (strings.Contains(text, "auth") || strings.Contains(text, "provider"))
		})
	}()
	wg.Wait()
	if mpE != nil && ocE != nil && piE != nil {
		return nil, ocE
	}
	out, seen := []Hit{}, map[string]bool{}
	for _, h := range slices.Concat(mp, oc, pi) {
		if !seen[h.Package] {
			seen[h.Package] = true
			out = append(out, h)
		}
	}
	// npm's search says nothing of what a package is to magpie: each
	// version's own package.json does, read once (npmKinds)
	npmKinds(ctx, out)
	markMalware(ctx, out)
	return out, nil
}

// markMalware marks the hits whose version an advisory calls malware. A
// hit that couldn't be checked isn't marked: its install is checked as
// any other (refuseMalware). A search waits for the marks 15 seconds at
// most, whatever the sources take.
func markMalware(ctx context.Context, hits []Hit) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	want := map[string]string{}
	for _, h := range hits {
		if checkedVersion(h.Version) {
			want[h.Package] = h.Version
		}
	}
	if len(want) == 0 {
		return
	}
	flagged, _ := MalwareOf(ctx, want)
	for i, h := range hits {
		if m, ok := flagged[h.Package]; ok && m.Version == h.Version {
			hits[i].Malware = &m
		}
	}
}

// searchNPM is npm's search for text, the packages keep says are plugins
// (given their name and keywords, lowercased, and the keywords).
func searchNPM(ctx context.Context, text string, keep func(string, []string) bool) ([]Hit, error) {
	v := url.Values{"text": {text}, "size": {"30"}}
	b, err := fetchNPM(ctx, "", "/-/v1/search?"+v.Encode(), 4<<20)
	if _, _, official := npmBase(""); err != nil && !official {
		// a registry of the user's that has no search (a private one):
		// npm's own has the plugins' packages
		b, err = fetchJSON(ctx, npmRegistry+"/-/v1/search?"+v.Encode(), 4<<20)
	}
	if err != nil {
		return nil, err
	}
	found, _, err := npmFound(b)
	if err != nil {
		return nil, err
	}
	if plain := PlainKeywords(text); len(found) == 0 && plain != text {
		return searchNPM(ctx, plain, keep)
	}
	var out []Hit
	for _, f := range found {
		if keep(f.hay, f.keywords) {
			out = append(out, f.Hit)
		}
	}
	return out, nil
}

// npmHit is a package npm's search found, with its keywords, and its
// name and keywords lowercased as one text for a keep to look through.
type npmHit struct {
	Hit
	keywords []string
	hay      string
	text     string // hay with its description
	matched  int    // the words of a search it has (searchMagpie)
}

// npmFound reads an answer of npm's search: the packages, and how many
// the search has in all.
func npmFound(b []byte) ([]npmHit, int, error) {
	var r struct {
		Total   int `json:"total"`
		Objects []struct {
			Package struct {
				Name        string   `json:"name"`
				Version     string   `json:"version"`
				Description string   `json:"description"`
				Keywords    []string `json:"keywords"`
				License     string   `json:"license"`
				Publisher   struct {
					Username string `json:"username"`
				} `json:"publisher"`
				Links struct {
					Homepage   string `json:"homepage"`
					Repository string `json:"repository"`
				} `json:"links"`
			} `json:"package"`
			Downloads struct {
				Weekly int `json:"weekly"`
			} `json:"downloads"`
		} `json:"objects"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, 0, err
	}
	var out []npmHit
	for _, o := range r.Objects {
		p := o.Package
		hay := strings.ToLower(p.Name + " " + strings.Join(p.Keywords, " "))
		out = append(out, npmHit{Hit: Hit{Package: p.Name, NPM: NPM{
			Version: p.Version, Description: p.Description, Publisher: p.Publisher.Username, License: p.License,
			Homepage: p.Links.Homepage, Repository: repoURL(p.Links.Repository), Weekly: o.Downloads.Weekly,
		}}, keywords: p.Keywords, hay: hay, text: hay + " " + strings.ToLower(p.Description)})
	}
	return out, r.Total, nil
}

// magpieOnNPM is every magpie plugin on npm: each package npm's search
// finds for "magpie" whose name or keywords say magpie, read whole (four
// pages of 250 in 2026-12) and kept ten minutes per registry. A plugin
// published from its author's own repository is found here, with or
// without a listing: magpie-community/plugins lists only its own
// packages since 12-19 (plugins 812a8c07), and npm's own ranking of
// "<words> magpie" put 13 of the 81 plugins it had listed in its first
// 30 for their names. So the search is the whole set, matched here.
var (
	magpieMu   sync.Mutex
	magpieAll  []npmHit
	magpieFrom string
	magpieAt   time.Time
)

const (
	magpieTTL   = 10 * time.Minute
	magpiePage  = 250
	magpiePages = 12
)

func magpieOnNPM(ctx context.Context) ([]npmHit, error) {
	base, _, _ := npmBase("")
	magpieMu.Lock()
	defer magpieMu.Unlock()
	if magpieAll != nil && magpieFrom == base && time.Since(magpieAt) < magpieTTL {
		return magpieAll, nil
	}
	page := func(from int) ([]npmHit, int, error) {
		v := url.Values{"text": {"magpie"}, "size": {fmt.Sprint(magpiePage)}, "from": {fmt.Sprint(from)}}
		b, err := fetchNPM(ctx, "", "/-/v1/search?"+v.Encode(), 16<<20)
		if _, _, official := npmBase(""); err != nil && !official {
			b, err = fetchJSON(ctx, npmRegistry+"/-/v1/search?"+v.Encode(), 16<<20)
		}
		if err != nil {
			return nil, 0, err
		}
		return npmFound(b)
	}
	first, total, err := page(0)
	if err != nil {
		return nil, err
	}
	rest := make([][]npmHit, min(magpieBlocks(total), magpiePages))
	rest[0] = first
	var wg sync.WaitGroup
	var errMu sync.Mutex
	var restErr error
	for i := 1; i < len(rest); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, _, err := page(i * magpiePage)
			if err != nil {
				errMu.Lock()
				restErr = err
				errMu.Unlock()
				return
			}
			rest[i] = got
		}()
	}
	wg.Wait()
	if restErr != nil {
		// a page that didn't come is unknown: what came is searched, and
		// asked again on the next search
		return magpieKeep(slices.Concat(rest...)), nil
	}
	magpieAll, magpieFrom, magpieAt = magpieKeep(slices.Concat(rest...)), base, time.Now()
	return magpieAll, nil
}

// magpieBlocks is how many pages of magpiePage hold total packages, one
// at least.
func magpieBlocks(total int) int {
	return max(1, (total+magpiePage-1)/magpiePage)
}

// magpieKeep is the packages that say they are magpie's: magpie in the
// name or a keyword, each once.
func magpieKeep(all []npmHit) []npmHit {
	out, seen := []npmHit{}, map[string]bool{}
	for _, h := range all {
		if strings.Contains(h.hay, "magpie") && !seen[h.Package] {
			seen[h.Package] = true
			out = append(out, h)
		}
	}
	return out
}

// searchMagpie is the magpie plugins on npm that have each word of q in
// their name, keywords or description, or when none has, the ones with
// most of them; the one named q first, then the most downloaded. Words
// are cut at spaces and at the marks package names join words with, so
// "layer guard" finds @ztxtech/magpie-layer-guard.
func searchMagpie(ctx context.Context, q string) ([]Hit, error) {
	all, err := magpieOnNPM(ctx)
	if err != nil {
		return nil, err
	}
	words := searchWords(q)
	if len(words) == 0 {
		return nil, nil
	}
	// each package's count of the words it has; "magpie" is in every one
	// of them, so it counts for none
	counted := slices.DeleteFunc(slices.Clone(words), func(w string) bool { return strings.Contains("magpie", w) })
	var found, partial []npmHit
	best := 0
	for _, h := range all {
		text := strings.Join(searchWords(h.text), " ")
		joined := strings.ReplaceAll(text, " ", "")
		has := func(w string) bool { return strings.Contains(text, w) || strings.Contains(joined, w) }
		if !slices.ContainsFunc(words, func(w string) bool { return !has(w) }) {
			found = append(found, h)
			continue
		}
		if len(found) > 0 {
			continue
		}
		// none has every word yet: a name in two languages ("Lamplighter
		// 点灯人") where npm has one of them finds the ones with most
		n := 0
		for _, w := range counted {
			if has(w) {
				n++
			}
		}
		h.matched = n
		if n > 0 && n >= best {
			best = n
			partial = append(partial, h)
		}
	}
	if len(found) == 0 {
		for _, h := range partial {
			if h.matched == best {
				found = append(found, h)
			}
		}
	}
	name := strings.ToLower(q)
	slices.SortStableFunc(found, func(a, b npmHit) int {
		ea, eb := magpieNamed(a.Package, name), magpieNamed(b.Package, name)
		if ea != eb {
			if ea {
				return -1
			}
			return 1
		}
		return b.Weekly - a.Weekly
	})
	out := []Hit{}
	for _, h := range found[:min(len(found), 30)] {
		out = append(out, h.Hit)
	}
	return out, nil
}

// magpieNamed says pkg is the package q names, with or without its scope.
func magpieNamed(pkg, q string) bool {
	_, short, _ := strings.Cut(pkg, "/")
	return pkg == q || short == q
}

// searchWords is s lowercased, in words cut at spaces and at the marks a
// package's name joins words with.
func searchWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("-_/@.·,:;()（）&|", r)
	})
}

// PlainKeywords is a search's text with each keywords: qualifier as the
// plain word it names: "keywords:pi-package rename" is "pi-package
// rename". npmmirror (the 「国内镜像」 switch, or a user's own registry
// pointed at it) knows no qualifier and answers {"objects":[],"total":0}
// to any text that has one, while its plain search finds the packages
// with the keyword (eachg0 on X: pi-rename not found), so a search that
// came back empty is asked again in plain words and the keyword is
// checked here.
func PlainKeywords(text string) string {
	f := strings.Fields(text)
	for i, w := range f {
		if k, ok := strings.CutPrefix(w, "keywords:"); ok && k != "" {
			f[i] = strings.ReplaceAll(k, ",", " ")
		}
	}
	return strings.Join(f, " ")
}

// Page is a package's page: its README and when it last changed.
type Page struct {
	Readme  string    `json:"readme"`
	Updated time.Time `json:"updated"`
}

// Readme is the package's README, as npm has it, or — for a plugin added
// from a folder on this computer or a git repository — the one its folder
// carries.
func Readme(ctx context.Context, name string) (Page, error) { return ReadmeIn(ctx, name, "") }

// readmeWait is how long a package's README is waited for, readmeDistWait
// how much longer when npm had none of it and the dist branch is asked.
var (
	readmeWait     = 12 * time.Second
	readmeDistWait = 3 * time.Second
)

// ReadmeIn is Readme in the reader's language (the UI's, "zh-CN", "ja"):
// the README a package carries named for it (README.zh-CN.md, README_zh.md
// and the like) in place of its README.md, from its folder where it is
// installed and from npm's or GitHub's copy where it isn't. Without one,
// or with lang "" or English, the README.md.
func ReadmeIn(ctx context.Context, name, lang string) (page Page, err error) {
	if IsGit(name) {
		// a git plugin's date is its release's or tag's (#5206, hoomoli),
		// asked beside the README, not after it. It is optional: a lookup
		// that fails leaves the README and the date it came with
		date := make(chan time.Time, 1)
		go func() { date <- githubDateKept(ctx, name) }()
		defer func() {
			if at := <-date; err == nil && !at.IsZero() {
				page.Updated = at
			}
		}()
		// one not installed yet (a repository tagged magpie-plugin): its
		// README as GitHub has it
		if _, err := os.Stat(Target(name)); err != nil {
			if repo := githubRepo(name); repo != "" {
				if r, ok := cachedReadme(ctx, name); ok {
					return Page{Readme: r}, nil
				}
				if r, ok := githubLangReadme(ctx, repo, lang); ok {
					return Page{Readme: r}, nil
				}
				return githubReadme(ctx, repo)
			}
		}
	}
	if IsPath(name) || IsGit(name) {
		t := Target(name)
		return onPath(t, "readme:"+lang, func() (Page, error) {
			if p, ok := folderLangReadme(t, lang); ok {
				return p, nil
			}
			return folderReadme(t)
		})
	}
	if !pkgName.MatchString(name) {
		return Page{}, fmt.Errorf("%q isn't an npm package name", name)
	}
	reader := ctx
	ctx, cancel := context.WithTimeout(ctx, readmeWait)
	defer cancel()
	if p, ok := folderLangReadme(Target(name), lang); ok {
		return p, nil // installed: its own file, as it was installed
	}
	// the copy the community repo keeps, before npm, which a human check
	// can stand in front of
	if r, ok := cachedReadme(ctx, name); ok {
		return Page{Readme: r}, nil
	}
	b, err := fetchNPM(ctx, name, "/"+npmPath(name), 32<<20)
	if err != nil {
		// one npm doesn't have (yet): the README the community repo's
		// dist branch packed with it. The branch has a little time of its
		// own: an npm that never answered has used all of the page's.
		dctx, dcancel := context.WithTimeout(reader, readmeDistWait)
		d, derr := distPkg(dctx, name)
		dcancel()
		if d != nil && d.Readme != "" {
			return Page{Readme: d.Readme}, nil
		}
		if errors.Is(err, errNotFound) && derr != nil {
			return Page{}, derr // not known to be missing
		}
		return Page{}, err
	}
	var d struct {
		Readme   string               `json:"readme"`
		Time     map[string]time.Time `json:"time"`
		DistTags map[string]string    `json:"dist-tags"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		// a page that isn't npm's entry (a human check, a portal)
		return Page{}, errors.New("the answer isn't the package's page; npm may be asking for a human check")
	}
	const most = 200 << 10
	if len(d.Readme) > most {
		d.Readme = d.Readme[:most]
	}
	// the registry's entry holds the README.md alone; one named for the
	// reader's language is in the package's files, which only the public
	// registry's copy is asked of jsDelivr for
	if _, _, official := npmBase(name); official {
		if r, ok := npmLangReadme(ctx, name, d.DistTags["latest"], lang); ok {
			d.Readme = r
		}
	}
	return Page{Readme: d.Readme, Updated: d.Time["modified"]}, nil
}

// folderReadme is the README a plugin's own folder carries: README.md,
// whatever its case, else a markdown or text one named beside it. A folder
// without one says so, rather than answering with npm's silence.
func folderReadme(dir string) (Page, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return Page{}, err
	}
	named := map[string]os.DirEntry{}
	for _, e := range ents {
		if !e.IsDir() {
			named[strings.ToLower(e.Name())] = e
		}
	}
	for _, want := range []string{"readme.md", "readme.markdown", "readme.txt", "readme"} {
		e, ok := named[want]
		if !ok {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return Page{}, err
		}
		const most = 200 << 10
		if len(b) > most {
			b = b[:most]
		}
		var at time.Time
		if fi, err := e.Info(); err == nil {
			at = fi.ModTime()
		}
		return Page{Readme: string(b), Updated: at}, nil
	}
	return Page{}, fmt.Errorf("%s has no README: add a README.md beside its package.json", dir)
}

// Installed is the version of the plugin spec installed, "" for one not
// installed. A plugin of the user's own, a folder or a file in one, has
// its package.json's, as Version reads it (L_8ang on X: a folder plugin's
// row and page showed no version anywhere), when it is one short line.
func Installed(spec string) string {
	if IsPath(spec) {
		return ownName(Version(spec))
	}
	b, err := os.ReadFile(filepath.Join(Target(spec), "package.json"))
	if err != nil {
		return ""
	}
	var p struct{ Version string }
	_ = json.Unmarshal(b, &p)
	return p.Version
}

// InstalledIcon is the picture the installed plugin spec's package.json
// gives in magpie.icon, as ownIcon takes one: the plugin's own, for its
// row, apart from those its providers give themselves in the auth hook
// (#1775). "" for none, or a plugin that is one file.
func InstalledIcon(spec string) string { return ownIcon(installedOwn(spec).Icon) }

// InstalledName is the name the installed plugin spec's package.json
// gives itself in magpie.name, for its row when the community's list
// doesn't name it: a package's dependency key has to be ASCII for Bun,
// so one installed from git, or from npm outside the list, had no other
// way to show a readable name (#4558). It is the package's own word,
// never used to resolve a name; "" for none, one that isn't one short
// line, or a plugin that is one file.
func InstalledName(spec string) string { return ownName(installedOwn(spec).Name) }

// installedOwn is the magpie block of the installed plugin spec's
// package.json, as the package says it: zero for none, or one that
// can't be read.
func installedOwn(spec string) (own struct {
	Icon string `json:"icon"`
	Name string `json:"name"`
}) {
	root := Target(spec)
	target := root
	if st, err := statAt(root, target); err == nil && !st.IsDir() {
		target = filepath.Dir(target)
	}
	b, err := readAt(root, filepath.Join(target, "package.json"))
	if err != nil {
		return own
	}
	var p struct {
		Magpie json.RawMessage `json:"magpie"`
	}
	if json.Unmarshal(b, &p) != nil || json.Unmarshal(p.Magpie, &own) != nil {
		own.Icon, own.Name = "", ""
	}
	return own
}

// ownName is a package's magpie.name as a row may show it: one line of
// at most 80 bytes, with no control or format characters (a bidi
// override would make it read as another name); "" otherwise.
func ownName(said string) string {
	n := strings.TrimSpace(said)
	if n == "" || len(n) > 80 || !utf8.ValidString(n) {
		return ""
	}
	for _, r := range n {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ""
		}
	}
	return n
}

// ownSummary is what a package.json's magpie.summary says of the package,
// by language ("en", "zh"), as its card shows it (#3608): a sentence a
// language, trimmed, of at most 300 bytes on one line, with nothing that
// could make it read as other text (control or format characters, a bidi
// override); a language that says anything else is left out, and nil is
// none. Not an object of strings at all is none too, never a failed read
// of the whole package.json.
func ownSummary(raw json.RawMessage) map[string]string {
	var said map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &said) != nil {
		return nil
	}
	out := map[string]string{}
	for lang, v := range said {
		s, ok := v.(string)
		l, t := strings.TrimSpace(lang), strings.TrimSpace(s)
		if !ok || l == "" || len(l) > 12 || t == "" || len(t) > 300 || !utf8.ValidString(t) || !utf8.ValidString(l) {
			continue
		}
		bad := false
		for _, r := range l + t {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				bad = true
				break
			}
		}
		if !bad {
			out[l] = t
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Upgrade installs the newest version of one plugin: npm's, or its git
// repository's commit now. One bun won't install says why.
func Upgrade(ctx context.Context, name string) error {
	name = WithoutUser(name)
	for _, e := range Load().Plugins {
		if (Name(e.Spec) == name || e.Spec == name) && IsGit(e.Spec) {
			err := reinstall(ctx, e.Spec)
			if err == nil {
				settleWaiting()
			}
			RestartFor(e.Spec)
			return noAnswer(ctx, e.Spec, err)
		}
		if Name(e.Spec) == name && !IsPath(e.Spec) {
			// the version npm has now, not bun's "latest" (installAt);
			// npm not answering, bun's as before
			_, err := add(ctx, name, newestOf(ctx, name))
			return noAnswer(ctx, name, err)
		}
	}
	return fmt.Errorf("no plugin %q", name)
}

// Icon is the icon the market gives the plugin spec, or else any listed
// plugin signing in to provider id; "" when none does. It never goes to
// the network: the list fetched last, else the cached copy, else the one
// built in.
func Icon(spec, id string) string {
	marketMu.Lock()
	l := marketList
	marketMu.Unlock()
	if l == nil {
		// parsed once for each copy, not for each plugin each look: the
		// Providers page parsed it for every plugin's row each poll, 13 MB
		// of what twenty polls allocated with real accounts
		l, _ = filememo.Read("plugin-market", marketCache(), parseMarket)
		if l == nil {
			l = builtinParsed()
		}
	}
	pkg := Name(spec)
	for _, x := range l {
		if x.Package == pkg && x.Icon != "" {
			return x.Icon
		}
	}
	if ic, ok := otherIcons[pkg]; ok {
		return ic
	}
	for _, x := range Community(l) {
		for _, p := range x.Providers {
			if p == id && x.Icon != "" {
				return x.Icon
			}
		}
	}
	if ic, ok := otherIcons[id]; ok {
		return ic
	}
	return ""
}

// otherIcons are the icons of OpenCode plugins the market no longer lists,
// by package, and of the providers they sign in to, so one installed still
// shows its vendor's.
var otherIcons = map[string]string{
	"opencode-gemini-auth":                "gemini-color",
	"opencode-antigravity-auth":           "antigravity-color",
	"opencode-copilot-auth":               "githubcopilot",
	"opencode-openai-codex-auth":          "openai",
	"oc-codex-multi-auth":                 "openai",
	"@ex-machina/opencode-anthropic-auth": "claude-color",
	"@servoy/opencode-kiro-auth":          "kiro-color",
	"opencode-qoder-bridge":               "qoder",
	"google":                              "gemini-color",
	"github-copilot":                      "githubcopilot",
	"openai":                              "openai",
	"anthropic":                           "claude-color",
}
