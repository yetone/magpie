package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func TestArtifactSearchAPI(t *testing.T) {
	h := artifacts(t)
	a1 := selfPage(t, `{"artifact":{"search":true}}`, nil)
	_, err := artifact.PublishPage(artifact.Publish{Title: "Quarterly Revenue", Description: "Q4 numbers", Page: []byte("<!doctype html><title>Quarterly Revenue</title><p>1")})
	if err != nil {
		t.Fatal(err)
	}
	tok := pageToken(t, h, ArtifactPagePath+a1.ID+"/")
	code, out := pageCall(h, a1.ID, "search", map[string]any{"t": tok, "query": "revenue"})
	if code != 200 {
		t.Fatalf("search: %d %v", code, out)
	}
	entries, _ := out["entries"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["title"] != "Quarterly Revenue" {
		t.Fatalf("entries: %v", out)
	}

	// Without search:true, refused
	a2 := selfPage(t, `{"artifact":{}}`, nil)
	tok2 := pageToken(t, h, ArtifactPagePath+a2.ID+"/")
	if code, out := pageCall(h, a2.ID, "search", map[string]any{"t": tok2, "query": "revenue"}); code != 403 || errCode(out) != "not_granted" {
		t.Fatalf("undeclared search: %d %v", code, out)
	}
}

func TestArtifactSampleWebSearchAndFast(t *testing.T) {
	h := artifacts(t)
	up := newSampleUpstream(t, func(body map[string]any) (int, string) {
		return 200, sampleSSE("end_turn", "searched")
	})
	if p, err := provider.Find("fake"); err == nil && p != nil {
		p.Searches = true
		if err := provider.Save(*p); err != nil {
			t.Fatal(err)
		}
	}
	id := publishFor(t, h, map[string]any{"sample": map[string]any{"webSearch": map[string]any{"maxSearches": 7}}})
	tok := pageToken(t, h, ArtifactPagePath+id+"/")
	code, lines, e := pageSample(h, id, map[string]any{
		"t":         tok,
		"messages":  []map[string]any{{"role": "user", "content": "latest news"}},
		"webSearch": true,
		"fast":      "off",
	})
	if code != 200 || e != nil || len(lines) == 0 {
		t.Fatalf("sample webSearch: %d %v %v", code, lines, e)
	}
	bodies := up.bodies()
	if len(bodies) != 1 {
		t.Fatalf("upstream calls=%d", len(bodies))
	}
	tools, _ := bodies[0]["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools=%v", bodies[0]["tools"])
	}
	ws := tools[0].(map[string]any)
	if ws["type"] != "web_search_20250305" || ws["name"] != "web_search" || ws["max_uses"] != float64(7) {
		t.Fatalf("web_search tool=%v", ws)
	}

	// Same prompt without webSearch must NOT hit the webSearch cache entry
	code, _, e = pageSample(h, id, map[string]any{
		"t":        tok,
		"messages": []map[string]any{{"role": "user", "content": "latest news"}},
	})
	if code != 200 || e != nil || len(up.bodies()) != 2 {
		t.Fatalf("cache should distinguish webSearch: %d %v calls=%d", code, e, len(up.bodies()))
	}
}

func TestArtifactTTSAndDictationExtendedBCP47(t *testing.T) {
	h, sp := ttsUp(t)
	id := publishFor(t, h, map[string]any{"tts": map[string]any{}})
	tok := shellTokenOf(t, h, id)
	code, _, ec := ttsCall(h, id, map[string]any{"t": tok, "text": "Hola", "voice": "buttery", "language": "es-MX"})
	if code != 200 || ec != "" {
		t.Fatalf("tts language es-MX: %d %s", code, ec)
	}
	sent, _ := sp.got()
	if len(sent) != 1 || !strings.Contains(string(sent[0]), `"instructions":"Speak in es-MX"`) {
		t.Fatalf("tts upstream: %s", sent)
	}
	if code, _, ec := ttsCall(h, id, map[string]any{"t": tok, "text": "Bad", "language": "spanish"}); code != 400 || ec != "invalid_argument" {
		t.Fatalf("tts invalid language: %d %s", code, ec)
	}

	dh, sc := hearUp(t)
	did := publishFor(t, dh, map[string]any{"dictation": map[string]any{}})
	dtok := shellTokenOf(t, dh, did)
	if code, _, ec := hearCall(dh, did, dtok, voice, "X-Magpie-Language", "zh-Hans-CN"); code != 200 {
		t.Fatalf("dictation zh-Hans-CN: %d %s", code, ec)
	}
	sentD, typesD := sc.got("/v1/audio/transcriptions")
	if vals, _ := formOf(t, typesD[0], sentD[0]); vals["language"] != "zh" {
		t.Fatalf("dictation base lang: %v", vals)
	}
}

