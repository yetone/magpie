package plugin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestGitHubDate(t *testing.T) {
	const sha = "0123456789012345678901234567890123456789"
	const sha256 = "be590a09a38e4dfe0a645c6c74b9eb389852c06c45aa8cd1d3b61a898f171ce6"
	const stamp = "2026-10-03T12:00:00Z"
	for _, tc := range []struct {
		name, ref string
		replies   map[string]string
		want      string
	}{
		{"latest release", "", map[string]string{"/releases/latest": `{"published_at":"` + stamp + `"}`}, stamp},
		{"pinned release", "v1.0.0", map[string]string{"/releases/tags/v1.0.0": `{"published_at":"` + stamp + `"}`}, stamp},
		{"annotated tag", "v1.0.0", map[string]string{"/git/ref/tags/v1.0.0": `{"object":{"type":"tag","sha":"` + sha + `"}}`, "/git/tags/" + sha: `{"tagger":{"date":"` + stamp + `"}}`}, stamp},
		{"lightweight tag", "", map[string]string{"/tags?per_page=1": `[{"name":"v1.0.0"}]`, "/git/ref/tags/v1.0.0": `{"object":{"type":"commit","sha":"` + sha + `"}}`, "/git/commits/" + sha: `{"committer":{"date":"` + stamp + `"}}`}, stamp},
		{"no release or tag", "", map[string]string{"/tags?per_page=1": `[]`}, ""},
		{"pinned ref never takes latest", "old", map[string]string{"/releases/latest": `{"published_at":"` + stamp + `"}`}, ""},
		{"pinned branch keeps fallback", "main", map[string]string{"/releases/latest": `{"published_at":"` + stamp + `"}`, "/tags?per_page=1": `[{"name":"v1.0.0"}]`}, ""},
		{"pinned commit keeps fallback", sha, map[string]string{"/releases/latest": `{"published_at":"` + stamp + `"}`, "/tags?per_page=1": `[{"name":"v1.0.0"}]`}, ""},
		{"pinned lightweight tag", "v1.0.0", map[string]string{"/git/ref/tags/v1.0.0": `{"object":{"type":"commit","sha":"` + sha + `"}}`, "/git/commits/" + sha: `{"committer":{"date":"` + stamp + `"}}`}, stamp},
		{"annotated tag without date", "v1.0.0", map[string]string{"/git/ref/tags/v1.0.0": `{"object":{"type":"tag","sha":"` + sha + `"}}`, "/git/tags/" + sha: `{"object":{"type":"commit","sha":"` + sha + `"}}`, "/git/commits/" + sha: `{"committer":{"date":"` + stamp + `"}}`}, stamp},
		{"malformed release", "", map[string]string{"/releases/latest": `not json`}, ""},
		// a SHA-256 repository's tag and commit (#9159): 64 hex digits
		{"SHA-256 annotated tag", "v1.0.0", map[string]string{"/git/ref/tags/v1.0.0": `{"object":{"type":"tag","sha":"` + sha256 + `"}}`, "/git/tags/" + sha256: `{"object":{"type":"commit","sha":"` + sha256 + `"}}`, "/git/commits/" + sha256: `{"committer":{"date":"` + stamp + `"}}`}, stamp},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if body, ok := tc.replies[r.URL.RequestURI()[len("/repos/example/plugin"):]]; ok {
					w.Write([]byte(body))
					return
				}
				http.NotFound(w, r)
			}))
			defer server.Close()
			old := githubAPI
			githubAPI = server.URL
			defer func() { githubAPI = old }()
			spec := "github:example/plugin"
			if tc.ref != "" {
				spec += "#" + tc.ref
			}
			got := githubDate(context.Background(), spec)
			if tc.want == "" {
				if !got.IsZero() {
					t.Fatalf("unexpected date: %v", got)
				}
				return
			}
			want, _ := time.Parse(time.RFC3339, tc.want)
			if !got.Equal(want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
}

type githubDateRoundTrip func(*http.Request) (*http.Response, error)

