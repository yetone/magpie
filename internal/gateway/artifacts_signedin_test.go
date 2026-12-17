package gateway

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

// Norcleeh on Discord: magpie in Docker, reached by its LAN address. A
// browser signed in to magpie web gets an artifact's runtime there as
// this computer's browser does (ServeArtifactSignedIn): the shell, the
// page with its token, and the store, comments and assets under _api.
// The same calls straight to the gateway from that computer, with the
// page's own token, are still refused; so is a foreign page, Origin null
// to the shell's calls, and a call without the page's token.
func TestArtifactSignedInViewer(t *testing.T) {
	h := artifacts(t)
	s := New()
	a, err := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Board</title><p>x"), Capabilities: artifact.Capabilities{"db": json.RawMessage(`{}`), "assets": json.RawMessage(`{}`)}})
	if err != nil {
		t.Fatal(err)
	}
	const remote, host = "192.168.1.9:50000", "192.168.1.5:3430"
	v := ArtifactViewer{Base: "/_magpie/a/wt/", At: "/m/_magpie/a/wt/", Origin: "http://" + host}
	do := func(method, name, body string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, v.Base+a.ID+"/"+name, strings.NewReader(body))
		r.RemoteAddr, r.Host = remote, host
		r.Header.Set("User-Agent", "Mozilla/5.0")
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		path, _, _ := strings.Cut(name, "?")
		s.ServeArtifactSignedIn(w, r, v, a.ID, path)
		return w
	}

	// a tab: the viewer shell, at magpie web's folder and origin, with no
	// app to install
	w := do("GET", "", "", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document")
	shell := w.Body.String()
	if w.Code != 200 || !strings.Contains(shell, v.At+a.ID+"/") || !strings.Contains(shell, `"base":"`+v.At+`"`) || strings.Contains(shell, ArtifactPagePath+a.ID) || strings.Contains(shell, `"shared":true`) || strings.Contains(shell, artifact.AppManifest) {
		t.Fatalf("the tab: %d %.600s", w.Code, shell)
	}
	stok, err := artifact.ShellToken(a.ID)
	if err != nil || !strings.Contains(shell, stok) {
		t.Fatalf("the shell's token: %v", err)
	}
	// its frame: the page, with its runtime and token, its calls at
	// magpie web's folder
	w = do("GET", "", "", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe")
	page := w.Body.String()
	m := tokenRe.FindStringSubmatch(page)
	if w.Code != 200 || m == nil || m[1] == "" || strings.Contains(page, `"shared":true`) || !strings.Contains(page, v.At+a.ID+"/_api") || !strings.Contains(page, v.Origin) {
		t.Fatalf("the frame: %d %.600s", w.Code, page)
	}
	tok := m[1]
	if w := do("GET", "", "", "Sec-Fetch-Mode", "cors", "Origin", "null"); tokenRe.MatchString(w.Body.String()) {
		t.Fatalf("a fetch of the page got the token: %.300s", w.Body)
	}

	// the store, from the page's sandbox
	call := func(c map[string]any, hdr ...string) (int, map[string]any) {
		b, _ := json.Marshal(c)
		w := do("POST", "_api/db", string(b), append([]string{"Origin", "null", "Content-Type", "text/plain;charset=UTF-8", "Sec-Fetch-Mode", "cors"}, hdr...)...)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if code, out := call(map[string]any{"t": tok, "op": "set", "path": "tasks/t1", "data": map[string]any{"title": "ship"}}); code != 200 {
		t.Fatalf("set: %d %v", code, out)
	}
	code, out := call(map[string]any{"t": tok, "op": "get", "path": "tasks/t1"})
	if doc, _ := out["doc"].(map[string]any); code != 200 || doc["data"].(map[string]any)["title"] != "ship" {
		t.Fatalf("get: %d %v", code, out)
	}
	// its assets
	if w := do("POST", "_api/assets", `{"t":"`+tok+`","op":"list"}`, "Origin", "null", "Content-Type", "text/plain", "Sec-Fetch-Mode", "cors"); w.Code != 200 {
		t.Errorf("assets: %d %s", w.Code, w.Body)
	}
	// its assets are shown from its own folder, which the frame's images
	// reach with the sign-in in their path (Chrome sends them without
	// the cookie): the runtime is told where, upload and list name it, and
	// another artifact's asset is not there
	blobs := v.At + a.ID + "/_api/blob/"
	if !strings.Contains(page, `"blobs":"`+blobs+`"`) {
		t.Fatalf("the frame's runtime has no blobs: %.600s", page)
	}
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	w = do("POST", "_api/upload?t="+tok+"&type=image/png", string(png), "Origin", "null", "Content-Type", "text/plain", "Sec-Fetch-Mode", "cors")
	var up struct{ ID, URL string }
	if json.Unmarshal(w.Body.Bytes(), &up); w.Code != 200 || up.ID == "" || up.URL != blobs+up.ID {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "_api/assets", `{"t":"`+tok+`","op":"list"}`, "Origin", "null", "Content-Type", "text/plain", "Sec-Fetch-Mode", "cors"); w.Code != 200 || !strings.Contains(w.Body.String(), `"url":"`+blobs+up.ID+`"`) {
		t.Errorf("assets: %d %s", w.Code, w.Body)
	}
	w = do("GET", "_api/blob/"+up.ID, "", "Sec-Fetch-Mode", "no-cors", "Sec-Fetch-Dest", "image")
	if w.Code != 200 || w.Body.String() != string(png) || w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("the <img>: %d %q %q", w.Code, w.Header().Get("Content-Type"), w.Body)
	}
	if w := do("POST", "_api/blob/"+up.ID, "x", "Origin", "null"); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("a POST to the asset: %d", w.Code)
	}
	b, err := artifact.PublishPage(artifact.Publish{Page: []byte("<title>Other</title><p>y"), Capabilities: artifact.Capabilities{"assets": json.RawMessage(`{}`)}})
	if err != nil {
		t.Fatal(err)
	}
	other, err := artifact.UploadAsset(b.ID, png, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if w := do("GET", "_api/blob/"+other.ID, "", "Sec-Fetch-Dest", "image"); w.Code != http.StatusNotFound {
		t.Errorf("another artifact's asset at this one's folder: %d", w.Code)
	}
	if w := do("POST", "_api/assets", `{"t":"`+tok+`","op":"delete","ref":"`+up.URL+`"}`, "Origin", "null", "Content-Type", "text/plain", "Sec-Fetch-Mode", "cors"); w.Code != 200 || !strings.Contains(w.Body.String(), `"deleted":true`) {
		t.Errorf("delete by its url: %d %s", w.Code, w.Body)
	}

	// the shell's comments, from magpie web's own origin, and its stream
	if w := do("POST", "_api/comments", `{"t":"`+stok+`","op":"list"}`, "Origin", v.Origin, "Content-Type", "application/json", "Sec-Fetch-Mode", "cors"); w.Code != 200 || !strings.Contains(w.Body.String(), `"threads":[]`) {
		t.Errorf("comments: %d %s", w.Code, w.Body)
	}

	for _, c := range []struct {
		name string
		call map[string]any
		hdr  []string
	}{
		{"no token", map[string]any{"t": "", "op": "get", "path": "tasks/t1"}, nil},
		{"the shell's token", map[string]any{"t": stok, "op": "get", "path": "tasks/t1"}, nil},
		{"a foreign page", map[string]any{"t": tok, "op": "get", "path": "tasks/t1"}, []string{"Origin", "https://evil.example"}},
		{"a localhost subdomain", map[string]any{"t": tok, "op": "get", "path": "tasks/t1"}, []string{"Origin", "http://evil.localhost:3430"}},
	} {
		if code, out := call(c.call, c.hdr...); code != http.StatusForbidden || errCode(out) != "not_granted" {
			t.Errorf("%s: %d %v", c.name, code, out)
		}
	}
	// a foreign page with the shell's token gets nothing of the shell's
	if w := do("POST", "_api/comments", `{"t":"`+stok+`","op":"list"}`, "Origin", "https://evil.example", "Content-Type", "text/plain"); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "threads") {
		t.Errorf("the shell's comments from a foreign page: %d %s", w.Code, w.Body)
	}
	if w := do("GET", "_api/shell?t="+stok, "", "Origin", "https://evil.example"); w.Code != http.StatusForbidden {
		t.Errorf("the shell's stream from a foreign page: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "", "x", "Origin", v.Origin); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("a POST to the page: %d", w.Code)
	}

	// the gateway's own port: that computer, with the page's token, the
	// link and a rebound name, reaches no store
	for _, c := range []struct{ peer, host string }{{remote, "192.168.1.5:3425"}, {"127.0.0.1:50001", "rebound.example:3425"}} {
		r := httptest.NewRequest(http.MethodPost, ArtifactPagePath+a.ID+"/_api/db", strings.NewReader(`{"t":"`+tok+`","op":"get","path":"tasks/t1"}`))
		r.RemoteAddr, r.Host = c.peer, c.host
		r.Header.Set("Origin", "null")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "ship") {
			t.Errorf("the gateway's port from %s at %s: %d %s", c.peer, c.host, w.Code, w.Body)
		}
	}
}
