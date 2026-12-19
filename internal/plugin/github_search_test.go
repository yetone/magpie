package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// searchAs answers GitHub's search over items as GitHub does: those the
// query's qualifiers keep (stars:0, stars:>0, created:A..B, both ends
// included), in the order given, a page of them; 1000 results at most,
// and a page past them is GitHub's 422.
func searchAs(t *testing.T, items []any, q url.Values) (int, []byte) {
	rest, ok := strings.CutPrefix(q.Get("q"), taggedQuery)
	if !ok {
		t.Errorf("searched %q", q.Get("q"))
		return 422, nil
	}
	num := func(v any) int {
		switch v := v.(type) {
		case float64:
			return int(v)
		case int:
			return v
		}
		return 0
	}
	keep := func(it map[string]any) bool { return true }
	for _, f := range strings.Fields(rest) {
		was := keep
		switch {
		case f == "stars:0":
			keep = func(it map[string]any) bool { return was(it) && num(it["stargazers_count"]) == 0 }
		case f == "stars:>0":
			keep = func(it map[string]any) bool { return was(it) && num(it["stargazers_count"]) > 0 }
		case strings.HasPrefix(f, "created:"):
			lo, hi, _ := strings.Cut(strings.TrimPrefix(f, "created:"), "..")
			a, err1 := time.Parse(time.RFC3339, lo)
			b, err2 := time.Parse(time.RFC3339, hi)
			if err1 != nil || err2 != nil {
				t.Errorf("created range %q", f)
				return 422, nil
			}
			keep = func(it map[string]any) bool {
				c, _ := time.Parse(time.RFC3339, fmt.Sprint(it["created_at"]))
				return was(it) && !c.Before(a) && !c.After(b)
			}
		default:
			t.Errorf("searched with %q", f)
			return 422, nil
		}
	}
	var hits []any
	for _, it := range items {
		if keep(it.(map[string]any)) {
			hits = append(hits, it)
		}
	}
	per, _ := strconv.Atoi(q.Get("per_page"))
	page, _ := strconv.Atoi(q.Get("page"))
	if per <= 0 || page <= 0 {
		t.Errorf("page %q of %q", q.Get("page"), q.Get("per_page"))
		return 422, nil
	}
	if (page-1)*per >= taggedCap {
		return 422, []byte(`{"message":"Only the first 1000 search results are available"}`)
	}
	from, to := min((page-1)*per, len(hits)), min(page*per, len(hits), taggedCap)
	b, _ := json.Marshal(map[string]any{"total_count": len(hits), "incomplete_results": false, "items": hits[from:to]})
	return 200, b
}

// manyTagged is a topic as 12-19's was, over GitHub's cap: starred
// repositories most starred first, then zero-star ones, one created an
// hour, with ours (liuarui/magpie-privacy-cn) last, past the 1000th of
// the one query.
func manyTagged(starred, zero int) []any {
	repo := func(full string, stars int, created time.Time) map[string]any {
		return map[string]any{
			"full_name": full, "html_url": "https://github.com/" + full, "stargazers_count": stars,
			"default_branch": "main", "created_at": created.Format(time.RFC3339), "pushed_at": "2026-12-18T10:00:00Z",
			"owner": map[string]any{"login": strings.Split(full, "/")[0], "avatar_url": ""},
		}
	}
	at := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	var l []any
	for i := range starred {
		l = append(l, repo(fmt.Sprintf("star%d/p", i), starred-i, at.Add(time.Duration(i)*time.Hour)))
	}
	for i := range zero - 1 {
		l = append(l, repo(fmt.Sprintf("zero%d/p", i), 0, at.Add(time.Duration(i)*time.Hour+time.Minute)))
	}
	return append(l, repo("liuarui/magpie-privacy-cn", 0, at.Add(-24*time.Hour)))
}

// bigGitHub serves search over items, and a plugin's package.json for
// the repositories in plugins (none for the rest, which the list leaves
// out). answer, when set, may answer a search itself first.
type bigGitHub struct {
	searches atomic.Int32
	mu       sync.Mutex
	queries  []string
	answer   func(w http.ResponseWriter, q url.Values) bool
}

