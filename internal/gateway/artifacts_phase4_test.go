package gateway

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

func TestArtifactShellAPIAndOfflineLibs(t *testing.T) {
	dir := t.TempDir()
	origDir := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() {
		artifact.CloseDBs()
		artifact.Dir = origDir
	})

	a, err := artifact.PublishPage(artifact.Publish{
		Title: "Quarterly Report",
		Page:  []byte("<!doctype html><html><head><title>Quarterly Report</title></head><body><p>Alpha</p></body></html>"),
		Files: map[string][]byte{
			"app.js":    []byte("console.log('ok');"),
			"image.bin": {0x89, 0x50, 0x4e, 0x47, 0x00, 0x01},
		},
		Capabilities: artifact.Capabilities{"db": json.RawMessage(`{}`), "assets": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatalf("PublishPage: %v", err)
	}
	who, _ := artifact.LocalViewer()
	db, _ := artifact.OpenDB(a.ID, 0, who)
	_ = db.Set("k/v", map[string]any{"x": 1})
	_, _ = artifact.UploadAsset(a.ID, []byte("asset-body"), "text/plain")

	stoken, err := artifact.ShellToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	ptoken, err := artifact.PageToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}

	s := &Server{}
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	postShell := func(body map[string]any) *http.Response {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPost, ts.URL+ArtifactPagePath+a.ID+"/_api/shell", bytes.NewReader(b))
		req.Header.Set("Content-Type", "text/plain")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("postShell: %v", err)
		}
		return resp
	}

	// Page token must be rejected on POST /_api/shell
	resp := postShell(map[string]any{"t": ptoken, "op": "source"})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for page token, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// op: source returns index.html, app.js text, and marks image.bin as binary
	resp = postShell(map[string]any{"t": stoken, "op": "source"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("source status %d", resp.StatusCode)
	}
	var srcOut struct {
		Version int `json:"version"`
		Files   []struct {
			Path    string `json:"path"`
			Binary  bool   `json:"binary"`
			Content string `json:"content"`
		} `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&srcOut); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if srcOut.Version != 1 || len(srcOut.Files) != 3 {
		t.Fatalf("unexpected source output: %+v", srcOut)
	}
	foundBin := false
	for _, f := range srcOut.Files {
		if f.Path == "image.bin" {
			foundBin = f.Binary && f.Content == ""
		}
	}
	if !foundBin {
		t.Fatalf("expected image.bin marked binary without content: %+v", srcOut.Files)
	}

	// op: export html
	resp = postShell(map[string]any{"t": stoken, "op": "export", "format": "html"})
	rawHTML, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(rawHTML), "<p>Alpha</p>") {
		t.Fatalf("unexpected export html: status=%d body=%q", resp.StatusCode, string(rawHTML))
	}

	// op: export zip
	resp = postShell(map[string]any{"t": stoken, "op": "export", "format": "zip"})
	rawZip, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("export zip status %d", resp.StatusCode)
	}
	zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
	if err != nil || len(zr.File) != 3 {
		t.Fatalf("invalid zip export: err=%v files=%d", err, len(zr.File))
	}

	// op: meta (rename + pin + folder)
	resp = postShell(map[string]any{"t": stoken, "op": "meta", "title": "Renamed Report", "pinned": true, "folder": "Finance"})
	var metaOut map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&metaOut)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || metaOut["title"] != "Renamed Report" || metaOut["folder"] != "Finance" || metaOut["pinned"] != true {
		t.Fatalf("unexpected metaOut: %+v", metaOut)
	}

	// op: stats & clear db + assets
	resp = postShell(map[string]any{"t": stoken, "op": "stats"})
	var statsOut struct {
		Stats artifact.ArtifactStats `json:"stats"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&statsOut)
	resp.Body.Close()
	if statsOut.Stats.DBDocs != 1 || statsOut.Stats.AssetFiles != 1 {
		t.Fatalf("unexpected statsOut: %+v", statsOut)
	}
	resp = postShell(map[string]any{"t": stoken, "op": "clear", "what": "db"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear db status %d", resp.StatusCode)
	}
	resp = postShell(map[string]any{"t": stoken, "op": "clear", "what": "assets"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear assets status %d", resp.StatusCode)
	}
	stAfter, _ := artifact.StorageStats(a.ID)
	if stAfter.DBDocs != 0 || stAfter.AssetFiles != 0 {
		t.Fatalf("expected cleared stats, got %+v", stAfter)
	}

	// op: duplicate
	resp = postShell(map[string]any{"t": stoken, "op": "duplicate"})
	var dupOut struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		URL   string `json:"url"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&dupOut)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || dupOut.ID == "" || dupOut.ID == a.ID || !strings.Contains(dupOut.Title, "(Copy)") {
		t.Fatalf("unexpected dupOut: %+v", dupOut)
	}

	// Offline bundled libraries endpoint GET /a/_libs/{name}
	for _, name := range []string{"manifest.json", "chart.js", "grid.js", "mermaid.js", "marked.js"} {
		r, err := http.Get(ts.URL + ArtifactLibsPath + name)
		if err != nil {
			t.Fatalf("GET %s: %v", name, err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusOK || len(b) == 0 || r.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("GET %s failed: status=%d len=%d cors=%q", name, r.StatusCode, len(b), r.Header.Get("Access-Control-Allow-Origin"))
		}
	}
	// Missing lib -> 404
	r404, _ := http.Get(ts.URL + ArtifactLibsPath + "does-not-exist.js")
	r404.Body.Close()
	if r404.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown lib, got %d", r404.StatusCode)
	}

	// op: delete
	resp = postShell(map[string]any{"t": stoken, "op": "delete"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete status %d", resp.StatusCode)
	}
	if _, err := artifact.Get(a.ID); err == nil {
		t.Fatal("expected artifact deleted")
	}
}
