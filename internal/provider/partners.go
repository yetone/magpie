package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/source"
)

// Partners are services that pay to be listed first in the add sheet,
// under a heading of their own that says so. Who they are changes without
// a release: the list is fetched from PartnersURL, as the plugin market's
// is, and kept on disk. A partner is a preset in all but where it comes
// from, so adding one, its editor and its key page work as a preset's do.
//
// A partner whose product is a plugin, not an endpoint, names its npm
// package as Plugin and no endpoint: it is listed at the top of the
// Plugins page's Discover (PluginPartners), never in the add sheet.

// PartnersURL is where the list is kept; MAGPIE_PARTNERS moves it, and
// MAGPIE_PARTNERS=off keeps to none.
const PartnersURL = "https://usemagpie.ai/api/partners"

// KindPartner is a partner's Kind: the add sheet lists them apart.
const KindPartner Kind = "partner"

// MaxPartners is the most partners listed, of the add sheet's and of the
// Plugins page's each; the rest of a longer list are left out.
const MaxPartners = 12

// Partner is one entry of the list: a preset, its tagline in each
// language, the languages it is shown in, and when it is shown.
type Partner struct {
	PresetDef
	// IconURL is the partner's logo, kept beside the user's own pictures
	// and shown as Icon.
	IconURL string `json:"iconUrl,omitempty"`
	// Notes is the tagline by language ("en", "zh", "zh-TW", "ja", ...);
	// "en" stands in for a language without one.
	Notes map[string]string `json:"notes,omitempty"`
	// Langs, when set, are the only languages the partner is listed in.
	Langs []string `json:"langs,omitempty"`
	// From and Until bound when it is listed; zero is unbounded.
	From  time.Time `json:"from,omitzero"`
	Until time.Time `json:"until,omitzero"`
	// Plugin is the npm package of a partner listed on the Plugins page:
	// one with no endpoint, which the add sheet never lists. An app from
	// before it drops such an entry, as it has no endpoint.
	Plugin string `json:"plugin,omitempty"`
}

// IsPlugin reports whether the partner is listed on the Plugins page, not
// in the add sheet.
func (p Partner) IsPlugin() bool { return p.Plugin != "" }

// Live reports whether the partner is listed at now.
func (p Partner) Live(now time.Time) bool {
	return (p.From.IsZero() || !now.Before(p.From)) && (p.Until.IsZero() || now.Before(p.Until))
}

type partnerFeed struct {
	Partners []Partner `json:"partners"`
}

// partnerCache is what is kept on disk: the list fetched last, and every
// partner ever listed, so a provider added from one that has since left
// still finds its preset (its endpoints, regions and key page).
type partnerCache struct {
	At       time.Time `json:"at"`
	Partners []Partner `json:"partners"`
	// Tried is when the last fetch started, and Error how it ended, ""
	// once it got the list (At is then its time) or while it is still
	// out. So the file tells a fetch that failed (Error) from one that
	// never came back (Tried after At, no Error) and from none asked
	// (Tried old): an app that kept an old list for days left nothing to
	// tell them apart (#3362).
	Tried time.Time          `json:"tried,omitzero"`
	Error string             `json:"error,omitempty"`
	Seen  map[string]Partner `json:"seen,omitempty"`
	// Noticed are the partners the add sheet has listed to the user; one
	// listed since is new, and the add button says so (NoticePartners).
	Noticed []string `json:"noticed,omitempty"`
}

var (
	partnerMu      sync.Mutex
	partnerState   *partnerCache // nil until read from disk
	partnerNext    time.Time     // the next fetch, when none is running
	partnerFetches bool
	partnerLogged  string        // the failure logged last, so a long one is logged once
	partnerGen     atomic.Uint64 // bumped whenever partnerState changes
	// partnerLogoLogged is the failure logged last of each partner whose
	// logo couldn't be fetched, by its id, until it is fetched
	partnerLogoLogged = map[string]string{}
)

// A list is fetched again after partnerEvery, so a partner added reaches
// an app left running within the hour; the list is a couple of KB and its
// icons aren't fetched again (partnerIcon). A var, so a test can shorten it.
var partnerEvery = time.Hour

const partnerRetry = 10 * time.Minute

