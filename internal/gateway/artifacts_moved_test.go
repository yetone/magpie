package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

// movable is a page of this computer that another one has published to as
// well, before the two synced. move gives it its new address, and has the
// other computer's page at the one both had.
func movable(t *testing.T, h http.Handler, hdr ...string) (id string, move func() (to string)) {
	t.Helper()
	call := func(args map[string]any) string {
		t.Helper()
		said, isErr := artifactsCall(t, h, artifactPublishTool, args, hdr...)
		if isErr {
			t.Fatal(said)
		}
		return said
	}
	id = publishedID(t, call(map[string]any{"html": "<title>Plan</title><p>one"}))
	here, there := artifact.Dir, t.TempDir()
	page := func() artifact.PageHere {
		t.Helper()
		all, _, err := artifact.PagesHere(0)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(all, func(p artifact.PageHere) bool { return p.ID == id })
		if i < 0 {
			t.Fatalf("no page at %s", id)
		}
		return all[i]
	}
	files := map[string]artifact.CarriedVersion{}
	put := func(p artifact.PageHere) artifact.PageHere {
		t.Helper()
		for _, print := range p.Prints {
			v, err := artifact.VersionFile(id, print)
			if err != nil {
				t.Fatal(err)
			}
			files[print] = v
		}
		return p
	}
	get := func(_ context.Context, print string) (artifact.CarriedVersion, error) { return files[print], nil }
	first := put(page())
	artifact.Dir = func() string { return there }
	if _, err := artifact.TakePage(t.Context(), id, first.Listed(), nil, first.Meta, get); err != nil {
		t.Fatal(err)
	}
	if _, err := artifact.PublishPage(artifact.Publish{ID: id, Page: []byte("<title>Plan</title><p>theirs"), Agent: "codex"}); err != nil {
		t.Fatal(err)
	}
	theirs := put(page())
	artifact.CloseDBs()
	artifact.Dir = here
	call(map[string]any{"id": id, "html": "<title>Plan</title><p>mine", "version": 1})
	return id, func() string {
		t.Helper()
		mine := page()
		to := mine.Line.ID(artifact.Marks{mine.Prints[1]: true})
		if err := artifact.MovePage(id, to, "Mac mini"); err != nil {
			t.Fatal(err)
		}
		if _, err := artifact.TakePage(t.Context(), id, theirs.Listed(), nil, theirs.Meta, get); err != nil {
			t.Fatal(err)
		}
		return to
	}
}

