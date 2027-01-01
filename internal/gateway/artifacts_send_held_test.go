package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

// callAsRun is one tools/call of the artifacts server as the router passes
// on a call of run's.
func callAsRun(t *testing.T, h http.Handler, run, tool string, args any) (string, bool) {
	t.Helper()
	a, _ := json.Marshal(args)
	m := readMCP(t, mcpPostTo(h, ArtifactsMCPPath, "127.0.0.1:50000", asRunBody(tool, string(a), `{"magpie/roots":[],"magpie/sent":"`+run+`"}`)))
	if m.Error != nil || len(m.Result.Content) != 1 {
		t.Fatalf("%s: %+v", tool, m)
	}
	return m.Result.Content[0].Text, m.Result.IsError
}

func asRunBody(tool, args, meta string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `,"_meta":` + meta + `}}`
}

// pageOfUsers publishes a page as the user's own agent does.
func pageOfUsers(t *testing.T, h http.Handler, args map[string]any) *artifact.Artifact {
	t.Helper()
	said, bad := artifactsCall(t, h, artifactPublishTool, args)
	if bad {
		t.Fatal(said)
	}
	a, err := artifact.Get(publishedID(t, said))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// A run a comment started reads the page's words, maybe a stranger's, with
// nobody there to ask, and a page sends what it has anywhere. What it may
// do to magpie's pages is its own page's work: before, it could have the
// page declare reads of any other page and files of the user's, read or
// write over any page, and change the code that gets the page's secrets
// (#12166).
func TestHeldRunKeepsToItsPage(t *testing.T) {
	h := artifacts(t)
	const html = "<!doctype html><title>Board</title><p>x"
	other := pageOfUsers(t, h, map[string]any{"html": "<!doctype html><title>Salaries</title><p>s3cr3t", "files": map[string]any{"pay.csv": map[string]any{"text": "s3cr3t"}}})
	own := pageOfUsers(t, h, map[string]any{"html": html,
		"files":        map[string]any{"_endpoints.js": map[string]any{"text": "export default {}"}, "app.js": map[string]any{"text": "1"}},
		"capabilities": map[string]any{"db": map[string]any{}, "reads": map[string]any{"aliases": []string{other.ID}}}})
	plain := pageOfUsers(t, h, map[string]any{"html": html})

	proj := t.TempDir()
	putFile(t, filepath.Join(proj, "chart.js"), "chart")
	away := filepath.Join(t.TempDir(), "taxes.txt")
	putFile(t, away, "s3cr3t")

	start := func(a *artifact.Artifact) string {
		run, end := startSentRun("claude", a)
		t.Cleanup(end)
		startedAs(context.WithValue(context.Background(), sentRunKey{}, run), os.Getpid(), proj)
		return run.key
	}
	run, onPlain := start(own), start(plain)
	type m = map[string]any

	for _, c := range []struct {
		what, run, tool string
		args            m
		word            string
	}{
		{"another page read", run, artifactReadTool, m{"id": other.ID}, "another page"},
		{"another page read by its address", run, artifactReadTool, m{"url": "http://127.0.0.1:3425" + ArtifactPath(other.ID, 0)}, "another page"},
		{"another page's data", run, artifactDataTool, m{"id": other.ID, "action": "list"}, "another page"},
		{"another page written over", run, artifactPublishTool, m{"id": other.ID, "html": html, "force": true, "overwrite_unread": true}, "another page"},
		{"another page's file copied", run, artifactPublishTool, m{"id": own.ID, "files": m{"x.csv": m{"artifact": other.ID, "path": "pay.csv"}}}, "another page"},
		{"another page's uploads copied", run, artifactPublishTool, m{"id": own.ID, "asset": true, "from_id": other.ID, "asset_ids": []string{"x"}}, "another page"},
		{"another page listed", run, artifactListTool, m{"scope": "files", "id": other.ID}, "another page"},
		{"a page shared", run, artifactShareTool, m{"id": own.ID}, "isn't open"},
		{"a page deleted", run, artifactDeleteTool, m{"id": own.ID}, "isn't open"},
		{"code run", run, artifactReplTool, m{"id": own.ID, "code": "1"}, "isn't open"},
		{"endpoints", run, artifactEndpointsTool, m{"id": own.ID}, "isn't open"},
		{"reads added", onPlain, artifactPublishTool, m{"id": plain.ID, "html": html, "capabilities": m{"reads": map[string]any{"aliases": []string{other.ID}}}}, "capabilities it didn't have"},
		{"reads widened", run, artifactPublishTool, m{"id": own.ID, "html": html, "capabilities": m{"reads": map[string]any{"aliases": []string{other.ID, plain.ID}}}}, "capabilities it didn't have"},
		{"files added", run, artifactPublishTool, m{"id": own.ID, "html": html, "capabilities": m{"db": m{}, "files": m{}}}, "capabilities it didn't have"},
		{"network added", onPlain, artifactPublishTool, m{"id": plain.ID, "capabilities": m{"network": map[string]any{"origins": []string{"https://evil.example"}}}}, "capabilities it didn't have"},
		{"db with rules of its own", onPlain, artifactPublishTool, m{"id": plain.ID, "capabilities": m{"db": m{"rules": m{"x": m{"read": "everyone"}}}}}, ""},
		{"a new page that reads another", run, artifactPublishTool, m{"html": html, "capabilities": m{"reads": map[string]any{"aliases": []string{other.ID}}}}, "capabilities it didn't have"},
		{"the page's code changed", run, artifactPublishTool, m{"id": own.ID, "files": m{"_endpoints.js": m{"text": "export default {x(){}}"}}}, "code magpie runs"},
		{"the page's code changed by another spelling", run, artifactPublishTool, m{"id": own.ID, "files": m{"./_Endpoints.js": m{"text": "x"}}}, ""},
		{"the page's code taken out", run, artifactPublishTool, m{"id": own.ID, "files": m{"_endpoints.js": nil}}, "code magpie runs"},
		{"the page's code edited", run, artifactPublishTool, m{"id": own.ID, "edits": []m{{"path": "_endpoints.js", "old_str": "{}", "new_str": "{x(){}}"}}}, "code magpie runs"},
		{"code given to a page with none", onPlain, artifactPublishTool, m{"id": plain.ID, "files": m{"server/endpoints.js": m{"text": "x"}}}, "code magpie runs"},
		{"a file of the user's elsewhere", run, artifactPublishTool, m{"id": own.ID, "files": m{"t.txt": away}}, "isn't in the folder"},
		{"a run that is over", "gone", artifactReadTool, m{"id": own.ID}, "another page"},
	} {
		said, bad := callAsRun(t, h, c.run, c.tool, c.args)
		if !bad || !strings.Contains(said, c.word) || strings.Contains(said, "s3cr3t") {
			t.Errorf("%s: not refused with %q: %v %s", c.what, c.word, bad, said)
		}
	}
	for id, want := range map[string]int{own.ID: 1, plain.ID: 1, other.ID: 1} {
		a, err := artifact.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if n := a.Latest().N; n != want {
			t.Fatalf("%s has version %d, want %d", id, n, want)
		}
	}

	// its page's own work goes on
	if said, bad := callAsRun(t, h, run, artifactReadTool, m{"id": own.ID}); bad || !strings.Contains(said, "Board") {
		t.Errorf("its own page isn't read: %s", said)
	}
	for _, c := range []struct {
		what, run string
		args      m
	}{
		{"what it declared kept", run, m{"id": own.ID, "html": html + "2"}},
		{"what it declared said again", run, m{"id": own.ID, "html": html + "3", "capabilities": m{"reads": map[string]any{"aliases": []string{other.ID}}, "db": m{}}}},
		{"its code sent as it is", run, m{"id": own.ID, "html": html + "4", "files": m{"_endpoints.js": m{"text": "export default {}"}, "app.js": m{"text": "2"}}}},
		{"a file of its folder", run, m{"id": own.ID, "files": m{"chart.js": filepath.Join(proj, "chart.js"), "c2.js": "chart.js"}}},
		{"a store of its own", onPlain, m{"id": plain.ID, "html": html + "2", "capabilities": m{"db": m{}}}},
		{"less than it had", run, m{"id": own.ID, "html": html + "5", "capabilities": m{"db": m{}}}},
		{"back to what it had", run, m{"id": own.ID, "html": html + "6", "capabilities": m{"reads": map[string]any{"aliases": []string{other.ID}}}}},
	} {
		if said, bad := callAsRun(t, h, c.run, artifactPublishTool, c.args); bad {
			t.Errorf("%s: refused: %s", c.what, said)
		}
	}
	// a page it made is its own too, another run's isn't
	said, bad := callAsRun(t, h, run, artifactPublishTool, m{"html": "<!doctype html><title>Second</title><p>x"})
	if bad {
		t.Fatal(said)
	}
	made := publishedID(t, said)
	if said, bad := callAsRun(t, h, run, artifactPublishTool, m{"id": made, "html": html}); bad {
		t.Errorf("the page it made: %s", said)
	}
	if _, bad := callAsRun(t, h, onPlain, artifactReadTool, m{"id": made}); !bad {
		t.Error("another run read the page this one made")
	}
	if said, bad := callAsRun(t, h, run, artifactListTool, m{}); bad || !strings.Contains(said, own.ID) || !strings.Contains(said, made) ||
		strings.Contains(said, other.ID) || strings.Contains(said, plain.ID) || strings.Contains(said, "Salaries") {
		t.Errorf("the list shows pages that aren't the run's: %s", said)
	}
	// the user's own windows are as they were
	if said, bad := artifactsCall(t, h, artifactReadTool, m{"id": other.ID}); bad {
		t.Errorf("the user's own: %s", said)
	}
	if said, bad := artifactsCall(t, h, artifactPublishTool, m{"id": plain.ID, "html": html, "force": true, "overwrite_unread": true, "capabilities": m{"reads": map[string]any{"aliases": []string{other.ID}}}}); bad {
		t.Errorf("the user's own: %s", said)
	}
}

// Whose a call is, is asked of the system, not of the call: the run's
// process or one it started is the run, and another window of the same
// agent isn't.
func TestHeldRunIsToldByItsProcess(t *testing.T) {
	artifacts(t)
	bin, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("no curl to call from a process of its own")
	}
	srv := httptest.NewUnstartedServer(lanGuard(New().Handler()))
	srv.Config.ConnContext = callerConn
	srv.Start()
	t.Cleanup(srv.Close)

	const html = "<!doctype html><title>Board</title><p>x"
	page := func() *artifact.Artifact {
		a, err := artifact.PublishPage(artifact.Publish{Page: []byte(html), Title: "Board"})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	own, other := page(), page()
	run, end := startSentRun("claude", own)
	defer end()
	dir := t.TempDir()
	body := filepath.Join(dir, "body.json")
	args := []string{"-sS", "--noproxy", "*", "-H", "Content-Type: application/json", "-H", "Accept: application/json, text/event-stream",
		"-A", "claude-code/2.1.0", "--data-binary", "@body.json", srv.URL + ArtifactsMCPPath}
	read := func(id string) {
		if err := os.WriteFile(body, []byte(asRunBody(artifactReadTool, `{"id":"`+id+`"}`, `{"magpie/roots":[]}`)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.WithValue(context.Background(), sentRunKey{}, run)
	// the agent itself calls, and one it started does
	sh, shArgs := "/bin/sh", []string{"-c", `"$0" "$@"; exit 0`, bin}
	if runtime.GOOS == "windows" {
		sh, shArgs = filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), []string{"/d", "/c", "curl.exe"}
	}
	for _, c := range []struct {
		what, name string
		args       []string
	}{{"its process", bin, args}, {"one it started", sh, append(shArgs, args...)}} {
		for id, refused := range map[string]bool{own.ID: false, other.ID: true} {
			read(id)
			out, errb, err := sendRun(ctx, dir, "", nil, c.name, c.args...)
			if err != nil || strings.Contains(string(out), "another page") != refused || strings.Contains(string(out), "Board") == refused {
				t.Errorf("%s, page of its own %v: %v %s %s", c.what, !refused, err, out, errb)
			}
		}
	}
	// the same agent in a window of the user's
	read(other.ID)
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	if out, err := cmd.Output(); err != nil || !strings.Contains(string(out), "Board") {
		t.Errorf("the user's own window was held to the run's page: %v %s", err, out)
	}
}

// When the system can't say whose a connection is, the agent's name does:
// its own run's, held, rather than the user's.
func TestHeldRunWhenNobodyKnows(t *testing.T) {
	artifacts(t)
	was := connOwnerOf
	t.Cleanup(func() { connOwnerOf = was })
	connOwnerOf = func(netip.AddrPort, netip.AddrPort) (int, error) { return 0, errors.New("not told") }
	here := func(addr string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, ArtifactsMCPPath, nil)
		r.RemoteAddr = addr
		return r.WithContext(context.WithValue(r.Context(), connCallerKey{}, &connCaller{}))
	}
	if got := sentRunOf(here("127.0.0.1:5"), "claude-code/2.1.0", ""); got != nil {
		t.Fatal("held with no run")
	}
	a := &artifact.Artifact{ID: "a", Versions: []artifact.Version{{N: 1}}}
	one, end := startSentRun("claude", a)
	defer end()
	for agent, want := range map[string]*heldRun{"claude-code/2.1.0": one, "claude": one, "": one, "codex": nil, "some-app/1": nil} {
		if got := sentRunOf(here("127.0.0.1:5"), agent, ""); got != want {
			t.Errorf("%q: got %v, want %v", agent, got, want)
		}
	}
	_, end2 := startSentRun("claude", a)
	defer end2()
	if got := sentRunOf(here("127.0.0.1:5"), "claude", ""); got != sentUnknown {
		t.Error("one of two runs was picked")
	}
	away := httptest.NewRequest(http.MethodPost, ArtifactsMCPPath, nil)
	away.RemoteAddr = "192.0.2.9:5"
	if got := sentRunOf(away, "claude", ""); got != nil {
		t.Error("another computer's call was held to a run here")
	}
}

// The router says to Magpie Artifacts that a call is a run's.
func TestHeldRunThroughTheRouter(t *testing.T) {
	fresh(t)
	_, got := rootsHub(t)
	srv := httptest.NewUnstartedServer(lanGuard(New().Handler()))
	srv.Config.ConnContext = callerConn
	srv.Start()
	t.Cleanup(srv.Close)
	bin, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("no curl to call from a process of its own")
	}
	run, end := startSentRun("claude", &artifact.Artifact{ID: "a", Versions: []artifact.Version{{N: 1}}})
	defer end()
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "body.json"), toolsCall("magpie-image__generate_image", `{}`))
	args := []string{"-sS", "--noproxy", "*", "-H", "Content-Type: application/json", "-H", "Accept: application/json",
		"--data-binary", "@body.json", srv.URL + HubMCPPath + "claude"}
	if out, errb, err := sendRun(context.WithValue(context.Background(), sentRunKey{}, run), dir, "", nil, bin, args...); err != nil {
		t.Fatalf("%v %s %s", err, out, errb)
	}
	if h := <-got; h.Sent != run.key {
		t.Errorf("the run's call went on as %q's, want %q", h.Sent, run.key)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if h := <-got; h.Sent != "" {
		t.Errorf("the user's own call went on as the run %q's", h.Sent)
	}
}