// partnerLogoWait is how long one partner's logo is waited for. A var, so
// a test can shorten it.
var partnerLogoWait = 20 * time.Second

var partnerID = lazyre.New(`^[a-z0-9][a-z0-9-]{1,40}$`)

// npmPackage is an npm package's name, as the plugin store checks one
// (internal/plugin's pkgName).
var npmPackage = lazyre.New(`^(@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*$`)

func partnerCacheFile() string { return filepath.Join(appdir.Cache(), "partners.json") }

func partnersSource() string {
	src := os.Getenv("MAGPIE_PARTNERS")
	if src == "" {
		if testing.Testing() {
			// a test never asks the real site; one that wants a list
			// names its own
			return "off"
		}
		src = PartnersURL
	}
	return src
}

// Partners are the add sheet's partners listed now, in the list's order:
// what was fetched last, never waited for. A list this process hasn't
// fetched, or fetched an hour ago, is fetched again behind the call, and
// the page asked again shows it.
func Partners() []Partner {
	return slices.DeleteFunc(listedPartners(), Partner.IsPlugin)
}

// PluginPartners are the Plugins page's partners listed now, in the
// list's order, as Partners.
func PluginPartners() []Partner {
	return slices.DeleteFunc(listedPartners(), func(p Partner) bool { return !p.IsPlugin() })
}

// listedPartners are every partner listed now, the add sheet's and the
// Plugins page's.
func listedPartners() []Partner {
	if partnersSource() == "off" {
		return nil
	}
	partnerMu.Lock()
	defer partnerMu.Unlock()
	loadPartners()
	if !partnerFetches && time.Now().After(partnerNext) {
		partnerFetches = true
		go refreshPartners()
	}
	now := time.Now()
	var out []Partner
	for _, p := range partnerState.Partners {
		if p.Live(now) {
			p.Sponsored = true
			out = append(out, p)
		}
	}
	return out
}

// PartnersNow is Partners for a command that ends at once, before a fetch
// behind it could: a list due is fetched first, waited for at most wait.
func PartnersNow(wait time.Duration) []Partner {
	if partnersSource() == "off" {
		return nil
	}
	partnerMu.Lock()
	loadPartners()
	due := !partnerFetches && time.Now().After(partnerNext)
	if due {
		partnerFetches = true
	}
	partnerMu.Unlock()
	if due {
		done := make(chan struct{})
		go func() { refreshPartners(); close(done) }()
		select {
		case <-done:
		case <-time.After(wait):
		}
	}
	return Partners()
}

// KeepPartnersFresh fetches the partner list when the magpie serving the
// gateway starts, and again whenever it is due (every hour, ten minutes
// after a failed fetch or one that left a logo out), whether or not a page asks for it, so a partner
// added reaches an app left running within the hour, and the list kept on
// disk is fresh for the next start.
func KeepPartnersFresh(ctx context.Context) {
	if partnersSource() == "off" {
		return
	}
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		partnerMu.Lock()
		loadPartners()
		due := !partnerFetches && !time.Now().Before(partnerNext)
		if due {
			partnerFetches = true
		}
		partnerMu.Unlock()
		if due {
			refreshPartners()
		}
		partnerMu.Lock()
		wait := time.Until(partnerNext)
		partnerMu.Unlock()
		// a fetch Partners started is still running when partnerNext
		// has passed: look again in a second
		t.Reset(max(wait, time.Second))
	}
}

// loadPartners reads the list kept on disk the first time it's asked for;
// partnerMu held.
func loadPartners() {
	if partnerState != nil {
		return
	}
	partnerState = &partnerCache{Seen: map[string]Partner{}}
	b, err := os.ReadFile(partnerCacheFile())
	if err != nil {
		return
	}
	var c partnerCache
	if json.Unmarshal(b, &c) != nil {
		return
	}
	if c.Seen == nil {
		c.Seen = map[string]Partner{}
	}
	// what was written is checked again: the rules may be stricter now
	c.Partners = validPartners(c.Partners)
	for id, p := range c.Seen {
		if v := validPartners([]Partner{p}); len(v) == 1 && v[0].ID == id {
			c.Seen[id] = v[0]
		} else {
			delete(c.Seen, id)
		}
	}
	// partnerNext stays zero: a process started fetches on its first ask,
	// whatever the kept list's age. Waiting out the kept list's six hours
	// held back a partner added minutes after it was fetched, restart or not.
	partnerState = &c
	partnerGen.Add(1)
}