// textsOf is every text of a call's answer.
func textsOf(t *testing.T, h http.Handler, tool string, args any, hdr ...string) (texts []string, isErr bool) {
	t.Helper()
	a, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	m := readMCP(t, mcpPostTo(h, ArtifactsMCPPath, "127.0.0.1:50000", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":`+string(a)+`}}`, hdr...))
	if m.Error != nil || len(m.Result.Content) == 0 {
		t.Fatalf("%s: %+v", tool, m)
	}
	for _, c := range m.Result.Content {
		texts = append(texts, c.Text)
	}
	return texts, m.Result.IsError
}

// An agent that worked on a page before Sync gave it a new address: its
// first call by the address it knows is for its own page and says where that
// is now. From then on the address is the other computer's page, which it
// has to read before it can publish there. An agent that never worked on it
// gets the other page at once, with nothing said.
func TestArtifactMovedToldOnce(t *testing.T) {
	codex := func(wd string) []string { return []string{MemoryCwdHeader, wd, MemoryClientHeader, "codex-mcp-client"} }
	claude := func(wd string) []string { return []string{MemoryCwdHeader, wd, MemoryClientHeader, "claude-code"} }
	for name, first := range map[string]struct {
		tool string
		args func(id string) map[string]any
		want string // in the answer
		now  string // its page's newest after
	}{
		"read by id":        {artifactReadTool, func(id string) map[string]any { return map[string]any{"id": id} }, "<p>mine", "<p>mine"},
		"read by address":   {artifactReadTool, func(id string) map[string]any { return map[string]any{"url": ArtifactURL(id, 0)} }, "<p>mine", "<p>mine"},
		"read of a version": {artifactReadTool, func(id string) map[string]any { return map[string]any{"id": id + "@1"} }, "<p>one", "<p>mine"},
		"publish":           {artifactPublishTool, func(id string) map[string]any { return map[string]any{"id": id, "html": "<p>more", "version": 2} }, "version 3", "<p>more"},
	} {
		t.Run(name, func(t *testing.T) {
			h, wd := artifacts(t), t.TempDir()
			id, move := movable(t, h, codex(wd)...)
			to := move()
			newest := func(id string) string {
				t.Helper()
				a, err := artifact.Get(id)
				if err != nil {
					t.Fatal(err)
				}
				p, _, err := artifact.File(id, a.Latest().N, artifact.Page)
				if err != nil {
					t.Fatal(err)
				}
				b, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}

			if said, isErr := textsOf(t, h, artifactReadTool, map[string]any{"id": id}, claude(wd)...); isErr || len(said) != 1 || !strings.Contains(said[0], "<p>theirs") {
				t.Errorf("one that never worked on it: %q", said)
			}
			said, isErr := textsOf(t, h, first.tool, first.args(id), codex(wd)...)
			if isErr || len(said) != 2 || !strings.Contains(said[0], first.want) || strings.Contains(said[0], "theirs") {
				t.Fatalf("the first call: %q", said)
			}
			for _, s := range []string{id, to, `"Mac mini"`, ArtifactPagePath + to} {
				if !strings.Contains(said[1], s) {
					t.Errorf("not told of %s: %q", s, said[1])
				}
			}
			if !strings.Contains(newest(to), first.now) || !strings.Contains(newest(id), "<p>theirs") {
				t.Errorf("its page is %q, the other %q", newest(to), newest(id))
			}

			// the address again, before that page was read: nothing goes over it
			over := map[string]any{"id": id, "html": "<p>over", "version": 2}
			for range 2 {
				if said, isErr = textsOf(t, h, artifactPublishTool, over, codex(wd)...); !isErr || len(said) != 1 || !strings.Contains(said[0], artifactReadTool) {
					t.Errorf("a publish over a page it hasn't read: %q", said)
				}
			}
			if said, isErr = textsOf(t, h, artifactDeleteTool, map[string]any{"id": id}, codex(wd)...); !isErr {
				t.Errorf("a page it hasn't read was deleted: %q", said)
			}
			if !strings.Contains(newest(id), "<p>theirs") {
				t.Errorf("the other computer's page is %q", newest(id))
			}
			if said, isErr = textsOf(t, h, artifactReadTool, map[string]any{"id": id}, codex(wd)...); isErr || len(said) != 1 || !strings.Contains(said[0], "<p>theirs") {
				t.Errorf("the second read: %q", said)
			}
			if said, isErr = textsOf(t, h, artifactPublishTool, over, codex(wd)...); isErr || len(said) != 1 || !strings.Contains(newest(id), "<p>over") {
				t.Errorf("a publish once it was read: %q", said)
			}
			if !strings.Contains(newest(to), first.now) {
				t.Errorf("its own page is %q now", newest(to))
			}
		})
	}
}

// What the viewer allowed a page isn't allowed the page that comes to its
// address: the viewer keeps their answers by another name there, and a yes to
// the tools of the page that moved is none to those of the one that came.
func TestArtifactMovedAnswersStay(t *testing.T) {
	h, wd := artifacts(t), t.TempDir()
	id, move := movable(t, h, MemoryCwdHeader, wd, MemoryClientHeader, "codex-mcp-client")
	caps, err := artifact.ParseCapabilities(json.RawMessage(`{"mcp": {"artifactServers": [{"server": "plan", "artifact": "` + id + `", "tools": ["get_item"]}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	asks, err := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Asks</title><p>a"), Capabilities: caps})
	if err != nil {
		t.Fatal(err)
	}
	// what the viewer of the page at id keeps its answers by
	keeps := func(id string) string {
		t.Helper()
		w := pageGet(h, ArtifactPagePath+id+"/", "Sec-Fetch-Dest", "document")
		m := regexp.MustCompile(`"kept":"([^"]*)"`).FindStringSubmatch(w.Body.String())
		if w.Code != http.StatusOK || m == nil {
			t.Fatalf("the viewer of %s: %d, says no name", id, w.Code)
		}
		return m[1]
	}
	tok, err := artifact.ShellToken(asks.ID)
	if err != nil {
		t.Fatal(err)
	}
	listed := func() string {
		t.Helper()
		_, out, _ := pageMCPCall(h, asks.ID, map[string]any{"t": tok, "op": "list"})
		all, _ := out["manifest"].([]any)
		if len(all) != 1 {
			t.Fatalf("the list says %v", out)
		}
		kept, _ := all[0].(map[string]any)["kept"].(string)
		return kept
	}
	// whether a yes to the page kept by that name lets a call through
	yes := func(kept string) bool {
		t.Helper()
		_, out, e := pageMCPCall(h, asks.ID, map[string]any{"t": tok, "op": "call", "server": "plan", "tool": "get_item", "input": map[string]any{},
			"allowed": map[string]any{"kind": "artifact", "artifact": kept, "tools": []string{"get_item"}}})
		if e == nil {
			t.Fatalf("a page without endpoints answered %v", out)
		}
		return e["code"] != "approval_required"
	}
	if keeps(id) != id || listed() != id || !yes(id) {
		t.Fatalf("before the move: kept by %q, listed as %q, a yes holds: %v", keeps(id), listed(), yes(id))
	}

	to := move()
	now := keeps(id)
	if now == id || !strings.HasPrefix(now, id) || strings.Contains(now, to) {
		t.Errorf("the page that came is kept by %q", now)
	}
	if got := keeps(to); got != to {
		t.Errorf("the page that moved is kept by %q, not %q", got, to)
	}
	if listed() != now {
		t.Errorf("its tools are asked about as %q, not %q", listed(), now)
	}
	if yes(id) {
		t.Error("a yes to the page that moved is one to the page that came")
	}
	if !yes(now) {
		t.Error("a yes to the page that came isn't one")
	}
}

// A page's file taken from the page that moved is that page's too.
func TestArtifactMovedFileOfAnother(t *testing.T) {
	h, wd := artifacts(t), t.TempDir()
	hdr := []string{MemoryCwdHeader, wd, MemoryClientHeader, "codex-mcp-client"}
	id, move := movable(t, h, hdr...)
	to := move()
	said, isErr := textsOf(t, h, artifactPublishTool, map[string]any{
		"html": "<title>Other</title><p>x", "files": map[string]any{"plan.html": map[string]any{"artifact": id, "path": artifact.Page}},
	}, hdr...)
	if isErr || len(said) != 2 || !strings.Contains(said[1], to) {
		t.Fatalf("publish: %q", said)
	}
	p, _, err := artifact.File(publishedID(t, said[0]), 1, "plan.html")
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(p); err != nil || !strings.Contains(string(b), "<p>mine") {
		t.Errorf("the file is %q %v", b, err)
	}
}

// What the gateway keeps by a page's address goes with the page or ends:
// nothing of it is left for the page that comes to the address.
func TestArtifactMovedLeavesNothing(t *testing.T) {
	h, root := artifacts(t), t.TempDir()
	base := desktopInstallBaseDir
	desktopInstallBaseDir = func(goos string) string { return filepath.Join(root, goos) }
	t.Cleanup(func() { desktopInstallBaseDir = base })
	id, move := movable(t, h)
	at := "http://127.0.0.1:3425" + ArtifactPagePath + id + "/"
	was, err := installDesktopOSShortcut("linux", id, "Plan", at)
	if err != nil {
		t.Fatal(err)
	}
	artifactTelemetryMu.Lock()
	artifactTelemetryBuf[id] = []artifactTelemetryEvent{{Kind: "error", Message: "of mine"}}
	artifactTelemetryMu.Unlock()
	callSessMu.Lock()
	callSess["old call"] = &callSession{id: "old call", artID: id, lastAt: time.Now().Add(-2 * callMaxDuration)}
	callSessMu.Unlock()
	desktopStateOf(id, nil)
	desktopAskOp("on", id, "")
	t.Cleanup(func() {
		artifactTelemetryMu.Lock()
		clear(artifactTelemetryBuf)
		artifactTelemetryMu.Unlock()
	})

	to := move()

	artifactTelemetryMu.Lock()
	if n := len(artifactTelemetryBuf[id]); n > 0 || len(artifactTelemetryBuf[to]) != 1 {
		t.Errorf("errors of the page: %d at the old address, %d at the new", n, len(artifactTelemetryBuf[to]))
	}
	artifactTelemetryMu.Unlock()
	callSessMu.Lock()
	if callSess["old call"] != nil {
		t.Error("a call is still on at the old address")
	}
	callSessMu.Unlock()
	desktopStatesMu.Lock()
	if desktopStates[id] != nil {
		t.Error("the window's state is at the old address")
	}
	desktopStatesMu.Unlock()
	for end := time.Now().Add(20 * time.Second); desktopAsked() && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
	}
	if desktopAsked() {
		t.Error("a question of the page that moved is still up")
	}
	rec, ok := readDesktopInstallRecord(to)
	if !ok || rec.URL != strings.Replace(at, id, to, 1) {
		t.Fatalf("its shortcut: %v %+v", ok, rec)
	}
	b, err := os.ReadFile(rec.EntryPath)
	if err != nil || !strings.Contains(string(b), to) || strings.Contains(string(b), id) {
		t.Errorf("the shortcut opens %s %v", b, err)
	}
	if _, err := os.Stat(was.EntryPath); was.EntryPath != rec.EntryPath && !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old shortcut is there too: %v", err)
	}
	if _, ok := readDesktopInstallRecord(id); ok {
		t.Error("the page that came has a shortcut")
	}
}

