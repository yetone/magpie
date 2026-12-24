package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/ghtoken"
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
	// audit asks it there too. One that can't say (npmmirror set as the
	// user's own, Huawei's mirror: Blues and tuke on Discord) has npm's
	// own asked after it.
	advisoryBulk = "https://registry.npmjs.org/-/npm/v1/security/advisories/bulk"
	// GitHub's advisory database, asked when the bulk endpoint can't be:
	// gitHubAffects packages a request, for it answers 60 requests an
	// hour without a token
	advisoryGitHub = "https://api.github.com/advisories"
	// advisoryInTests has a test ask the endpoints above (its own fake
	// servers). Every other test's install is taken as checked: tests
	// never reach the network, and a fake bun's install has no advisory
	advisoryInTests = false
	// how long a clean answer stands; a flagged one stands for good
	advisoryCleanFor = time.Hour
	// how long each source has: with one deadline over both, an npm that
	// never answered left GitHub none, and a network that reaches GitHub
	// alone installed nothing (gstory on Discord)
	advisoryNPMFor    = 10 * time.Second
	advisoryGitHubFor = 15 * time.Second
	// how long npm's own is asked alone. One silent for longer has GitHub
	// asked beside it (Wayne90760587 on X); one that answers, as it mostly
	// does well before, spends none of GitHub's 60 an hour
	advisoryHeadStart = 3 * time.Second
	// how long after a connection that failed the source is asked again,
	// once
	advisoryAgainAfter = 500 * time.Millisecond
)

const bulkPath = "/-/npm/v1/security/advisories/bulk"

// gitHubAffects is how many packages one GitHub request asks of. It takes
// 1000, but their names go in the address.
const gitHubAffects = 100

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

// advisoryAnswer is what asking the advisories came to: the packages
// flagged, and why each one that couldn't be said is unknown. A package
// asked of and in neither is clean.
type advisoryAnswer struct {
	flagged map[string]Malware
	unknown map[string]error
}

// or is a and b together, both asked of the same packages: what either
// flagged is flagged, whatever the other said, and only what neither
// could say is unknown.
func (a advisoryAnswer) or(b advisoryAnswer) advisoryAnswer {
	out := advisoryAnswer{map[string]Malware{}, map[string]error{}}
	maps.Copy(out.flagged, a.flagged)
	maps.Copy(out.flagged, b.flagged)
	for n, why := range a.unknown {
		if also := b.unknown[n]; also != nil {
			out.unknown[n] = fmt.Errorf("%w; %w", why, also)
		}
	}
	return out
}

// askAdvisories asks each package's registry's bulk endpoint, npm's own
// for the ones a registry of the user's in npm's place couldn't say, and
// GitHub for what npm's own is silent on: what is flagged, and why each
// package none could say is unknown. A registry of the user's has
// advisoryNPMFor to itself, for its packages' names go to nobody else
// while it may still say; the rest is askNPMAndGitHub's.
func askAdvisories(ctx context.Context, want map[string]string) (map[string]Malware, map[string]error) {
	// by the endpoint each package's registry has, as npm audit asks it
	type group struct {
		url, token string
		want       map[string]string
		// inNPMsPlace is a registry the user has every package come from,
		// not one a scope of theirs has: npm's own knows its packages too
		inNPMsPlace bool
	}
	groups := map[string]*group{}
	all := Registry().URL
	for n, v := range want {
		u, token, inPlace := advisoryBulk, "", false
		if base, tok, official := npmBase(n); !official {
			u, token, inPlace = strings.TrimRight(base, "/")+bulkPath, tok, base == all
		}
		g := groups[u]
		if g == nil {
			g = &group{url: u, token: token, want: map[string]string{}, inNPMsPlace: inPlace}
			groups[u] = g
		}
		g.want[n] = v
	}
	answers := make(chan advisoryAnswer, len(groups))
	for _, g := range groups {
		go func() {
			if g.url == advisoryBulk {
				answers <- askNPMAndGitHub(ctx, g.want)
				return
			}
			a := askRegistry(ctx, g.url, g.token, g.want)
			switch {
			case len(a.unknown) == 0:
			case g.inNPMsPlace:
				a = a.or(askNPMAndGitHub(ctx, g.want))
			default:
				a = a.or(askGitHub(ctx, g.want))
			}
			answers <- a
		}()
	}
	flagged, unknown := map[string]Malware{}, map[string]error{}
	for range groups {
		a := <-answers
		maps.Copy(flagged, a.flagged)
		maps.Copy(unknown, a.unknown)
	}
	return flagged, unknown
}