// refreshPartners fetches the list and keeps it; on a failure the list
// held stays, and it is tried again in ten minutes, as it is when a
// partner's logo couldn't be fetched (partnerLogos). When it started and
// how it ended are kept with the list (Tried, Error), and a failure is
// logged once until the list is fetched again.
func refreshPartners() {
	partnerMu.Lock()
	loadPartners()
	partnerState.Tried, partnerState.Error = time.Now(), ""
	savePartners()
	partnerMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	src := partnersSource()
	list, err := fetchPartners(ctx, src)
	every := partnerEvery
	if err == nil && !partnerLogos(list) {
		every = min(every, partnerRetry)
	}
	partnerMu.Lock()
	defer partnerMu.Unlock()
	partnerFetches = false
	loadPartners()
	if err != nil {
		partnerNext = time.Now().Add(partnerRetry)
		partnerState.Error = partnerError(err)
		savePartners()
		if partnerState.Error != partnerLogged {
			partnerLogged = partnerState.Error
			log.Printf("partners: the list couldn't be fetched from %s, asked again in %s: %s", src, partnerRetry, partnerLogged)
		}
		return
	}
	if partnerLogged != "" {
		partnerLogged = ""
		log.Printf("partners: the list is fetched again from %s", src)
	}
	now := time.Now()
	partnerState.At, partnerState.Partners = now, list
	for _, p := range list {
		partnerState.Seen[p.ID] = p
	}
	partnerGen.Add(1)
	partnerNext = now.Add(every)
	savePartners()
}

// partnerError is err as the list keeps it: its text, cut to a size
// that stays readable in the file.
func partnerError(err error) string {
	msg := strings.Join(strings.Fields(err.Error()), " ")
	if r := []rune(msg); len(r) > 500 {
		msg = string(r[:500]) + "…"
	}
	return msg
}

// savePartners writes what is held to disk; partnerMu held.
func savePartners() {
	b, err := json.Marshal(partnerState)
	if err != nil {
		return
	}
	// loadPartners reads a file that doesn't parse as no list and no Seen:
	// it is kept aside before it is written over, and not written over
	// when it can't be read. Every try writes the file (Tried, #3362), so
	// without this the first one, offline too, lost the presets of the
	// partners no longer listed that providers added from them still use.
	if lastgood.KeepUnparsed(partnerCacheFile(), lastgood.Into[partnerCache]) != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(partnerCacheFile()), 0o755)
	tmp := partnerCacheFile() + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, partnerCacheFile())
	}
}

// NoticePartners keeps that the user has been shown the partners ids, so
// they are no longer new. It is kept whether or not they are counted.
func NoticePartners(ids ...string) {
	if partnersSource() == "off" {
		return
	}
	partnerMu.Lock()
	defer partnerMu.Unlock()
	loadPartners()
	changed := false
	for _, id := range ids {
		if _, ok := partnerState.Seen[id]; ok && !slices.Contains(partnerState.Noticed, id) {
			partnerState.Noticed = append(partnerState.Noticed, id)
			changed = true
		}
	}
	if changed {
		savePartners()
	}
}

// PartnerNoticed reports whether the user has been shown the partner id.
func PartnerNoticed(id string) bool {
	partnerMu.Lock()
	defer partnerMu.Unlock()
	loadPartners()
	return slices.Contains(partnerState.Noticed, id)
}

func fetchPartners(ctx context.Context, src string) ([]Partner, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", src, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "magpie")
	req.Header.Set("Accept", "application/json")
	res, err := source.Do(http.DefaultClient, req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("partners: %s", res.Status)
	}
	var f partnerFeed
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&f); err != nil {
		return nil, fmt.Errorf("partners: %w", err)
	}
	return validPartners(f.Partners), nil
}

