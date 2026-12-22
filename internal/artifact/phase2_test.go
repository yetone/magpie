package artifact

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestStoreMetaEditsAndCopyAsset(t *testing.T) {
	dir := t.TempDir()
	was := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() { CloseDBs(); Dir = was })

	icon := "chart"
	ctxNote := "tracks Q4 metrics\nupdated weekly"
	pin := true
	a, err := PublishPage(Publish{
		Page:           []byte("<!doctype html><title>Metrics</title><h1>Old</h1><p>foo foo</p>"),
		Files:          map[string][]byte{"app.js": []byte("const x = 1;\n"), "bin.dat": {0x00, 0xff, 0xfe}},
		Icon:           &icon,
		SessionContext: &ctxNote,
		Pin:            &pin,
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.Icon != "chart" || a.SessionContext != ctxNote || !a.Pinned {
		t.Fatalf("meta not persisted: %+v", a)
	}

	// SetMeta updates without bumping version
	unpin := false
	newTitle := "Metrics Renamed"
	updated, err := SetMeta(a.ID, MetaPatch{Title: &newTitle, Pinned: &unpin})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != "Metrics Renamed" || updated.Pinned || updated.Latest().N != 1 {
		t.Fatalf("SetMeta: %+v", updated)
	}

	// ApplyEdits: single + replace_all + supporting file
	page, files, base, err := ApplyEdits(a.ID, 0, []FileEdit{
		{OldStr: "<h1>Old</h1>", NewStr: "<h1>New</h1>"},
		{OldStr: "foo", NewStr: "bar", ReplaceAll: true},
		{Path: "app.js", OldStr: "const x = 1;", NewStr: "const x = 2;"},
	})
	if err != nil || base != 1 {
		t.Fatalf("ApplyEdits: %v base=%d", err, base)
	}
	if !strings.Contains(string(page), "<h1>New</h1><p>bar bar</p>") || string(files["app.js"]) != "const x = 2;\n" {
		t.Fatalf("edited contents: page=%q files=%q", page, files)
	}

	// Ambiguous without replace_all fails
	if _, _, _, err := ApplyEdits(a.ID, 0, []FileEdit{{OldStr: "foo", NewStr: "bar"}}); err == nil {
		t.Fatal("ambiguous edit should fail")
	}
	// Missing old_str fails
	if _, _, _, err := ApplyEdits(a.ID, 0, []FileEdit{{OldStr: "does-not-exist", NewStr: "x"}}); err == nil {
		t.Fatal("missing old_str should fail")
	}
	// Binary file edit fails
	if _, _, _, err := ApplyEdits(a.ID, 0, []FileEdit{{Path: "bin.dat", OldStr: "a", NewStr: "b"}}); err == nil {
		t.Fatal("binary edit should fail")
	}

	// CopyAsset between two artifacts
	bArt, err := PublishPage(Publish{Page: []byte("<!doctype html><title>Dest</title><p>dest</p>")})
	if err != nil {
		t.Fatal(err)
	}
	as, err := UploadAsset(a.ID, []byte("a,b\n1,2\n"), "text/csv")
	if err != nil {
		t.Fatal(err)
	}
	copied, err := CopyAsset(a.ID, as.ID, bArt.ID)
	if err != nil {
		t.Fatal(err)
	}
	if copied.ID == as.ID || copied.ContentType != "text/csv" || copied.Size != as.Size {
		t.Fatalf("CopyAsset: %+v vs %+v", copied, as)
	}
	// Copying an asset that doesn't belong to srcArtID fails
	if _, err := CopyAsset(bArt.ID, as.ID, a.ID); err == nil {
		t.Fatal("CopyAsset with mismatched source artifact should fail")
	}
	if got := AssetMIMEForPath("photo.webp"); got != "image/webp" {
		t.Fatalf("AssetMIMEForPath: %q", got)
	}
	if got := AssetMIMEForPath("malware.exe"); got != "" {
		t.Fatalf("AssetMIMEForPath exe: %q", got)
	}
}

func TestDBIfVersionDeleteSentinelPaginationAndLevels(t *testing.T) {
	dir := t.TempDir()
	was := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() { CloseDBs(); Dir = was })

	caps, err := ParseCapabilities(json.RawMessage(`{"db":{"rules":[{"path":"adminonly","read":"view","write":"admin"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := PublishPage(Publish{Page: []byte("<!doctype html><title>DB</title>"), Capabilities: caps})
	if err != nil {
		t.Fatal(err)
	}
	db, err := OpenDB(a.ID, 0, Viewer{Agent: true})
	if err != nil {
		t.Fatal(err)
	}

	// if_version == 0 succeeds only when document does not exist
	v0, v1, v9 := int64(0), int64(1), int64(9)
	if err := db.Batch([]Op{{Op: "set", Path: "items/a", Data: map[string]any{"name": "A", "meta": map[string]any{"k1": 1, "k2": 2}}, IfVersion: &v0}}); err != nil {
		t.Fatalf("create with if_version=0: %v", err)
	}
	if err := db.Batch([]Op{{Op: "set", Path: "items/a", Data: map[string]any{"name": "dup"}, IfVersion: &v0}}); err == nil {
		t.Fatal("second create with if_version=0 should fail")
	} else {
		var de *DBError
		if !errors.As(err, &de) || de.Code != "conflict" {
			t.Fatalf("want conflict, got %v", err)
		}
	}
	// Wrong if_version fails conflict
	if err := db.Batch([]Op{{Op: "update", Path: "items/a", Data: map[string]any{"name": "X"}, IfVersion: &v9}}); err == nil {
		t.Fatal("stale if_version should fail")
	}

	// {"__delete__": true} rejected in set and inside arrays
	if err := db.Batch([]Op{{Op: "set", Path: "items/b", Data: map[string]any{"x": map[string]any{"__delete__": true}}}}); err == nil {
		t.Fatal("__delete__ in set should fail")
	}
	if err := db.Batch([]Op{{Op: "update", Path: "items/a", Data: map[string]any{"arr": []any{map[string]any{"__delete__": true}}}}}); err == nil {
		t.Fatal("__delete__ in array should fail")
	}

	// {"__delete__": true} in update removes nested field and respects if_version=1
	if err := db.Batch([]Op{{
		Op:        "update",
		Path:      "items/a",
		Data:      map[string]any{"meta": map[string]any{"k1": map[string]any{"__delete__": true}}},
		IfVersion: &v1,
	}}); err != nil {
		t.Fatalf("update with __delete__ & if_version=1: %v", err)
	}
	doc, err := db.Get("items/a")
	if err != nil || doc == nil || doc.Version != 2 {
		t.Fatalf("doc after update: %+v %v", doc, err)
	}
	meta := doc.Data["meta"].(map[string]any)
	if _, hasK1 := meta["k1"]; hasK1 || meta["k2"] != float64(2) {
		t.Fatalf("nested __delete__ failed: %+v", meta)
	}

	// Pagination with RunPage
	for i := range 5 {
		if err := db.Set(fmt.Sprintf("pages/p%02d", i), map[string]any{"n": i}); err != nil {
			t.Fatal(err)
		}
	}
	p1, next1, err := db.RunPage(Query{Collection: "pages", OrderBy: "n", Limit: 2})
	if err != nil || len(p1) != 2 || next1 == "" {
		t.Fatalf("page 1: len=%d next=%q err=%v", len(p1), next1, err)
	}
	p2, next2, err := db.RunPage(Query{Collection: "pages", OrderBy: "n", Limit: 2, Cursor: next1})
	if err != nil || len(p2) != 2 || next2 == "" {
		t.Fatalf("page 2: len=%d next=%q err=%v", len(p2), next2, err)
	}
	p3, next3, err := db.RunPage(Query{Collection: "pages", OrderBy: "n", Limit: 2, Cursor: next2})
	if err != nil || len(p3) != 1 || next3 != "" {
		t.Fatalf("page 3: len=%d next=%q err=%v", len(p3), next3, err)
	}
	if p1[0].ID != "p00" || p2[0].ID != "p02" || p3[0].ID != "p04" {
		t.Fatalf("pagination order: %s %s %s", p1[0].ID, p2[0].ID, p3[0].ID)
	}

	// ParseLevel + simulated viewer level
	lvlInteract, ok := ParseLevel("interact")
	if !ok || lvlInteract != LevelInteract {
		t.Fatalf("ParseLevel interact: %v %v", lvlInteract, ok)
	}
	if _, ok := ParseLevel("self"); ok {
		t.Fatal("ParseLevel should reject self")
	}
	dbInteract, err := OpenDB(a.ID, 0, Viewer{ID: "u_1", Level: lvlInteract})
	if err != nil {
		t.Fatal(err)
	}
	if err := dbInteract.Set("adminonly/d1", map[string]any{"x": 1}); err == nil {
		t.Fatal("interact viewer should not write adminonly collection")
	}
	lvlAdmin, _ := ParseLevel("admin")
	dbAdmin, err := OpenDB(a.ID, 0, Viewer{ID: "u_1", Level: lvlAdmin})
	if err != nil {
		t.Fatal(err)
	}
	if err := dbAdmin.Set("adminonly/d1", map[string]any{"x": 1}); err != nil {
		t.Fatalf("admin viewer should write adminonly: %v", err)
	}
}
