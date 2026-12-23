package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

func TestArtifactsPhase4API(t *testing.T) {
	dir := t.TempDir()
	origDir := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() {
		artifact.CloseDBs()
		artifact.Dir = origDir
	})

	a, err := artifact.PublishPage(artifact.Publish{
		Title:        "Budget",
		Page:         []byte("<!doctype html><html><head><title>Budget</title></head><body>ok</body></html>"),
		Capabilities: artifact.Capabilities{"db": json.RawMessage(`{}`), "assets": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	who, _ := artifact.LocalViewer()
	db, _ := artifact.OpenDB(a.ID, 0, who)
	_ = db.Set("rows/r1", map[string]any{"v": 42})
	_, _ = artifact.UploadAsset(a.ID, []byte("abc"), "text/plain")

	mux := http.NewServeMux()
	artifactRoutes(mux)

	post := func(path string, payload any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Meta update
	rec := post("/api/artifacts/meta", map[string]any{"id": a.ID, "title": "Budget 2026", "folder": "Ops", "pinned": true, "archived": false})
	if rec.Code != http.StatusOK {
		t.Fatalf("meta status %d: %s", rec.Code, rec.Body.String())
	}

	// GET /api/artifacts returns enriched fields & storage stats
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/api/artifacts", nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/artifacts %d", getRec.Code)
	}
	var listOut struct {
		Artifacts []artifactJSON `json:"artifacts"`
	}
	if err := json.NewDecoder(getRec.Body).Decode(&listOut); err != nil {
		t.Fatal(err)
	}
	if len(listOut.Artifacts) != 1 || listOut.Artifacts[0].Title != "Budget 2026" || listOut.Artifacts[0].Folder != "Ops" || !listOut.Artifacts[0].Pinned || listOut.Artifacts[0].DBDocs != 1 || listOut.Artifacts[0].AssetFiles != 1 {
		t.Fatalf("unexpected artifacts list: %+v", listOut.Artifacts)
	}

	// Duplicate
	dupRec := post("/api/artifacts/duplicate", map[string]any{"id": a.ID})
	if dupRec.Code != http.StatusOK {
		t.Fatalf("duplicate status %d: %s", dupRec.Code, dupRec.Body.String())
	}
	var dupOut struct {
		Artifact artifactJSON `json:"artifact"`
	}
	_ = json.NewDecoder(dupRec.Body).Decode(&dupOut)
	if dupOut.Artifact.ID == "" || dupOut.Artifact.ID == a.ID || dupOut.Artifact.Folder != "Ops" {
		t.Fatalf("unexpected duplicate response: %+v", dupOut)
	}

	// Clear db & assets
	if r := post("/api/artifacts/clear", map[string]any{"id": a.ID, "what": "db"}); r.Code != http.StatusOK {
		t.Fatalf("clear db %d: %s", r.Code, r.Body.String())
	}
	if r := post("/api/artifacts/clear", map[string]any{"id": a.ID, "what": "assets"}); r.Code != http.StatusOK {
		t.Fatalf("clear assets %d: %s", r.Code, r.Body.String())
	}
	st, _ := artifact.StorageStats(a.ID)
	if st.DBDocs != 0 || st.AssetFiles != 0 {
		t.Fatalf("expected cleared stats, got %+v", st)
	}
}
