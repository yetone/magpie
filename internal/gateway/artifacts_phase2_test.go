package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/magpie/internal/artifact"
)

func TestArtifactCommentsMCPTool(t *testing.T) {
	h := artifacts(t)
	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{
		"html": "<!doctype html><title>Doc</title><p>Hello</p>",
	})
	if isErr {
		t.Fatal(said)
	}
	id := publishedID(t, said)

	// Seed a thread with an image attachment
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	imgID, err := artifact.SaveCommentImage(id, png, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	th1, err := artifact.StartThread(id, artifact.NewThread{
		Label:   "Intro",
		Version: 1,
		Author:  "u_owner",
		Text:    "Please brighten the heading",
		Images:  []string{imgID},
	})
	if err != nil {
		t.Fatal(err)
	}
	th2, err := artifact.StartThread(id, artifact.NewThread{
		Label:   "Footer",
		Version: 1,
		Author:  "u_owner",
		Text:    "Fix typo",
	})
	if err != nil {
		t.Fatal(err)
	}

	// status
	said, isErr = artifactsCall(t, h, artifactCommentsTool, map[string]any{"id": id, "action": "status"})
	if isErr {
		t.Fatal(said)
	}
	var st map[string]any
	if err := json.Unmarshal([]byte(said), &st); err != nil || st["open"] != float64(2) || st["resolved"] != float64(0) {
		t.Fatalf("status: %s", said)
	}
	stamp1 := st["stamp"].(string)

	// read with pagination (limit=1)
	said, isErr = artifactsCall(t, h, artifactCommentsTool, map[string]any{"id": id, "action": "read", "limit": 1})
	if isErr {
		t.Fatal(said)
	}
	var page1 map[string]any
	if err := json.Unmarshal([]byte(said), &page1); err != nil || page1["next_cursor"] != "1" {
		t.Fatalf("read page 1: %s", said)
	}

	// read single thread includes image file_path
	said, isErr = artifactsCall(t, h, artifactCommentsTool, map[string]any{"id": id, "action": "read", "thread_id": th1.ID})
	if isErr || !strings.Contains(said, imgID) || !strings.Contains(said, "file_path") {
		t.Fatalf("read single thread: %v %s", isErr, said)
	}

	// reply as agent
	said, isErr = artifactsCall(t, h, artifactCommentsTool, map[string]any{
		"id": id, "action": "reply", "thread_id": th1.ID, "text": "Updated the heading color!",
	}, MemoryClientHeader, "claude-code")
	if isErr || !strings.Contains(said, "Updated the heading color!") {
		t.Fatalf("reply: %v %s", isErr, said)
	}

	// resolve & reopen & filter
	if said, isErr = artifactsCall(t, h, artifactCommentsTool, map[string]any{"id": id, "action": "resolve", "thread_id": th1.ID}); isErr || !strings.Contains(said, `"resolved": true`) {
		t.Fatalf("resolve: %v %s", isErr, said)
	}
	said, isErr = artifactsCall(t, h, artifactCommentsTool, map[string]any{"id": id, "action": "read", "status": "open"})
	if isErr || !strings.Contains(said, th2.ID) || strings.Contains(said, th1.ID) {
		t.Fatalf("filter open: %v %s", isErr, said)
	}
	if said, isErr = artifactsCall(t, h, artifactCommentsTool, map[string]any{"id": id, "action": "reopen", "thread_id": th1.ID}); isErr || !strings.Contains(said, `"resolved": false`) {
		t.Fatalf("reopen: %v %s", isErr, said)
	}

	// watch returns immediately when after_stamp is stale
	said, isErr = artifactsCall(t, h, artifactCommentsTool, map[string]any{
		"id": id, "action": "watch", "after_stamp": stamp1, "timeout_seconds": 2,
	})
	if isErr || !strings.Contains(said, `"changed": true`) {
		t.Fatalf("watch stale stamp: %v %s", isErr, said)
	}

	// watch wakes up when a new comment arrives in another goroutine
	curStamp := artifact.CommentsStamp(id)
	done := make(chan string, 1)
	go func() {
		res, _ := artifactsCall(t, h, artifactCommentsTool, map[string]any{
			"id": id, "action": "watch", "after_stamp": curStamp, "timeout_seconds": 5,
		})
		done <- res
	}()
	time.Sleep(120 * time.Millisecond)
	if _, err := artifact.Reply(id, th2.ID, "u_owner", "", "Ping!", false); err != nil {
		t.Fatal(err)
	}
	select {
	case res := <-done:
		if !strings.Contains(res, `"changed": true`) || !strings.Contains(res, "Ping!") {
			t.Fatalf("watch live wakeup: %s", res)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("watch timed out waiting for live comment")
	}

	// delete thread
	if said, isErr = artifactsCall(t, h, artifactCommentsTool, map[string]any{"id": id, "action": "delete", "thread_id": th2.ID}); isErr || !strings.Contains(said, `"deleted": true`) {
		t.Fatalf("delete thread: %v %s", isErr, said)
	}
}

func TestArtifactCheckMCPToolVerifyAndCDPPreview(t *testing.T) {
	h := artifacts(t)
	badHTML := `<html><head><script type="application/json">{bad json <tag>}</script></head><body>
		<img src="/_blob/` + strings.Repeat("a", 32) + `">
		<script src="missing.js"></script>
		<script>claude.use("sample"); claude.use("notifications");</script>
	</body></html>`
	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{
		"html":         badHTML,
		"capabilities": map[string]any{"notifications": map[string]any{}},
	})
	if isErr {
		t.Fatal(said)
	}
	id := publishedID(t, said)

	// Static verify catches every issue
	said, isErr = artifactsCall(t, h, artifactCheckTool, map[string]any{"id": id, "action": "verify"})
	if isErr {
		t.Fatal(said)
	}
	for _, want := range []string{"missing_doctype", "missing_title", "invalid_json_script", "unescaped_json_script", "missing_asset", "missing_file", "undeclared_capability", "unserved_capability"} {
		if !strings.Contains(said, want) {
			t.Errorf("verify missing %s in:\n%s", want, said)
		}
	}

	// Preview falls back gracefully when no Chrome binary exists
	origBrowser := artifactCheckBrowser
	artifactCheckBrowser = func() string { return "" }
	t.Cleanup(func() { artifactCheckBrowser = origBrowser })
	said, isErr = artifactsCall(t, h, artifactCheckTool, map[string]any{"id": id, "action": "preview"})
	if isErr || !strings.Contains(said, `"browser_available": false`) {
		t.Fatalf("preview fallback: %v %s", isErr, said)
	}

	// Preview via real runCDPSession against a fake loopback CDP WebSocket server
	fakePNG := base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	cdpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			_, raw, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var req struct {
				ID     int    `json:"id"`
				Method string `json:"method"`
			}
			json.Unmarshal(raw, &req)
			switch req.Method {
			case "Page.navigate":
				b, _ := json.Marshal(map[string]any{"id": req.ID, "result": map[string]any{"frameId": "f1"}})
				conn.Write(r.Context(), websocket.MessageText, b)
				for _, ev := range []map[string]any{
					{"method": "Runtime.consoleAPICalled", "params": map[string]any{"type": "error", "args": []any{map[string]any{"value": "boom console"}}}},
					{"method": "Runtime.exceptionThrown", "params": map[string]any{"exceptionDetails": map[string]any{"text": "Uncaught TypeError"}}},
					{"method": "Page.loadEventFired", "params": map[string]any{}},
				} {
					eb, _ := json.Marshal(ev)
					conn.Write(r.Context(), websocket.MessageText, eb)
				}
			case "Runtime.evaluate":
				res := map[string]any{"result": map[string]any{"value": map[string]any{
					"title": "Demo", "bodyTextLength": 42, "scrollWidth": 450, "innerWidth": 400,
					"horizontalOverflow": true, "brokenImages": []string{"/_blob/bad"},
				}}}
				b, _ := json.Marshal(map[string]any{"id": req.ID, "result": res})
				conn.Write(r.Context(), websocket.MessageText, b)
			case "Page.captureScreenshot":
				b, _ := json.Marshal(map[string]any{"id": req.ID, "result": map[string]any{"data": fakePNG}})
				conn.Write(r.Context(), websocket.MessageText, b)
			default:
				b, _ := json.Marshal(map[string]any{"id": req.ID, "result": map[string]any{}})
				conn.Write(r.Context(), websocket.MessageText, b)
			}
		}
	}))
	defer cdpSrv.Close()

	wsURL := "ws" + strings.TrimPrefix(cdpSrv.URL, "http")
	origCDP := artifactCheckCDP
	artifactCheckCDP = func(ctx context.Context, pageURL string, widths []int, theme string, waitMs int, out *artifactOut) ([]previewViewportResult, error) {
		return runCDPSession(ctx, wsURL, pageURL, widths, theme, 50, out)
	}
	t.Cleanup(func() { artifactCheckCDP = origCDP })

	shotDir := t.TempDir()
	said, isErr = artifactsCall(t, h, artifactCheckTool, map[string]any{
		"id": id, "action": "preview", "widths": []int{400}, "theme": "dark", "out_dir": shotDir,
	})
	if isErr {
		t.Fatal(said)
	}
	for _, want := range []string{`"browser_available": true`, `"boom console"`, `"Uncaught TypeError"`, `"horizontal_overflow": true`, `preview-400px-dark.png`} {
		if !strings.Contains(said, want) {
			t.Errorf("preview missing %s in:\n%s", want, said)
		}
	}
	if _, err := os.Stat(filepath.Join(shotDir, "preview-400px-dark.png")); err != nil {
		t.Fatalf("screenshot not written: %v", err)
	}
}

