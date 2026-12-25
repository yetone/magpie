package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

// Work › Artifacts lists what agents published, newest first with each
// version's own address, and Delete takes one away with every version; one
// deleted already is gone as asked.
func TestArtifactsAPI(t *testing.T) {
	dir := t.TempDir()
	was := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() { artifact.CloseDBs(); artifact.Dir = was })
	a, err := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Report</title>one"), Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Plan</title>x")})
	// the report's update makes it the newest
	if _, err := artifact.PublishPage(artifact.Publish{ID: a.ID, Page: []byte("two"), Label: "fixed totals"}); err != nil {
		t.Fatal(err)
	}

	srv := webPageHandler(t, webHost{func() {}}, nil)
	list := func() []artifactJSON {
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest("GET", "/api/artifacts", nil))
		var out struct{ Artifacts []artifactJSON }
		if rw.Code != http.StatusOK || json.Unmarshal(rw.Body.Bytes(), &out) != nil {
			t.Fatalf("/api/artifacts: %d %s", rw.Code, rw.Body)
		}
		return out.Artifacts
	}
	got := list()
	if len(got) != 2 {
		t.Fatalf("listed %+v", got)
	}
	// newest first (two published in one millisecond go by id)
	if got[0].Updated.Before(got[1].Updated) {
		t.Fatalf("not newest first: %+v", got)
	}
	r := got[0]
	if r.ID != a.ID {
		r = got[1]
	}
	if r.ID != a.ID {
		t.Fatalf("no report in %+v", got)
	}
	if r.Title != "Report" || !strings.HasSuffix(r.URL, "/a/"+a.ID+"/") || len(r.Versions) != 2 {
		t.Fatalf("the report %+v", r)
	}
	if v := r.Versions[0]; v.N != 2 || v.Label != "fixed totals" || !strings.HasSuffix(v.URL, "/a/"+a.ID+"@2/") {
		t.Fatalf("newest version %+v", v)
	}
	if v := r.Versions[1]; v.N != 1 || v.Agent != "codex" || v.AgentName != "Codex" || !strings.HasSuffix(v.URL, "/a/"+a.ID+"@1/") {
		t.Fatalf("first version %+v", v)
	}

	del := func(id string) int {
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest("POST", "/api/artifacts/delete", strings.NewReader(`{"id":"`+id+`"}`)))
		return rw.Code
	}
	if c := del(a.ID); c != http.StatusOK {
		t.Fatalf("delete: %d", c)
	}
	if got := list(); len(got) != 1 || got[0].ID != b.ID {
		t.Fatalf("after delete %+v", got)
	}
	if _, err := artifact.Get(a.ID); err == nil {
		t.Fatal("the deleted artifact is still there")
	}
	if c := del(a.ID); c != http.StatusOK {
		t.Fatalf("deleting it again: %d", c)
	}
}

// The tray panel's few (?recent=N): only the N newest, in the page's
// order, with no agents' names when there are none; a count past the
// most is held to it, and one that isn't a count lists them all.
func TestArtifactsRecent(t *testing.T) {
	dir := t.TempDir()
	was := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() { artifact.CloseDBs(); artifact.Dir = was })
	srv := webPageHandler(t, webHost{func() {}}, nil)
	get := func(q string) (ids []string, agents bool) {
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest("GET", "/api/artifacts"+q, nil))
		var out struct{ Artifacts []artifactJSON }
		var keys map[string]json.RawMessage
		if rw.Code != http.StatusOK || json.Unmarshal(rw.Body.Bytes(), &out) != nil || json.Unmarshal(rw.Body.Bytes(), &keys) != nil {
			t.Fatalf("/api/artifacts%s: %d %s", q, rw.Code, rw.Body)
		}
		for _, a := range out.Artifacts {
			ids = append(ids, a.ID)
		}
		_, agents = keys["agents"]
		return ids, agents
	}
	if ids, agents := get("?recent=5"); len(ids) != 0 || agents {
		t.Fatalf("none yet: %v, agents %v", ids, agents)
	}
	if _, agents := get(""); !agents {
		t.Fatal("the page's empty list lost its agents")
	}
	n := recentMax + 3
	for i := range n {
		if _, err := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Page " + strconv.Itoa(i) + "</title>x")}); err != nil {
			t.Fatal(err)
		}
	}
	all, _ := get("")
	if len(all) != n {
		t.Fatalf("listed %d of %d", len(all), n)
	}
	for q, k := range map[string]int{"?recent=5": 5, "?recent=1": 1, "?recent=999": recentMax, "?recent=-2": n, "?recent=x": n} {
		if ids, _ := get(q); !slices.Equal(ids, all[:k]) {
			t.Errorf("%s: %v, want the newest %d %v", q, ids, k, all[:k])
		}
	}
}

