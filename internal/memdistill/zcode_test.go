package memdistill

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// A ZCode conversation, rows in OpenCode's tables in ZCode's own database,
// is read for memory like any other agent's (#8032, nonamelane; on X: "memory
// can't learn from ZCode"). Before, ZCode had no transcript, so due passed
// every one of its sessions over. A user row ZCode put in the turn itself
// (semantics.origin agent_runtime) is not something the user said, and
// the model is not asked about it as the user's.
func TestZCodeSessionsRead(t *testing.T) {
	sb := newSandbox(t)
	list, read = listed, transcriptOf
	sb.at = time.Now()
	on(t, "")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".zcode", "cli", "db")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Join(home, ".zcode")) })
	db, err := sql.Open("sqlite", filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// the columns ZCode 0.2's own tables have (PRAGMA table_info, #8032)
	for _, q := range []string{
		`CREATE TABLE session (id TEXT PRIMARY KEY, parent_id TEXT, directory TEXT NOT NULL, title TEXT NOT NULL,
			time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, title_source TEXT NOT NULL)`,
		`CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, time_created INTEGER NOT NULL,
			time_updated INTEGER NOT NULL, data TEXT NOT NULL, sequence INTEGER)`,
		`CREATE TABLE part (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, session_id TEXT NOT NULL,
			time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL, sequence INTEGER)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	at := sb.at.Add(-2 * time.Hour).UnixMilli()
	if _, err := db.Exec(`INSERT INTO session VALUES ('sess_zc1', NULL, ?, 'Releases', ?, ?, 'ai')`, filepath.Join(sb.dir, "proj"), at, at+4000); err != nil {
		t.Fatal(err)
	}
	for i, m := range []struct{ role, origin, text string }{
		{"user", "agent_runtime", "Remember the todo list"},
		{"user", "real_user", "zcode: we release with make ship"},
		{"assistant", "", "Done."},
		{"user", "real_user", "never use npm here, pnpm only"},
		{"assistant", "", "Noted."},
	} {
		data := `{"role":"` + m.role + `","time":{"created":0}}`
		if m.origin != "" {
			data = `{"role":"` + m.role + `","time":{"created":0},"semantics":{"origin":"` + m.origin + `"}}`
		}
		mid, ts := "msg_"+string(rune('a'+i)), at+int64(i+1)*1000
		if _, err := db.Exec(`INSERT INTO message VALUES (?, 'sess_zc1', ?, ?, ?, ?)`, mid, ts, ts, data, i+1); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO part VALUES (?, ?, 'sess_zc1', ?, ?, ?, 1)`, "prt_"+mid, mid, ts, ts, `{"type":"text","text":"`+m.text+`"}`); err != nil {
			t.Fatal(err)
		}
	}
	res, err := Run(context.Background(), "auto/m", sb.complete)
	if err != nil || res.Read != 1 || len(sb.asked) != 1 || sb.asked[0] != "auto/m User: zcode: we release with make ship" {
		t.Fatalf("%+v %v %q", res, err, sb.asked)
	}
}
