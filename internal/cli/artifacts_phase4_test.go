package cli

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

func TestArtifactsCLIPhase4Subcommands(t *testing.T) {
	dir := t.TempDir()
	origDir := artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() {
		artifact.CloseDBs()
		artifact.Dir = origDir
	})

	a, err := artifact.PublishPage(artifact.Publish{
		Title:        "Notes",
		Page:         []byte("<!doctype html><html><head><title>Notes</title></head><body>ok</body></html>"),
		Capabilities: artifact.Capabilities{"db": json.RawMessage(`{}`), "assets": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	who, _ := artifact.LocalViewer()
	db, _ := artifact.OpenDB(a.ID, 0, who)
	_ = db.Set("n/1", map[string]any{"t": "x"})
	_, _ = artifact.UploadAsset(a.ID, []byte("hi"), "text/plain")

	run := func(args ...string) string {
		t.Helper()
		var buf bytes.Buffer
		if err := artifactsTo(&buf, args, time.Now()); err != nil {
			t.Fatalf("artifacts %v: %v", args, err)
		}
		return buf.String()
	}

	run("pin", a.ID)
	run("rename", a.ID, "Weekly", "Notes")
	run("folder", a.ID, "Team")
	run("archive", a.ID)
	got, err := artifact.Get(a.ID)
	if err != nil || !got.Pinned || !got.Archived || got.Title != "Weekly Notes" || got.Folder != "Team" {
		t.Fatalf("unexpected meta after CLI commands: %+v err=%v", got, err)
	}

	run("unarchive", a.ID)
	run("unpin", a.ID)
	run("folder", a.ID)
	got, _ = artifact.Get(a.ID)
	if got.Pinned || got.Archived || got.Folder != "" {
		t.Fatalf("expected cleared flags/folder: %+v", got)
	}

	run("duplicate", a.ID)
	all, _ := artifact.List()
	if len(all) != 2 {
		t.Fatalf("expected 2 artifacts after duplicate, got %d", len(all))
	}

	run("clear", a.ID, "db")
	run("clear", a.ID, "assets")
	st, _ := artifact.StorageStats(a.ID)
	if st.DBDocs != 0 || st.AssetFiles != 0 {
		t.Fatalf("expected cleared stats, got %+v", st)
	}
}
