package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/gateway"
)

func artifactsSandbox(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	old := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() { artifact.CloseDBs(); artifact.Dir = old })
}

// `magpie artifacts` does what Work › Artifacts does: lists them newest
// first with who made each, opens one (a version too), and deletes one
// with every version.
func TestArtifactsCommand(t *testing.T) {
	artifactsSandbox(t)
	var opened []string
	old := openArtifact
	openArtifact = func(u string) error { opened = append(opened, u); return nil }
	t.Cleanup(func() { openArtifact = old })

	run := func(args ...string) (string, error) {
		var b bytes.Buffer
		err := artifactsTo(&b, args, time.Now())
		return b.String(), err
	}
	if out, err := run(); err != nil || !strings.Contains(out, "Nothing published yet") {
		t.Fatalf("empty list: %q %v", out, err)
	}
	a, err := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Q3 report</title>"), Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := artifact.PublishPage(artifact.Publish{ID: a.ID, Page: []byte("<title>Q3 report</title>2"), Agent: "codex"}); err != nil {
		t.Fatal(err)
	}
	b, _ := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Old one</title>"), Agent: "some-agent"})

	out, err := run()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Q3 report  Codex · just now · 2 versions") || !strings.Contains(out, "/a/"+a.ID+"/") ||
		!strings.Contains(out, "Old one  some-agent") {
		t.Fatalf("list:\n%s", out)
	}
	var rows []struct {
		ID       string `json:"id"`
		Versions []struct {
			N   int    `json:"n"`
			URL string `json:"url"`
		} `json:"versions"`
	}
	out, _ = run("--json")
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("--json: %v\n%s", err, out)
	}
	if rows[0].ID != b.ID || len(rows[1].Versions) != 2 || rows[1].Versions[0].N != 2 || !strings.HasSuffix(rows[1].Versions[1].URL, "/a/"+a.ID+"@1/") {
		t.Fatalf("--json rows: %+v", rows)
	}

	if _, err := run("open", a.ID+"@1"); err != nil || len(opened) != 1 || !strings.HasSuffix(opened[0], "/a/"+a.ID+"@1/") {
		t.Fatalf("open @1: %v %v", err, opened)
	}
	if _, err := run("open", a.ID+"@3"); err == nil || len(opened) != 1 {
		t.Fatalf("a version it hasn't opened: %v %v", err, opened)
	}
	for _, bad := range [][]string{{"open"}, {"open", "nope"}, {"delete", a.ID + "@1"}, {"--help-me"}} {
		if _, err := run(bad...); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}
	if _, err := artifact.Get(a.ID); err != nil {
		t.Fatalf("a refused delete deleted it: %v", err)
	}
	if out, err := run("delete", "http://127.0.0.1:3425/a/"+a.ID+"/"); err != nil || !strings.Contains(out, "2 versions") {
		t.Fatalf("delete by address: %q %v", out, err)
	}
	if _, err := artifact.Get(a.ID); err == nil {
		t.Fatal("still there after delete")
	}
	if _, err := run("delete", a.ID); err == nil {
		t.Fatal("deleted what was gone")
	}
}

