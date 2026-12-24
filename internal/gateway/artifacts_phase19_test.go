package gateway

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

func TestPhase19ShellDiffAndDBBrowser(t *testing.T) {
	dir := t.TempDir()
	origDir := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() {
		artifact.CloseDBs()
		artifact.Dir = origDir
	})
	art, err := artifact.PublishPage(artifact.Publish{
		Title:        "Diff & DB App",
		Page:         []byte("<!doctype html>\n<h1>Hello v1</h1>\n<p>keep</p>\n"),
		Files:        map[string][]byte{"old.css": []byte("body{color:red}\n")},
		Capabilities: artifact.Capabilities{"db": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := artifact.PublishPage(artifact.Publish{
		ID:    art.ID,
		Title: "Diff & DB App",
		Page:  []byte("<!doctype html>\n<h1>Hello v2</h1>\n<p>keep</p>\n"),
		Files: map[string][]byte{
			"old.css":  nil,
			"notes.js": []byte("console.log('added');\n"),
		},
	}); err != nil {
		t.Fatal(err)
	}

	stok, err := artifact.ShellToken(art.ID)
	if err != nil {
		t.Fatal(err)
	}
	ptok, err := artifact.PageToken(art.ID)
	if err != nil {
		t.Fatal(err)
	}
	h := New().Handler()

	// 1. PageToken must be refused for shell diff and db_browse/db_put/db_delete.
	for _, op := range []string{"diff", "db_browse", "db_put", "db_delete"} {
		rr := postLocalJSON(t, h, "/a/"+art.ID+"/_api/shell", map[string]any{"t": ptok, "op": op, "path": "items/a", "data": map[string]any{"x": 1}})
		if rr.Code != http.StatusForbidden {
			t.Fatalf("op=%s with page token: got %d, want 403 (%s)", op, rr.Code, rr.Body.String())
		}
	}

	// 2. Shell diff compares v1 -> v2 across modified/added/removed files.
	rrDiff := postLocalJSON(t, h, "/a/"+art.ID+"/_api/shell", map[string]any{
		"t":              stok,
		"op":             "diff",
		"version":        2,
		"compareVersion": 1,
	})
	if rrDiff.Code != http.StatusOK {
		t.Fatalf("diff failed: %d %s", rrDiff.Code, rrDiff.Body.String())
	}
	var diffOut struct {
		FromVersion int `json:"fromVersion"`
		ToVersion   int `json:"toVersion"`
		Files       []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Rows   []struct {
				K string `json:"k"`
				T string `json:"t"`
			} `json:"rows"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rrDiff.Body.Bytes(), &diffOut); err != nil {
		t.Fatal(err)
	}
	if diffOut.FromVersion != 1 || diffOut.ToVersion != 2 {
		t.Fatalf("unexpected diff versions: %+v", diffOut)
	}
	byName := map[string]string{}
	sawPlusV2 := false
	for _, f := range diffOut.Files {
		byName[f.Name] = f.Status
		if f.Name == artifact.Page {
			for _, r := range f.Rows {
				if r.K == "+" && r.T == "<h1>Hello v2</h1>" {
					sawPlusV2 = true
				}
			}
		}
	}
	if byName[artifact.Page] != "modified" || byName["notes.js"] != "added" || byName["old.css"] != "removed" {
		t.Fatalf("unexpected file statuses: %v", byName)
	}
	if !sawPlusV2 {
		t.Fatalf("expected + row for <h1>Hello v2</h1> in index.html diff: %+v", diffOut.Files)
	}

	// 3. DB browser put -> browse (filtered & unfiltered) -> delete.
	rrPut1 := postLocalJSON(t, h, "/a/"+art.ID+"/_api/shell", map[string]any{
		"t":    stok,
		"op":   "db_put",
		"path": "items/a",
		"data": map[string]any{"title": "Alpha", "qty": 3},
	})
	if rrPut1.Code != http.StatusOK {
		t.Fatalf("db_put 1 failed: %d %s", rrPut1.Code, rrPut1.Body.String())
	}
	rrPut2 := postLocalJSON(t, h, "/a/"+art.ID+"/_api/shell", map[string]any{
		"t":    stok,
		"op":   "db_put",
		"path": "notes/n1",
		"data": map[string]any{"body": "hello"},
	})
	if rrPut2.Code != http.StatusOK {
		t.Fatalf("db_put 2 failed: %d %s", rrPut2.Code, rrPut2.Body.String())
	}

	rrBrowse := postLocalJSON(t, h, "/a/"+art.ID+"/_api/shell", map[string]any{"t": stok, "op": "db_browse", "q": "items"})
	if rrBrowse.Code != http.StatusOK {
		t.Fatalf("db_browse failed: %d %s", rrBrowse.Code, rrBrowse.Body.String())
	}
	var brOut struct {
		Total int                  `json:"total"`
		Docs  []artifact.SharedDoc `json:"docs"`
	}
	if err := json.Unmarshal(rrBrowse.Body.Bytes(), &brOut); err != nil {
		t.Fatal(err)
	}
	if brOut.Total != 1 || len(brOut.Docs) != 1 || brOut.Docs[0].Path != "items/a" || brOut.Docs[0].Data["title"] != "Alpha" {
		t.Fatalf("unexpected db_browse result: %+v", brOut)
	}

	rrDel := postLocalJSON(t, h, "/a/"+art.ID+"/_api/shell", map[string]any{"t": stok, "op": "db_delete", "path": "items/a"})
	if rrDel.Code != http.StatusOK {
		t.Fatalf("db_delete failed: %d %s", rrDel.Code, rrDel.Body.String())
	}
	rrAfter := postLocalJSON(t, h, "/a/"+art.ID+"/_api/shell", map[string]any{"t": stok, "op": "db_browse"})
	var afterOut struct {
		Total int `json:"total"`
	}
	json.Unmarshal(rrAfter.Body.Bytes(), &afterOut)
	if afterOut.Total != 1 {
		t.Fatalf("expected 1 doc remaining after delete, got %d", afterOut.Total)
	}
}