func (f githubDateRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Every metadata request consumes the same optional budget, rather than
// giving each fallback another four seconds before the README can show
func TestGitHubDateSharesOneDeadline(t *testing.T) {
	api, client := githubAPI, http.DefaultClient
	githubAPI = "https://github-date.test"
	t.Cleanup(func() { githubAPI, http.DefaultClient = api, client })
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var paths []string
		http.DefaultClient = &http.Client{Transport: githubDateRoundTrip(func(r *http.Request) (*http.Response, error) {
			paths = append(paths, r.URL.Path)
			if deadline, ok := r.Context().Deadline(); !ok || !deadline.Equal(start.Add(4*time.Second)) {
				t.Errorf("metadata request %s has deadline %v, want the shared four-second budget", r.URL.Path, deadline)
			}
			status, body := http.StatusOK, ""
			switch r.URL.Path {
			case "/repos/example/plugin/releases/latest":
				status = http.StatusNotFound
			case "/repos/example/plugin/tags":
				body = `[{"name":"v1"}]`
			case "/repos/example/plugin/git/ref/tags/v1":
				body = `{"object":{"type":"commit","sha":"0123456789012345678901234567890123456789"}}`
			default:
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			time.Sleep(time.Second)
			return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		})}
		if got := githubDate(context.Background(), "github:example/plugin"); !got.IsZero() {
			t.Errorf("a timed-out optional lookup returned a date: %v", got)
		}
		if len(paths) != 4 || time.Since(start) != 4*time.Second {
			t.Errorf("metadata lookup used %d requests and %v, want four requests within one four-second budget", len(paths), time.Since(start))
		}
	})
}

// forgetGitHubDates drops the dates githubDateKept keeps, now and when
// the test ends.
func forgetGitHubDates(t *testing.T) {
	forget := func() {
		githubDates.Lock()
		githubDates.m = nil
		githubDates.Unlock()
	}
	forget()
	t.Cleanup(forget)
}