// validPartners keeps the entries magpie can list safely, at most
// MaxPartners of the add sheet's and as many of the Plugins page's: an id
// of its own that no built-in preset has, a name, and https addresses
// only. What a partner may not set (a decision API, no key, an endpoint
// of the user's own) is cleared.
func validPartners(in []Partner) []Partner {
	var out []Partner
	ids := map[string]bool{}
	n := map[bool]int{}
	for _, p := range in {
		if err := checkPartner(p); err != nil || ids[p.ID] || n[p.IsPlugin()] == MaxPartners {
			continue
		}
		ids[p.ID] = true
		n[p.IsPlugin()]++
		if p.IsPlugin() {
			// a plugin's partner is its name, its tagline, its logo and
			// its site: nothing a preset of it would carry
			out = append(out, Partner{
				PresetDef: PresetDef{ID: p.ID, Name: p.Name, Short: p.Short, Icon: p.Icon, Website: p.Website, SiteHost: p.SiteHost, Kind: KindPartner, Note: p.Notes["en"]},
				IconURL:   p.IconURL, Notes: p.Notes, Langs: p.Langs, From: p.From, Until: p.Until, Plugin: p.Plugin,
			})
			if !strings.HasPrefix(p.Icon, "file:") || IconFile(strings.TrimPrefix(p.Icon, "file:")) == "" {
				out[len(out)-1].Icon = "generic"
			}
			continue
		}
		p.Kind, p.Sponsored = KindPartner, false
		p.Decide, p.NoKey, p.Hosts = "", false, false
		p.Endpoint, p.EndpointHint, p.EndpointNeeded = "", "", ""
		for i := range p.Regions {
			p.Regions[i].Decide = ""
		}
		p.SplitAccounts = slices.ContainsFunc(p.Regions, func(r Region) bool { return placeOf(r) == "china" }) &&
			slices.ContainsFunc(p.Regions, func(r Region) bool { return placeOf(r) == "global" })
		if p.Chat == "" && p.Responses == "" && p.Anthropic == "" {
			// the first region is the default, as a built-in preset's is,
			// unless it is China's or Global's and the user is in the
			// other (homeRegion): its key page, site and catalog with it
			r := p.Regions[homeRegion(p.Regions, inMainlandChina())]
			p.Chat, p.Responses, p.Anthropic = r.Chat, r.Responses, r.Anthropic
			p.KeysURL, p.Website, p.Catalog = cmp.Or(r.KeysURL, p.KeysURL), cmp.Or(r.Website, p.Website), cmp.Or(r.Catalog, p.Catalog)
			if r.Website != "" {
				p.SiteHost = r.SiteHost
			}
		}
		p.Note = p.Notes["en"]
		if !strings.HasPrefix(p.Icon, "file:") || IconFile(strings.TrimPrefix(p.Icon, "file:")) == "" {
			p.Icon = "generic"
		}
		out = append(out, p)
	}
	return out
}

// homeRegion is the region a new provider of a partner starts at: the
// first, unless the first is China's or Global's and the other is listed
// too, when it is the one where the user is (inChina, from this
// computer's time zone). Unknown (0) keeps the first. Kimi Code lists
// China first, and a user abroad started at a plan that isn't theirs.
// Only a region named for China or Global counts: "Pay as you go ·
// China" is another plan, and "Auto" or "Direct" no place.
func homeRegion(rs []Region, inChina int) int {
	if len(rs) < 2 || inChina == 0 {
		return 0
	}
	first := placeOf(rs[0])
	if first == "" {
		return 0
	}
	want := "global"
	if inChina > 0 {
		want = "china"
	}
	if first == want {
		return 0
	}
	if i := slices.IndexFunc(rs, func(r Region) bool { return placeOf(r) == want }); i > 0 {
		return i
	}
	return 0
}

// placeOf says whether a region is China's ("china"), Global's ("global")
// or neither (""), by its id or its name.
func placeOf(r Region) string {
	id, name := strings.ToLower(r.ID), strings.ToLower(strings.TrimSpace(r.Name))
	switch {
	case id == "cn" || id == "china" || name == "china" || name == "china mainland" || name == "mainland china":
		return "china"
	case id == "global" || id == "intl" || name == "global" || name == "international":
		return "global"
	}
	return ""
}

// inMainlandChina says whether this computer's time zone is mainland
// China's: 1 it is, -1 it isn't, 0 unknown (no zone could be read). A
// var, so a test sets where it is.
var inMainlandChina = func() int { return chinaZone(cmp.Or(LocalZone(), systemZoneName())) }