// `magpie artifacts share` prints the link the list then shows, and
// unshare takes it down; neither takes a version.
// `magpie artifacts` lists them at MAGPIE_WEB_URL, else MAGPIE_PUBLIC_URL,
// as given, as magpie web's answers to agents do (#8014: in a container
// it listed http://127.0.0.1:3425), and at this computer's address
// without either. open opens this computer's browser, at this computer's.
func TestArtifactsCommandListsThePublicAddress(t *testing.T) {
	artifactsSandbox(t)
	t.Setenv("LAZYCAT_APP_DOMAIN", "")
	var opened []string
	old := openArtifact
	openArtifact = func(u string) error { opened = append(opened, u); return nil }
	t.Cleanup(func() { openArtifact = old })
	a, err := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Q3</title>"), Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ public, web, at string }{
		{"https://123.abc:666/magpie/", "", "https://123.abc:666/magpie"},
		{"https://123.abc:666", "", "https://123.abc:666"},
		{"https://123.abc:666", "https://page.example:667", "https://page.example:667"},
		{"", "", gateway.URL()},
	} {
		t.Setenv("MAGPIE_PUBLIC_URL", c.public)
		t.Setenv("MAGPIE_WEB_URL", c.web)
		var b bytes.Buffer
		if err := artifactsTo(&b, nil, time.Now()); err != nil || !strings.Contains(b.String(), "\n  "+c.at+"/a/"+a.ID+"/\n") {
			t.Errorf("%q %q: list %q %v", c.public, c.web, b.String(), err)
		}
		b.Reset()
		var rows []struct {
			URL      string
			Versions []struct{ URL string }
		}
		if err := artifactsTo(&b, []string{"--json"}, time.Now()); err != nil || json.Unmarshal(b.Bytes(), &rows) != nil || len(rows) != 1 ||
			rows[0].URL != c.at+"/a/"+a.ID+"/" || rows[0].Versions[0].URL != c.at+"/a/"+a.ID+"@1/" {
			t.Errorf("%q %q: --json %s %v", c.public, c.web, b.String(), err)
		}
		b.Reset()
		opened = nil
		if err := artifactsTo(&b, []string{"open", a.ID}, time.Now()); err != nil || len(opened) != 1 || opened[0] != gateway.URL()+"/a/"+a.ID+"/" {
			t.Errorf("%q %q: open %v %v", c.public, c.web, opened, err)
		}
	}
}

