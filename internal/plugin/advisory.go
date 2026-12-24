package plugin

import (
	"bytes"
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
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/source"
)

// Malware is an advisory that one version of an npm package is malware:
// GitHub's advisory database says so (type malware), and npm's audit
// lists it (CWE-506, "Malware in <package>"). magpie installs no such
// version by any path, turns one installed off, and the Plugins page
// says what the advisory means (Stephen_Liam_ on X:
// magpie-privacy-cn 0.2.2, GHSA-wq6g-hg93-jv76).
type Malware struct {
	Package string `json:"package"`
	Version string `json:"version"`
	// ID is the advisory's GHSA id, URL its page
	ID    string `json:"id,omitempty"`
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`
}

// MalwareError is an install or a switch-on refused because the version
// is flagged as malware.
type MalwareError struct{ Malware }

func (e *MalwareError) Error() string {
	link := e.URL
	if link == "" {
		link = e.ID
	}
	return fmt.Sprintf("%s %s is flagged as malware (%s), so magpie won't install or run it. A computer that installed or ran it should be treated as compromised: change its keys and passwords from another computer", e.Package, e.Version, link)
}

// AdvisoryUnknownError is an install refused because neither advisory
// source could say whether the version is malware: a failed read is
// unknown, never clean, and an install waits until it can be checked.
type AdvisoryUnknownError struct {
	Package, Version string
	Err              error
}

func (e *AdvisoryUnknownError) Error() string {
	return fmt.Sprintf("couldn't check %s %s against the malware advisories, so it isn't installed; try again when npm or GitHub can be reached (%v)", e.Package, e.Version, e.Err)
}

func (e *AdvisoryUnknownError) Unwrap() error { return e.Err }

var (
	// npm's bulk advisory endpoint, which npm audit asks: npmmirror
	// doesn't have it ("[NOT_IMPLEMENTED] /-/npm/v1/security/*"), so with
	// 「国内镜像」 it is still npm's own that is asked. A registry of the
	// user's own is asked in its place (#8233), with their token: npm
	// audit asks it there too.
	advisoryBulk = "https://registry.npmjs.org/-/npm/v1/security/advisories/bulk"
	// GitHub's advisory database, asked when the bulk endpoint can't be
	// (one request a package: 60 an hour without a token)
	advisoryGitHub = "https://api.github.com/advisories"
	// advisoryInTests has a test ask the endpoints above (its own fake
	// servers). Every other test's install is taken as checked: tests
	// never reach the network, and a fake bun's install has no advisory
	advisoryInTests = false
	// how long a clean answer stands; a flagged one stands for good
	advisoryCleanFor = time.Hour
	// how long each source has. GitHub's time starts once npm's is over:
	// with one deadline over both, an npm that never answered left GitHub
	// none, and a network that reaches GitHub alone installed nothing
	// (gstory on Discord)
	advisoryNPMFor    = 10 * time.Second
	advisoryGitHubFor = 15 * time.Second
)

const bulkPath = "/-/npm/v1/security/advisories/bulk"

// advisories are the answers had, by name@version.
var advisories struct {
	sync.Mutex
	clean map[string]time.Time
	bad   map[string]Malware
}

func advisoryKey(name, version string) string { return name + "@" + version }

// checkedVersion is whether a version is one the advisories can be asked
// of: an exact one, not a tag or a range.
func checkedVersion(v string) bool { return exactVersion.MatchString(v) }

// MalwareOf is what the advisories say of each package at its version
// (name → version): the flagged ones, and the ones that couldn't be
// checked with why. A clean answer is kept for advisoryCleanFor, a
// flagged one for good; one not had is never kept. A version that isn't
// exact can't be checked and is unknown.
func MalwareOf(ctx context.Context, want map[string]string) (flagged map[string]Malware, unknown map[string]error) {
	flagged, unknown = map[string]Malware{}, map[string]error{}
	if testing.Testing() && !advisoryInTests {
		return flagged, unknown
	}
	ask := map[string]string{}
	now := time.Now()
	advisories.Lock()
	for n, v := range want {
		if !checkedVersion(v) {
			unknown[n] = fmt.Errorf("%q isn't an exact version", v)
			continue
		}
		k := advisoryKey(n, v)
		if m, ok := advisories.bad[k]; ok {
			flagged[n] = m
		} else if at, ok := advisories.clean[k]; ok && now.Sub(at) < advisoryCleanFor {
			continue
		} else {
			ask[n] = v
		}
	}
	advisories.Unlock()
	if len(ask) == 0 {
		return flagged, unknown
	}
	got, why := askAdvisories(ctx, ask)
	advisories.Lock()
	defer advisories.Unlock()
	if advisories.clean == nil {
		advisories.clean, advisories.bad = map[string]time.Time{}, map[string]Malware{}
	}
	for n, v := range ask {
		k := advisoryKey(n, v)
		if m, ok := got[n]; ok {
			advisories.bad[k] = m
			flagged[n] = m
			continue
		}
		if e := why[n]; e != nil {
			unknown[n] = e
			continue
		}
		advisories.clean[k] = time.Now()
	}
	return flagged, unknown
}

// CheckVersion is whether magpie may install package name at version:
// a MalwareError when it is flagged, an AdvisoryUnknownError when that
// can't be said.
func CheckVersion(ctx context.Context, name, version string) error {
	flagged, unknown := MalwareOf(ctx, map[string]string{name: version})
	if m, ok := flagged[name]; ok {
		return &MalwareError{m}
	}
	if err := unknown[name]; err != nil {
		return &AdvisoryUnknownError{Package: name, Version: version, Err: err}
	}
	return nil
}

// askAdvisories asks each package's registry's bulk endpoint, then
// GitHub for the ones it couldn't say: what is flagged, and why each
// package neither could say is unknown. Each registry has advisoryNPMFor,
// and GitHub advisoryGitHubFor for all it is asked, within ctx.
func askAdvisories(ctx context.Context, want map[string]string) (map[string]Malware, map[string]error) {
	flagged, unknown := map[string]Malware{}, map[string]error{}
	// by the endpoint each package's registry has, as npm audit asks it
	type group struct {
		url, token string
		want       map[string]string
	}
	groups := map[string]*group{}
	for n, v := range want {
		u, token := advisoryBulk, ""
		if base, tok, official := npmBase(n); !official {
			u, token = strings.TrimRight(base, "/")+bulkPath, tok
		}
		g := groups[u]
		if g == nil {
			g = &group{url: u, token: token, want: map[string]string{}}
			groups[u] = g
		}
		g.want[n] = v
	}
	left := map[string]error{} // what npm's couldn't say, and why
	for _, g := range groups {
		start := time.Now()
		nctx, cancel := context.WithTimeout(ctx, advisoryNPMFor)
		got, err := askBulk(nctx, g.url, g.token, g.want)
		cancel()
		if err == nil {
			for n, m := range got {
				flagged[n] = m
			}
			continue
		}
		log.Printf("plugins: npm's advisories (%s) didn't answer: %v", g.url, err)
		why := unsaidBy(ctx, g.url, start, err)
		for n := range g.want {
			left[n] = why
		}
	}
	if len(left) == 0 {
		return flagged, unknown
	}
	start := time.Now()
	gctx, cancel := context.WithTimeout(ctx, advisoryGitHubFor)
	defer cancel()
	for n, why := range left {
		m, ok, err := askGitHubAdvisory(gctx, n, want[n])
		switch {
		case err != nil:
			unknown[n] = fmt.Errorf("%w; %w", why, unsaidBy(ctx, advisoryGitHub, start, err))
		case ok:
			flagged[n] = m
		}
	}
	return flagged, unknown
}

// advisoryUnsaid is why one advisory source couldn't say, short enough
// for the Plugins page: the host, what came of asking it, and the way it
// was asked, which is what a reader can do something about.
type advisoryUnsaid struct {
	host, why string
	err       error
}

func (e *advisoryUnsaid) Error() string { return e.host + ": " + e.why }
func (e *advisoryUnsaid) Unwrap() error { return e.err }

// unsaidBy is the advisoryUnsaid of asking u, which started at start and
// came to err.
func unsaidBy(ctx context.Context, u string, start time.Time, err error) error {
	e := &advisoryUnsaid{host: hostOf(u), why: err.Error(), err: err}
	var se *statusError
	if errors.As(err, &se) {
		// it was reached: the way to it isn't the matter
		e.why = se.Status
		return e
	}
	var ue *url.Error
	reached := !errors.As(err, &ue)
	if !reached {
		e.why = ue.Err.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		e.why, reached = fmt.Sprintf("no answer in %s", time.Since(start).Round(time.Second)), false
	}
	if !reached {
		e.why += askedThrough(ctx, u)
	}
	return e
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Host
	}
	return u
}

// askedThrough says which way a plugin download of u goes, "" when that
// can't be told.
func askedThrough(ctx context.Context, u string) string {
	req, err := http.NewRequestWithContext(netproxy.Downloads(ctx), "GET", u, nil)
	if err != nil {
		return ""
	}
	p, _, err := netproxy.ForRequest(req)
	switch {
	case err != nil:
		return ""
	case p == nil:
		return " (with no proxy)"
	}
	return " (through the proxy " + netproxy.Redact(p.String()) + ")"
}

// bulkAdvisory is one of the bulk endpoint's answers.
type bulkAdvisory struct {
	ID                 int      `json:"id"`
	URL                string   `json:"url"`
	Title              string   `json:"title"`
	VulnerableVersions string   `json:"vulnerable_versions"`
	CWE                []string `json:"cwe"`
}

// malware is whether an advisory is malware, not a vulnerability:
// GitHub's malware advisories reach npm's audit as CWE-506 (Embedded
// Malicious Code), titled "Malware in <package>".
func (a bulkAdvisory) malware() bool {
	return slices.Contains(a.CWE, "CWE-506") || strings.HasPrefix(a.Title, "Malware in ")
}

// askBulk posts one version a package to a bulk advisory endpoint, which
// answers each package with the advisories that cover any version it was
// given: one version a package, so what it answers is that version's.
func askBulk(ctx context.Context, u, token string, want map[string]string) (map[string]Malware, error) {
	body := map[string][]string{}
	for n, v := range want {
		body[n] = []string{v}
	}
	b, _ := json.Marshal(body)
	ctx = netproxy.Downloads(ctx)
	req, err := http.NewRequestWithContext(ctx, "POST", u, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "magpie")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	c := *http.DefaultClient
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		// a token goes to its own registry alone, and a POST isn't
		// followed elsewhere
		return http.ErrUseLastResponse
	}
	res, err := source.DoOfficial(&c, req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, &statusError{URL: u, Code: res.StatusCode, Status: res.Status}
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var got map[string][]bulkAdvisory
	if err := json.Unmarshal(raw, &got); err != nil {
		return nil, fmt.Errorf("unreadable answer from %s: %w", u, err)
	}
	out := map[string]Malware{}
	for n, as := range got {
		v, asked := want[n]
		if !asked {
			continue
		}
		for _, a := range as {
			if a.malware() {
				out[n] = Malware{Package: n, Version: v, ID: ghsaOf(a.URL), URL: a.URL, Title: a.Title}
				break
			}
		}
	}
	return out, nil
}

// ghsaOf is the GHSA id an advisory's URL ends in, "" when it names none.
func ghsaOf(u string) string {
	i := strings.LastIndex(u, "/")
	if id := u[i+1:]; strings.HasPrefix(id, "GHSA-") {
		return id
	}
	return ""
}

// askGitHubAdvisory asks GitHub's advisory database whether name at
// version is malware.
func askGitHubAdvisory(ctx context.Context, name, version string) (Malware, bool, error) {
	v := url.Values{"type": {"malware"}, "ecosystem": {"npm"}, "affects": {name + "@" + version}, "per_page": {"5"}}
	// GitHub's own, never a mirror's copy: a stand-in's empty answer
	// would read as clean
	b, err := fetchJSONFrom(ctx, advisoryGitHub+"?"+v.Encode(), 4<<20, source.DoOfficial)
	if err != nil {
		return Malware{}, false, err
	}
	var got []struct {
		GHSA    string `json:"ghsa_id"`
		URL     string `json:"html_url"`
		Summary string `json:"summary"`
		Type    string `json:"type"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		return Malware{}, false, fmt.Errorf("unreadable answer from GitHub: %w", err)
	}
	for _, a := range got {
		if a.Type == "" || a.Type == "malware" {
			return Malware{Package: name, Version: version, ID: a.GHSA, URL: a.URL, Title: a.Summary}, true, nil
		}
	}
	return Malware{}, false, nil
}

