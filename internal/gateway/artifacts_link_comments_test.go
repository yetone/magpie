package gateway

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/artifact/linktest"
	"github.com/yetone/magpie/internal/sessions"
)

// shellCall is a call of the viewer's shell: its share menu, its export.
func shellCall(h http.Handler, id, token, op string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]any{"t": token, "op": op, "format": "zip"})
	r := httptest.NewRequest(http.MethodPost, ArtifactPagePath+id+"/_api/shell", bytes.NewReader(b))
	r.RemoteAddr, r.Host = "127.0.0.1:50001", "127.0.0.1:3425"
	r.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// invitedPage is a page of an agent's whose link takes comments, asked for
// from the viewer.
func invitedPage(t *testing.T, h http.Handler, site *linktest.Site, caps map[string]any) (id, shell, link string) {
	t.Helper()
	id = publishFor(t, h, caps)
	shell, _ = artifact.ShellToken(id)
	w := shellCall(h, id, shell, "invite-on")
	var in artifact.Invite
	json.Unmarshal(w.Body.Bytes(), &in)
	ids := site.Links()
	if w.Code != 200 || !in.Can || !in.On || len(ids) != 1 || !strings.HasSuffix(in.URL, ids[0]) || in.Host != strings.TrimPrefix(site.URL, "http://") {
		t.Fatalf("invited: %d %s, up: %v", w.Code, w.Body, ids)
	}
	return id, shell, ids[0]
}