// chinaZone reads a time zone's name: an IANA name, or Windows' own,
// whose China Standard Time is Beijing's (Hong Kong's too, which Windows
// doesn't tell apart). Hong Kong, Macau and Taipei have zones of their
// own, so they are abroad.
func chinaZone(name string) int {
	switch name {
	case "":
		return 0
	case "Asia/Shanghai", "Asia/Urumqi", "Asia/Chongqing", "Asia/Chungking", "Asia/Harbin", "Asia/Kashgar", "PRC", "China Standard Time":
		return 1
	}
	return -1
}

func checkPartner(p Partner) error {
	if !partnerID.MatchString(p.ID) {
		return errors.New("bad id")
	}
	if builtinPreset(p.ID) != nil {
		return errors.New("a built-in preset's id")
	}
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("no name")
	}
	if p.IsPlugin() {
		// a package's name alone: the Plugins page installs it as npm
		// has it, and knows it installed by that name
		if len(p.Plugin) > 214 || !npmPackage.MatchString(p.Plugin) {
			return errors.New("not an npm package's name")
		}
		if p.Chat != "" || p.Responses != "" || p.Anthropic != "" || len(p.Regions) > 0 {
			return errors.New("a plugin's partner with an endpoint")
		}
		for _, u := range []string{p.Website, p.IconURL} {
			if u != "" && !httpsURL(u) {
				return fmt.Errorf("not https: %s", u)
			}
		}
		return nil
	}
	if p.Chat == "" && p.Responses == "" && p.Anthropic == "" && len(p.Regions) == 0 {
		return errors.New("no endpoint")
	}
	urls := []string{p.Chat, p.Responses, p.Anthropic, p.Website, p.KeysURL, p.IconURL}
	for _, r := range p.Regions {
		if r.Chat == "" && r.Responses == "" && r.Anthropic == "" {
			return errors.New("a region with no endpoint")
		}
		urls = append(urls, r.Chat, r.Responses, r.Anthropic, r.KeysURL, r.Website)
	}
	for _, u := range urls {
		if u != "" && !httpsURL(u) {
			return fmt.Errorf("not https: %s", u)
		}
	}
	return nil
}

func httpsURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

// partnerLogos gives every partner of the list its Icon and reports
// whether each logo is there. The logos are fetched side by side, each
// with a wait of its own: one after another in what the list had left of
// its 20 seconds, a slow one left those behind it out, and a partner
// whose logo didn't come was shown with the generic icon for the hour to
// the next fetch, with nothing logged (chen on Discord). A failure is
// logged once until the logo is fetched.
func partnerLogos(list []Partner) bool {
	errs := make([]error, len(list))
	var wg sync.WaitGroup
	for i := range list {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), partnerLogoWait)
			defer cancel()
			list[i].Icon, errs[i] = partnerIcon(ctx, list[i])
		})
	}
	wg.Wait()
	all := true
	partnerMu.Lock()
	defer partnerMu.Unlock()
	for i, p := range list {
		if errs[i] == nil {
			if partnerLogoLogged[p.ID] != "" {
				delete(partnerLogoLogged, p.ID)
				log.Printf("partners: %s's logo is fetched from %s", p.Name, p.IconURL)
			}
			continue
		}
		all = false
		if msg := partnerError(errs[i]); partnerLogoLogged[p.ID] != msg {
			partnerLogoLogged[p.ID] = msg
			log.Printf("partners: %s's logo couldn't be fetched from %s, asked again in %s: %s", p.Name, p.IconURL, partnerRetry, msg)
		}
	}
	return all
}

// partnerIcon keeps the partner's logo, through FetchIcon's checks, and
// returns the Icon that shows it: the one kept before when it can't be
// fetched, else the generic one, with why.
func partnerIcon(ctx context.Context, p Partner) (string, error) {
	if p.IconURL == "" {
		return "generic", nil
	}
	// an icon kept from the same URL is used as it is, so an hourly fetch
	// doesn't download it again; a partner's new logo goes at a new URL
	partnerMu.Lock()
	loadPartners()
	s, ok := partnerState.Seen[p.ID]
	partnerMu.Unlock()
	kept := ok && s.IconURL == p.IconURL && s.Icon != "" && s.Icon != "generic"
	if kept {
		if f := IconFile(strings.TrimPrefix(s.Icon, iconPrefix)); f != "" {
			if _, err := os.Stat(f); err == nil {
				return s.Icon, nil
			}
		}
	}
	icon, err := fetchPartnerIcon(ctx, p.IconURL)
	switch {
	case err == nil:
		return icon, nil
	case kept:
		return s.Icon, err
	}
	return "generic", err
}

