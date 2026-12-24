package plugin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// npm's human check answers 200 with a page that isn't the package's entry
// (River_WLan on X: "unexpected end of JSON input", no README). The copy the
// community repo keeps comes first, and npm is not asked when it has one.
func TestReadmeFromTheKeptCopyBeforeNPM(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var npm atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/npm/"):
			npm.Add(1) // the human check: 200 and nothing a package page holds
		case r.URL.Path == "/copy/rsshub-plugin":
			_, _ = w.Write([]byte("# kept copy"))
		case r.URL.Path == "/copy/@sc/scoped":
			_, _ = w.Write([]byte("# scoped copy"))
		case r.URL.Path == "/copy/github/o/r":
			_, _ = w.Write([]byte("# repo copy"))
		case r.URL.Path == "/copy/portal":
			_, _ = w.Write([]byte("<!DOCTYPE html><title>sign in</title>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	a, b := npmRegistry, readmeBases
	npmRegistry, readmeBases = srv.URL+"/npm", []string{srv.URL + "/copy/%s"}
	defer func() { npmRegistry, readmeBases = a, b }()
	ctx := context.Background()

	for name, want := range map[string]string{"rsshub-plugin": "# kept copy", "@sc/scoped": "# scoped copy", "github:o/r": "# repo copy"} {
		p, err := Readme(ctx, name)
		if err != nil || p.Readme != want {
			t.Errorf("%s: %q, %v; want %q", name, p.Readme, err, want)
		}
	}
	if n := npm.Load(); n != 0 {
		t.Errorf("npm was asked %d times though the kept copy had the README", n)
	}
	// no copy (or a portal's page in its place): npm is asked, and its
	// human check reads as one, not as "unexpected end of JSON input"
	for _, name := range []string{"portal", "nocopy"} {
		_, err := Readme(ctx, name)
		if err == nil || strings.Contains(err.Error(), "unexpected end") || !strings.Contains(err.Error(), "human check") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if npm.Load() != 2 {
		t.Errorf("npm asked %d times, want 2", npm.Load())
	}
}

// A copy that doesn't answer holds the page for readmeCacheWait, not
// longer; npm is asked after it.
func TestKeptCopyThatHangsDoesNotHoldThePage(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/copy/") {
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		_, _ = w.Write([]byte(`{"readme":"# from npm"}`))
	}))
	defer srv.Close()
	defer close(release)
	a, b, c := npmRegistry, readmeBases, readmeCacheWait
	npmRegistry, readmeBases, readmeCacheWait = srv.URL+"/npm", []string{srv.URL + "/copy/%s"}, 100*time.Millisecond
	defer func() { npmRegistry, readmeBases, readmeCacheWait = a, b, c }()
	p, err := Readme(context.Background(), "slow-copy")
	if err != nil || p.Readme != "# from npm" {
		t.Fatalf("%q, %v", p.Readme, err)
	}
}

// The kept copy's addresses share one wait: a first one that never answers
// doesn't keep the second, which has the README, from being asked, and
// many that never answer leave npm the page's time.
func TestDeadCopiesLeaveTheOthersTheirTime(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/dead/"):
			<-r.Context().Done()
		case strings.HasPrefix(r.URL.Path, "/copy/"):
			_, _ = w.Write([]byte("# kept copy"))
		default:
			_, _ = w.Write([]byte(`{"readme":"# from npm"}`))
		}
	}))
	t.Cleanup(srv.Close)
	a, b, c, d := npmRegistry, readmeBases, readmeCacheWait, readmeNextAfter
	t.Cleanup(func() { npmRegistry, readmeBases, readmeCacheWait, readmeNextAfter = a, b, c, d })
	npmRegistry, readmeNextAfter = srv.URL+"/npm", time.Millisecond

	readmeBases, readmeCacheWait = []string{srv.URL + "/dead/%s", srv.URL + "/copy/%s"}, time.Hour
	if p, err := Readme(context.Background(), "first-dead"); err != nil || p.Readme != "# kept copy" {
		t.Errorf("the second address has it: %q, %v", p.Readme, err)
	}
	// 40 half seconds, one after another, are more than the page has
	readmeBases, readmeCacheWait = slices.Repeat([]string{srv.URL + "/dead/%s"}, 40), 500*time.Millisecond
	if p, err := Readme(context.Background(), "all-dead"); err != nil || p.Readme != "# from npm" {
		t.Errorf("npm has it: %q, %v", p.Readme, err)
	}
}

// An npm that never answers uses up the page's time, not the dist
// branch's: the README packed there is shown.
func TestSilentNPMLeavesTheDistReadmeItsTime(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	fakeDist(t, map[string][]string{distOnly: {"0.1.0"}}, false)
	fakeNPM(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	b, w, d := readmeBases, readmeWait, readmeDistWait
	t.Cleanup(func() { readmeBases, readmeWait, readmeDistWait = b, w, d })
	readmeBases, readmeWait, readmeDistWait = nil, 50*time.Millisecond, 20*time.Second
	p, err := Readme(context.Background(), distOnly)
	if err != nil || !strings.Contains(p.Readme, "from dist") {
		t.Fatalf("%q, %v; want the dist branch's README", p.Readme, err)
	}
}

func TestReadmeKey(t *testing.T) {
	for spec, want := range map[string]string{
		"x": "x", "@a/b": "@a/b", "github:o/r": "github/o/r", "github:o/r#v1": "github/o/r",
		"https://github.com/o/r": "", "../x": "", "": "",
	} {
		if got := readmeKey(spec); got != want {
			t.Errorf("readmeKey(%q) = %q, want %q", spec, got, want)
		}
	}
}