func TestArtifactRoomMCPToolBroadcastAndPeers(t *testing.T) {
	h := artifacts(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{
		"html":         "<!doctype html><title>Room</title>",
		"capabilities": map[string]any{"room": map[string]any{}},
	})
	if isErr {
		t.Fatal(said)
	}
	id := publishedID(t, said)
	tok := pageToken(t, h, ArtifactPagePath+id+"/")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + ArtifactPagePath + id + "/_api/live?t=" + tok
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"null"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	// Read hi, then join lobby & set presence
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	conn.Write(ctx, websocket.MessageText, []byte(`{"t":"join","room":"","ref":1}`))
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}
	conn.Write(ctx, websocket.MessageText, []byte(`{"t":"presence","room":"","patch":{"slide":3}}`))
	time.Sleep(50 * time.Millisecond)

	// artifact_room peers sees the live viewer and presence
	said, isErr = artifactsCall(t, h, artifactRoomTool, map[string]any{"id": id, "action": "peers"})
	if isErr || !strings.Contains(said, `"count": 1`) || !strings.Contains(said, `"slide": 3`) {
		t.Fatalf("peers: %v %s", isErr, said)
	}

	// artifact_room send broadcasts live message to connected peer
	said, isErr = artifactsCall(t, h, artifactRoomTool, map[string]any{
		"id": id, "action": "send", "topic": "goto", "data": map[string]any{"slide": 5},
	}, MemoryClientHeader, "codex")
	if isErr || !strings.Contains(said, `"reached": 1`) {
		t.Fatalf("send: %v %s", isErr, said)
	}
	_, raw, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"topic":"goto"`) || !strings.Contains(string(raw), `"slide":5`) || !strings.Contains(string(raw), `"kind":"agent"`) {
		t.Fatalf("peer got unexpected msg: %s", raw)
	}
}

func TestArtifactPublishReadListDeletePhase2(t *testing.T) {
	h := artifacts(t)
	rootDir := t.TempDir()
	os.WriteFile(filepath.Join(rootDir, "index.html"), []byte("<!doctype html><title>Board</title><p>v1</p>"), 0o600)
	os.WriteFile(filepath.Join(rootDir, "style.css"), []byte("body{color:red}"), 0o600)
	os.WriteFile(filepath.Join(rootDir, "logo.png"), []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2}, 0o600)
	os.WriteFile(filepath.Join(rootDir, "notes.txt"), []byte("hello asset"), 0o600)

	// Publish using root + icon + session_context + pin
	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{
		"root":            rootDir,
		"file_path":       "index.html",
		"files":           map[string]any{"style.css": "style.css"},
		"capabilities":    map[string]any{"assets": map[string]any{}},
		"icon":            "kanban",
		"session_context": "Sprint 42 board",
		"pin":             true,
	})
	if isErr {
		t.Fatal(said)
	}
	id := publishedID(t, said)

	// Targeted edits publish v2 cleanly
	said, isErr = artifactsCall(t, h, artifactPublishTool, map[string]any{
		"id": id,
		"edits": []any{
			map[string]any{"old_str": "<p>v1</p>", "new_str": "<p>v2</p>"},
			map[string]any{"path": "style.css", "old_str": "red", "new_str": "blue"},
		},
	})
	if isErr || !strings.Contains(said, "version 2") {
		t.Fatalf("edits publish: %v %s", isErr, said)
	}

	// Metadata-only update does NOT bump version
	said, isErr = artifactsCall(t, h, artifactPublishTool, map[string]any{
		"id": id, "icon": "rocket", "session_context": "Sprint 43 board",
	})
	if isErr || !strings.Contains(said, "version 2") || !strings.Contains(said, "rocket") {
		t.Fatalf("meta-only update: %v %s", isErr, said)
	}

	// Batch upload assets via asset:true + file_paths under root
	said, isErr = artifactsCall(t, h, artifactPublishTool, map[string]any{
		"id": id, "asset": true, "root": rootDir, "file_paths": []string{"logo.png", "notes.txt"},
	})
	if isErr {
		t.Fatal(said)
	}
	var upOut struct {
		Assets []struct {
			ID          string `json:"id"`
			ContentType string `json:"contentType"`
		} `json:"assets"`
	}
	if err := json.Unmarshal([]byte(said), &upOut); err != nil || len(upOut.Assets) != 2 {
		t.Fatalf("asset upload: %s", said)
	}
	txtAssetID := upOut.Assets[1].ID

	// Publish second artifact copying static file + copying asset from first
	said, isErr = artifactsCall(t, h, artifactPublishTool, map[string]any{
		"html":  "<!doctype html><title>Child</title><p>child</p>",
		"files": map[string]any{"copied.css": map[string]any{"artifact": id, "path": "style.css"}},
	})
	if isErr {
		t.Fatal(said)
	}
	id2 := publishedID(t, said)
	said, isErr = artifactsCall(t, h, artifactPublishTool, map[string]any{
		"id": id2, "asset": true, "from_id": id, "asset_ids": []string{txtAssetID},
	})
	if isErr || !strings.Contains(said, "copiedFrom") {
		t.Fatalf("asset copy: %v %s", isErr, said)
	}

	// read_artifact batch paths + out_dir + asset_id
	outDir := t.TempDir()
	said, isErr = artifactsCall(t, h, artifactReadTool, map[string]any{
		"id": id, "paths": []string{"index.html", "style.css"}, "out_dir": outDir,
	})
	if isErr || !strings.Contains(said, "pinned: true") || !strings.Contains(said, "Sprint 43 board") {
		t.Fatalf("read batch: %v %s", isErr, said)
	}
	if b, err := os.ReadFile(filepath.Join(outDir, "style.css")); err != nil || string(b) != "body{color:blue}" {
		t.Fatalf("exported style.css: %q %v", b, err)
	}
	said, isErr = artifactsCall(t, h, artifactReadTool, map[string]any{"id": id, "asset_id": txtAssetID})
	if isErr || !strings.Contains(said, "hello asset") {
		t.Fatalf("read asset: %v %s", isErr, said)
	}

	// list_artifacts scopes: pinned, files, assets, cursor
	said, isErr = artifactsCall(t, h, artifactListTool, map[string]any{"scope": "pinned"})
	if isErr || !strings.Contains(said, id) || strings.Contains(said, id2) {
		t.Fatalf("list pinned: %v %s", isErr, said)
	}
	said, isErr = artifactsCall(t, h, artifactListTool, map[string]any{"scope": "files", "id": id2})
	if isErr || !strings.Contains(said, "copied.css") {
		t.Fatalf("list files: %v %s", isErr, said)
	}
	said, isErr = artifactsCall(t, h, artifactListTool, map[string]any{"scope": "assets", "id": id, "limit": 1})
	if isErr || !strings.Contains(said, `"next_cursor": "1"`) {
		t.Fatalf("list assets page 1: %v %s", isErr, said)
	}

	// delete_artifact with asset_id deletes only the asset, keeping artifact alive
	said, isErr = artifactsCall(t, h, artifactDeleteTool, map[string]any{"id": id, "asset_id": txtAssetID})
	if isErr || !strings.Contains(said, txtAssetID) {
		t.Fatalf("delete asset: %v %s", isErr, said)
	}
	if _, err := artifact.Get(id); err != nil {
		t.Fatalf("artifact was deleted when deleting single asset: %v", err)
	}
}

func TestArtifactDataPhase2(t *testing.T) {
	h := artifacts(t)
	said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{
		"html": "<!doctype html><title>App</title>",
		"capabilities": map[string]any{
			"db": map[string]any{"rules": []any{map[string]any{"path": "secret", "read": "admin", "write": "admin"}}},
		},
	})
	if isErr {
		t.Fatal(said)
	}
	id := publishedID(t, said)

	// file_path bulk batch import
	seedDir := t.TempDir()
	batchFile := filepath.Join(seedDir, "seed.json")
	os.WriteFile(batchFile, []byte(`[
		{"op":"set","path":"tasks/t1","data":{"n":1,"dropMe":"yes"},"if_version":0},
		{"op":"set","path":"tasks/t2","data":{"n":2}},
		{"op":"set","path":"tasks/t3","data":{"n":3}},
		{"op":"set","path":"secret/s1","data":{"v":"top"}}
	]`), 0o600)
	if said, isErr = artifactsCall(t, h, artifactDataTool, map[string]any{"id": id, "action": "batch", "file_path": batchFile}); isErr {
		t.Fatalf("batch file_path: %s", said)
	}

	// __delete__ + if_version conflict & success
	if said, isErr = artifactsCall(t, h, artifactDataTool, map[string]any{
		"id": id, "action": "update", "path": "tasks/t1", "if_version": 9, "data": map[string]any{"n": 10},
	}); !isErr || !strings.Contains(said, "conflict") {
		t.Fatalf("stale if_version: %v %s", isErr, said)
	}
	if said, isErr = artifactsCall(t, h, artifactDataTool, map[string]any{
		"id": id, "action": "update", "path": "tasks/t1", "if_version": 1,
		"data": map[string]any{"dropMe": map[string]any{"__delete__": true}},
	}); isErr {
		t.Fatalf("update __delete__: %s", said)
	}
	said, isErr = artifactsCall(t, h, artifactDataTool, map[string]any{"id": id, "action": "get", "path": "tasks/t1"})
	if isErr || strings.Contains(said, "dropMe") {
		t.Fatalf("dropMe still present: %v %s", isErr, said)
	}

	// cursor pagination + out_dir export
	exportDir := t.TempDir()
	said, isErr = artifactsCall(t, h, artifactDataTool, map[string]any{
		"id": id, "action": "query", "path": "tasks", "order_by": "n", "limit": 2, "out_dir": exportDir,
	})
	if isErr || !strings.Contains(said, `"next_cursor": "o:2"`) {
		t.Fatalf("query export: %v %s", isErr, said)
	}
	if _, err := os.Stat(filepath.Join(exportDir, "tasks", "t1.json")); err != nil {
		t.Fatalf("exported json missing: %v", err)
	}

	// as_level view refuses write & hides admin-only doc
	if said, isErr = artifactsCall(t, h, artifactDataTool, map[string]any{
		"id": id, "action": "set", "path": "tasks/t9", "data": map[string]any{"x": 1}, "as_level": "view",
	}); !isErr || !strings.Contains(said, "as_level 'view'") {
		t.Fatalf("as_level view write: %v %s", isErr, said)
	}
	said, isErr = artifactsCall(t, h, artifactDataTool, map[string]any{
		"id": id, "action": "get", "path": "secret/s1", "as_level": "interact",
	})
	if isErr || !strings.Contains(said, "no document") {
		t.Fatalf("as_level interact reading admin secret: %v %s", isErr, said)
	}
	said, isErr = artifactsCall(t, h, artifactDataTool, map[string]any{
		"id": id, "action": "get", "path": "secret/s1", "as_level": "admin",
	})
	if isErr || !strings.Contains(said, "top") {
		t.Fatalf("as_level admin reading admin secret: %v %s", isErr, said)
	}

	// profiles action
	said, isErr = artifactsCall(t, h, artifactDataTool, map[string]any{"id": id, "action": "profiles"})
	if isErr || !strings.Contains(said, `"isOwner": true`) {
		t.Fatalf("profiles: %v %s", isErr, said)
	}
}