func TestArtifactCommentEditAndImageRoutes(t *testing.T) {
	noAgents(t)
	h := artifacts(t)
	id := publishFor(t, h, map[string]any{"comments": map[string]any{}})
	shell := shellTokenOf(t, h, id)
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")

	req := httptest.NewRequest(http.MethodPost, ArtifactPagePath+id+"/_api/comment-image", bytes.NewReader(png))
	req.RemoteAddr, req.Host = "127.0.0.1:50001", "127.0.0.1:3425"
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set("X-Magpie-Token", shell)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var imgResp map[string]string
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &imgResp) != nil || imgResp["id"] == "" {
		t.Fatalf("upload comment image: %d %s", w.Code, w.Body)
	}
	imgID := imgResp["id"]

	// Serve comment image with shell token; reject without
	gReq := httptest.NewRequest(http.MethodGet, ArtifactPagePath+id+"/_api/comment-image/"+imgID+"?t="+shell, nil)
	gReq.RemoteAddr, gReq.Host = "127.0.0.1:50001", "127.0.0.1:3425"
	gw := httptest.NewRecorder()
	h.ServeHTTP(gw, gReq)
	if gw.Code != 200 || !bytes.Equal(gw.Body.Bytes(), png) {
		t.Fatalf("get comment image: %d len=%d", gw.Code, gw.Body.Len())
	}
	gBad := httptest.NewRequest(http.MethodGet, ArtifactPagePath+id+"/_api/comment-image/"+imgID, nil)
	gBad.RemoteAddr, gBad.Host = "127.0.0.1:50001", "127.0.0.1:3425"
	gbw := httptest.NewRecorder()
	h.ServeHTTP(gbw, gBad)
	if gbw.Code != 403 {
		t.Fatalf("unauthenticated comment image: %d", gbw.Code)
	}

	// Create with image, then edit
	code, out := commentCall(h, id, map[string]any{"t": shell, "op": "create", "text": "Original", "images": []string{imgID}})
	if code != 200 {
		t.Fatalf("create: %d %v", code, out)
	}
	tid, cid := out["threadId"].(string), out["commentId"].(string)
	code, out = commentCall(h, id, map[string]any{"t": shell, "op": "edit", "thread": tid, "comment": cid, "text": "Edited text"})
	if code != 200 {
		t.Fatalf("edit: %d %v", code, out)
	}
	th, _ := artifact.GetThread(id, tid)
	if th.Comments[0].Text != "Edited text" || th.Comments[0].Edited == nil || len(th.Comments[0].Images) != 1 {
		t.Fatalf("thread after edit: %+v", th.Comments[0])
	}
}

func TestArtifactAssetsPagination(t *testing.T) {
	h := artifacts(t)
	id := publishFor(t, h, map[string]any{"assets": map[string]any{}})
	for i := 0; i < 105; i++ {
		if _, err := artifact.UploadAsset(id, []byte(fmt.Sprintf("item-%d", i)), "text/plain"); err != nil {
			t.Fatal(err)
		}
	}
	tok := pageToken(t, h, ArtifactPagePath+id+"/")
	code, p1 := pageCall(h, id, "assets", map[string]any{"t": tok, "op": "list"})
	if code != 200 {
		t.Fatalf("page 1: %d %v", code, p1)
	}
	a1, _ := p1["assets"].([]any)
	next, _ := p1["next"].(string)
	if len(a1) != 100 || next != "100" {
		t.Fatalf("page 1: len=%d next=%q", len(a1), next)
	}
	code, p2 := pageCall(h, id, "assets", map[string]any{"t": tok, "op": "list", "cursor": next})
	if code != 200 {
		t.Fatalf("page 2: %d %v", code, p2)
	}
	a2, _ := p2["assets"].([]any)
	if len(a2) != 5 || p2["next"] != nil {
		t.Fatalf("page 2: len=%d next=%v", len(a2), p2["next"])
	}
}