func serveBig(t *testing.T, items []any, plugins ...string) *bigGitHub {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("MAGPIE_PLUGIN_MARKET", "")
	t.Setenv("MAGPIE_PLUGIN_CATALOG", "off")
	g := &bigGitHub{}
	has := map[string]bool{}
	for _, p := range plugins {
		has[p] = true
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search/repositories" {
			g.searches.Add(1)
			g.mu.Lock()
			g.queries = append(g.queries, r.URL.Query().Get("q")+" page "+r.URL.Query().Get("page"))
			a := g.answer
			g.mu.Unlock()
			if a != nil && a(w, r.URL.Query()) {
				return
			}
			code, b := searchAs(t, items, r.URL.Query())
			w.WriteHeader(code)
			w.Write(b)
			return
		}
		if repo, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/raw/"), "/main/package.json"); ok && has[repo] {
			fmt.Fprintf(w, `{"name":%q,"version":"1.0.0","magpie":{"middleware":"mw.js"}}`, strings.ReplaceAll(repo, "/", "-"))
			return
		}
		if repo, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/raw/"), "/main/mw.js"); ok && has[repo] {
			w.Write([]byte("export default {}"))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	api, raw, reg := githubAPI, githubRaw, npmRegistry
	githubAPI, githubRaw, npmRegistry = srv.URL, srv.URL+"/raw", srv.URL+"/npm"
	forget := func() {
		taggedMu.Lock()
		taggedL, taggedWhy = nil, nil
		taggedMu.Unlock()
		readMu.Lock()
		clear(readRepo)
		clear(readSoon)
		readMu.Unlock()
	}
	forget()
	t.Cleanup(func() { githubAPI, githubRaw, npmRegistry = api, raw, reg; forget() })
	return g
}

func repoNames(l []Tagged) []string {
	var out []string
	for _, x := range l {
		out = append(out, x.Repo)
	}
	return out
}

// liuarui on plugins#2727: with 1049 repositories tagged, the 1000 GitHub's
// search gives one query left out a zero-star repository tagged a moment
// ago. The search is asked in slices each under the cap, by stars and then
// by when the repositories were created, and every repository is in the
// list, once, the most starred first.
func TestTaggedReposPastSearchCap(t *testing.T) {
	// 1500 with no stars: stars:0 alone is over the cap, and is cut by date
	items := manyTagged(250, 1500)
	g := serveBig(t, items, "star0/p", "zero700/p", "liuarui/magpie-privacy-cn")

	l, err := TaggedRepos(context.Background())
	if err != nil {
		t.Fatalf("search past the cap: %v", err)
	}
	// the most starred first; the zero-star ones in either order
	if got := repoNames(l); len(got) != 3 || got[0] != "star0/p" || !strings.Contains(strings.Join(got, " "), "zero700/p") ||
		!strings.Contains(strings.Join(got, " "), "liuarui/magpie-privacy-cn") {
		t.Fatalf("repos %q", got)
	}
	// every query asked was one GitHub gives whole, but the first pages
	// that said a query was too big: no page asked past the 1000th
	g.mu.Lock()
	qs := append([]string(nil), g.queries...)
	g.mu.Unlock()
	for _, q := range qs {
		if p := q[strings.LastIndex(q, " ")+1:]; p != "1" {
			if n, _ := strconv.Atoi(p); (n-1)*taggedPage >= taggedCap {
				t.Errorf("asked past the cap: %s", q)
			}
		}
	}
	// what it cost: 1750 results in pages of 100 is at least 18 searches;
	// the first pages of slices that had to be cut again add a few
	if n := g.searches.Load(); n < 18 || n > 24 {
		t.Errorf("%d searches for 1750 results", n)
	}
	t.Logf("%d searches for 1750 results", g.searches.Load())
}

// 12-19's own numbers: 1053 tagged, 634 with no stars. Neither slice by
// stars is over the cap, so the search costs 1+7+5 pages, and the
// zero-star repository past the 1000th of the one query is listed.
func TestTaggedReposPastSearchCapByStars(t *testing.T) {
	items := manyTagged(419, 634)
	g := serveBig(t, items, "liuarui/magpie-privacy-cn")
	l, err := TaggedRepos(context.Background())
	if err != nil || strings.Join(repoNames(l), " ") != "liuarui/magpie-privacy-cn" {
		t.Fatalf("%v %v", err, repoNames(l))
	}
	if n := g.searches.Load(); n != 13 {
		t.Fatalf("%d searches, want 13", n)
	}
}