// refuseMalware is the check an install of an npm spec makes before Bun
// runs: an exact version is asked of the advisories; a tag or a range is
// asked at the version npm says is its newest, so the check after the
// add (afterInstall) mostly finds its answer had. Nothing for a path or
// a git spec: the advisories are of npm's versions.
//
// A version that couldn't be checked is refused here, unless the
// community repo's dist branch may serve it (distWanted): that one is
// unsure, and afterInstall keeps it only as the branch's own tarball.
func refuseMalware(ctx context.Context, spec string) (unsure *AdvisoryUnknownError, err error) {
	if IsPath(spec) || IsGit(spec) {
		return nil, nil
	}
	name := Name(spec)
	want := strings.TrimPrefix(strings.TrimPrefix(spec, name), "@")
	if testing.Testing() && !advisoryInTests {
		return nil, nil
	}
	if !checkedVersion(want) {
		v, err := NPMLatest(ctx, name)
		if err != nil || !checkedVersion(v) {
			// what Bun installs is checked after it
			return nil, nil
		}
		want = v
	}
	err = CheckVersion(ctx, name, want)
	if _, _, ok := distWanted(spec); ok && errors.As(err, &unsure) {
		return unsure, nil
	}
	return nil, err
}

// malwarePath keeps the installed plugins found flagged, for the page
// and for switching one on, across restarts.
func malwarePath() string { return filepath.Join(settings.Dir(), "plugin-malware.json") }