func TestArtifactMCPFileArgs(t *testing.T) {
	h := artifacts(t)
	projDir := t.TempDir()
	os.WriteFile(filepath.Join(projDir, "note.txt"), []byte("hello from disk"), 0o600)
	os.MkdirAll(filepath.Join(projDir, ".git"), 0o700)
	os.WriteFile(filepath.Join(projDir, ".git", "HEAD"), []byte("secret"), 0o600)

	f := &fakeHub{
		on:      true,
		servers: map[string][]HubServer{"": {{Name: "github"}}},
		tools:   map[string][]HubTool{"": {{Server: "github", Tool: "upload", Spec: hubSpec("upload")}}},
	}
	withHub(t, f)
	id := publishFor(t, h, map[string]any{
		"assets": map[string]any{},
		"files":  map[string]any{"project": projDir},
		"mcp":    map[string]any{"servers": []any{map[string]any{"server": "github", "tools": []string{"upload"}}}},
	})
	tok := shellTokenOf(t, h, id)

	// list advertises fileArgs: true
	code, out, e := pageMCPCall(h, id, map[string]any{"t": tok, "op": "list"})
	if code != 200 || e != nil || out["fileArgs"] != true {
		t.Fatalf("list fileArgs: %d %v %v", code, out, e)
	}

	// Upload asset & pass both asset and project file via $file
	asset, err := artifact.UploadAsset(id, []byte("hello asset"), "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	code, _, e = pageMCPCall(h, id, map[string]any{
		"t": tok, "op": "call", "server": "github", "tool": "upload", "files": true,
		"input": map[string]any{
			"a": map[string]any{"$file": asset.ID},
			"b": map[string]any{"$file": map[string]any{"asset": asset.ID, "encoding": "base64"}},
			"c": map[string]any{"$file": map[string]any{"path": "note.txt"}},
		},
	})
	if code != 200 || e != nil {
		t.Fatalf("call with $file: %d %v", code, e)
	}
	calls := f.ran()
	if len(calls) != 1 {
		t.Fatalf("hub calls=%d", len(calls))
	}
	rawArgs := strings.TrimPrefix(calls[0], " github upload ")
	var gotInput map[string]string
	if err := json.Unmarshal([]byte(rawArgs), &gotInput); err != nil {
		t.Fatalf("unmarshal %q: %v", rawArgs, err)
	}
	if gotInput["a"] != "hello asset" || gotInput["b"] != base64.StdEncoding.EncodeToString([]byte("hello asset")) || gotInput["c"] != "hello from disk" {
		t.Fatalf("resolved $file input: %+v", gotInput)
	}

	// .git and traversal are refused
	for _, badPath := range []string{".git/HEAD", "../escape.txt"} {
		code, _, e = pageMCPCall(h, id, map[string]any{
			"t": tok, "op": "call", "server": "github", "tool": "upload", "files": true,
			"input": map[string]any{"c": map[string]any{"$file": map[string]any{"path": badPath}}},
		})
		if code != 400 || e == nil || e["code"] != "bad_request" {
			t.Errorf("bad $file path %q: %d %v", badPath, code, e)
		}
	}
}

func TestArtifactThemeInShellAndRuntime(t *testing.T) {
	noAgents(t)
	h := artifacts(t)
	if err := settings.Save(settings.Settings{Theme: "dark"}); err != nil {
		t.Fatal(err)
	}
	id := publishFor(t, h, nil)
	shellBody := pageGet(h, ArtifactPagePath+id+"/", "Sec-Fetch-Dest", "document").Body.String()
	if !strings.Contains(shellBody, `<html data-theme="dark">`) || !strings.Contains(shellBody, `"theme":"dark"`) {
		t.Fatalf("shell missing dark theme: %.400s", shellBody)
	}
	pageBody := pageGet(h, ArtifactPagePath+id+"/", "Sec-Fetch-Dest", "iframe").Body.String()
	if !strings.Contains(pageBody, `"theme":"dark"`) || !strings.Contains(pageBody, `"contract":"0.2.110"`) {
		t.Fatalf("runtime missing theme/contract: %.800s", pageBody)
	}
}

