package plugin

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// silentNPM is an npm registry that takes every ask and never answers, and
// fakeNPM's cleanup lets its handlers go.
func silentNPM(t *testing.T) {
	t.Helper()
	npmSays(t, func(http.ResponseWriter, *http.Request) bool { return false })
}

// npmSays is an npm registry that answers what say does, and never answers
// what say returns false for.
func npmSays(t *testing.T, say func(w http.ResponseWriter, r *http.Request) bool) {
	t.Helper()
	over := make(chan struct{})
	fakeNPM(t, func(w http.ResponseWriter, r *http.Request) {
		if say(w, r) {
			return
		}
		select {
		case <-r.Context().Done():
		case <-over:
		}
	})
	t.Cleanup(func() { close(over) })
}

// The dist branch is asked beside npm: an npm that takes the ask and never
// answers leaves it its time, and Update finds the community repo's newest
// version instead of none (Wayne90760587 on X).
func TestSilentNPMLeavesTheDistBranchItsTime(t *testing.T) {
	depsSandbox(t, map[string]string{distOnly: "0.1.285"}, `{"plugins":[]}`)
	silentNPM(t)
	fakeDist(t, map[string][]string{distOnly: {"0.1.285", "0.1.286"}}, false)
	npmGraceFor(t, 10*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	info, err := npmAsk(ctx, distOnly)
	if err != nil || info.Version != "0.1.286" {
		t.Errorf("%q, %v; want the dist branch's 0.1.286", info.Version, err)
	}
	if ctx.Err() != nil {
		t.Error("npm was waited for to the end of the ask's time")
	}
}

func npmGraceFor(t *testing.T, d time.Duration) {
	t.Helper()
	was := npmGrace
	npmGrace = d
	t.Cleanup(func() { npmGrace = was })
}

// What the newest version is when the dist branch has said and npm says it
// too, says no such package, or says nothing.
func TestNewestOfNPMAndTheDistBranch(t *testing.T) {
	npmHas := func(v string) func(http.ResponseWriter, *http.Request) bool {
		return func(w http.ResponseWriter, r *http.Request) bool {
			if strings.HasPrefix(r.URL.Path, "/downloads/") {
				_, _ = w.Write([]byte(`{"downloads":0}`))
				return true
			}
			// after the branch, whose index is a local read
			time.Sleep(200 * time.Millisecond)
			_, _ = w.Write([]byte(`{"version":"` + v + `"}`))
			return true
		}
	}
	missing := func(w http.ResponseWriter, r *http.Request) bool {
		http.NotFound(w, r)
		return true
	}
	silent := func(http.ResponseWriter, *http.Request) bool { return false }
	for _, c := range []struct {
		name  string
		npm   func(http.ResponseWriter, *http.Request) bool
		grace time.Duration
		last  string // what npm said the last time
		have  string // the version installed
		want  string // "" is not known
	}{
		{"npm's is newer and in time", npmHas("0.1.290"), time.Minute, "", "0.1.285", "0.1.290"},
		{"npm's is older", npmHas("0.1.285"), time.Minute, "", "0.1.285", "0.1.286"},
		{"npm had a newer one, and is waited for", npmHas("0.1.290"), time.Millisecond, "0.1.290", "0.1.285", "0.1.290"},
		{"npm is silent", silent, time.Millisecond, "", "0.1.285", "0.1.286"},
		{"npm is silent, nothing installed", silent, time.Millisecond, "", "", "0.1.286"},
		{"npm is silent, the branch's is installed", silent, time.Millisecond, "", "0.1.286", "0.1.286"},
		{"npm is silent, a newer one is installed", silent, time.Millisecond, "", "0.1.287", ""},
		{"npm hasn't the package", missing, time.Minute, "", "0.1.287", "0.1.286"},
	} {
		t.Run(c.name, func(t *testing.T) {
			deps := map[string]string{}
			if c.have != "" {
				deps[distOnly] = c.have
			}
			depsSandbox(t, deps, `{"plugins":[]}`)
			npmSays(t, c.npm)
			fakeDist(t, map[string][]string{distOnly: {"0.1.285", "0.1.286"}}, false)
			npmGraceFor(t, c.grace)
			if c.last != "" {
				npmMu.Lock()
				npmCached()[distOnly] = npmEntry{Info: NPM{Version: c.last}, At: time.Now(), WeeklyAt: time.Now()}
				npmMu.Unlock()
			}
			d := 20 * time.Second
			if c.want == "" {
				d = 2 * time.Second // npm has all of it
			}
			ctx, cancel := context.WithTimeout(context.Background(), d)
			defer cancel()
			info, err := npmAsk(ctx, distOnly)
			if info.Version != c.want {
				t.Errorf("%q, %v; want %q", info.Version, err, c.want)
			}
			if c.want == "" && (whyNot(err) != "offline" || errors.Is(err, errNotFound)) {
				t.Errorf("%v is %q, want npm not reached", err, whyNot(err))
			}
		})
	}
}

// A plugin of the community repo at "latest" while npm says nothing of its
// newest version: the dist branch says which one it is, that one is asked
// of the advisories, and the branch's own tarball is what goes in. Bun is
// never handed the tag, which it would ask the same npm about without end
// and install before anyone had checked what it picked.
func TestLatestWhileNPMIsSilent(t *testing.T) {
	const latest = "0.1.286"
	type want struct {
		have string // the version there after it, "" is none
		dist bool   // from the dist branch's tarball
		says string // in the log
		err  func(error) bool
	}
	malware := func(err error) bool { var e *MalwareError; return errors.As(err, &e) }
	unchecked := func(err error) bool { var e *AdvisoryUnknownError; return errors.As(err, &e) && e.Version == latest }
	unknown := func(err error) bool { var e *NewestUnknownError; return errors.As(err, &e) && e.Package == distOnly }
	for _, c := range []struct {
		name    string
		have    string // the version installed
		flagged bool
		down    bool // neither npm nor GitHub can say
		gone    bool // the dist branch can't be read
		tamper  bool // its tarball isn't the one its index names
		want    want
	}{
		{name: "clean", want: want{have: latest, dist: true, says: "from the community repo's own tarball"}},
		{name: "clean, over an older one", have: "0.1.285", want: want{have: latest, dist: true}},
		{name: "bad", flagged: true, want: want{err: malware}},
		{name: "no answer, the branch has it", down: true, want: want{have: latest, dist: true, says: "goes in unchecked"}},
		{name: "no answer, the branch can't be read", down: true, gone: true, want: want{err: unknown}},
		{name: "no answer, not the index's tarball", down: true, tamper: true, want: want{err: unchecked}},
		{name: "a newer one installed", have: "0.1.287", want: want{have: "0.1.287", err: unknown}},
		// npm's copy of the very version that was checked, not of the tag
		{name: "clean, not the index's tarball", tamper: true, want: want{have: latest}},
	} {
		t.Run(c.name, func(t *testing.T) {
			deps := map[string]string{}
			if c.have != "" {
				deps[distOnly] = c.have
			}
			depsSandbox(t, deps, `{"plugins":[]}`)
			dir := os.Getenv("HOME")
			silentNPM(t)
			checkEachFor(t, time.Second) // the advisories have as long
			fakeDist(t, map[string][]string{distOnly: {"0.1.285", latest}}, c.tamper)
			if c.gone {
				srv := httptest.NewServer(http.NotFoundHandler())
				srv.Close()
				distBase = srv.URL // put back by fakeDist
			}
			var flagged []string
			if c.flagged {
				flagged = []string{distOnly + "@" + latest}
			}
			f, _ := serveAdvisories(t, flagged...)
			f.down(c.down, c.down)
			var said bytes.Buffer
			was := log.Writer()
			log.SetOutput(&said)
			err := install(ctxMinute(t), distOnly+"@latest")
			log.SetOutput(was)
			if c.want.err == nil && err != nil || c.want.err != nil && !c.want.err(err) {
				t.Fatalf("install: %v", err)
			}
			if v := Installed(distOnly); v != c.want.have || c.want.dist != fromDist(distOnly) {
				t.Errorf("%q is installed from %v, want %q", v, depsOf(t), c.want.have)
			}
			if !strings.Contains(said.String(), c.want.says) {
				t.Errorf("the log hasn't %q:\n%s", c.want.says, said.String())
			}
			for _, a := range bunAdds(t, dir) {
				if c.want.err != nil || c.want.dist && !strings.HasPrefix(a, "./dist/") || strings.HasSuffix(a, "@latest") {
					t.Errorf("bun was asked to add %q", a)
				}
			}
		})
	}
}

// Everything else is as before while npm is silent: another's package is
// Bun's to pick, and so is a community package npm says it hasn't got.
func TestLatestIsBunsToPickOtherwise(t *testing.T) {
	for _, c := range []struct {
		name, pkg string
		npm       func(t *testing.T)
	}{
		{"another's package, npm silent", "magpie-x", silentNPM},
		{"a community package npm hasn't got", distOnly, npmHasNothing},
	} {
		t.Run(c.name, func(t *testing.T) {
			depsSandbox(t, nil, `{"plugins":[]}`)
			dir := os.Getenv("HOME")
			c.npm(t)
			checkEachFor(t, time.Second)
			t.Setenv("MAGPIE_FAKE_BUN_LATEST", "0.1.286")
			fakeDist(t, map[string][]string{distOnly: {"0.1.286"}}, false)
			serveAdvisories(t)
			if err := install(ctxMinute(t), c.pkg+"@latest"); err != nil {
				t.Fatal(err)
			}
			if adds := bunAdds(t, dir); !slices.Equal(adds, []string{c.pkg + "@latest"}) {
				t.Errorf("bun was asked to add %q", adds)
			}
		})
	}
}

func checkEachFor(t *testing.T, d time.Duration) {
	t.Helper()
	was := checkEach
	checkEach = d
	t.Cleanup(func() { checkEach = was })
}

// A version of a community plugin the advisories call clean, while the
// registry Bun installs from takes its ask and never answers: the branch's
// own tarball goes in, held to its index's sha512. Whatever the registry
// answers leaves the install to Bun, and so does a branch that can't help
// (Wayne90760587 on X).
func TestCleanVersionWhileNPMIsSilent(t *testing.T) {
	const spec = distOnly + "@0.1.286"
	const manifest = "/@magpie-community%2Fopencode-agy-cli-auth/0.1.286"
	type say = func(http.ResponseWriter, *http.Request) bool
	silent := func(http.ResponseWriter, *http.Request) bool { return false }
	has := func(w http.ResponseWriter, r *http.Request) bool {
		_, _ = w.Write([]byte(`{"version":"0.1.286"}`))
		return true
	}
	missing := func(w http.ResponseWriter, r *http.Request) bool {
		http.NotFound(w, r)
		return true
	}
	late := func(w http.ResponseWriter, r *http.Request) bool {
		time.Sleep(200 * time.Millisecond)
		return has(w, r)
	}
	for _, c := range []struct {
		name    string
		npm     say
		mirror  say // npmmirror with 「国内镜像」 on, nil is off
		grace   time.Duration
		spec    string // spec, when ""
		have    string // the version installed
		flagged bool
		tamper  bool // the branch's tarball isn't the one its index names
		stuck   bool // the branch's tarball never comes
		dist    bool // want the branch's, not Bun's from npm
	}{
		{name: "npm is silent", npm: silent, dist: true},
		{name: "npm is silent, an older one installed", npm: silent, have: "0.1.285", dist: true},
		{name: "npm is silent, a bad version", npm: silent, flagged: true},
		{name: "npm has it", npm: has, grace: time.Minute},
		{name: "npm hasn't got it", npm: missing, grace: time.Minute},
		{name: "npm answers before the tarball is here", npm: late, stuck: true},
		{name: "npm is silent, the branch hasn't got it", npm: silent, spec: distOnly + "@0.1.280"},
		{name: "npm is silent, not the index's tarball", npm: silent, tamper: true},
		{name: "npmmirror is silent, npm has it", npm: has, mirror: silent, dist: true},
		{name: "npmmirror has it, npm is silent", npm: silent, mirror: has, grace: time.Minute},
		{name: "npm is silent, another's package", npm: silent, spec: "magpie-x@1.0.0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.spec == "" {
				c.spec = spec
			}
			if c.grace == 0 {
				c.grace = 10 * time.Millisecond
			}
			deps := map[string]string{}
			if c.have != "" {
				deps[distOnly] = c.have
			}
			depsSandbox(t, deps, `{"plugins":[]}`)
			dir := os.Getenv("HOME")
			if c.mirror != nil {
				npmSays(t, c.mirror)
				mirror := npmRegistry
				was := npmMirrorOf
				t.Cleanup(func() { npmMirrorOf = was })
				npmMirrorOf = func(u string) string {
					if rest, ok := strings.CutPrefix(u, npmRegistry); ok {
						return mirror + rest
					}
					return ""
				}
			}
			var asked atomic.Bool
			askedNow, once := make(chan struct{}), sync.Once{}
			npmSays(t, func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.EscapedPath() == manifest {
					asked.Store(true)
					once.Do(func() { close(askedNow) })
				}
				return c.npm(w, r)
			})
			npmGraceFor(t, c.grace)
			fakeDist(t, map[string][]string{distOnly: {"0.1.285", "0.1.286"}}, c.tamper)
			// the one Bun installs from is the one asked, and of the version
			wantAsked := c.spec == spec && c.mirror == nil
			switch {
			case c.stuck:
				stuckTarballs(t)
			case wantAsked:
				// The ask goes out on its own goroutine and ends with the
				// install. The branch's tarball comes once npm has it, so a
				// busy machine's late ask isn't read as none.
				tarballsAfter(t, askedNow)
			}
			var flagged []string
			if c.flagged {
				flagged = []string{spec}
			}
			serveAdvisories(t, flagged...)
			err := install(ctxMinute(t), c.spec)
			adds := bunAdds(t, dir)
			if c.flagged {
				if !errors.As(err, new(*MalwareError)) || len(adds) != 0 {
					t.Errorf("%v, and bun was asked to add %q", err, adds)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if v := Installed(Name(c.spec)); Name(c.spec)+"@"+v != c.spec || fromDist(distOnly) != c.dist {
				t.Errorf("%q is installed from %v", v, depsOf(t))
			}
			if c.dist {
				if len(adds) != 1 || !strings.HasPrefix(adds[0], "./dist/") {
					t.Errorf("bun was asked to add %q", adds)
				}
			} else if !slices.Equal(adds, []string{c.spec}) {
				t.Errorf("bun was asked to add %q, want %q as npm has it", adds, c.spec)
			}
			if asked.Load() != wantAsked {
				t.Errorf("npm was asked for the version: %v, want %v", asked.Load(), wantAsked)
			}
		})
	}
}

// stuckTarballs is the dist branch as it is, but for its tarballs, which
// never come.
func stuckTarballs(t *testing.T) { t.Helper(); tarballsAfter(t, nil) }

// tarballsAfter is the dist branch as it is, but for its tarballs, which
// come once ready is closed (never, for nil).
func tarballsAfter(t *testing.T, ready <-chan struct{}) {
	t.Helper()
	to, err := url.Parse(distBase)
	if err != nil {
		t.Fatal(err)
	}
	over := make(chan struct{})
	pass := httputil.NewSingleHostReverseProxy(to)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/tgz/") {
			pass.ServeHTTP(w, r)
			return
		}
		select {
		case <-r.Context().Done():
		case <-over:
		case <-ready:
			pass.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(over) })
	distBase = srv.URL // put back by fakeDist
}