// A page something is at work on stays where it is until that is over.
func TestArtifactMovesOnceFree(t *testing.T) {
	h := artifacts(t)
	id, move := movable(t, h)
	for name, on := range map[string]func() (off func()){
		"an agent's run on a comment": func() func() {
			sends.Lock()
			sends.busy[id] = true
			sends.Unlock()
			return func() { sends.Lock(); delete(sends.busy, id); sends.Unlock() }
		},
		"a comment waiting for one": func() func() {
			sends.Lock()
			sends.queue[id] = []sendJob{{thread: "t"}}
			sends.Unlock()
			return func() { sends.Lock(); delete(sends.queue, id); sends.Unlock() }
		},
		"a session's run": func() func() {
			sessionRunsMu.Lock()
			sessionRuns[id+"\x00t"] = &sessionRun{cancel: func() {}}
			sessionRunsMu.Unlock()
			return func() { sessionRunsMu.Lock(); delete(sessionRuns, id+"\x00t"); sessionRunsMu.Unlock() }
		},
		"a visitor's run": func() func() {
			visitorRuns.Lock()
			if visitorRuns.by == nil {
				visitorRuns.by = map[string]*visitorRun{}
			}
			visitorRuns.by["r"] = &visitorRun{id: id, thread: "t", cancel: func(error) {}}
			visitorRuns.Unlock()
			return func() { visitorRuns.Lock(); delete(visitorRuns.by, "r"); visitorRuns.Unlock() }
		},
		"a call": func() func() {
			callSessMu.Lock()
			callSess["c"] = &callSession{id: "c", artID: id, lastAt: time.Now()}
			callSessMu.Unlock()
			return func() { callSessMu.Lock(); delete(callSess, "c"); callSessMu.Unlock() }
		},
	} {
		off := on()
		if err := artifact.MovePage(id, "abcdefghijklmnopqrstuvwxyz", ""); !errors.Is(err, artifact.ErrPageBusy) {
			t.Errorf("moved during %s: %v", name, err)
		}
		off()
	}
	move()
}