var fetchPartnerIcon = FetchIcon

// keptPartnerIcons are the pictures the partners listed now show, which
// pruneIcons leaves (#3424): no provider points at a partner's logo until
// one is added from it, so the prune after any save of providers.json
// took it once it was an hour old, and the add sheet showed the partner
// with the generic icon until the next fetch got the logo again.
func keptPartnerIcons() []string {
	if partnersSource() == "off" {
		return nil
	}
	partnerMu.Lock()
	defer partnerMu.Unlock()
	loadPartners()
	var out []string
	for _, p := range partnerState.Partners {
		if name, ok := strings.CutPrefix(p.Icon, iconPrefix); ok {
			out = append(out, name)
		}
	}
	return out
}

// partnerPreset is the preset of a partner listed now or before, for a
// provider added from it: one no longer listed isn't Sponsored.
func partnerPreset(id string) *PresetDef {
	if partnersSource() == "off" && !partnersHeldForTest.Load() {
		return nil
	}
	partnerMu.Lock()
	defer partnerMu.Unlock()
	loadPartners()
	p, ok := partnerState.Seen[id]
	if !ok || p.IsPlugin() {
		return nil
	}
	d := p.PresetDef
	d.Sponsored = false
	for _, l := range partnerState.Partners {
		if l.ID == id && l.Live(time.Now()) {
			d.Sponsored = true
		}
	}
	return &d
}

// PartnerGen changes whenever the set of known partner presets changes,
// so callers caching derived vendor tables can tell without reallocating
// on every read.
func PartnerGen() uint64 { return partnerGen.Load() }

// PartnerPresets lists the preset of every partner known to this process
// (listed now or seen before), excluding plugin-only partners.
func PartnerPresets() []PresetDef {
	if partnersSource() == "off" && !partnersHeldForTest.Load() {
		return nil
	}
	partnerMu.Lock()
	defer partnerMu.Unlock()
	loadPartners()
	if partnerState == nil || len(partnerState.Seen) == 0 {
		return nil
	}
	out := make([]PresetDef, 0, len(partnerState.Seen))
	for _, p := range partnerState.Seen {
		if p.IsPlugin() {
			continue
		}
		out = append(out, p.PresetDef)
	}
	return out
}

// resetPartners forgets the list held in memory, for tests. A fetch
// still running would store its list over the one held after the reset,
// so it is waited for first.
func resetPartners() {
	claimPartnerFetch()
	partnerState, partnerNext, partnerFetches, partnerLogged = nil, time.Time{}, false, ""
	clear(partnerLogoLogged)
	partnerGen.Add(1)
	partnerMu.Unlock()
}

// claimPartnerFetch waits for the fetch running, if any, to end and returns
// with partnerMu held and no fetch running, for tests.
func claimPartnerFetch() {
	for {
		partnerMu.Lock()
		if !partnerFetches {
			return
		}
		partnerMu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
}

// partnersHeldForTest has partnerPreset read a test's list
// (PartnersForTest) where a test otherwise keeps to none.
var partnersHeldForTest atomic.Bool

// PartnersForTest lists ps as the partners fetched now, unchecked (a
// test's endpoints are http), for another package's tests; restore puts
// back what was held before.
func PartnersForTest(ps []Partner) (restore func()) {
	partnerMu.Lock()
	defer partnerMu.Unlock()
	was := partnerState
	c := &partnerCache{At: time.Now(), Partners: ps, Seen: map[string]Partner{}}
	for _, p := range ps {
		p.Kind = KindPartner
		c.Seen[p.ID] = p
	}
	partnerState = c
	partnersHeldForTest.Store(true)
	partnerGen.Add(1)
	return func() {
		partnerMu.Lock()
		defer partnerMu.Unlock()
		partnerState = was
		partnersHeldForTest.Store(false)
		partnerGen.Add(1)
	}
}