// A visitor's words are for the owner alone: the viewer lists them, and
// nothing an agent or the page itself can ask for holds them.
func TestArtifactVisitorsWordsReachNoAgent(t *testing.T) {
	h := artifacts(t)
	site := linktest.New(t)
	keepSends(t)
	sendLook = func(ag string) string { return "/fake/" + ag }
	sendSessions = func() []sessions.Session { return nil }
	var mu sync.Mutex
	var ran []string
	sendRun = func(_ context.Context, dir, stdin string, env []string, name string, args ...string) ([]byte, []byte, error) {
		mu.Lock()
		defer mu.Unlock()
		ran = append(ran, strings.Join(append(append([]string{dir, stdin, name}, env...), args...), "\n"))
		return []byte(`{"type":"result","result":"Done.","is_error":false}`), nil, nil
	}
	id, shell, link := invitedPage(t, h, site, map[string]any{"comments": map[string]any{}})
	const words, name = "zirconium giraffe", "Quillfeather"
	tid := site.Say(link, "", name, words)
	holds := func(s string) bool {
		return strings.Contains(s, words) || strings.Contains(s, name) || strings.Contains(s, `"`+tid+`"`)
	}

	_, out := commentCall(h, id, map[string]any{"t": shell, "op": "pull"})
	if b, _ := json.Marshal(out); !holds(string(b)) || !strings.Contains(string(b), `"visitor":"`+name+`"`) {
		t.Fatalf("the viewer's list: %s", b)
	}

	// a run on the page, asked for in the owner's own thread
	_, out = commentCall(h, id, map[string]any{"t": shell, "op": "create", "text": "Make it bigger", "send": true})
	own, _ := out["threadId"].(string)
	if own == "" {
		t.Fatalf("the owner's own: %v", out)
	}
	sendsIdle(t)
	mu.Lock()
	if len(ran) != 1 || !strings.Contains(ran[0], "Make it bigger") || holds(ran[0]) {
		t.Errorf("the run was given %q", ran)
	}
	mu.Unlock()

	// the tools
	for _, args := range []map[string]any{{"action": "read"}, {"action": "status"}, {"action": "watch", "timeout_seconds": 1}} {
		args["id"] = id
		if said, isErr := artifactsCall(t, h, artifactCommentsTool, args); isErr || holds(said) || args["action"] == "read" && !strings.Contains(said, "Make it bigger") {
			t.Errorf("artifact_comments %v: %s", args["action"], said)
		}
	}
	for _, args := range []map[string]any{{"action": "read", "thread": tid}, {"action": "reply", "thread": tid, "text": "hi"}, {"action": "resolve", "thread": tid}, {"action": "delete", "thread": tid}} {
		args["id"] = id
		if said, _ := artifactsCall(t, h, artifactCommentsTool, args); strings.Contains(said, words) || strings.Contains(said, name) {
			t.Errorf("artifact_comments %v of the visitor's: %s", args["action"], said)
		}
	}
	if said, isErr := artifactsCall(t, h, artifactReadTool, map[string]any{"id": id}); isErr || holds(said) {
		t.Errorf("read_artifact: %s", said)
	}
	for _, path := range []string{"visitors.json", "../visitors.json", "../../visitors.json"} {
		if said, _ := artifactsCall(t, h, artifactReadTool, map[string]any{"id": id, "path": path}); holds(said) {
			t.Errorf("read_artifact of %s: %s", path, said)
		}
		if w := pageGet(h, ArtifactPagePath+id+"/"+path); holds(w.Body.String()) {
			t.Errorf("GET %s: %s", path, w.Body)
		}
	}

	// the page's own script, and what is exported
	tok := pageToken(t, h, ArtifactPagePath+id+"/")
	for _, op := range []string{"list", "pull"} {
		if code, out := commentCall(h, id, map[string]any{"t": tok, "op": op}, "Origin", "null"); code == 200 {
			t.Errorf("the page's %s: %v", op, out)
		}
	}
	z, err := zip.NewReader(bytes.NewReader(shellCall(h, id, shell, "export").Body.Bytes()), int64(shellCall(h, id, shell, "export").Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		r.Close()
		if f.Name == "visitors.json" || holds(string(b)) {
			t.Errorf("exported in %s: %s", f.Name, b)
		}
	}

	// no call hands it over either: the one that can (artifacts_visitors.go)
	// is refused for the agent here, which takes the owner's own
	for _, c := range []struct {
		body map[string]any
		code string
	}{
		{map[string]any{"op": "send", "comments": []string{tid}}, "claude_unavailable"},
		{map[string]any{"op": "reply", "text": "go", "send": true}, "unavailable"},
		{map[string]any{"op": "edit", "text": "go"}, "unavailable"},
	} {
		c.body["t"], c.body["thread"] = shell, tid
		if _, out := commentCall(h, id, c.body); errCode(out) != c.code {
			t.Errorf("%v of the visitor's: %v", c.body["op"], out)
		}
	}
	sendsIdle(t)
	mu.Lock()
	defer mu.Unlock()
	if len(ran) != 1 {
		t.Errorf("an agent was started for it: %q", ran[1:])
	}
	if got := site.Said(link); got != name+": "+words+"\n" {
		t.Errorf("on the link after all that: %q", got)
	}
}

// The viewer answers, resolves and deletes on the link, stops its comments
// and the link itself, and hears when the site can't be reached.
func TestArtifactLinkComments(t *testing.T) {
	noAgents(t)
	h := artifacts(t)
	site := linktest.New(t)
	id, shell, link := invitedPage(t, h, site, nil)
	tid := site.Say(link, "", "Ada", "Hello")
	bad := site.Say(link, "", "Bo", "Spam")
	call := func(c map[string]any) string {
		t.Helper()
		c["t"] = shell
		_, out := commentCall(h, id, c)
		return errCode(out)
	}
	if code := call(map[string]any{"op": "pull"}); code != "" {
		t.Fatal(code)
	}
	site.Fail(http.StatusBadGateway)
	for _, c := range []map[string]any{{"op": "reply", "text": "hi"}, {"op": "resolve", "resolved": true}, {"op": "delete"}} {
		c["thread"] = tid
		if code := call(c); code != "link_unreachable" {
			t.Errorf("%v with the site down: %q", c["op"], code)
		}
	}
	for _, op := range []string{"invite-off", "unshare"} {
		if w := shellCall(h, id, shell, op); w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "link_unreachable") {
			t.Errorf("%s with the site down: %d %s", op, w.Code, w.Body)
		}
	}
	// the list says it can't be read now, and holds what was
	_, out := commentCall(h, id, map[string]any{"t": shell, "op": "pull"})
	l, _ := out["link"].(map[string]any)
	if ts, _ := out["threads"].([]any); len(ts) != 2 || l["failed"] != true || l["at"] == nil {
		t.Errorf("the list with the site down: %v", out)
	}
	site.Fail(0)

	for _, c := range []map[string]any{{"op": "reply", "thread": tid, "text": "Thanks"}, {"op": "resolve", "thread": tid, "resolved": true}, {"op": "delete", "thread": bad}} {
		if code := call(c); code != "" {
			t.Errorf("%v: %s", c["op"], code)
		}
	}
	if got := site.Said(link); got != "Ada: Hello (resolved)\nowner: Thanks\n" {
		t.Errorf("on the link: %q", got)
	}
	var in artifact.Invite
	w := shellCall(h, id, shell, "invite-off")
	json.Unmarshal(w.Body.Bytes(), &in)
	if w.Code != 200 || !in.Can || in.On || in.URL == "" {
		t.Errorf("comments stopped: %d %s", w.Code, w.Body)
	}
	if code := call(map[string]any{"op": "reply", "thread": tid, "text": "late"}); code != "link_closed" {
		t.Errorf("a reply after: %q", code)
	}
	w, in = shellCall(h, id, shell, "unshare"), artifact.Invite{}
	json.Unmarshal(w.Body.Bytes(), &in)
	if w.Code != 200 || !in.Can || in.URL != "" || len(site.Links()) != 0 {
		t.Errorf("sharing stopped: %d %s", w.Code, w.Body)
	}
	if _, out = commentCall(h, id, map[string]any{"t": shell, "op": "list"}); out["link"] != nil {
		t.Errorf("the list after: %v", out["link"])
	} else if ts, _ := out["threads"].([]any); len(ts) != 1 {
		t.Errorf("the comments after: %v", ts)
	}
	// a page's own script has no part in any of it
	tok, _ := artifact.PageToken(id)
	for _, op := range []string{"invite", "invite-on", "invite-off", "unshare"} {
		if w := shellCall(h, id, tok, op); w.Code != http.StatusForbidden {
			t.Errorf("%s from the page: %d %s", op, w.Code, w.Body)
		}
	}
}

