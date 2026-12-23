package artifact

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhase4MetaStatsDuplicateAndClear(t *testing.T) {
	dir := t.TempDir()
	orig := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() {
		CloseDBs()
		Dir = orig
	})

	a, err := PublishPage(Publish{
		Title: "Board",
		Page:  []byte("<!doctype html><html><head><title>Board</title></head><body><h1>Hi</h1></body></html>"),
		Files: map[string][]byte{
			"app.js": []byte("console.log('hi');"),
		},
		Capabilities: Capabilities{"db": json.RawMessage(`{}`), "assets": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatalf("PublishPage: %v", err)
	}

	folder := "Work / Q4"
	archived := true
	pinned := true
	updated, err := SetMeta(a.ID, MetaPatch{Folder: &folder, Archived: &archived, Pinned: &pinned})
	if err != nil {
		t.Fatalf("SetMeta: %v", err)
	}
	if updated.Folder != "Work / Q4" || !updated.Archived || !updated.Pinned {
		t.Fatalf("unexpected meta: %+v", updated)
	}

	// Write a DB doc and upload an asset, verify Stats reflects both
	who := Viewer{ID: "u_test", Level: LevelOwner}
	db, err := OpenDB(a.ID, 0, who)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	if err := db.Set("items/one", map[string]any{"name": "Alpha"}); err != nil {
		t.Fatalf("db.Set: %v", err)
	}
	as, err := UploadAsset(a.ID, []byte("hello world"), "text/plain")
	if err != nil {
		t.Fatalf("UploadAsset: %v", err)
	}

	st, err := StorageStats(a.ID)
	if err != nil {
		t.Fatalf("StorageStats: %v", err)
	}
	if st.VersionsBytes <= 0 || st.DBDocs != 1 || st.DBBytes <= 0 || st.AssetFiles != 1 || st.AssetBytes != int64(len("hello world")) {
		t.Fatalf("unexpected stats: %+v", st)
	}
	if st.TotalBytes != st.VersionsBytes+st.DBBytes+st.AssetBytes {
		t.Fatalf("TotalBytes mismatch: %+v", st)
	}

	// Duplicate clones page, files, caps, folder, and assets
	dup, err := Duplicate(a.ID)
	if err != nil {
		t.Fatalf("Duplicate: %v", err)
	}
	if dup.ID == a.ID {
		t.Fatal("duplicate reused same ID")
	}
	if dup.Title != "Board (Copy)" || dup.Folder != "Work / Q4" {
		t.Fatalf("unexpected dup meta: title=%q folder=%q", dup.Title, dup.Folder)
	}
	if !dup.Latest().Capabilities.Has("db") || !dup.Latest().Capabilities.Has("assets") {
		t.Fatalf("duplicate lost capabilities: %+v", dup.Latest().Capabilities)
	}
	if p, _, err := File(dup.ID, 0, "app.js"); err != nil {
		t.Fatalf("duplicate missing app.js: %v", err)
	} else if b, _ := os.ReadFile(p); string(b) != "console.log('hi');" {
		t.Fatalf("unexpected app.js content: %q", string(b))
	}
	dupAssets, _, err := Assets(dup.ID)
	if err != nil || len(dupAssets) != 1 || dupAssets[0].ID == as.ID {
		t.Fatalf("expected 1 cloned asset with fresh ID, got %+v err=%v", dupAssets, err)
	}

	// ClearData wipes DB and notifies subscribers
	if err := ClearData(a.ID); err != nil {
		t.Fatalf("ClearData: %v", err)
	}
	stAfterDB, err := StorageStats(a.ID)
	if err != nil || stAfterDB.DBDocs != 0 || stAfterDB.DBBytes != 0 {
		t.Fatalf("expected DB cleared, got %+v err=%v", stAfterDB, err)
	}
	if doc, err := db.Get("items/one"); err != nil || doc != nil {
		t.Fatalf("expected doc gone after ClearData, got %+v err=%v", doc, err)
	}

	// ClearAssets wipes assets
	if err := ClearAssets(a.ID); err != nil {
		t.Fatalf("ClearAssets: %v", err)
	}
	stAfterAs, err := StorageStats(a.ID)
	if err != nil || stAfterAs.AssetFiles != 0 || stAfterAs.AssetBytes != 0 {
		t.Fatalf("expected assets cleared, got %+v err=%v", stAfterAs, err)
	}
}

func TestPhase4AreaAnchorAndOfflineLibs(t *testing.T) {
	dir := t.TempDir()
	orig := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() { Dir = orig })

	// Area anchor W/H clamping and NaN rejection
	anc, err := CheckAnchor(&Anchor{Path: "0/1", X: 0.2, Y: 0.3, W: 1.5, H: -0.2})
	if err != nil {
		t.Fatalf("CheckAnchor: %v", err)
	}
	if anc.W != 1 || anc.H != 0 {
		t.Fatalf("expected clamped W=1 H=0, got W=%v H=%v", anc.W, anc.H)
	}
	if _, err := CheckAnchor(&Anchor{Path: "0/1", X: 0.2, Y: 0.3, W: math.NaN()}); err == nil {
		t.Fatal("expected NaN W to fail CheckAnchor")
	}

	// Bundled offline libraries + manifest + local override + traversal guard
	manifest := LibManifest("/a/_libs/", true)
	if len(manifest) < 4 {
		t.Fatalf("expected at least 4 bundled libs, got %d", len(manifest))
	}
	for _, name := range []string{"chart.js", "grid.js", "mermaid.js", "marked.js"} {
		data, ct, bundled, err := ReadLib(name, "/a/_libs/", true)
		if err != nil || len(data) == 0 || !bundled || !strings.Contains(ct, "javascript") {
			t.Fatalf("ReadLib(%q): len=%d ct=%q bundled=%v err=%v", name, len(data), ct, bundled, err)
		}
	}
	// Traversal rejected even when target file exists outside _libs/
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ReadLib("../secret.txt", "/a/_libs/", true); err == nil {
		t.Fatal("expected path traversal to be rejected")
	}
	// Local disk override takes precedence over bundled
	localDir := filepath.Join(dir, "_libs")
	if err := os.MkdirAll(localDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localDir, "chart.js"), []byte("window.Chart = 'custom';"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, _, bundled, err := ReadLib("chart.js", "/a/_libs/", true)
	if err != nil || bundled || string(data) != "window.Chart = 'custom';" {
		t.Fatalf("expected local override, got bundled=%v data=%q err=%v", bundled, string(data), err)
	}
}
