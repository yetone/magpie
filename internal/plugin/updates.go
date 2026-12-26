package plugin

// Plugin updates, as magpie keeps itself up to date: the community's
// plugins (@magpie-community/*, the ones the built-in subscriptions move
// onto) update by themselves, a little after magpie starts and every hour; anyone else's new version waits for the reader, who sees a dot
// on Plugins and updates it with a click. Each plugin's own switch
// turns that on or off (AutoUpdates). A plugin pinned to a version stays
// on it. Updating never cuts a reply streaming through a plugin:
// the host it runs on finishes it (see Restart).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/ghtoken"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
	"github.com/yetone/magpie/internal/update"
)

// Updates is what magpie's last look at npm found for the plugins.
type Updates struct {
	Checked time.Time `json:"checked"`
	// Waiting are the plugins with a newer version that magpie leaves to
	// the reader: someone else's, or one pinned to a version.
	Waiting []Waiting `json:"waiting"`
	// Updated are the plugins magpie updated by itself, the latest last.
	Updated []Updated `json:"updated"`
	// Looked is each installed plugin's last look, by spec: the hourly
	// one's or the reader's Check, of npm or of its repository. The
	// plugin's page says when it was, or that it couldn't be checked (an
	// X user: a plugin from GitHub showed no sign of when its repository
	// was last asked, nor of a look that got no answer)
	Looked map[string]Look `json:"looked,omitempty"`
}

// Look is what asking a plugin's source for its newest version found
// last: when it last answered, and when it was last asked and didn't,
// with why. A look with no answer says nothing of whether the plugin is
// up to date: the page says it couldn't check, never that it is current.
type Look struct {
	At     time.Time `json:"at,omitzero"`
	Failed time.Time `json:"failed,omitzero"`
	// Why and Error say why the last ask got no answer (whyNot's word,
	// and the error), Limited when it was GitHub's rate limit
	Why     string       `json:"why,omitempty"`
	Error   string       `json:"error,omitempty"`
	Limited *GitHubLimit `json:"limited,omitempty"`
}

// look notes on u what asking spec's source found at now: an answer, or
// err with why there was none. An answer from before is kept beside a
// failure, as when it was last known.
func (u *Updates) look(spec string, now time.Time, err error) {
	if u.Looked == nil {
		u.Looked = map[string]Look{}
	}
	l := u.Looked[spec]
	if err == nil {
		u.Looked[spec] = Look{At: now}
		return
	}
	l.Failed, l.Why, l.Error, l.Limited = now, whyNot(err), err.Error(), limitOf(err)
	u.Looked[spec] = l
}

// keepLooks drops the looks of plugins no longer on the list.
func (u *Updates) keepLooks() {
	have := map[string]bool{}
	for _, e := range Load().Plugins {
		have[e.Spec] = true
	}
	for spec := range u.Looked {
		if !have[spec] {
			delete(u.Looked, spec)
		}
	}
}

// limitOf is GitHub's rate limit as err says it was used up, nil when
// it wasn't that.
func limitOf(err error) *GitHubLimit {
	if le := (lookErr{}); errors.As(err, &le) {
		return le.c.Limited
	}
	var l ghtoken.Limited
	if !errors.As(err, &l) {
		return nil
	}
	g := &GitHubLimit{Token: l.Token}
	if !l.Until.IsZero() {
		g.Until = l.Until.UTC().Format(time.RFC3339)
	}
	return g
}

// Waiting is a plugin with a newer version on npm than the one installed,
// or, for one from a git repository (Git), whose repository is at another
// commit than the one installed: Version and Latest are then the two
// commits.
type Waiting struct {
	Spec    string `json:"spec"`
	Package string `json:"package"`
	Version string `json:"version"`
	Latest  string `json:"latest"`
	Git     bool   `json:"git,omitempty"`
}