// Share puts an artifact on usemagpie.ai and answers its link, which the
// list then shows; Stop sharing takes the link down and keeps the
// artifact.
func TestArtifactsShareAPI(t *testing.T) {
	dir := t.TempDir()
	was := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() { artifact.CloseDBs(); artifact.Dir = was })
	var mu sync.Mutex
	live := false
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/owner"):
			if r.Header.Get("Authorization") != "Bearer tok" {
				http.Error(w, "wrong token", http.StatusForbidden)
				return
			}
			w.Write([]byte(`{"code":"c0de","url":"https://magpieusercontent.com/a/abcdefghijklmnop#owner=c0de"}`))
		case r.Method == http.MethodPost:
			live = true
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"id":"abcdefghijklmnop","url":"https://magpieusercontent.com/a/abcdefghijklmnop","token":"tok","version":1}`))
		case r.Method == http.MethodGet:
			// its assets (none)
			w.Write([]byte(`{"blobs":[]}`))
		case r.Method == http.MethodDelete:
			live = false
			w.Write([]byte(`{"deleted":true}`))
		}
	}))
	t.Cleanup(site.Close)
	t.Setenv("MAGPIE_SHARE_SITE", site.URL)
	a, err := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Report</title>one")})
	if err != nil {
		t.Fatal(err)
	}
	srv := webPageHandler(t, webHost{func() {}}, nil)
	post := func(path, id string) *httptest.ResponseRecorder {
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest("POST", path, strings.NewReader(`{"id":"`+id+`"}`)))
		return rw
	}
	listed := func() artifactJSON {
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest("GET", "/api/artifacts", nil))
		var out struct{ Artifacts []artifactJSON }
		if json.Unmarshal(rw.Body.Bytes(), &out) != nil || len(out.Artifacts) != 1 {
			t.Fatalf("/api/artifacts: %d %s", rw.Code, rw.Body)
		}
		return out.Artifacts[0]
	}
	if r := listed(); r.Shared != "" {
		t.Fatalf("shared before sharing: %+v", r)
	}
	rw := post("/api/artifacts/share", a.ID)
	var got struct{ URL string }
	if rw.Code != http.StatusOK || json.Unmarshal(rw.Body.Bytes(), &got) != nil || got.URL != "https://magpieusercontent.com/a/abcdefghijklmnop" {
		t.Fatalf("share: %d %s", rw.Code, rw.Body)
	}
	if r := listed(); r.Shared != got.URL || r.SharedVersion != 1 {
		t.Fatalf("listed %+v", r)
	}
	// the owner opens it with a one-time code
	rw = post("/api/artifacts/owner-link", a.ID)
	if rw.Code != http.StatusOK || json.Unmarshal(rw.Body.Bytes(), &got) != nil || got.URL != "https://magpieusercontent.com/a/abcdefghijklmnop#owner=c0de" {
		t.Fatalf("owner-link: %d %s", rw.Code, rw.Body)
	}
	if rw := post("/api/artifacts/unshare", a.ID); rw.Code != http.StatusOK {
		t.Fatalf("unshare: %d %s", rw.Code, rw.Body)
	}
	mu.Lock()
	defer mu.Unlock()
	if r := listed(); r.Shared != "" || live {
		t.Fatalf("still shared: %+v, link up %v", r, live)
	}
}

// An import says whether the page's server code stayed with its author.
func TestArtifactsImport(t *testing.T) {
	dir := t.TempDir()
	was := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() { artifact.CloseDBs(); artifact.Dir = was })
	caps := map[string]any{"db": map[string]any{}}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"title": "Report", "version": 1, "capabilities": caps,
			"files": []map[string]string{{"path": artifact.Page, "contentBase64": "PHA+b25l"}}})
	}))
	t.Cleanup(site.Close)
	srv := webPageHandler(t, webHost{func() {}}, nil)
	for _, stayed := range []bool{false, true} {
		if stayed {
			caps["server"] = map[string]any{"entry": "_server.js"}
		}
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest("POST", "/api/artifacts/import", strings.NewReader(`{"url":"`+site.URL+`/a/abcdefghijklmnop"}`)))
		var got struct {
			Artifact   artifactJSON
			CodeStayed *bool
		}
		if rw.Code != http.StatusOK || json.Unmarshal(rw.Body.Bytes(), &got) != nil || got.Artifact.Title != "Report" || got.CodeStayed == nil || *got.CodeStayed != stayed {
			t.Errorf("its code stayed %v: %d %s", stayed, rw.Code, rw.Body)
		}
	}
}

// A page is shared on the local network from the list, and stopped there:
// the list says so, and only a click in magpie's own window asks for it.
func TestArtifactsLAN(t *testing.T) {
	dir := t.TempDir()
	was, contained := artifact.Dir, artifact.LANContained
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() { artifact.CloseDBs(); artifact.Dir, artifact.LANContained = was, contained })
	a, err := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Report</title>one")})
	if err != nil {
		t.Fatal(err)
	}
	srv := webPageHandler(t, webHost{func() {}}, nil)
	ask := func(method, at, body string) (int, string) {
		rw := httptest.NewRecorder()
		srv.ServeHTTP(rw, httptest.NewRequest(method, at, strings.NewReader(body)))
		return rw.Code, rw.Body.String()
	}
	state := func(more string) (st artifact.LANState) {
		t.Helper()
		n, b := ask("POST", "/api/artifacts/lan", `{"id":"`+a.ID+`"`+more+`}`)
		if n != http.StatusOK || json.Unmarshal([]byte(b), &st) != nil {
			t.Fatalf("%s: %d %s", more, n, b)
		}
		return st
	}
	artifact.LANContained = func() bool { return true }
	if st := state(""); st.On || st.Cant != "container" {
		t.Errorf("in a container: %+v", st)
	}
	if n, _ := ask("POST", "/api/artifacts/lan", `{"id":"`+a.ID+`","on":true}`); n == http.StatusOK {
		t.Error("shared from a container")
	}
	artifact.LANContained = func() bool { return false }
	if artifact.LANCant() != "" {
		t.Skip("this computer has no address on a local network")
	}
	if st := state(`,"on":true`); !st.On {
		t.Fatalf("shared: %+v", st)
	}
	l, _ := artifact.LANShared(a.ID)
	if _, b := ask("GET", "/api/artifacts", ""); !strings.Contains(b, `"lan":true`) || l == nil || strings.Contains(b, l.Token) {
		t.Errorf("the list doesn't say so, or tells the link: %.300s", b)
	}
	if st := state(`,"on":false`); st.On {
		t.Errorf("stopped: %+v", st)
	}
	if _, b := ask("GET", "/api/artifacts", ""); strings.Contains(b, `"lan":true`) {
		t.Errorf("stopped, the list: %.300s", b)
	}
	if n, _ := ask("POST", "/api/artifacts/lan", `{"id":"no-such-page","on":true}`); n == http.StatusOK {
		t.Error("a page there isn't is shared")
	}
}