func TestArtifactsShareCommand(t *testing.T) {
	artifactsSandbox(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/owner") {
			w.Write([]byte(`{"code":"c0de","url":"https://magpieusercontent.com/a/abcdefghijklmnop#owner=c0de"}`))
			return
		}
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"id":"abcdefghijklmnop","url":"https://magpieusercontent.com/a/abcdefghijklmnop","token":"tok","version":1}`))
			return
		}
		w.Write([]byte(`{"deleted":true}`))
	}))
	t.Cleanup(site.Close)
	t.Setenv("MAGPIE_SHARE_SITE", site.URL)
	run := func(args ...string) (string, error) {
		var b bytes.Buffer
		err := artifactsTo(&b, args, time.Now())
		return b.String(), err
	}
	a, _ := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Plan</title>")})
	const link = "https://magpieusercontent.com/a/abcdefghijklmnop"
	if _, err := run("unshare", a.ID); err == nil {
		t.Fatal("unshared one never shared")
	}
	var opened []string
	was := openArtifact
	openArtifact = func(u string) error { opened = append(opened, u); return nil }
	t.Cleanup(func() { openArtifact = was })
	if _, err := run("open-shared", a.ID); err == nil || !strings.Contains(err.Error(), "isn't shared") || len(opened) != 0 {
		t.Fatalf("open-shared, not shared: %v %v", err, opened)
	}
	if _, err := run("share", a.ID+"@1"); err == nil {
		t.Fatal("shared a version")
	}
	if out, err := run("share", a.ID); err != nil || !strings.Contains(out, link) {
		t.Fatalf("share: %q %v", out, err)
	}
	if out, err := run("open-shared", a.ID); err != nil || !strings.Contains(out, "as its owner") || len(opened) != 1 || opened[0] != link+"#owner=c0de" {
		t.Fatalf("open-shared: %q %v %v", out, err, opened)
	}
	if out, _ := run(); !strings.Contains(out, "shared: "+link) {
		t.Fatalf("list:\n%s", out)
	}
	if out, _ := run("--json"); !strings.Contains(out, `"shared": "`+link+`"`) {
		t.Fatalf("--json:\n%s", out)
	}
	if out, err := run("unshare", a.ID); err != nil || !strings.Contains(out, "isn't shared any more") {
		t.Fatalf("unshare: %q %v", out, err)
	}
	if out, _ := run(); strings.Contains(out, "shared:") {
		t.Fatalf("still listed as shared:\n%s", out)
	}
}

// share --lan and unshare --lan are the window's share on the local
// network, apart from the link on usemagpie.ai.
func TestArtifactsLANCommand(t *testing.T) {
	artifactsSandbox(t)
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := artifactsTo(&out, args, time.Now())
		return out.String(), err
	}
	a, err := artifact.PublishPage(artifact.Publish{Title: "Plan", Page: []byte("<!doctype html><p>one")})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := run("unshare", a.ID, "--lan"); err == nil {
		t.Fatalf("stopped one that isn't shared: %q", out)
	}
	for _, args := range [][]string{{"share", "--lan"}, {"share", a.ID + "@1", "--lan"}, {"delete", a.ID, "--lan"}, {"share", a.ID, "--lna"}} {
		if out, err := run(args...); err == nil {
			t.Fatalf("%v: %q", args, out)
		}
	}
	if l, err := artifact.LANShared(a.ID); err != nil || l != nil {
		t.Fatal("shared by a command that was refused", l, err)
	}
	if why := artifact.LANCant(); why != "" {
		if out, err := run("share", a.ID, "--lan"); err == nil {
			t.Fatalf("shared where it can't be (%s): %q", why, out)
		}
		return
	}
	// no gateway serves in this test, and it says so
	if out, err := run("share", a.ID, "--lan"); err != nil || !strings.Contains(out, "on the local network") || !strings.Contains(out, "gateway is running") {
		t.Fatalf("share --lan: %q %v", out, err)
	}
	if sh, err := artifact.Shared(a.ID); err != nil || sh != nil {
		t.Fatalf("share --lan shared it on usemagpie.ai: %+v %v", sh, err)
	}
	// shared on another network than the one it is on now, it has a new link
	lan := filepath.Join(artifact.Dir(), a.ID, "lan.json")
	b, err := os.ReadFile(lan)
	there := regexp.MustCompile(`"nets": ?\[[^\]]*\]`).ReplaceAll(b, []byte(`"nets":["192.0.2.0/24"]`))
	if err != nil || bytes.Equal(there, b) {
		t.Fatalf("lan.json: %s %v", b, err)
	}
	if err := os.WriteFile(lan, there, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := run("share", a.ID, "--lan"); err != nil || !strings.Contains(out, "it was shared on another network") {
		t.Fatalf("share --lan on another network: %q %v", out, err)
	}
	if out, err := run("share", a.ID, "--lan"); err != nil || strings.Contains(out, "another network") {
		t.Fatalf("share --lan again: %q %v", out, err)
	}
	if out, _ := run(); !strings.Contains(out, "shared on the local network") {
		t.Fatalf("list:\n%s", out)
	}
	if out, _ := run("--json"); !strings.Contains(out, `"lan": true`) {
		t.Fatalf("--json:\n%s", out)
	}
	if out, err := run("unshare", a.ID); err == nil || !strings.Contains(err.Error(), "--lan") {
		t.Fatalf("unshare of one on the local network only: %q %v", out, err)
	}
	if out, err := run("unshare", "--lan", a.ID); err != nil || !strings.Contains(out, "isn't shared on the local network any more") {
		t.Fatalf("unshare --lan: %q %v", out, err)
	}
	if out, _ := run(); strings.Contains(out, "local network") {
		t.Fatalf("still listed as shared:\n%s", out)
	}
}

// An import says when the page's server code stayed with its author, and
// only then.
func TestArtifactsImportCommand(t *testing.T) {
	artifactsSandbox(t)
	caps := map[string]any{"db": map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"title": "Plan", "version": 1, "capabilities": caps,
			"files": []map[string]string{{"path": artifact.Page, "contentBase64": base64.StdEncoding.EncodeToString([]byte("<!doctype html><p>one"))}}})
	}))
	defer srv.Close()
	for _, stayed := range []bool{false, true} {
		if stayed {
			caps["server"] = map[string]any{"entry": "_server.js"}
		}
		var out bytes.Buffer
		if err := artifactsTo(&out, []string{"import", srv.URL + "/a/abcdefghijklmnop"}, time.Now()); err != nil {
			t.Fatal(err)
		}
		if got := out.String(); !strings.Contains(got, "✓ imported Plan") || strings.Contains(got, artifact.CodeStays+"\n") != stayed {
			t.Errorf("its code stayed %v: %q", stayed, got)
		}
	}
}