// Updated is a plugin magpie updated by itself.
type Updated struct {
	Package string    `json:"package"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	At      time.Time `json:"at"`
}

const (
	// updateEvery is how often magpie looks for plugin updates: a fix to a
	// community plugin reaches its users within the hour (one look at npm's
	// metadata for the plugins installed; six hours left someone told of a
	// fix installing it by hand, #681)
	updateEvery = time.Hour
	// bunEvery is how often magpie looks for a newer Bun
	bunEvery = 6 * time.Hour
	// roundLasts is how long one look and the updates it makes may take:
	// they are made one at a time, and a slow download holds nothing else
	// up any more
	roundLasts = 30 * time.Minute
	// keepUpdated is how many updates magpie remembers making
	keepUpdated = 20
)

// Official is whether the package is the community's, magpie's own,
// which magpie keeps up to date by itself.
func Official(pkg string) bool { return strings.HasPrefix(pkg, "@magpie-community/") }

// Pinned is whether spec names a version (or a range or a tag other than
// latest): the user chose it, and it stays. A git one's version is its
// repository's, not npm's: it is never pinned, and never asked of npm.
func Pinned(spec string) bool {
	if IsPath(spec) || IsGit(spec) {
		return false
	}
	v := strings.TrimPrefix(spec, Name(spec))
	return v != "" && v != "@latest"
}

var (
	updatesMu sync.Mutex
	// latestOf is what npm says of each package's newest version, asked
	// now, none for one it never told (tests stub it). Not Info's answer of up to an
	// hour ago: a magpie started after a community fix was published, or
	// the hourly look, found the version before it and updated nothing
	// for another hour (ysm119 on Discord: Cursor's 0.2.25 a quarter of an
	// hour after it was published, on a magpie started since).
	latestOf = func(ctx context.Context, names []string) map[string]NPM {
		return infoWithin(ctx, names, 0)
	}
	// installNewest installs the version of the package npm has as its
	// newest (installAt; tests stub it)
	installNewest = installAt
	// gitHeadOf is the commit a git plugin's repository is at now, and
	// reinstallGit fetches one from it again (tests stub them)
	gitHeadOf    = func(ctx context.Context, spec string) (string, error) { return GitHead(ctx, spec, true) }
	reinstallGit = reinstall
)

func updatesPath() string { return filepath.Join(settings.Dir(), "plugin-updates.json") }

func readUpdates() Updates {
	var u Updates
	if b, err := steady.ReadFile(updatesPath()); err == nil {
		_ = json.Unmarshal(b, &u)
	}
	return u
}

// writeUpdates writes b as plugin-updates.json. readUpdates reads a file
// that doesn't parse as no updates, and Updated, the plugins magpie updated
// by itself, can't be found again: such a file is kept aside first, and
// one that can't be isn't written over.
func writeUpdates(b []byte) error {
	if err := lastgood.KeepUnparsed(updatesPath(), lastgood.Into[Updates]); err != nil {
		return err
	}
	return writeWhole(updatesPath(), b)
}

// waitsNoMore is whether an update the last look found waits no more: the
// plugin was updated, removed or switched off since. A git one waits only
// while the commit installed is still the one the look saw installed and
// its repository's commit then is another: the repository may move on
// between the look and the reader's Update, which then installs a commit
// newer than the look's, and that kept the dot and Update all up till the
// next look, an hour later, Update only saying it was up to date
// (matrix0487, #4802: fdaa691 installed, 3b411a5 found, ba898e7 updated to).
func waitsNoMore(have map[string]Entry) func(Waiting) bool {
	return func(w Waiting) bool {
		e, ok := have[w.Package]
		if ok && w.Git {
			have := GitCommit(e.Spec)
			if e.Off || e.Spec != w.Spec || !SameCommit(have, w.Version) {
				return true
			}
			if head := GitHeadCached(e.Spec); head != "" && SameCommit(have, head) {
				return true
			}
			return !GitBehind(e.Spec, w.Latest)
		}
		return !ok || e.Off || !update.Newer(w.Latest, Installed(e.Spec))
	}
}

// installedNow is each plugin on the list by its package.
func installedNow() map[string]Entry {
	have := map[string]Entry{}
	for _, e := range Load().Plugins {
		have[Name(e.Spec)] = e
	}
	return have
}

// settleWaiting writes plugin-updates.json again without the updates that
// wait no more, after an install or update: what the reader has just
// updated isn't kept on file as waiting until the next look rewrites it.
func settleWaiting() {
	updatesMu.Lock()
	defer updatesMu.Unlock()
	u := readUpdates()
	n := len(u.Waiting)
	if n == 0 {
		return
	}
	if u.Waiting = slices.DeleteFunc(u.Waiting, waitsNoMore(installedNow())); len(u.Waiting) == n {
		return
	}
	if b, err := json.MarshalIndent(u, "", "  "); err == nil {
		if err := os.MkdirAll(settings.Dir(), 0o700); err == nil {
			_ = writeUpdates(b)
		}
	}
}

// PendingUpdates is what the last look found, less what has changed since:
// a plugin updated, removed or switched off since waits no more.
func PendingUpdates() Updates {
	updatesMu.Lock()
	defer updatesMu.Unlock()
	u := readUpdates()
	u.Waiting = slices.DeleteFunc(u.Waiting, waitsNoMore(installedNow()))
	if u.Waiting == nil {
		u.Waiting = []Waiting{}
	}
	if u.Updated == nil {
		u.Updated = []Updated{}
	}
	return u
}

// LastUpdated is the update magpie made by itself to the package since
// the time given, if it made one.
func LastUpdated(pkg string, since time.Time) (Updated, bool) {
	u := PendingUpdates()
	for i := len(u.Updated) - 1; i >= 0; i-- {
		if x := u.Updated[i]; x.Package == pkg && x.At.After(since) {
			return x, true
		}
	}
	return Updated{}, false
}

// CheckUpdates asks npm for each plugin's newest version, updates the
// ones magpie updates by itself (AutoUpdates) to it and notes the others'
// as waiting. The plugins updated are loaded again, a reply streaming
// through the old ones finishing first. While the plugins answer
// requests, an update it would make waits (UpdateWaits): loading it
// again restarts every plugin.
func CheckUpdates(ctx context.Context) (Updates, error) {
	var es, gits []Entry
	var names []string
	listed := map[string]bool{}
	for _, e := range Load().Plugins {
		listed[e.Spec], listed[Name(e.Spec)] = true, true
		// a git one's package may be on npm too, as someone else's: its
		// repository is asked instead
		if IsGit(e.Spec) && !e.Off {
			gits = append(gits, e)
		} else if !IsPath(e.Spec) && !IsGit(e.Spec) {
			es = append(es, e)
			names = append(names, Name(e.Spec))
		}
	}
	es, gits = silentLast(es), silentLast(gits)
	start := time.Now()
	latest := map[string]NPM{}
	if len(names) > 0 {
		latest = latestOf(ctx, names)
	}
	// what each plugin's source said: nil for an answer, else why none.
	// One that gave none keeps what it waited with before: not reached
	// is not "no update" (a failed read is unknown)
	looked, unknown := map[string]error{}, map[string]bool{}
	var waiting []Waiting
	var made []Updated
	var errs []error
	// the plugins updated, whose providers alone are listed again
	var updated []string
	// the updates held while the plugins answer requests (UpdateWaits),
	// and those whose install failed, which keep how long they waited;
	// every other plugin looked at has none held now
	holds := map[string]bool{}
	defer func() {
		for _, e := range append(gits, es...) {
			if !holds[e.Spec] && !unknown[e.Spec] {
				updateGoes(e.Spec)
			}
		}
		// a plugin removed, or its spec changed, while its update was
		// held: kept on file, it would have the next look come every
		// lookAgainAtLeast for good
		forgetHoldsBut(listed)
	}()
	// a git one waits for the reader whoever's it is, unless they switched
	// its automatic updates on: its repository's newest commit is nobody's
	// release
	for _, e := range gits {
		head, err := gitHeadOf(ctx, e.Spec)
		if errors.Is(err, errNoHead) {
			continue // a version range: no commit to compare
		}
		looked[e.Spec] = err
		if err != nil {
			unknown[e.Spec] = true
		}
		if errors.As(err, new(*hostQuiet)) {
			log.Printf("the plugin %s isn't looked at this round: %s", e.Spec, err)
		}
		if err != nil || !GitBehind(e.Spec, head) {
			continue
		}
		w := Waiting{Spec: e.Spec, Package: Name(e.Spec), Version: short(GitCommit(e.Spec)), Latest: short(head), Git: true}
		if !AutoUpdates(e) {
			waiting = append(waiting, w)
			continue
		}
		if UpdateWaits(e.Spec, w.Latest) {
			holds[e.Spec] = true
			continue
		}
		if err := reinstallGit(ctx, e.Spec); err != nil {
			holds[e.Spec] = true
			errs = append(errs, err)
			log.Printf("updating the plugin %s: %s", e.Spec, err)
			waiting = append(waiting, w)
			continue
		}
		made = append(made, Updated{Package: w.Package, From: w.Version, To: w.Latest, At: time.Now().UTC().Truncate(time.Second)})
		updated = append(updated, e.Spec)
		log.Printf("updated the plugin %s from %s to %s", e.Spec, w.Version, w.Latest)
	}
	for _, e := range es {
		pkg, have, now := Name(e.Spec), Installed(e.Spec), latest[Name(e.Spec)].Version
		// with no answer now, infoWithin's is what npm said last: why
		// none came is kept, as a Check keeps it
		looked[e.Spec] = npmSaid(pkg, start)
		if now == "" && looked[e.Spec] == nil {
			looked[e.Spec] = errUnanswered // its answer came too late to compare
		}
		if now == "" {
			unknown[e.Spec] = true
		}
		if e.Off || have == "" || now == "" || !update.Newer(now, have) {
			continue
		}
		if needs := newerThanThis(latest[pkg].Needs); needs != "" {
			// a version this magpie can't run: the one installed stays,
			// and no update waits for the reader that would install it
			log.Printf("the plugin %s stays at %s: %s needs magpie %s, this is %s", pkg, have, now, needs, MagpieVersion)
			continue
		}
		if !AutoUpdates(e) {
			waiting = append(waiting, Waiting{Spec: e.Spec, Package: pkg, Version: have, Latest: now})
			continue
		}
		if UpdateWaits(e.Spec, now) {
			holds[e.Spec] = true
			continue
		}
		if err := installNewest(ctx, pkg, now); err != nil {
			holds[e.Spec] = true
			errs = append(errs, err)
			log.Printf("updating the plugin %s: %s", pkg, err)
			waiting = append(waiting, Waiting{Spec: e.Spec, Package: pkg, Version: have, Latest: now})
			continue
		}
		v := Installed(e.Spec)
		if v == "" {
			v = now
		}
		made = append(made, Updated{Package: pkg, From: have, To: v, At: time.Now().UTC().Truncate(time.Second)})
		updated = append(updated, e.Spec)
		log.Printf("updated the plugin %s from %s to %s", pkg, have, v)
	}
	updatesMu.Lock()
	u := readUpdates()
	at := time.Now().UTC().Truncate(time.Second)
	have := installedNow()
	for _, w := range u.Waiting {
		if unknown[w.Spec] && !waitsNoMore(have)(w) && !slices.ContainsFunc(waiting, func(x Waiting) bool { return x.Spec == w.Spec }) {
			waiting = append(waiting, w)
		}
	}
	u.Checked = at
	u.Waiting = waiting
	for spec, err := range looked {
		u.look(spec, at, err)
	}
	u.keepLooks()
	u.Updated = append(u.Updated, made...)
	if n := len(u.Updated); n > keepUpdated {
		u.Updated = u.Updated[n-keepUpdated:]
	}
	if b, err := json.MarshalIndent(u, "", "  "); err == nil {
		if err := os.MkdirAll(settings.Dir(), 0o700); err == nil {
			_ = writeUpdates(b)
		}
	}
	updatesMu.Unlock()
	if len(updated) > 0 {
		RestartFor(updated...)
	}
	if len(errs) > 0 {
		return u, errs[0]
	}
	return u, nil
}

// InstallMissing installs again each plugin on the list whose package
// isn't in plugins/ (a git one's too when package.json no longer names
// it), as its spec says, and says how many it installed. Nothing else
// does: an update skips a plugin with no version installed, and the host
// says "no such plugin" for it at every start until the user takes it off
// and adds it again (#2002, anganing: after an update every plugin
// switched on said so, on Windows). One switched off is installed too, so
// it loads when it is switched back on.
func InstallMissing(ctx context.Context) (int, error) {
	var errs []error
	var made []string
	for _, e := range silentLast(Load().Plugins) {
		if IsPath(e.Spec) || Installed(e.Spec) != "" {
			continue
		}
		if err := install(ctx, e.Spec); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Spec, err))
			continue
		}
		if err := ensurePi(ctx, Target(e.Spec)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Spec, err))
		}
		made = append(made, e.Spec)
	}
	n := len(made)
	if n > 0 {
		settleWaiting()
		RestartFor(made...)
	}
	return n, errors.Join(errs...)
}

// KeepUpdated looks for plugin updates a little after magpie starts, then
// every updateEvery, run by the magpie serving the gateway (one magpie,
// never two at once).
//
// Each look, and magpie's start, asks the malware advisories of every
// npm plugin at its version installed first (CheckInstalled).
func KeepUpdated(ctx context.Context) {
	sweepFetches()
	sweepBunZips()
	lookForMalware(ctx)
	t := time.NewTimer(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if len(Load().Plugins) > 0 {
			cctx, cancel := context.WithTimeout(OneRound(ctx), roundLasts)
			if n, err := InstallMissing(cctx); n > 0 || err != nil {
				log.Printf("installed %d missing plugins again: %v", n, err)
			}
			lookForMalware(cctx)
			_, _ = CheckUpdates(cctx)
			cancel()
		}
		// sooner when an update waits for the plugins to be quiet
		t.Reset(nextLook(updateEvery))
	}
}

// VersionCheck is what asking npm now found of one installed plugin.
type VersionCheck struct {
	Spec    string `json:"spec"`
	Package string `json:"package"`
	Version string `json:"version"`          // installed
	Latest  string `json:"latest,omitempty"` // npm's newest, when it answered
	// Status is "update" (npm has a newer version), "current", "unknown"
	// (npm didn't say: Why and Error say why), or "folder" for one that
	// has no versions to ask about. For a plugin from a git repository it
	// is its repository's answer: "update" when it is at another commit
	// than Commit (Head), "current", "pinned" when the spec names that
	// commit, "unknown" (it didn't say), or "git" when no commit can be
	// compared (bun named none it installed).
	Status string `json:"status"`
	// Commit and Head are a git one's commit installed and its
	// repository's now, as the page shows them. A pinned one has no Head:
	// its pin is not the branch's head.
	Commit string `json:"commit,omitempty"`
	Head   string `json:"head,omitempty"`
	// Pin is the commit a git spec fixes (#<commit>), as the spec writes
	// it: the check was scoped to it, not to the repository's branch.
	Pin string `json:"pin,omitempty"`
	// Why is why npm didn't say: "offline" (not reached), "limited" (too
	// many requests), "registry" (it answered with an error) or "missing"
	// (it has no such package)
	Why   string `json:"why,omitempty"`
	Error string `json:"error,omitempty"`
	// Limited is set when a git one's repository couldn't be asked
	// because GitHub's rate limit was used up, for the page to say so in
	// its own words, as the library's skills do (#1942)
	Limited *GitHubLimit `json:"limited,omitempty"`
	// Auto is whether magpie updates it by itself (AutoUpdates), so an
	// update found would come anyway
	Auto bool `json:"auto"`
	Off  bool `json:"off"`
}

// GitHubLimit is GitHub's rate limit used up: until when (RFC 3339, ""
// when GitHub didn't say), and whether the request carried a GitHub token.
type GitHubLimit struct {
	Until string `json:"until,omitempty"`
	Token bool   `json:"token,omitempty"`
}

// VersionChecks is what a check asked now found.
type VersionChecks struct {
	At      time.Time      `json:"at"`
	Plugins []VersionCheck `json:"plugins"`
}

// checkEach is how long npm is waited for, for each package a check asks
var checkEach = 15 * time.Second

// CheckNow asks npm now, not what it said within the hour, for the newest
// version of each installed plugin, for the reader's Check for updates.
// Nothing is installed: what it finds is updated as any update is, with
// Upgrade. What npm says is kept, as Info keeps it, and the updates found
// for the reader (someone else's, or pinned) wait for them as the
// background look's do, putting the dot on Plugins.
//
// The malware advisories are asked beside npm, not before it: with neither
// answering, the reader waited for the one's whole time and then the
// other's.
func CheckNow(ctx context.Context, only ...string) VersionChecks {
	looked := make(chan struct{})
	go func() {
		defer close(looked)
		lookForMalware(ctx)
	}()
	es := Load().Plugins
	if len(only) > 0 {
		es = slices.DeleteFunc(slices.Clone(es), func(e Entry) bool { return !slices.Contains(only, e.Spec) })
	}
	out := make([]VersionCheck, len(es))
	var wg sync.WaitGroup
	sem := make(chan struct{}, npmAtOnce)
	for i, e := range es {
		c := VersionCheck{Spec: e.Spec, Package: Name(e.Spec), Version: Installed(e.Spec), Off: e.Off}
		c.Auto = AutoUpdates(e)
		switch {
		case IsPath(e.Spec):
			c.Status = "folder"
		case IsGit(e.Spec):
			c.Pin = GitPin(e.Spec)
			if c.Commit = short(GitCommit(e.Spec)); c.Commit == "" {
				c.Status = "git"
			}
		}
		out[i] = c
		if c.Status != "" {
			continue
		}
		if IsGit(e.Spec) {
			wg.Add(1)
			go func(c *VersionCheck, spec string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if c.Pin != "" {
					c.Status = "update"
					if SameCommit(c.Commit, c.Pin) {
						c.Status = "pinned"
					}
					return
				}
				cctx, cancel := context.WithTimeout(ctx, checkEach)
				head, err := GitHead(cctx, spec, true)
				cancel()
				if errors.Is(err, errNoHead) {
					c.Status = "git" // a version range: no commit to compare
					return
				}
				if err != nil {
					c.Status, c.Why, c.Error, c.Limited = "unknown", whyNot(err), err.Error(), limitOf(err)
					return
				}
				c.Head, c.Status = short(head), "current"
				if GitBehind(spec, head) {
					c.Status = "update"
				}
			}(&out[i], e.Spec)
			continue
		}
		wg.Add(1)
		go func(c *VersionCheck) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			cctx, cancel := context.WithTimeout(ctx, checkEach)
			info, err := npmAsk(cctx, c.Package)
			cancel()
			if err == nil || errors.Is(err, errNotFound) {
				npmMu.Lock()
				npmCached()[c.Package] = npmEntry{Info: info, At: time.Now(), WeeklyAt: time.Now()}
				saveNPM()
				npmMu.Unlock()
			}
			if err == nil && info.Version == "" {
				err = errNoVersion
			}
			if err != nil {
				c.Status, c.Why, c.Error = "unknown", whyNot(err), err.Error()
				return
			}
			c.Latest, c.Status = info.Version, "current"
			if c.Version != "" && update.Newer(info.Version, c.Version) {
				c.Status = "update"
			}
		}(&out[i])
	}
	wg.Wait()
	<-looked
	// one flagged just now was turned off meanwhile
	for _, e := range Load().Plugins {
		if i := slices.IndexFunc(out, func(c VersionCheck) bool { return c.Spec == e.Spec }); i >= 0 {
			out[i].Off, out[i].Auto = e.Off, AutoUpdates(e)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)

	// the updates found wait for the reader, as the background look's do;
	// one npm didn't answer for waits as it did
	updatesMu.Lock()
	u := readUpdates()
	asked := map[string]bool{}
	var waiting []Waiting
	for _, c := range out {
		if c.Status == "unknown" || c.Status == "git" || c.Status == "folder" {
			continue
		}
		asked[c.Package] = true
		switch {
		case c.Status != "update" || c.Off || c.Auto:
		case c.Pin != "":
			// installed off its pin: the pin is what an update gives, as
			// the hourly look's GitBehind has it
			waiting = append(waiting, Waiting{Spec: c.Spec, Package: c.Package, Version: c.Commit, Latest: short(c.Pin), Git: true})
		case c.Head != "":
			waiting = append(waiting, Waiting{Spec: c.Spec, Package: c.Package, Version: c.Commit, Latest: c.Head, Git: true})
		default:
			waiting = append(waiting, Waiting{Spec: c.Spec, Package: c.Package, Version: c.Version, Latest: c.Latest})
		}
	}
	for _, w := range u.Waiting {
		if !asked[w.Package] {
			waiting = append(waiting, w)
		}
	}
	// the time of a look at every plugin; one plugin's own is its Look
	if len(only) == 0 {
		u.Checked = now
	}
	u.Waiting = waiting
	for _, c := range out {
		switch c.Status {
		case "current", "update", "pinned":
			u.look(c.Spec, now, nil)
		case "unknown":
			u.look(c.Spec, now, lookErr{c})
		}
	}
	u.keepLooks()
	if b, err := json.MarshalIndent(u, "", "  "); err == nil {
		if err := os.MkdirAll(settings.Dir(), 0o700); err == nil {
			_ = writeUpdates(b)
		}
	}
	updatesMu.Unlock()
	return VersionChecks{At: now, Plugins: out}
}

// errUnanswered is npm not answering the hourly look for a package in
// time: it tells no more than that
var errUnanswered = errors.New("npm didn't answer")

// errNoVersion is an answer from npm that names no version
var errNoVersion = errors.New("npm named no version")

// npmSaid is what npm's answer for the package since the time given was,
// as its answers are kept (infoWithin keeps what it said last when it
// doesn't answer now): nil for an answer with a version, errNotFound
// when it has no such package (nor the dist branch), the error of an ask
// that got none, or errUnanswered when none ended.
func npmSaid(pkg string, since time.Time) error {
	npmMu.Lock()
	defer npmMu.Unlock()
	if e, ok := npmCached()[pkg]; ok && !e.At.Before(since) {
		if e.Info.Version == "" {
			return errNotFound
		}
		return nil
	}
	if f, ok := npmFailed[pkg]; ok && !f.at.Before(since) {
		return f.err
	}
	return errUnanswered
}

// lookErr is a check's answer that got none, as a Look keeps it: its
// word and error as the check said them.
type lookErr struct{ c VersionCheck }

func (e lookErr) Error() string { return e.c.Error }

// whyNot is why npm said nothing of a package, in a word the page says in
// its own: not reached, too many requests, an error, or no such package.
func whyNot(err error) string {
	var se *statusError
	var ue *url.Error
	var ne net.Error
	var le lookErr
	switch {
	case errors.As(err, &le):
		return le.c.Why
	case errors.Is(err, errUnanswered), errors.As(err, new(*hostQuiet)):
		return "offline"
	case errors.Is(err, errNotFound):
		return "missing"
	case errors.As(err, &se) && se.Code == http.StatusTooManyRequests, errors.As(err, new(ghtoken.Limited)):
		return "limited"
	case errors.As(err, &se):
		return "registry"
	case errors.As(err, &ue), errors.As(err, &ne), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "offline"
	}
	return "registry"
}

// lookForMalware is CheckInstalled, its failure logged: a plugin that
// couldn't be checked keeps what was found of it before.
func lookForMalware(ctx context.Context) {
	if len(Load().Plugins) == 0 {
		return
	}
	if err := CheckInstalled(ctx); err != nil {
		log.Printf("plugins: %v", err)
	}
}