// askNPMAndGitHub asks npm's own bulk endpoint, and GitHub when npm
// couldn't say or has said nothing for advisoryHeadStart. The first to say
// of every package is who is heard, with what the other has flagged by
// then; the other is left.
func askNPMAndGitHub(ctx context.Context, want map[string]string) advisoryAnswer {
	ctx, leave := context.WithCancel(ctx)
	var asking sync.WaitGroup
	defer asking.Wait()
	defer leave()
	npm, github := make(chan advisoryAnswer, 1), make(chan advisoryAnswer, 1)
	asking.Go(func() { npm <- askRegistry(ctx, advisoryBulk, "", want) })
	besideIt := sync.OnceFunc(func() {
		asking.Go(func() { github <- askGitHub(ctx, want) })
	})
	headStart := time.NewTimer(advisoryHeadStart)
	defer headStart.Stop()
	var fromNPM, fromGitHub *advisoryAnswer
	for {
		select {
		case a := <-npm:
			fromNPM = &a
		case a := <-github:
			fromGitHub = &a
		case <-headStart.C:
			besideIt()
			continue
		}
		// the other's too, when it is in: a select takes either
		select {
		case a := <-npm:
			fromNPM = &a
		case a := <-github:
			fromGitHub = &a
		default:
		}
		switch {
		case fromNPM != nil && fromGitHub != nil:
			return fromNPM.or(*fromGitHub)
		case fromNPM != nil && len(fromNPM.unknown) == 0:
			return *fromNPM
		case fromGitHub != nil && len(fromGitHub.unknown) == 0:
			return *fromGitHub
		case fromNPM != nil:
			besideIt()
		}
	}
}

// askRegistry asks one registry's bulk endpoint within advisoryNPMFor. It
// says of all of want or of none.
func askRegistry(ctx context.Context, u, token string, want map[string]string) advisoryAnswer {
	start := time.Now()
	nctx, cancel := context.WithTimeout(ctx, advisoryNPMFor)
	defer cancel()
	got, err := connectedOnceMore(nctx, func() (map[string]Malware, error) { return askBulk(nctx, u, token, want) })
	if err == nil {
		return advisoryAnswer{flagged: got}
	}
	if ctx.Err() == nil {
		log.Printf("plugins: npm's advisories (%s) didn't answer: %v", u, err)
	}
	a := advisoryAnswer{unknown: map[string]error{}}
	why := unsaidBy(ctx, u, start, err)
	for n := range want {
		a.unknown[n] = why
	}
	return a
}

// askGitHub asks GitHub's advisory database within advisoryGitHubFor,
// gitHubAffects packages a request.
func askGitHub(ctx context.Context, want map[string]string) advisoryAnswer {
	start := time.Now()
	gctx, cancel := context.WithTimeout(ctx, advisoryGitHubFor)
	defer cancel()
	a := advisoryAnswer{map[string]Malware{}, map[string]error{}}
	for names := range slices.Chunk(slices.Sorted(maps.Keys(want)), gitHubAffects) {
		some := map[string]string{}
		for _, n := range names {
			some[n] = want[n]
		}
		got, err := askGitHubAdvisories(gctx, some)
		if err != nil {
			why := unsaidBy(ctx, advisoryGitHub, start, err)
			for _, n := range names {
				a.unknown[n] = why
			}
			continue
		}
		maps.Copy(a.flagged, got)
	}
	return a
}

// connectedOnceMore is ask, asked once more after a moment when its
// connection failed (refused, reset, cut before the whole reply), as a
// poor way to npm or GitHub does now and then. Whatever the source itself
// answered stands: a 403, a 429 and an answer nothing can be read from
// aren't asked for again.
func connectedOnceMore[T any](ctx context.Context, ask func() (T, error)) (T, error) {
	got, err := ask()
	var failed net.Error
	if err == nil || !errors.As(err, &failed) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return got, err
	}
	select {
	case <-ctx.Done():
		return got, err
	case <-time.After(advisoryAgainAfter):
	}
	return ask()
}

