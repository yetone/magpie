package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

type stubDesktopWindow struct {
	bounds  map[string]any
	options map[string]any
	badge   string
	tray    map[string]any
	regions []map[string]any
}

func (w *stubDesktopWindow) SetOptions(opts map[string]any) map[string]any {
	if w.options == nil {
		w.options = map[string]any{}
	}
	for k, v := range opts {
		w.options[k] = v
	}
	return w.options
}
func (w *stubDesktopWindow) GetOptions() map[string]any { return w.options }
func (w *stubDesktopWindow) SetBounds(b map[string]any) map[string]any {
	w.bounds = b
	return b
}
func (w *stubDesktopWindow) GetBounds() map[string]any              { return w.bounds }
func (w *stubDesktopWindow) Place(string)                           {}
func (w *stubDesktopWindow) Show()                                  {}
func (w *stubDesktopWindow) Hide()                                  {}
func (w *stubDesktopWindow) SetIgnoreMouseEvents(bool)              {}
func (w *stubDesktopWindow) SetVisibleOnAllWorkspaces(bool)         {}
func (w *stubDesktopWindow) SetDraggableRegions(r []map[string]any) { w.regions = r }
func (w *stubDesktopWindow) SetApplicationMenu([]map[string]any)    {}
func (w *stubDesktopWindow) PopupMenu([]map[string]any)             {}
func (w *stubDesktopWindow) SetDockBadge(b string)                  { w.badge = b }
func (w *stubDesktopWindow) SetTray(o map[string]any)               { w.tray = o }
func (w *stubDesktopWindow) RemoveTray()                            { w.tray = nil }
func (w *stubDesktopWindow) ShowNotification(string, string)        {}
func (w *stubDesktopWindow) Hold(bool)                              {}

func postLocalJSON(t *testing.T, handler http.Handler, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, bytes.NewReader(b))
	req.Host = "127.0.0.1:4141"
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Content-Type", "text/plain")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

func TestPhase5EndpointsRouteAndMCPTool(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := artifact.ParseCapabilities(json.RawMessage(`{
		"db": {},
		"endpoints": {
			"openapi": "3.1.0",
			"paths": {"/hello/{name}": {"get": {}}, "/echo": {"post": {}}}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>EP</title><p>ep</p>"),
		Capabilities: caps,
		Files: map[string][]byte{
			"_endpoints.js": []byte(`export default async function(req, ctx) {
				if (req.method === "GET") return { status: 200, body: { hi: req.params.name } };
				await ctx.db.set("echo/last", { text: req.body.text });
				return { status: 201, body: { saved: req.body.text } };
			}`),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ptok, err := artifact.PageToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	srv := New()

	// HTTP POST /a/<id>/_api/endpoints works with PageToken.
	rr := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/endpoints", map[string]any{
		"t": ptok, "method": "GET", "path": "/hello/magpie",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /hello/magpie status=%d body=%s", rr.Code, rr.Body.String())
	}
	var out struct {
		Status int            `json:"status"`
		Body   map[string]any `json:"body"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || out.Status != 200 || out.Body["hi"] != "magpie" {
		t.Fatalf("unexpected endpoint response: %s", rr.Body.String())
	}

	// Undeclared path is rejected.
	rrBad := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/endpoints", map[string]any{
		"t": ptok, "method": "GET", "path": "/nope",
	})
	if rrBad.Code == http.StatusOK {
		t.Fatalf("expected error on undeclared path, got 200: %s", rrBad.Body.String())
	}

	// MCP artifact_endpoints tool: get_endpoints, call_endpoint, run_script.
	txt, err := artifactEndpointsToolCall(context.Background(), json.RawMessage(`{"id":"`+a.ID+`","action":"get_endpoints"}`))
	if err != nil || !strings.Contains(txt, "/hello/{name}") {
		t.Fatalf("get_endpoints failed: err=%v out=%s", err, txt)
	}
	txt2, err := artifactEndpointsToolCall(context.Background(), json.RawMessage(`{"id":"`+a.ID+`","action":"call_endpoint","method":"POST","path":"/echo","body":{"text":"ping"}}`))
	if err != nil || !strings.Contains(txt2, `"saved": "ping"`) {
		t.Fatalf("call_endpoint failed: err=%v out=%s", err, txt2)
	}
	txt3, err := artifactEndpointsToolCall(context.Background(), json.RawMessage(`{"id":"`+a.ID+`","action":"run_script","code":"const d = await db.get('echo/last'); return d.data.text;"}`))
	if err != nil || !strings.Contains(txt3, `"ping"`) {
		t.Fatalf("run_script failed: err=%v out=%s", err, txt3)
	}
}

