package agent

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// xiaoguoba962464 on X: with the Codex app on magpie, part of the older
// history was gone. A thread Codex packed (.zst) whose last turn was
// more than 30 days before stayed on OpenAI when magpie became Codex's
// provider: only the last 30 days were rewritten, and the app left the
// rest out of its project lists and refused each one. Every one moves
// now, of any age.
func TestCodexOldPackedThreadsFollowMagpieIn(t *testing.T) {
	const (
		old    = "019a0000-0000-7000-8000-0000000000d7"
		recent = "019a0000-0000-7000-8000-0000000000d8"
	)
	home, _ := codexHome(t, "", "model = \"gpt-5.4\"\n")
	dir := filepath.Join(home, ".codex")
	oldPath := codexThreadOn(t, dir, old, "openai")
	packThread(t, oldPath)
	packThread(t, codexThreadOn(t, dir, recent, "openai"))
	db, err := sql.Open("sqlite", filepath.Join(dir, "state_5.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE threads SET updated_at = ? WHERE id = ?`, time.Now().Add(-200*24*time.Hour).Unix(), old); err != nil {
		t.Fatal(err)
	}
	db.Close()
	cx := codex(home)
	if err := cx.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{old, recent} {
		if p := codexRowOn(t, dir, id); p != "magpie" {
			t.Errorf("thread %s on %q, want magpie", id, p)
		}
	}
	if p := zstMetaProvider(t, oldPath+".zst"); p != "magpie" {
		t.Fatalf("the old packed rollout on %q, want magpie", p)
	}
	if _, err := os.Stat(oldPath + ".zst"); err != nil {
		t.Fatal(err)
	}
}