// AdvisoryReason is why one advisory source couldn't say, short enough for
// the Plugins page: what came of asking it, and the way it was asked,
// which is what a reader can do something about. As an error it is that in
// English; its parts are for the page to say in the reader's language.
type AdvisoryReason struct {
	// Source is "npm", "GitHub" or the host of a registry of the user's;
	// "" when Why names it
	Source string `json:"source"`
	// Why is an i18n.js key, or a status as it is ("HTTP 503")
	Why string `json:"why"`
	// Proxy is the proxy it was asked through, "direct" for none, and ""
	// when it was reached or the way can't be told
	Proxy string `json:"proxy"`

	said string
	err  error
}

func (r *AdvisoryReason) Error() string {
	if r.said == "" {
		return r.Source + ": " + r.Why
	}
	return r.said
}

func (r *AdvisoryReason) Unwrap() error { return r.err }

// Reasons are why each source asked couldn't say, in the order they were
// asked; none when it was something else (a version that isn't exact).
func (e *AdvisoryUnknownError) Reasons() []*AdvisoryReason {
	var out []*AdvisoryReason
	var walk func(error)
	walk = func(err error) {
		switch w := err.(type) {
		case *AdvisoryReason:
			out = append(out, w)
		case interface{ Unwrap() error }:
			walk(w.Unwrap())
		case interface{ Unwrap() []error }:
			for _, e := range w.Unwrap() {
				walk(e)
			}
		}
	}
	walk(e.Err)
	return out
}

// unsaidBy is the AdvisoryReason of asking u, which started at start and
// came to err.
func unsaidBy(ctx context.Context, u string, start time.Time, err error) error {
	host := hostOf(u)
	r := &AdvisoryReason{Source: host, err: err}
	switch u {
	case advisoryBulk:
		r.Source = "npm"
	case advisoryGitHub:
		r.Source = "GitHub"
	}
	var se *statusError
	var ue *url.Error
	switch {
	// reached: the way to it isn't the matter
	case errors.As(err, &se):
		r.Why, r.said = "HTTP "+strconv.Itoa(se.Code), host+": "+se.Status
		return r
	case errors.As(err, new(ghtoken.Limited)):
		r.Source, r.Why, r.said = "", "GitHub is turning requests away for now", host+": "+err.Error()
		return r
	case errors.Is(err, context.DeadlineExceeded):
		r.said = fmt.Sprintf("%s: no answer in %s", host, time.Since(start).Round(time.Second))
	case errors.As(err, &ue):
		r.said = host + ": " + ue.Err.Error()
	default:
		r.Why, r.said = "bad reply", host+": "+err.Error()
		return r
	}
	r.Why, r.Proxy = unreachedWhy(err), askedThrough(ctx, u)
	switch r.Proxy {
	case "":
	case "direct":
		r.said += " (with no proxy)"
	default:
		r.said += " (through the proxy " + r.Proxy + ")"
	}
	return r
}

// unreachedWhy is the i18n.js key for a request that came to no answer.
func unreachedWhy(err error) string {
	var op, dial *net.OpError
	var ne net.Error
	switch {
	// net/http's words for a proxy it couldn't connect to; "socks connect"
	// is also a SOCKS proxy that answered it can't reach the host
	case errors.As(err, &op) && (op.Op == "proxyconnect" || op.Op == "socks connect" && errors.As(op.Err, &dial)):
		return "proxy not reachable"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "no answer"
	// 10061 is Windows' own (WSAECONNREFUSED), no errno anywhere else
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.Errno(10061)):
		return "connection refused"
	}
	return "can't reach"
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Host
	}
	return u
}

// askedThrough is the proxy a plugin download of u goes through, without
// its login, "direct" for none and "" when that can't be told.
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
		return "direct"
	}
	return netproxy.Redact(p.String())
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