func TestGitHubReadmeDatePrefersReleaseAndKeepsFallback(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MAGPIE_PLUGIN_CATALOG", "off")
	forgetGitHubDates(t)
	var releases atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/example/plugin/releases/tags/v1":
			releases.Add(1)
			w.Write([]byte(`{"published_at":"2026-10-03T12:00:00Z"}`))
		case "/raw/example/plugin/HEAD/README.md":
			w.Write([]byte("# Remote README"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	api, raw := githubAPI, githubRaw
	githubAPI, githubRaw = server.URL, server.URL+"/raw"
	defer func() { githubAPI, githubRaw = api, raw }()
	spec := "github:example/plugin#v1"
	p, err := Readme(context.Background(), spec)
	if err != nil || p.Updated.Format(time.RFC3339) != "2026-10-03T12:00:00Z" {
		t.Fatalf("uninstalled: %+v, %v", p, err)
	}
	if err := os.MkdirAll(Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(Dir(), "package.json"), []byte(`{"dependencies":{"example-plugin":"github:example/plugin#v1"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	dir := Target(spec)
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "README.md")
	if err := os.WriteFile(file, []byte("# Installed README"), 0600); err != nil {
		t.Fatal(err)
	}
	fallback := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(file, fallback, fallback); err != nil {
		t.Fatal(err)
	}
	p, err = Readme(context.Background(), spec)
	if err != nil || p.Readme != "# Installed README" || p.Updated.Format(time.RFC3339) != "2026-10-03T12:00:00Z" {
		t.Fatalf("installed: %+v, %v", p, err)
	}
	// the date found for the page before installing is kept: GitHub is
	// asked once for the two
	if n := releases.Load(); n != 1 {
		t.Fatalf("GitHub was asked for the release %d times, want once", n)
	}
	// No release (or API access) must keep the installed README's date.
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden, http.StatusServiceUnavailable, http.StatusOK} {
		failed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
		githubAPI = failed.URL
		p, err = Readme(context.Background(), spec)
		failed.Close()
		if err != nil || !p.Updated.Equal(fallback) {
			t.Fatalf("fallback at %d: %+v, %v", status, p, err)
		}
	}
	// a lookup given up on keeps the README's date, and is not kept: the
	// next page asks again
	forgetGitHubDates(t)
	githubAPI = server.URL
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	p, err = Readme(canceled, spec)
	if err != nil || p.Readme != "# Installed README" || !p.Updated.Equal(fallback) {
		t.Fatalf("canceled metadata lookup: %+v, %v", p, err)
	}
	p, err = Readme(context.Background(), spec)
	if err != nil || p.Updated.Format(time.RFC3339) != "2026-10-03T12:00:00Z" {
		t.Fatalf("after a canceled lookup: %+v, %v", p, err)
	}
}

// Cached and translated README paths take the same optional date as the
// default README, whether the plugin is installed or is still in Discover
func TestGitHubReadmeDateOnCachedAndLocalizedPaths(t *testing.T) {
	forgetGitHubDates(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	const stamp = "2025-09-01T00:00:00Z"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cache":
			w.Write([]byte("# Kept README"))
		case "/repos/example/plugin/releases/tags/v1":
			w.Write([]byte(`{"published_at":"` + stamp + `"}`))
		case "/repos/example/plugin/contents":
			w.Write([]byte(`[{"name":"README.md","type":"file"},{"name":"README_zh.md","type":"file"}]`))
		case "/raw/example/plugin/HEAD/README_zh.md":
			w.Write([]byte("# 仓库中文"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	api, raw, bases := githubAPI, githubRaw, readmeBases
	githubAPI, githubRaw, readmeBases = server.URL, server.URL+"/raw", []string{server.URL + "/cache?name=%s"}
	t.Cleanup(func() { githubAPI, githubRaw, readmeBases = api, raw, bases })
	spec := "github:example/plugin#v1"
	check := func(want string) {
		t.Helper()
		p, err := ReadmeIn(context.Background(), spec, "zh-CN")
		if err != nil || p.Readme != want || p.Updated.Format(time.RFC3339) != stamp {
			t.Fatalf("README %q with release date: %+v, %v", want, p, err)
		}
	}
	t.Setenv("MAGPIE_PLUGIN_CATALOG", "")
	check("# Kept README")
	t.Setenv("MAGPIE_PLUGIN_CATALOG", "off")
	check("# 仓库中文")
	if err := os.MkdirAll(Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(Dir(), "package.json"), []byte(`{"dependencies":{"example-plugin":"github:example/plugin#v1"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(Target(spec), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(Target(spec), "README_zh.md"), []byte("# 本地中文"), 0600); err != nil {
		t.Fatal(err)
	}
	check("# 本地中文")
}

// A GitHub metadata preference never changes another source's date, even
// when the registry or folder is successfully read through the same API
func TestReadmeDateKeepsNPMAndLocalSources(t *testing.T) {
	forgetGitHubDates(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MAGPIE_PLUGIN_CATALOG", "off")
	const stamp = "2024-01-02T03:04:05Z"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/example-plugin" {
			t.Errorf("a non-GitHub README asked for metadata: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"readme":"# npm README","time":{"modified":"` + stamp + `"}}`))
	}))
	t.Cleanup(server.Close)
	api, registry := githubAPI, npmRegistry
	githubAPI, npmRegistry = server.URL, server.URL
	t.Cleanup(func() { githubAPI, npmRegistry = api, registry })
	p, err := Readme(context.Background(), "example-plugin")
	if err != nil || p.Readme != "# npm README" || p.Updated.Format(time.RFC3339) != stamp {
		t.Fatalf("npm's date: %+v, %v", p, err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "README.md")
	if err := os.WriteFile(file, []byte("# local README"), 0600); err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, at, at); err != nil {
		t.Fatal(err)
	}
	p, err = Readme(context.Background(), dir)
	if err != nil || p.Readme != "# local README" || !p.Updated.Equal(at) {
		t.Fatalf("local file's date: %+v, %v", p, err)
	}
}