// A slice that doesn't answer leaves the list incomplete: every
// repository the last list had and the search didn't name stays, the
// error says the search answered in part, and it is asked again in a
// minute, not held its ten minutes. What was read of the repositories in
// that slice is kept for the next ask.
func TestTaggedReposSliceDown(t *testing.T) {
	items := manyTagged(250, 900)
	g := serveBig(t, items, "star200/p", "zero700/p", "liuarui/magpie-privacy-cn")
	ctx := context.Background()
	if l, err := TaggedRepos(ctx); err != nil || len(l) != 3 {
		t.Fatalf("first: %v %v", err, repoNames(l))
	}
	readMu.Lock()
	cached := len(readRepo)
	readMu.Unlock()

	// the starred slice down: star200/p, past the first page of the whole
	// query, isn't named by the search now, and stays as the last list
	// had it
	var down atomic.Bool
	down.Store(true)
	g.mu.Lock()
	g.answer = func(w http.ResponseWriter, q url.Values) bool {
		if down.Load() && strings.Contains(q.Get("q"), "stars:>0") {
			http.Error(w, "down", 503)
			return true
		}
		return false
	}
	g.mu.Unlock()
	taggedMu.Lock()
	taggedAt = time.Time{}
	taggedMu.Unlock()
	l, err := TaggedRepos(ctx)
	var part *taggedPartial
	if !errors.As(err, &part) || !strings.Contains(err.Error(), "503") {
		t.Fatalf("a slice down: error %v", err)
	}
	if got := strings.Join(repoNames(l), " "); got != "star200/p zero700/p liuarui/magpie-privacy-cn" {
		t.Fatalf("a slice down: %s", got)
	}
	taggedMu.Lock()
	at, why := taggedAt, taggedWhy
	taggedMu.Unlock()
	if left := taggedTTL - time.Since(at); left > time.Minute+5*time.Second || left < 30*time.Second || why == nil {
		t.Fatalf("a slice down: asked again in %s, why %v", left, why)
	}
	if b := taggedOnDisk(); len(b) != 3 {
		t.Fatalf("on disk: %d", len(b))
	}
	readMu.Lock()
	n := len(readRepo)
	readMu.Unlock()
	if n != cached {
		t.Fatalf("a slice down forgot what was read: %d of %d", n, cached)
	}

	// up again: whole, no error
	down.Store(false)
	taggedMu.Lock()
	taggedAt = time.Time{}
	taggedMu.Unlock()
	if l, err := TaggedRepos(ctx); err != nil || len(l) != 3 {
		t.Fatalf("up again: %v %v", err, repoNames(l))
	}
}

// GitHub lets 10 searches a minute through without a token, fewer than a
// refresh past the cap asks. A page refused for the rate limit waits for
// its minute and is asked once more, so the list is whole; one whose
// limit lifts past taggedLimitWait isn't waited on.
func TestTaggedReposWaitsOutSearchLimit(t *testing.T) {
	items := manyTagged(419, 634)
	g := serveBig(t, items, "liuarui/magpie-privacy-cn")
	var refused atomic.Int32
	limit := func(until time.Time) func(w http.ResponseWriter, q url.Values) bool {
		return func(w http.ResponseWriter, q url.Values) bool {
			if q.Get("page") != "3" || !strings.Contains(q.Get("q"), "stars:0") || refused.Add(1) > 1 {
				return false
			}
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(until.Unix(), 10))
			w.WriteHeader(403)
			w.Write([]byte(`{"message":"API rate limit exceeded for 127.0.0.1."}`))
			return true
		}
	}
	g.mu.Lock()
	g.answer = limit(time.Now())
	g.mu.Unlock()
	l, err := TaggedRepos(context.Background())
	if err != nil || strings.Join(repoNames(l), " ") != "liuarui/magpie-privacy-cn" || refused.Load() != 2 {
		t.Fatalf("limited once: %v %v, refused %d", err, repoNames(l), refused.Load())
	}

	// a limit an hour off: not waited on, and the list says why
	refused.Store(0)
	g.mu.Lock()
	g.answer = limit(time.Now().Add(time.Hour))
	g.mu.Unlock()
	taggedMu.Lock()
	taggedAt = time.Time{}
	taggedMu.Unlock()
	start := time.Now()
	l, err = TaggedRepos(context.Background())
	var part *taggedPartial
	if !errors.As(err, &part) || len(l) != 1 || time.Since(start) > taggedLimitWait {
		t.Fatalf("limited for an hour: %v %v", err, repoNames(l))
	}
}