// The viewer that has the page open goes with it: its stream says where the
// page is now, and ends.
func TestArtifactMovedViewerFollows(t *testing.T) {
	h := artifacts(t)
	id, move := movable(t, h)
	shell, err := artifact.ShellToken(id)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	req, err := http.NewRequest(http.MethodGet, srv.URL+ArtifactPagePath+id+"/_api/shell?t="+shell, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "127.0.0.1:3425"
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the shell's stream: %s", resp.Status)
	}
	to := move()
	said := make(chan []string, 1)
	go func() {
		var all []string
		for sc := bufio.NewScanner(resp.Body); sc.Scan(); {
			if l, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				all = append(all, l)
			}
		}
		said <- all
	}()
	select {
	case all := <-said:
		if len(all) == 0 || all[len(all)-1] != `{"moved":"`+to+`"}` {
			t.Errorf("the stream said %q, want where the page went", all)
		}
	case <-time.After(30 * time.Second):
		t.Error("the stream of the page that moved goes on")
	}
	// one let in would be streamed to without an end
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, http.MethodGet, ArtifactPagePath+id+"/_api/shell?t="+shell, nil)
	r.RemoteAddr, r.Host = "127.0.0.1:50001", "127.0.0.1:3425"
	w := httptest.NewRecorder()
	if h.ServeHTTP(w, r); w.Code != http.StatusForbidden {
		t.Errorf("the old shell is let in at the address: %d", w.Code)
	}
}
