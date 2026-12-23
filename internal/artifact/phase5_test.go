package artifact

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPhase5EndpointsSandboxAndOpenAPI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	capsRaw := json.RawMessage(`{
		"db": {},
		"endpoints": {
			"openapi": "3.1.0",
			"info": {"title": "Todo API", "version": "1.0.0"},
			"paths": {
				"/items": {"get": {}, "post": {}},
				"/items/{id}": {"get": {}, "delete": {}}
			}
		}
	}`)
	caps, err := ParseCapabilities(capsRaw)
	if err != nil {
		t.Fatalf("ParseCapabilities: %v", err)
	}
	handler := `export default async function(req, ctx) {
		if (req.method === "POST" && req.path === "/items") {
			const id = "it_" + String(req.body.name || "x");
			await ctx.db.set("items/" + id, { name: req.body.name, tag: req.query.tag || "" });
			return { status: 201, headers: { "X-Handler": "moejs", "Set-Cookie": "blocked=1" }, body: { id: id, name: req.body.name } };
		}
		if (req.method === "GET" && req.params && req.params.id) {
			const doc = await ctx.db.get("items/" + req.params.id);
			if (!doc) return { status: 404, body: { error: "missing" } };
			return { status: 200, body: doc.data };
		}
		const all = await ctx.db.query("items");
		return { status: 200, body: { count: all.length } };
	}`
	a, err := PublishPage(Publish{
		Page:         []byte("<!doctype html><title>EP</title><p>hi</p>"),
		Capabilities: caps,
		Files: map[string][]byte{
			"_endpoints.js": []byte(handler),
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	who, err := LocalViewer()
	if err != nil {
		t.Fatalf("LocalViewer: %v", err)
	}

	// Undeclared route is refused before executing handler.
	if _, err := InvokeEndpoint(context.Background(), a.ID, 0, EndpointRequest{Method: "GET", Path: "/undeclared"}, who); err == nil {
		t.Fatal("expected undeclared route to be rejected")
	}

	// POST creates doc in db, strips Set-Cookie, preserves X-Handler.
	res, err := InvokeEndpoint(context.Background(), a.ID, 0, EndpointRequest{
		Method: "POST",
		Path:   "/items",
		Query:  map[string]string{"tag": "urgent"},
		Body:   map[string]any{"name": "milk"},
	}, who)
	if err != nil {
		t.Fatalf("InvokeEndpoint POST: %v", err)
	}
	if res.Status != 201 {
		t.Fatalf("status=%d want 201", res.Status)
	}
	if res.Headers["X-Handler"] != "moejs" {
		t.Fatalf("missing X-Handler header: %#v", res.Headers)
	}
	for k := range res.Headers {
		if strings.EqualFold(k, "Set-Cookie") {
			t.Fatalf("Set-Cookie should have been stripped: %#v", res.Headers)
		}
	}

	// GET with path param {id} reads back from artifact db.
	got, err := InvokeEndpoint(context.Background(), a.ID, 0, EndpointRequest{Method: "GET", Path: "/items/it_milk"}, who)
	if err != nil {
		t.Fatalf("InvokeEndpoint GET /items/{id}: %v", err)
	}
	if got.Status != 200 {
		t.Fatalf("GET status=%d want 200", got.Status)
	}
	m, _ := got.Body.(map[string]any)
	if m["name"] != "milk" || m["tag"] != "urgent" {
		t.Fatalf("unexpected GET body: %#v", got.Body)
	}

	// RunEndpointScript runs ad-hoc script with db, args, and console logs.
	sr, err := RunEndpointScript(context.Background(), a.ID, 0, `
		console.log("checking", args.key);
		const d = await db.get("items/" + args.key);
		return { found: !!d, name: d && d.data.name };
	`, json.RawMessage(`{"key":"it_milk"}`), who)
	if err != nil {
		t.Fatalf("RunEndpointScript: %v", err)
	}
	if sr.Error != "" {
		t.Fatalf("script error: %s", sr.Error)
	}
	if !strings.Contains(sr.Logs, "checking it_milk") {
		t.Fatalf("logs=%q want 'checking it_milk'", sr.Logs)
	}
	rm, _ := sr.Result.(map[string]any)
	if rm["found"] != true || rm["name"] != "milk" {
		t.Fatalf("unexpected script result: %#v", sr.Result)
	}

	// Timeout enforcement interrupts infinite loop promptly.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	sr2, err := RunEndpointScript(ctx, a.ID, 0, `while (true) {}`, nil, who)
	if err == nil && (sr2 == nil || sr2.Error == "") {
		t.Fatal("expected infinite loop script to terminate with error")
	}
}

// Every viewer has one server state, so a page can't declare one a viewer
// or a room: it would show each what the others wrote as their own.
func TestServerScopeIsTheArtifact(t *testing.T) {
	for _, scope := range []string{"viewer", "room", "me"} {
		if _, err := ParseCapabilities(json.RawMessage(`{"server": {"scope": "` + scope + `"}}`)); err == nil {
			t.Errorf("scope %s was taken", scope)
		}
	}
	for _, ok := range []string{`{}`, `{"scope": "artifact"}`, `{"entry": "_server.js"}`} {
		if _, err := ParseCapabilities(json.RawMessage(`{"server": ` + ok + `}`)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
}

func TestPhase5ServerSyncIdempotentTextReducerAndFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := ParseCapabilities(json.RawMessage(`{"server": {"scope": "artifact", "entry": "_server.js"}}`))
	if err != nil {
		t.Fatalf("ParseCapabilities: %v", err)
	}
	reducer := `export default function reduce(state, ops) {
		var total = 0;
		for (var k in state) {
			if (typeof state[k] === "number") total += state[k];
		}
		return { state: state, computed: { sum: total, doubled: total * 2 } };
	}`
	a, err := PublishPage(Publish{
		Page:         []byte("<!doctype html><title>SRV</title><p>sync</p>"),
		Capabilities: caps,
		Files: map[string][]byte{
			"_server.js": []byte(reducer),
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	ch, unsub := WatchServer(a.ID)
	defer unsub()

	hello := "Hello World"
	ops := []ServerOp{
		{ID: "op-1", Kind: "set", Key: "a", Value: 10},
		{ID: "op-2", Kind: "set", Key: "b", Value: 5},
		{ID: "op-3", Kind: "text", Key: "notes", TextOp: &ServerTextOp{Set: &hello}},
		{ID: "op-4", Kind: "text", Key: "notes", TextOp: &ServerTextOp{Index: 6, Delete: 5, Insert: "Magpie"}},
	}
	who, err := LocalViewer()
	if err != nil {
		t.Fatalf("LocalViewer: %v", err)
	}
	snap, err := SyncServerOps(context.Background(), a.ID, 0, 0, ops, who)
	if err != nil {
		t.Fatalf("SyncServerOps: %v", err)
	}
	if snap.Seq != 4 {
		t.Fatalf("seq=%d want 4", snap.Seq)
	}
	if snap.Texts["notes"] != "Hello Magpie" {
		t.Fatalf("text=%q want 'Hello Magpie'", snap.Texts["notes"])
	}
	if snap.Computed["sum"] != float64(15) || snap.Computed["doubled"] != float64(30) {
		t.Fatalf("computed=%#v want sum=15 doubled=30", snap.Computed)
	}

	select {
	case seq := <-ch:
		if seq != 4 {
			t.Fatalf("watched seq=%d want 4", seq)
		}
	case <-time.After(time.Second):
		t.Fatal("expected WatchServer notification")
	}

	// Re-submitting exact same op IDs must be strictly idempotent (no duplicate seq).
	snap2, err := SyncServerOps(context.Background(), a.ID, 0, 0, ops, who)
	if err != nil {
		t.Fatalf("SyncServerOps retry: %v", err)
	}
	if snap2.Seq != 4 || len(snap2.Journal) != 4 {
		t.Fatalf("retry duplicated ops: seq=%d len=%d", snap2.Seq, len(snap2.Journal))
	}

	// Scoped files put/get/delete.
	fm, err := PutServerFile(a.ID, 0, "draft.md", "text/markdown", "# Hi")
	if err != nil {
		t.Fatalf("PutServerFile: %v", err)
	}
	if fm.Name != "draft.md" || fm.Size != 4 {
		t.Fatalf("unexpected file meta: %#v", fm)
	}
	st, err := GetServerState(a.ID, 0, 4)
	if err != nil {
		t.Fatalf("GetServerState: %v", err)
	}
	if st.Files["draft.md"].Text != "# Hi" {
		t.Fatalf("missing saved file: %#v", st.Files)
	}
	deleted, err := DeleteServerFile(a.ID, 0, "draft.md")
	if err != nil || !deleted {
		t.Fatalf("DeleteServerFile deleted=%v err=%v", deleted, err)
	}
}

func TestPhase5DesktopThreeTierPermissions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	projDir := filepath.Join(home, "project")
	outsideFile := filepath.Join(home, "outside.txt")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	caps, err := ParseCapabilities(json.RawMessage(`{"desktop": {"title": "Native Note", "width": 900, "height": 620}}`))
	if err != nil {
		t.Fatalf("ParseCapabilities: %v", err)
	}
	a, err := PublishPage(Publish{
		Page:         []byte("<!doctype html><title>Desk</title><p>native</p>"),
		Capabilities: caps,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Starts at default tier.
	tier, err := GetDesktopTier(a.ID)
	if err != nil || tier != DesktopTierDefault {
		t.Fatalf("initial tier=%q err=%v want default", tier, err)
	}

	// RequiredDesktopTier boundaries.
	if RequiredDesktopTier("childProcess", "exec") != DesktopTierFull {
		t.Fatal("childProcess must require full tier")
	}
	if RequiredDesktopTier("pty", "spawn") != DesktopTierFull {
		t.Fatal("pty must require full tier")
	}
	if RequiredDesktopTier("globalShortcut", "register") != DesktopTierApp {
		t.Fatal("globalShortcut must require app tier")
	}
	if RequiredDesktopTier("window", "setBounds") != DesktopTierDefault {
		t.Fatal("window must be default tier")
	}

	// Default tier allows relative appdata paths, blocks traversal & project & outside paths.
	p, reqTier, err := ResolveDesktopPath(a.ID, projDir, DesktopTierDefault, "notes/todo.json")
	if err != nil || reqTier != DesktopTierDefault || !strings.Contains(p, "appdata") {
		t.Fatalf("default appdata path failed: p=%q req=%q err=%v", p, reqTier, err)
	}
	if _, _, err := ResolveDesktopPath(a.ID, projDir, DesktopTierDefault, "../../escape.txt"); err == nil {
		t.Fatal("default tier must block relative traversal outside appdata")
	}
	if _, need, err := ResolveDesktopPath(a.ID, projDir, DesktopTierDefault, filepath.Join(projDir, "readme.md")); err == nil || need != DesktopTierApp {
		t.Fatalf("default tier must require app tier for project dir: need=%q err=%v", need, err)
	}

	// App tier allows project dir, still blocks outside paths.
	if err := SetDesktopTier(a.ID, DesktopTierApp); err != nil {
		t.Fatalf("SetDesktopTier(app): %v", err)
	}
	if _, reqTier, err := ResolveDesktopPath(a.ID, projDir, DesktopTierApp, filepath.Join(projDir, "readme.md")); err != nil || reqTier != DesktopTierApp {
		t.Fatalf("app tier should allow project dir: req=%q err=%v", reqTier, err)
	}
	if _, need, err := ResolveDesktopPath(a.ID, projDir, DesktopTierApp, outsideFile); err == nil || need != DesktopTierFull {
		t.Fatalf("app tier must require full tier for arbitrary files: need=%q err=%v", need, err)
	}

	// Full tier allows outside file and persists on disk.
	if err := SetDesktopTier(a.ID, DesktopTierFull); err != nil {
		t.Fatalf("SetDesktopTier(full): %v", err)
	}
	gotTier, err := GetDesktopTier(a.ID)
	if err != nil || gotTier != DesktopTierFull {
		t.Fatalf("persisted tier=%q err=%v want full", gotTier, err)
	}
	if _, reqTier, err := ResolveDesktopPath(a.ID, projDir, DesktopTierFull, outsideFile); err != nil || reqTier != DesktopTierFull {
		t.Fatalf("full tier should allow outside file: req=%q err=%v", reqTier, err)
	}
}

// A tier saved by v0.1.7135 may be one the page gave itself: it says no
// viewer chose it, so it counts for nothing and the viewer is asked again.
func TestDesktopTierWithoutViewerIsAskedAgain(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := ParseCapabilities(json.RawMessage(`{"desktop": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Desk</title>"), Capabilities: caps})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(desktopPermsPath(a.ID), []byte(`{"tier":"full","updatedAt":"2026-12-23T02:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := GetDesktopTier(a.ID); err != nil || got != DesktopTierDefault {
		t.Fatalf("a tier with no viewer behind it reads %q, %v", got, err)
	}
	if err := SetDesktopTier(a.ID, DesktopTierFull); err != nil {
		t.Fatal(err)
	}
	if got, _ := GetDesktopTier(a.ID); got != DesktopTierFull {
		t.Fatalf("the viewer's tier reads %q", got)
	}
}
