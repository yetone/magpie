package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

func TestPhase12ArtifactEditMCPArtifactServerTelemetryPreviewAndRepl(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := New()
	h := srv.Handler()

	// 1. Target artifact exposing an OpenAPI endpoint (for kind:"artifact" MCP server).
	epCaps, err := artifact.ParseCapabilities(json.RawMessage(`{
		"endpoints": {"openapi": "3.1.0", "paths": {"/double": {"post": {"operationId": "double_num", "summary": "Doubles x"}}}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	epArt, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>CalcEP</title><p>calc</p>"),
		Capabilities: epCaps,
		Files: map[string][]byte{
			"_endpoints.js": []byte(`export default async function(req) { return { status: 200, body: { doubled: (req.body.x || 0) * 2 } }; }`),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2. Caller artifact declaring artifact, db, and mcp.artifactServers pointing at epArt.
	callerCapsRaw := `{
		"artifact": {},
		"db": {},
		"mcp": {"artifactServers": [{"server": "calc", "artifact": "` + epArt.ID + `", "tools": ["double_num"]}]}
	}`
	callerCaps, err := artifact.ParseCapabilities(json.RawMessage(callerCapsRaw))
	if err != nil {
		t.Fatalf("ParseCapabilities artifactServers: %v", err)
	}
	art, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>Caller12</title><p>HELLO_OLD</p>"),
		Capabilities: callerCaps,
	})
	if err != nil {
		t.Fatal(err)
	}
	ptok, err := artifact.PageToken(art.ID)
	if err != nil {
		t.Fatal(err)
	}
	stok, err := artifact.ShellToken(art.ID)
	if err != nil {
		t.Fatal(err)
	}

	// 2a. Page self-edit via POST /_api/publish with `edits`.
	rrEdit := postLocalJSON(t, h, "/a/"+art.ID+"/_api/publish", map[string]any{
		"t":     ptok,
		"base":  1,
		"label": "surgical edit",
		"edits": []map[string]any{{"old_str": "HELLO_OLD", "new_str": "HELLO_NEW"}},
	})
	if rrEdit.Code != http.StatusOK || !strings.Contains(rrEdit.Body.String(), `"version":"2"`) {
		t.Fatalf("self edit failed: %d %s", rrEdit.Code, rrEdit.Body.String())
	}

	// 2b. MCP artifactServers list, describe, and call (dispatches to epArt's endpoint).
	rrList := postLocalJSON(t, h, "/a/"+art.ID+"/_api/mcp", map[string]any{"t": stok, "op": "list"})
	if rrList.Code != http.StatusOK || !strings.Contains(rrList.Body.String(), `"kind":"artifact"`) || !strings.Contains(rrList.Body.String(), `"double_num"`) {
		t.Fatalf("mcp list artifactServers failed: %d %s", rrList.Code, rrList.Body.String())
	}
	rrCall := postLocalJSON(t, h, "/a/"+art.ID+"/_api/mcp", map[string]any{
		"t": stok, "op": "call", "server": "calc", "tool": "double_num", "input": map[string]any{"x": 21},
		"allowed": map[string]any{"kind": "artifact", "artifact": epArt.ID, "tools": []string{"double_num"}},
	})
	if rrCall.Code != http.StatusOK || !strings.Contains(rrCall.Body.String(), `"doubled":42`) {
		t.Fatalf("mcp call artifactServer failed: %d %s", rrCall.Code, rrCall.Body.String())
	}

	// 3. Telemetry beacon: rejects wrong token, records valid PageToken event, surfaces in artifact_check verify.
	rrTelDeny := postLocalJSON(t, h, "/a/"+art.ID+"/_api/telemetry", map[string]any{
		"t": "wrong", "kind": "error", "message": "boom",
	})
	if rrTelDeny.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for invalid telemetry token, got %d", rrTelDeny.Code)
	}
	rrTel := postLocalJSON(t, h, "/a/"+art.ID+"/_api/telemetry", map[string]any{
		"t": ptok, "kind": "unhandledrejection", "message": "TypeError: x is undefined", "version": 2,
	})
	if rrTel.Code != http.StatusOK || !strings.Contains(rrTel.Body.String(), `"recorded":true`) {
		t.Fatalf("telemetry record failed: %d %s", rrTel.Code, rrTel.Body.String())
	}
	chkJSON, err := artifactCheckToolCall(context.Background(), &artifactCaller{}, artifactArgs{ID: art.ID, Action: "verify"})
	if err != nil || !strings.Contains(chkJSON, "TypeError: x is undefined") || !strings.Contains(chkJSON, "runtime_telemetry") {
		t.Fatalf("artifact_check verify missing runtime_telemetry: err=%v out=%s", err, chkJSON)
	}

	// 4. Preview handler serves real read-only db docs (refusing writes 403) and offline /a/_libs/marked.js.
	db, err := artifact.OpenDB(art.ID, 2, artifact.Viewer{ID: "u_owner", Level: artifact.LevelOwner, Agent: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Set("items/i1", map[string]any{"name": "Seeded"}); err != nil {
		t.Fatal(err)
	}
	latestArt, _ := artifact.Get(art.ID)
	ph, home, err := artifactPreviewHandler(latestArt, latestArt.Latest(), "light")
	if err != nil {
		t.Fatal(err)
	}
	reqGet := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234"+home+"_api/db", strings.NewReader(`{"op":"get","path":"items/i1"}`))
	rrGet := httptest.NewRecorder()
	ph.ServeHTTP(rrGet, reqGet)
	if rrGet.Code != http.StatusOK || !strings.Contains(rrGet.Body.String(), `"Seeded"`) {
		t.Fatalf("preview db get failed: %d %s", rrGet.Code, rrGet.Body.String())
	}
	reqSet := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234"+home+"_api/db", strings.NewReader(`{"op":"set","path":"items/i2","data":{"x":1}}`))
	rrSet := httptest.NewRecorder()
	ph.ServeHTTP(rrSet, reqSet)
	if rrSet.Code != http.StatusForbidden {
		t.Fatalf("expected 403 read-only preview db write, got %d %s", rrSet.Code, rrSet.Body.String())
	}
	reqLib := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1234/a/_libs/marked.js", nil)
	rrLib := httptest.NewRecorder()
	ph.ServeHTTP(rrLib, reqLib)
	if rrLib.Code != http.StatusOK || rrLib.Body.Len() < 1000 {
		t.Fatalf("preview /a/_libs/marked.js failed: code=%d len=%d", rrLib.Code, rrLib.Body.Len())
	}

	// 5. artifact_repl MCP tool orchestration (with stubbed CDP runner).
	prevRepl := artifactReplCDP
	t.Cleanup(func() { artifactReplCDP = prevRepl })
	var gotExpr string
	artifactReplCDP = func(_ context.Context, _ string, expr string, _ int, _ string, _ int, _ *artifactOut) (*replResult, error) {
		gotExpr = expr
		return &replResult{Value: map[string]any{"answer": 42}, Console: []string{"ok"}}, nil
	}
	replOut, err := artifactReplToolCall(context.Background(), &artifactCaller{}, json.RawMessage(`{"id":"`+art.ID+`","action":"eval","expression":"1+41"}`))
	if err != nil || gotExpr != "1+41" || !strings.Contains(replOut, `"answer": 42`) {
		t.Fatalf("artifact_repl eval failed: err=%v expr=%q out=%s", err, gotExpr, replOut)
	}

	// 6. artifact_comments persistent unwatch / resume_replies + status.
	unwOut, err := artifactCommentsToolCall(context.Background(), &artifactCaller{agent: "codex"}, artifactArgs{ID: art.ID, Action: "unwatch"})
	if err != nil || !strings.Contains(unwOut, `"paused": true`) {
		t.Fatalf("unwatch failed: err=%v out=%s", err, unwOut)
	}
	resOut, err := artifactCommentsToolCall(context.Background(), &artifactCaller{agent: "codex"}, artifactArgs{ID: art.ID, Action: "resume_replies"})
	if err != nil || !strings.Contains(resOut, `"watching": true`) || !strings.Contains(resOut, `"paused": false`) {
		t.Fatalf("resume_replies failed: err=%v out=%s", err, resOut)
	}

	// 7. publish_artifact force / overwrite_unread bypasses optimistic version lock.
	if said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{
		"id": art.ID, "version": 1, "html": "<!doctype html><title>Conflict</title><p>fail</p>",
	}); !isErr || !strings.Contains(said, "version") {
		t.Fatalf("expected version conflict without force, got isErr=%v said=%s", isErr, said)
	}
	if said, isErr := artifactsCall(t, h, artifactPublishTool, map[string]any{
		"id": art.ID, "version": 1, "force": true, "html": "<!doctype html><title>Forced</title><p>ok</p>",
	}); isErr || !strings.Contains(said, "version 3") {
		t.Fatalf("expected force publish to succeed as v3, got isErr=%v said=%s", isErr, said)
	}
}