// askGitHubAdvisories asks GitHub's advisory database, in one request,
// which of want (name → version) are malware. The answer is one list for
// all of them, and each advisory names the packages it covers. One that
// covers several of want is asked again of each alone: the list doesn't
// say at whose version it was found.
func askGitHubAdvisories(ctx context.Context, want map[string]string) (map[string]Malware, error) {
	const most = 100 // advisories a page holds
	var affects []string
	for _, n := range slices.Sorted(maps.Keys(want)) {
		affects = append(affects, advisoryKey(n, want[n]))
	}
	v := url.Values{"type": {"malware"}, "ecosystem": {"npm"}, "affects": {strings.Join(affects, ",")}, "per_page": {strconv.Itoa(most)}}
	// GitHub's own, never a mirror's copy: a stand-in's empty answer
	// would read as clean
	b, err := connectedOnceMore(ctx, func() ([]byte, error) {
		return fetchJSONFrom(ctx, advisoryGitHub+"?"+v.Encode(), 16<<20, source.DoOfficial)
	})
	if err != nil {
		return nil, err
	}
	var got []struct {
		GHSA            string `json:"ghsa_id"`
		URL             string `json:"html_url"`
		Summary         string `json:"summary"`
		Type            string `json:"type"`
		Vulnerabilities []struct {
			Package struct {
				Name string `json:"name"`
			} `json:"package"`
		} `json:"vulnerabilities"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		return nil, fmt.Errorf("unreadable answer from GitHub: %w", err)
	}
	if len(got) >= most && len(want) > 1 {
		// there may be more of them than the page holds
		return askGitHubEach(ctx, want)
	}
	out := map[string]Malware{}
	for _, a := range got {
		if a.Type != "" && a.Type != "malware" {
			continue
		}
		covers := map[string]string{}
		for _, vu := range a.Vulnerabilities {
			for n, ver := range want {
				if strings.EqualFold(n, vu.Package.Name) {
					covers[n] = ver
				}
			}
		}
		if len(want) == 1 {
			covers = want // asked of it alone, so it is of it
		}
		switch len(covers) {
		case 0:
			// flagged, and not said which: none of them reads as clean
			return askGitHubEach(ctx, want)
		case 1:
			for n, ver := range covers {
				if _, ok := out[n]; !ok {
					out[n] = Malware{Package: n, Version: ver, ID: a.GHSA, URL: a.URL, Title: a.Summary}
				}
			}
		default:
			each, err := askGitHubEach(ctx, covers)
			if err != nil {
				return nil, err
			}
			maps.Copy(out, each)
		}
	}
	return out, nil
}

// askGitHubEach asks GitHub's advisory database of each of want alone.
func askGitHubEach(ctx context.Context, want map[string]string) (map[string]Malware, error) {
	out := map[string]Malware{}
	for n, v := range want {
		got, err := askGitHubAdvisories(ctx, map[string]string{n: v})
		if err != nil {
			return nil, err
		}
		maps.Copy(out, got)
	}
	return out, nil
}

// refuseMalware is the check an install of an npm spec makes before Bun
// runs: an exact version is asked of the advisories; a tag or a range is
// asked at the version npm says is its newest, so the check after the
// add (afterInstall) mostly finds its answer had. Nothing for a path or
// a git spec: the advisories are of npm's versions. as is the spec to
// install: spec itself, but for a community package whose newest npm
// doesn't say (distNewest).
//
// A version that couldn't be checked is refused, unless it is the
// community repo's own: the advisories are of what npm serves, and the
// dist branch's tarball isn't npm's. It is built from magpie-community's
// repo and held to the sha512 the branch's index names, so whoever can
// push there is who is trusted, as for every install from there. vouched
// is that tarball, had already: npm's copy of the same version has nothing
// to vouch for it while the advisories are out of reach, so it is never
// added, not even to be replaced (a plugin host starting in between would
// load it), and a branch that can't be read is waited for here, before
// installMu, not with every other install behind it. A clean version comes
// from there too when npm doesn't say a word (npmAsked.orDist).
func refuseMalware(ctx context.Context, spec string) (as string, vouched *distTarball, err error) {
	if IsPath(spec) || IsGit(spec) {
		return spec, nil, nil
	}
	name := Name(spec)
	want := strings.TrimPrefix(strings.TrimPrefix(spec, name), "@")
	if testing.Testing() && !advisoryInTests {
		return spec, nil, nil
	}
	as = spec
	_, _, ours := distWanted(spec)
	var silent error // why npm didn't say what its newest version is
	var npm *npmAsked
	if checkedVersion(want) {
		if ours {
			actx, cancel := context.WithCancel(ctx)
			defer cancel()
			npm = askNPMHas(actx, name, want)
		}
	} else {
		// its own time: an npm that takes the ask and never answers would
		// have all of the install's, and Bun none
		start := time.Now()
		lctx, cancel := context.WithTimeout(ctx, checkEach)
		v, lerr := NPMLatest(lctx, name)
		cancel()
		switch {
		case lerr == nil && checkedVersion(v):
			want = v
		case ours && lerr != nil && !errors.Is(lerr, errNotFound):
			base, _, _ := npmBase(name)
			silent = unsaidBy(ctx, base, start, lerr)
			if want, err = distNewest(ctx, name, silent); err != nil {
				return "", nil, err
			}
			as = name + "@" + want
		default:
			// what Bun installs is checked after it
			return spec, nil, nil
		}
	}
	err = CheckVersion(ctx, name, want)
	var unsure *AdvisoryUnknownError
	unchecked := errors.As(err, &unsure)
	switch {
	case !ours || err != nil && !unchecked:
		return as, nil, err
	case err == nil && npm != nil:
		return as, npm.orDist(ctx, name, want), nil
	case err == nil && silent == nil:
		return as, nil, nil
	}
	t, derr := vouchedDist(ctx, name, want)
	switch {
	case derr == nil && unchecked:
		log.Printf("plugins: %s goes in unchecked, from the community repo's own tarball: %v", as, err)
		return as, &t, nil
	case derr == nil:
		log.Printf("plugins: %s goes in from the community repo's own tarball: %v", as, silent)
		return as, &t, nil
	case unchecked:
		return as, nil, unsureOf(unsure, derr)
	}
	// clean, and only npm has it: Bun is given that very version
	log.Printf("plugins: %s is asked of npm: %v; the community repo's dist branch: %v", as, silent, derr)
	return as, nil, nil
}

// distNewest is the version the dist branch names as the newest of a
// @magpie-community package, for an install at "latest" while npm doesn't
// say (silent is why). Bun, handed the tag, would ask the same npm and
// wait for it without end, and what it picked would be in before anyone
// had asked the advisories of it. A version older than the one installed
// is none to go to: npm's silence is no reason to go back.
func distNewest(ctx context.Context, name string, silent error) (string, error) {
	d, ok, err := distInfo(ctx, name)
	switch {
	case err != nil:
	case !ok || !checkedVersion(d.Version):
		err = errors.New("the community repo's dist branch names no newest version")
	default:
		err = distBehind(name, d.Version)
	}
	if err != nil {
		return "", &NewestUnknownError{Package: name, Err: fmt.Errorf("%w; %w", silent, err)}
	}
	if needs := newerThanThis(d.Needs); needs != "" {
		return "", &NeedsMagpieError{Package: name, Version: d.Version, Needs: needs, Have: MagpieVersion}
	}
	return d.Version, nil
}

// npmAsked is an ask of the registry Bun installs from, for one version of
// a @magpie-community package, made beside the malware check.
type npmAsked struct {
	u     string
	start time.Time
	err   chan error // its end, whatever that was
}

// askNPMHas asks for the version's package.json where Bun would: at
// npmmirror with the 「国内镜像」 switch on. ctx ends the ask.
func askNPMHas(ctx context.Context, name, version string) *npmAsked {
	base, token, official := npmBase(name)
	u := base + "/" + npmPath(name) + "/" + version
	if official {
		if m := npmMirrorOf(u); m != "" {
			u = m
		}
	}
	a := &npmAsked{u: u, start: time.Now(), err: make(chan error, 1)}
	go func() {
		_, err := fetchRegistry(ctx, u, token, 1<<20)
		a.err <- err
	}()
	return a
}

// orDist is the dist branch's own tarball of a version the advisories call
// clean, for a registry that takes an ask and says nothing in npmGrace:
// Bun has no end of its own for that, and waited for it as long as the
// install had (still "Resolving dependencies" after six minutes), with
// every other install behind it. nil is Bun's to install, as ever: the
// registry answered, whatever it said, before the tarball was here, or
// the branch hasn't got it.
func (a *npmAsked) orDist(ctx context.Context, name, version string) *distTarball {
	answered := func(err error) bool {
		return !errors.Is(err, context.DeadlineExceeded) && !os.IsTimeout(err)
	}
	grace := time.NewTimer(time.Until(a.start.Add(npmGrace)))
	defer grace.Stop()
	select {
	case err := <-a.err:
		if answered(err) {
			return nil
		}
	case <-grace.C:
	}
	ctx, cancel := context.WithTimeout(ctx, distReadFor)
	defer cancel()
	type read struct {
		t   distTarball
		err error
	}
	dist := make(chan read, 1)
	go func() {
		t, err := vouchedDist(ctx, name, version)
		dist <- read{t, err}
	}()
	for {
		select {
		case err := <-a.err:
			if answered(err) {
				return nil
			}
		case d := <-dist:
			why := fmt.Sprintf("%s: no answer in %s", hostOf(a.u), time.Since(a.start).Round(time.Second))
			if d.err != nil {
				log.Printf("plugins: %s@%s is asked of npm: %s; the community repo's dist branch: %v", name, version, why, d.err)
				return nil
			}
			log.Printf("plugins: %s@%s goes in from the community repo's own tarball: %s", name, version, why)
			return &d.t
		}
	}
}

// NewestUnknownError is a plugin not installed because its newest version
// isn't known: npm didn't say, and the community repo's dist branch, asked
// in its place, couldn't either or has only an older one.
type NewestUnknownError struct {
	Package string
	Err     error
}

func (e *NewestUnknownError) Error() string {
	return fmt.Sprintf("magpie couldn't tell the newest version of %s, so it wasn't installed: %v", e.Package, e.Err)
}

func (e *NewestUnknownError) Unwrap() error { return e.Err }

// vouchedDist is fetchDist for a version whose npm copy can't be checked.
// A minimumReleaseAge in the user's bunfig holds back a version by the day
// npm published it, which Bun reads and a tarball doesn't say: with one
// set, the branch's copy isn't installed round it.
func vouchedDist(ctx context.Context, name, version string) (distTarball, error) {
	if at := bunfigHolds(); at != "" {
		return distTarball{}, fmt.Errorf("not installed from there: the minimumReleaseAge in %s holds back new versions", at)
	}
	return fetchDist(ctx, name, version)
}

// unsureOf is ue with why the community repo's own copy isn't installed in
// its place.
func unsureOf(ue *AdvisoryUnknownError, derr error) *AdvisoryUnknownError {
	return &AdvisoryUnknownError{Package: ue.Package, Version: ue.Version, Err: fmt.Errorf("%w; the community repo's dist branch: %w", ue.Err, derr)}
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
// is mostly had already (refuseMalware asked of npm's newest), and the ask
// is bounded by each source's time (askAdvisories) otherwise.
//
// One that can't be checked stays when it is the community repo's own
// tarball (refuseMalware says why). npm's copy of a community package gets
// here unchecked only when Bun picked another version than the one asked
// about before the add (its minimumReleaseAge) or the package was new to
// npm just then: the branch's is put in its place, or none.
func afterInstall(ctx context.Context, bun, spec string, before depsState) error {
	if IsPath(spec) || IsGit(spec) || testing.Testing() && !advisoryInTests {
		return nil
	}
	name := Name(spec)
	v, known := installedVersion(name)
	if known && v == "" {
		return nil
	}
	err := CheckVersion(ctx, name, v)
	if err == nil {
		return nil
	}
	var unsure *AdvisoryUnknownError
	if _, _, ok := distWanted(spec); ok && known && errors.As(err, &unsure) {
		var derr error
		if !fromDist(name) {
			var t distTarball
			if t, derr = vouchedDist(ctx, name, v); derr == nil {
				derr = t.add(ctx, bun)
			}
		}
		if derr == nil && fromDist(name) {
			log.Printf("plugins: %s: %v; kept, as the community repo's own tarball", spec, err)
			return nil
		}
		if derr != nil {
			err = unsureOf(unsure, derr)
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