func TestPhase5ServerSyncRoute(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := artifact.ParseCapabilities(json.RawMessage(`{"server": {"scope": "artifact"}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>SRV</title><p>srv</p>"),
		Capabilities: caps,
	})
	if err != nil {
		t.Fatal(err)
	}
	ptok, err := artifact.PageToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	srv := New()

	rr := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/server", map[string]any{
		"t": ptok, "op": "sync", "sinceSeq": 0,
		"ops": []map[string]any{
			{"id": "op1", "kind": "set", "key": "title", "value": "Synced"},
			{"id": "op2", "kind": "text", "key": "body", "textOp": map[string]any{"set": "abc"}},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("server sync status=%d body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"Synced"`) || !strings.Contains(rr.Body.String(), `"abc"`) {
		t.Fatalf("unexpected server snapshot: %s", rr.Body.String())
	}
}

func TestPhase5CallShellTokenGateAndLifecycle(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := artifact.ParseCapabilities(json.RawMessage(`{"call": {"voice": "airy", "canShare": true}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>Call</title><p>voice</p>"),
		Capabilities: caps,
	})
	if err != nil {
		t.Fatal(err)
	}
	ptok, err := artifact.PageToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	stok, err := artifact.ShellToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	srv := New()

	// PageToken MUST be rejected — only ShellToken can control voice calls.
	rrDeny := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/call", map[string]any{
		"t": ptok, "op": "start", "prompt": "You are a tutor.",
	})
	if rrDeny.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for PageToken on /_api/call, got %d: %s", rrDeny.Code, rrDeny.Body.String())
	}

	// ShellToken starts, updates config, and ends a call cleanly.
	rrStart := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/call", map[string]any{
		"t": stok, "op": "start", "prompt": "You are a tutor.", "voice": "buttery", "speed": 1.1,
	})
	if rrStart.Code != http.StatusOK {
		t.Fatalf("call start status=%d body=%s", rrStart.Code, rrStart.Body.String())
	}
	var started struct {
		CallID   string `json:"callId"`
		CanShare bool   `json:"canShare"`
	}
	if err := json.Unmarshal(rrStart.Body.Bytes(), &started); err != nil || started.CallID == "" || !started.CanShare {
		t.Fatalf("unexpected call start body: %s", rrStart.Body.String())
	}

	rrCfg := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/call", map[string]any{
		"t": stok, "op": "config", "callId": started.CallID, "language": "zh-CN", "voice": "glassy", "speed": 1.25,
	})
	if rrCfg.Code != http.StatusOK {
		t.Fatalf("call config status=%d body=%s", rrCfg.Code, rrCfg.Body.String())
	}

	rrEnd := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/call", map[string]any{
		"t": stok, "op": "end", "callId": started.CallID,
	})
	if rrEnd.Code != http.StatusOK {
		t.Fatalf("call end status=%d body=%s", rrEnd.Code, rrEnd.Body.String())
	}
}

func TestPhase5DesktopShellTokenTierGatesAndNativeHost(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := artifact.ParseCapabilities(json.RawMessage(`{"desktop": {"title": "DeskApp", "width": 880, "height": 600}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>Desk</title><p>native</p>"),
		Capabilities: caps,
	})
	if err != nil {
		t.Fatal(err)
	}
	ptok, err := artifact.PageToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	stok, err := artifact.ShellToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}

	stubWin := &stubDesktopWindow{}
	opened := false
	SetDesktopWindowOpener(func(id, title, url string, w, h int) (DesktopWindowController, error) {
		opened = true
		stubWin.bounds = map[string]any{"x": 0, "y": 0, "width": w, "height": h}
		return stubWin, nil
	})
	t.Cleanup(func() { SetDesktopWindowOpener(nil) })
	t.Cleanup(func() { endDesktop(t, a.ID) }) // it puts a badge on the Dock

	srv := New()

	// PageToken rejected.
	rrDeny := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/desktop", map[string]any{
		"t": ptok, "module": "os", "method": "platform", "args": []any{},
	})
	if rrDeny.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for PageToken on /_api/desktop, got %d", rrDeny.Code)
	}

	// Default tier: os.platform, fs inside appdata, install.request opening native window, window.setBounds.
	rrOS := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/desktop", map[string]any{
		"t": stok, "module": "os", "method": "platform", "args": []any{},
	})
	plat := runtime.GOOS
	if plat == "windows" {
		plat = "win32" // as Node names it
	}
	if rrOS.Code != http.StatusOK || !strings.Contains(rrOS.Body.String(), `"`+plat+`"`) {
		t.Fatalf("os.platform failed: %d %s", rrOS.Code, rrOS.Body.String())
	}
	rrWrite := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/desktop", map[string]any{
		"t": stok, "module": "fs", "method": "writeFile", "args": []any{"hello.txt", "world"},
	})
	if rrWrite.Code != http.StatusOK || !strings.Contains(rrWrite.Body.String(), `"ok":true`) {
		t.Fatalf("fs.writeFile failed: %d %s", rrWrite.Code, rrWrite.Body.String())
	}
	rrRead := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/desktop", map[string]any{
		"t": stok, "module": "fs", "method": "readFile", "args": []any{"hello.txt"},
	})
	if rrRead.Code != http.StatusOK || !strings.Contains(rrRead.Body.String(), `"world"`) {
		t.Fatalf("fs.readFile failed: %d %s", rrRead.Code, rrRead.Body.String())
	}

	// Default tier MUST reject childProcess.exec (requires Full Computer Access).
	rrExecDeny := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/desktop", map[string]any{
		"t": stok, "module": "childProcess", "method": "exec", "args": []any{"echo hi"},
	})
	if rrExecDeny.Code != http.StatusForbidden || !strings.Contains(rrExecDeny.Body.String(), "EPERM") {
		t.Fatalf("expected EPERM on childProcess.exec at default tier, got %d %s", rrExecDeny.Code, rrExecDeny.Body.String())
	}

	// Native window opener via install.request + window/dock/tray delegation.
	rrInst := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/desktop", map[string]any{
		"t": stok, "module": "install", "method": "request", "args": []any{},
	})
	if rrInst.Code != http.StatusOK || !opened {
		t.Fatalf("install.request failed: code=%d opened=%v body=%s", rrInst.Code, opened, rrInst.Body.String())
	}
	_ = postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/desktop", map[string]any{
		"t": stok, "module": "app", "method": "setDockBadge", "args": []any{"7"},
	})
	if stubWin.badge != "7" {
		t.Fatalf("expected dock badge '7' on native controller, got %q", stubWin.badge)
	}

	// The shell relays the page's own module calls with its token, so none of
	// them may change the tier, whatever they are named or carry.
	for _, m := range []map[string]any{
		{"module": "permissions", "method": "setTier", "args": []any{"full"}},
		{"module": "permissions", "method": "request", "args": []any{"full"}},
		{"module": "permissions", "method": "state", "args": []any{"full"}, "tier": "full"},
		{"module": "os", "method": "platform", "args": []any{}, "tier": "full"},
	} {
		m["t"] = stok
		rr := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/desktop", m)
		if rr.Code == http.StatusOK {
			t.Errorf("%v.%v went through: %s", m["module"], m["method"], rr.Body.String())
		}
		if got, _ := artifact.GetDesktopTier(a.ID); got != artifact.DesktopTierDefault {
			t.Fatalf("%v.%v set the tier to %q", m["module"], m["method"], got)
		}
	}

	// The viewer's choice, in its own field -> childProcess.exec now succeeds.
	rrUp := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/desktop", map[string]any{
		"t": stok, "tier": "full", "id": askedDesktop(t, srv.Handler(), a.ID),
	})
	if rrUp.Code != http.StatusOK || !strings.Contains(rrUp.Body.String(), `"full"`) {
		t.Fatalf("tier full failed: %d %s", rrUp.Code, rrUp.Body.String())
	}
	cmd := "echo magpie_desktop_ok"
	if runtime.GOOS == "windows" {
		cmd = "echo magpie_desktop_ok"
	}
	rrExecOK := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/desktop", map[string]any{
		"t": stok, "module": "childProcess", "method": "exec", "args": []any{cmd},
	})
	if rrExecOK.Code != http.StatusOK || !strings.Contains(rrExecOK.Body.String(), "magpie_desktop_ok") {
		t.Fatalf("childProcess.exec at full tier failed: %d %s", rrExecOK.Code, rrExecOK.Body.String())
	}
}