var malwareMu sync.Mutex

func readMalware() []Malware {
	b, err := os.ReadFile(malwarePath())
	if err != nil {
		return nil
	}
	var f struct {
		Flagged []Malware `json:"flagged"`
	}
	_ = json.Unmarshal(b, &f)
	return f.Flagged
}

func writeMalware(ms []Malware) error {
	if len(ms) == 0 {
		err := os.Remove(malwarePath())
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	b, err := json.MarshalIndent(map[string]any{"flagged": ms}, "", "  ")
	if err != nil {
		return err
	}
	return edit.WriteAtomic(malwarePath(), b)
}

// Flagged is the advisory of each installed plugin found flagged as
// malware at the version it is installed at, by spec. One updated or
// installed again at another version since isn't (its own check said it
// is clean, or it wasn't installed).
func Flagged() map[string]Malware {
	malwareMu.Lock()
	ms := readMalware()
	malwareMu.Unlock()
	if len(ms) == 0 {
		return nil
	}
	out := map[string]Malware{}
	for _, e := range Load().Plugins {
		if IsPath(e.Spec) || IsGit(e.Spec) {
			continue
		}
		v := Installed(e.Spec)
		for _, m := range ms {
			if m.Package == Name(e.Spec) && m.Version == v {
				out[e.Spec] = m
			}
		}
	}
	return out
}

// flaggedInstalled is the advisory kept for package name at version.
func flaggedInstalled(name, version string) (Malware, bool) {
	malwareMu.Lock()
	defer malwareMu.Unlock()
	for _, m := range readMalware() {
		if m.Package == name && m.Version == version {
			return m, true
		}
	}
	return Malware{}, false
}

// CheckInstalled asks the advisories of every npm plugin at the version
// installed, in one request, and turns off each one flagged as malware,
// which the page then names with its advisory. One that couldn't be
// checked keeps what was found of it before: an unknown answer turns
// nothing off and nothing back on. Run at start and with each look for
// updates (KeepUpdated, CheckNow), not on a request.
func CheckInstalled(ctx context.Context) error {
	want := map[string]string{}
	specs := map[string]Entry{}
	for _, e := range Load().Plugins {
		if IsPath(e.Spec) || IsGit(e.Spec) {
			continue
		}
		if v := Installed(e.Spec); checkedVersion(v) {
			want[Name(e.Spec)] = v
			specs[Name(e.Spec)] = e
		}
	}
	if len(want) == 0 {
		return nil
	}
	flagged, unknown := MalwareOf(ctx, want)
	malwareMu.Lock()
	kept := readMalware()
	before := len(kept)
	// the ones still installed at the version flagged stay, whatever the
	// answer now (a flag isn't taken back by a failed read)
	kept = slices.DeleteFunc(kept, func(m Malware) bool { return want[m.Package] != m.Version })
	changed := len(kept) != before
	for n, m := range flagged {
		if !slices.ContainsFunc(kept, func(k Malware) bool { return k.Package == n && k.Version == m.Version }) {
			kept = append(kept, m)
			changed = true
		}
	}
	var err error
	if changed {
		err = writeMalware(kept)
	}
	malwareMu.Unlock()
	for n, m := range flagged {
		if e := specs[n]; !e.Off {
			log.Printf("plugins: %s %s is flagged as malware (%s): turning it off", n, m.Version, m.URL)
			if oerr := SetOff(e.Spec, true); oerr != nil {
				err = errors.Join(err, oerr)
			}
		}
	}
	var why []error
	for n, e := range unknown {
		why = append(why, fmt.Errorf("%s: %w", n, e))
	}
	if len(why) > 0 {
		err = errors.Join(err, fmt.Errorf("couldn't check against the malware advisories: %w", errors.Join(why...)))
	}
	return err
}

// afterInstall checks the version Bun installed of an npm spec, which a
// tag or a range leaves to Bun (its minimumReleaseAge, the user's
// registry): one flagged, or one that can't be checked, is taken out
// again and the version before it put back. installMu held; the answer
// is mostly had already (refuseMalware asked of npm's newest, and unsure
// is what it couldn't check), and the ask is bounded by each source's
// time (askAdvisories) otherwise.
//
// One that can't be checked stays when it is the community repo's own
// tarball: the advisories are of what npm serves, and this isn't npm's.
// It is built from magpie-community's repo, and installDist holds it to
// the sha512 the dist branch's index names, so whoever can push there is
// who is trusted, as for every install from there. npm's copy of the same
// version has nothing to vouch for it while the advisories are out of
// reach, so the branch's is put in its place, or none.
func afterInstall(ctx context.Context, bun, spec string, before depsState, unsure *AdvisoryUnknownError) error {
	if IsPath(spec) || IsGit(spec) || testing.Testing() && !advisoryInTests {
		return nil
	}
	name := Name(spec)
	v, known := installedVersion(name)
	if known && v == "" {
		return nil
	}
	var err error
	if unsure != nil && unsure.Version == v {
		// asked a moment ago: a source that hangs isn't waited for again
		// with every other install behind it
		err = unsure
	} else {
		err = CheckVersion(ctx, name, v)
	}
	if err == nil {
		return nil
	}
	if _, _, ok := distWanted(spec); ok && known && errors.As(err, &unsure) {
		var derr error
		if !fromDist(name) {
			_, derr = installDist(ctx, bun, name, v)
		}
		if derr == nil && fromDist(name) {
			log.Printf("plugins: %s: %v; kept, as the community repo's own tarball", spec, err)
			return nil
		}
		if derr != nil {
			err = &AdvisoryUnknownError{Package: name, Version: v, Err: fmt.Errorf("%w; the community repo's dist branch: %w", unsure.Err, derr)}
		}
	}
	log.Printf("plugins: %s: %v; taking it out again", spec, err)
	before.undo()
	_ = os.RemoveAll(filepath.Join(Dir(), "node_modules", filepath.FromSlash(name)))
	if _, had := before.deps[name]; had {
		// the copy bun.lock had, put back from it
		if out, ierr := bunCommand(ctx, bun, Dir(), "install", "--ignore-scripts").CombinedOutput(); ierr != nil {
			log.Printf("plugins: putting %s back: %v: %s", name, ierr, bunSaid(string(out), 4))
		}
	}
	return err
}

// fromDist is whether plugins/package.json has name at a tarball of the
// community repo's dist branch, not at npm's.
func fromDist(name string) bool {
	deps, err := pkgDeps()
	if err != nil {
		return false
	}
	_, ok := distSpec(deps[name])
	return ok
}
