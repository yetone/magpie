package gui

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

type statsReply struct {
	sessions.Stats
	Repos  map[string]string `json:"repos"`
	Others []usage.RepoUse   `json:"others"`
}

func claudeSession(t *testing.T, id, cwd string, at time.Time, input int) {
	t.Helper()
	dir, _ := json.Marshal(cwd)
	stamp := at.UTC().Format(time.RFC3339Nano)
	p := filepath.Join(sessions.ClaudeDir(), "projects", "p", id+".jsonl")
	repotest.Put(t, p, fmt.Sprintf(`{"type":"user","sessionId":%[1]q,"cwd":%[2]s,"timestamp":%[3]q,"uuid":"u-%[1]s","message":{"role":"user","content":"hello"}}
{"type":"assistant","sessionId":%[1]q,"cwd":%[2]s,"timestamp":%[3]q,"uuid":"a-%[1]s","message":{"id":"msg_%[1]s","role":"assistant","model":"claude-opus-5-5","usage":{"input_tokens":%[4]d,"output_tokens":9},"content":[{"type":"text","text":"hi"}]}}
`, id, dir, stamp, input))
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

// The Sessions tab's answer says which repository each folder is in, one
// for its clones and worktrees, and what the other computers spent in each;
// the overview of a repository is of the sessions in all of its folders,
// that of a folder of its own alone (cheez_ai on X).
func TestSessionsByRepository(t *testing.T) {
	home := sandboxHome(t)
	src := filepath.Join(home, "src")
	app, again, tree, plain, bare := filepath.Join(src, "app"), filepath.Join(src, "again"), filepath.Join(src, "tree"), filepath.Join(src, "plain"), filepath.Join(src, "bare")
	repotest.Clone(t, app, "https://github.com/acme/app.git")
	repotest.Clone(t, again, "git@github.com:Acme/App.git") // as another clone spells it
	repotest.Worktree(t, app, tree)
	repotest.Clone(t, bare, "")
	repotest.Put(t, filepath.Join(plain, "x"), "x")
	at := time.Now().Add(-time.Minute)
	for i, d := range []string{app, again, tree, plain, bare} {
		claudeSession(t, fmt.Sprint("byrepo-", i), d, at, 1<<i)
	}
	letGo := func() {
		forgetStats()
		letGoRepos()
	}
	letGo()
	t.Cleanup(letGo)

	mux := http.NewServeMux()
	sessionRoutes(mux, nil)
	get := func(p, had string, v any) *httptest.ResponseRecorder {
		t.Helper()
		rw, r := httptest.NewRecorder(), httptest.NewRequest("GET", p, nil)
		if had != "" {
			r.Header.Set("X-Magpie-Had", had)
		}
		mux.ServeHTTP(rw, r)
		if rw.Code != 200 {
			t.Fatalf("%s: %d %s", p, rw.Code, rw.Body)
		}
		if v != nil {
			if err := json.Unmarshal(rw.Body.Bytes(), v); err != nil {
				t.Fatalf("%s: %v in %s", p, err, rw.Body)
			}
		}
		return rw
	}
	var st statsReply
	first := get("/api/sessions/stats?days=7", "", &st)
	const key = "github.com/Acme/App" // sorts first of the two spellings
	if want := map[string]string{app: key, again: key, tree: key}; !maps.Equal(st.Repos, want) {
		t.Fatalf("repositories %v, want %v", st.Repos, want)
	}
	if st.Others != nil {
		t.Fatalf("no other computer, and yet %+v", st.Others)
	}

	count := func(q url.Values) (n int, folders []string) {
		t.Helper()
		var o sessions.Overview
		q.Set("days", "7")
		get("/api/sessions/overview?"+q.Encode(), "", &o)
		for _, s := range o.Top["tokens"] {
			folders = append(folders, filepath.Base(s.Cwd))
		}
		slices.Sort(folders)
		return o.Count, folders
	}
	for _, c := range []struct {
		q    url.Values
		want []string
	}{
		{url.Values{}, []string{"again", "app", "bare", "plain", "tree"}},
		{url.Values{"repo": {"github.com/acme/app"}}, []string{"again", "app", "tree"}},
		{url.Values{"cwd": {plain}}, []string{"plain"}},
		{url.Values{"cwd": {app}}, []string{"app"}},
		{url.Values{"repo": {"github.com/acme/other"}}, nil},
	} {
		if n, got := count(c.q); n != len(c.want) || !slices.Equal(got, c.want) {
			t.Fatalf("overview of %v: %d, %v; want %v", c.q, n, got, c.want)
		}
	}

	// the same page asked again is told so, until another computer's day is in
	tag := first.Header().Get("X-Magpie-Tag")
	if rw := get("/api/sessions/stats?days=7", tag, nil); rw.Header().Get("X-Magpie-Same") != "1" {
		t.Fatal("the same answer was sent again")
	}
	if err := usage.KeepShared(usage.SharedDay{Computer: "aaaaaaaaaaaaaaaa", Name: "studio", Day: at.Format(time.DateOnly), Calls: []usage.SharedCall{
		{Record: usage.Record{Time: at, Agent: "claude", Provider: "anthropic", Model: "claude-opus-5-5", Input: 500, Status: 200}, Repo: "github.com/acme/app"},
		{Record: usage.Record{Time: at, Agent: "claude", Provider: "anthropic", Model: "claude-opus-5-5", Input: 70, Status: 200}, Repo: "gitlab.com/acme/app"},
		{Record: usage.Record{Time: at, Agent: "claude", Provider: "anthropic", Model: "claude-opus-5-5", Input: 9, Status: 200}},
	}}); err != nil {
		t.Fatal(err)
	}
	st = statsReply{}
	if rw := get("/api/sessions/stats?days=7", tag, &st); rw.Header().Get("X-Magpie-Same") == "1" {
		t.Fatal("another computer's day came in, and the page was told nothing changed")
	}
	got := map[string]int{}
	for _, u := range st.Others {
		got[u.Computer+" "+u.Repo] = u.Input
	}
	if want := map[string]int{"studio " + key: 500, "studio gitlab.com/acme/app": 70}; !maps.Equal(got, want) {
		t.Fatalf("others %v, want %v", got, want)
	}
}