// A project file in a tool's input is read only once the viewer allowed the
// page to read the files, however deep the input holds it: without the
// shell's word nothing is read, no tool runs, and the shell is told to ask.
func TestArtifactMCPFileArgsNeedTheFilesConsent(t *testing.T) {
	h := artifacts(t)
	proj := t.TempDir()
	os.WriteFile(filepath.Join(proj, "note.txt"), []byte("hello from disk"), 0o600)
	f := &fakeHub{
		on:      true,
		servers: map[string][]HubServer{"": {{Name: "github"}}},
		tools:   map[string][]HubTool{"": {{Server: "github", Tool: "upload", Spec: hubSpec("upload")}}},
	}
	withHub(t, f)
	id := publishFor(t, h, map[string]any{
		"assets": map[string]any{},
		"files":  map[string]any{"project": proj},
		"mcp":    map[string]any{"servers": []any{map[string]any{"server": "github", "tools": []string{"upload"}}}},
	})
	tok := shellTokenOf(t, h, id)
	asset, err := artifact.UploadAsset(id, []byte("hello asset"), "text/plain")
	if err != nil {
		t.Fatal(err)
	}
	nested := func(depth int) map[string]any {
		in := map[string]any{"$file": map[string]any{"path": "note.txt"}}
		for range depth {
			in = map[string]any{"in": in}
		}
		return in
	}
	for _, depth := range []int{1, 39, 45, 60} {
		code, _, e := pageMCPCall(h, id, map[string]any{"t": tok, "op": "call", "server": "github", "tool": "upload", "input": nested(depth)})
		if code != 403 || e == nil || e["code"] != "files_consent_required" {
			t.Errorf("a project file %d deep, not allowed: %d %v", depth, code, e)
		}
	}
	if ran := f.ran(); len(ran) != 0 {
		t.Fatalf("a tool ran without the viewer's files consent: %v", ran)
	}
	// an asset is the page's own: no question
	if code, _, e := pageMCPCall(h, id, map[string]any{"t": tok, "op": "call", "server": "github", "tool": "upload", "input": map[string]any{"a": map[string]any{"$file": asset.ID}}}); code != 200 || e != nil {
		t.Fatalf("an asset: %d %v", code, e)
	}
	if code, _, e := pageMCPCall(h, id, map[string]any{"t": tok, "op": "call", "server": "github", "tool": "upload", "files": true, "input": nested(45)}); code != 200 || e != nil {
		t.Fatalf("allowed: %d %v", code, e)
	}
	if ran := f.ran(); len(ran) != 2 || !strings.Contains(ran[1], "hello from disk") {
		t.Fatalf("allowed, the tool heard %v", ran)
	}
}

// A page stops an agent's run, and hears which threads there are, only
// when its version declares customAnchors; the viewer's own Stop always
// works.
func TestArtifactPageStopNeedsCustomAnchors(t *testing.T) {
	noAgents(t)
	h := artifacts(t)
	for _, c := range []struct {
		decl map[string]any
		want bool
	}{{map[string]any{}, false}, {map[string]any{"customAnchors": true}, true}} {
		id := publishFor(t, h, map[string]any{"comments": c.decl})
		tok := shellTokenOf(t, h, id)
		code, out := commentCall(h, id, map[string]any{"t": tok, "op": "create", "text": "Look here"})
		if code != 200 {
			t.Fatalf("create: %d %v", code, out)
		}
		tid := out["threadId"].(string)
		if code, out = commentCall(h, id, map[string]any{"t": tok, "op": "list"}); code != 200 || out["customAnchors"] != c.want {
			t.Errorf("%v: the list says customAnchors=%v", c.decl, out["customAnchors"])
		}
		// queued, so a stop takes it out
		sends.Lock()
		sends.queue[id] = []sendJob{{thread: tid}}
		sends.Unlock()
		t.Cleanup(func() { sends.Lock(); delete(sends.queue, id); sends.Unlock() })
		queued := func() int { sends.Lock(); defer sends.Unlock(); return len(sends.queue[id]) }
		code, out = commentCall(h, id, map[string]any{"t": tok, "op": "stop", "thread": tid, "page": true})
		if stopped := code == 200 && queued() == 0; stopped != c.want {
			t.Errorf("%v: the page's stop: %d %v, %d queued", c.decl, code, out, queued())
		}
		if code, out = commentCall(h, id, map[string]any{"t": tok, "op": "stop", "thread": tid}); code != 200 || queued() != 0 {
			t.Errorf("%v: the viewer's stop: %d %v, %d queued", c.decl, code, out, queued())
		}
	}
}