// What is on the link is the visitors' threads and the owner's answers in
// them. The owner's own threads are written to an agent, before the link
// was made or after, and no ask to the site holds a word of one or of the
// agent's answer in it.
func TestArtifactOwnCommentsStayOffTheLink(t *testing.T) {
	h := artifacts(t)
	site := linktest.New(t)
	keepSends(t)
	sendLook = func(ag string) string { return "/fake/" + ag }
	sendSessions = func() []sessions.Session { return nil }
	sendRun = func(context.Context, string, string, []string, string, ...string) ([]byte, []byte, error) {
		return []byte(`{"type":"result","result":"cobalt walrus","is_error":false}`), nil, nil
	}
	id := publishFor(t, h, map[string]any{"comments": map[string]any{}})
	shell, _ := artifact.ShellToken(id)
	call := func(c map[string]any) map[string]any {
		t.Helper()
		c["t"] = shell
		code, out := commentCall(h, id, c)
		if code != 200 {
			t.Fatalf("%v: %d %v", c["op"], code, out)
		}
		return out
	}
	ops := func(op ...string) {
		t.Helper()
		for _, op := range op {
			if w := shellCall(h, id, shell, op); w.Code != 200 {
				t.Fatalf("%s: %d %s", op, w.Code, w.Body)
			}
		}
	}
	before, _ := call(map[string]any{"op": "create", "text": "amber lantern", "send": true})["threadId"].(string)
	sendsIdle(t)
	ops("invite-on")
	link := site.Links()[0]
	after, _ := call(map[string]any{"op": "create", "text": "velvet anchor", "send": true})["threadId"].(string)
	sendsIdle(t)
	call(map[string]any{"op": "reply", "thread": before, "text": "marble thicket"})
	call(map[string]any{"op": "resolve", "thread": after, "resolved": true})
	tid := site.Say(link, "", "Ada", "Hello")
	call(map[string]any{"op": "pull"})
	call(map[string]any{"op": "reply", "thread": tid, "text": "copper meadow"})
	// the page goes again, on the same link and on another
	if _, err := artifact.ShareLatest(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if got := site.Said(link); got != "Ada: Hello\nowner: copper meadow\n" {
		t.Errorf("on the link: %q", got)
	}
	ops("invite-off", "invite-on", "unshare", "invite-on")

	// all of it is here
	list, _ := json.Marshal(call(map[string]any{"op": "pull"}))
	own := []string{"amber lantern", "velvet anchor", "marble thicket", "cobalt walrus", before, after}
	for _, w := range append([]string{"copper meadow"}, own...) {
		if w == "" || !strings.Contains(string(list), w) {
			t.Errorf("%q isn't in the viewer's list: %s", w, list)
		}
	}
	sent := site.Sent()
	// plain bytes: the page and the answer to the visitor are found in them
	for _, w := range []string{"<h1 id=top>Plan</h1>", "copper meadow"} {
		if !strings.Contains(sent, w) {
			t.Errorf("%q isn't in what the site was sent", w)
		}
	}
	for _, w := range own {
		if strings.Contains(sent, w) {
			t.Errorf("the site was sent %q", w)
		}
	}
}

// The link is asked while the page is open, and only then; what comes is
// told to the open viewer.
func TestArtifactLinkFollowedWhileOpen(t *testing.T) {
	noAgents(t)
	h := artifacts(t)
	site := linktest.New(t)
	id, shell, link := invitedPage(t, h, site, nil)
	if site.Asks("list") != 0 {
		t.Fatalf("asked %d times with no viewer open", site.Asks("list"))
	}
	site.Say(link, "", "Ada", "Hello")
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+ArtifactPagePath+id+"/_api/shell?t="+shell, nil)
	req.Host = "127.0.0.1:3425"
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("the stream: %v %v", resp, err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	timer := time.AfterFunc(20*time.Second, leave)
	defer timer.Stop()
	heard := false
	for !heard && sc.Scan() {
		heard = sc.Text() == `data: {"link":true}`
	}
	if !heard {
		t.Fatalf("the open viewer wasn't told: %v", sc.Err())
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		_, out := commentCall(h, id, map[string]any{"t": shell, "op": "list"})
		if ts, _ := out["threads"].([]any); len(ts) == 1 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("not listed: %v", out)
		}
	}
	if _, err := os.Stat(artifact.Dir()); err != nil || site.Asks("list") != 1 {
		t.Fatalf("asked %d times", site.Asks("list"))
	}
}

