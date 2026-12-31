package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// The bots made in Orca are found by themselves in ~/.orca/bots, each by
// the name its bot.json gives, and go with their folders (#11377). What
// isn't a bot is not listed: a group's home or a folder with no bot.json,
// one Orca has written half of, one with no name or a name that isn't a
// string, a file, and a folder whose name can't end an agent's id.
func TestOrcaBotsFound(t *testing.T) {
	h := t.TempDir()
	root := filepath.Join(h, ".orca", "bots")
	put := func(folder, bot string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, folder), 0o755); err != nil {
			t.Fatal(err)
		}
		if bot == "" {
			return
		}
		if err := os.WriteFile(filepath.Join(root, folder, "bot.json"), []byte(bot), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	same := func(want ...string) {
		t.Helper()
		var got []string
		for _, a := range OrcaBots(h) {
			got = append(got, a.ID+"="+a.Name)
			if a.Dir != filepath.Join(root, a.ID[len("orca#"):]) || a.Icon != "orca" || !a.Nested || !a.Detected() {
				t.Errorf("%s: %+v", a.ID, a)
			}
		}
		if len(got) != len(want) {
			t.Fatalf("got %q, want %q", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("got %q, want %q", got, want)
			}
		}
	}

	same() // no Orca here
	put("reviewer", `{"id":"b1","name":" Reviewer ","folder":"reviewer","agent":"claude"}`)
	put("daily-news-2", `{"id":"b2","name":"每日新闻"}`)
	put("group", "")
	put("half", `{"id":"b3","name":"Ha`)
	put("nameless", `{"id":"b4","name":"  "}`)
	put("number", `{"id":"b5","name":7}`)
	put("a#b", `{"id":"b6","name":"Hash"}`)
	put(".trash", `{"id":"b7","name":"Trash"}`)
	if err := os.WriteFile(filepath.Join(root, "notes"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	same("orca#daily-news-2=Orca · 每日新闻", "orca#reviewer=Orca · Reviewer")

	// Orca has written the rest of it, and deleted another
	put("half", `{"id":"b3","name":"Half"}`)
	if err := os.RemoveAll(filepath.Join(root, "reviewer")); err != nil {
		t.Fatal(err)
	}
	same("orca#daily-news-2=Orca · 每日新闻", "orca#half=Orca · Half")
}