// A visitor's comment is no news to the page, nor to a page that reads its
// store: the first either hears of is a write there.
func TestArtifactLinkNewsIsForTheViewer(t *testing.T) {
	noAgents(t)
	h := artifacts(t)
	site := linktest.New(t)
	id, shell, link := invitedPage(t, h, site, map[string]any{"db": map[string]any{}})
	reader := publishFor(t, h, map[string]any{"reads": map[string]any{"sources": map[string]any{"it": id}}})
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx, leave := context.WithTimeout(context.Background(), 20*time.Second)
	defer leave()
	var streams []*bufio.Scanner
	for _, at := range []string{id + "/_api/events?t=" + ptok(t, id), reader + "/_api/reads/events?alias=it&t=" + ptok(t, reader)} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+ArtifactPagePath+at, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() && !strings.HasPrefix(sc.Text(), ": ") {
		}
		streams = append(streams, sc)
	}
	site.Say(link, "", "Ada", "Hello")
	if _, out := commentCall(h, id, map[string]any{"t": shell, "op": "pull"}); len(out["threads"].([]any)) != 1 {
		t.Fatalf("not pulled: %v", out)
	}
	if said, isErr := artifactsCall(t, h, artifactDataTool, map[string]any{"id": id, "action": "set", "path": "notes/n1", "data": map[string]any{"text": "hi"}}); isErr {
		t.Fatal(said)
	}
	for i, want := range []string{`data: {"paths":["notes/n1"]}`, `data: {"alias":"it","paths":["notes/n1"]}`} {
		first := ""
		for first == "" && streams[i].Scan() {
			if strings.HasPrefix(streams[i].Text(), "data: ") {
				first = streams[i].Text()
			}
		}
		if first != want {
			t.Errorf("stream %d heard %q first", i, first)
		}
	}
}
