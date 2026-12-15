package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

// hh0592821 on Discord: Codex joined beside its ChatGPT sign-in (Keep
// ChatGPT sign-in), and every so often the ChatGPT app's picker had the
// account's own models alone while the Agents page said connected, until
// Codex was disconnected, connected again and the app restarted. The app
// shows magpie's models only from the list magpie names for it
// (model_catalog_json); with that taken out, Check looked at the base URL
// alone and found nothing off, and nothing wrote the list again until
// magpie's models or the backend's list changed.
func TestCodexDeskListTakenOutIsDrift(t *testing.T) {
	home, read := codexHome(t, chatGPTAuth, `model = "gpt-5.5"`+"\n")
	dir := filepath.Join(home, ".codex")
	desk := filepath.Join(dir, "magpie-desktop-models.json")
	cfg := filepath.Join(dir, "config.toml")
	app := true
	codexAppReads(t, &app)
	list := `{"models":[{"slug":"gpt-5.5"},{"slug":"fake/m1"}]}`
	deskListIs(t, &list)

	cx := codex(home)
	if ok, err := cx.Join(); err != nil || !ok {
		t.Fatalf("join: %v %v", ok, err)
	}
	if !strings.Contains(read(), "magpie-desktop-models.json") {
		t.Fatalf("joined, no list named for the app:\n%s", read())
	}
	if d := cx.Drift(); d != nil || cx.DeskMissing() {
		t.Fatalf("joined: drift %+v, missing %v", d, cx.DeskMissing())
	}

	for _, tc := range []struct {
		name string
		undo func()
	}{
		{"the key taken out", func() { edit.DelTOMLTop(cfg, "model_catalog_json") }},
		{"the key and the file taken out", func() {
			edit.DelTOMLTop(cfg, "model_catalog_json")
			os.Remove(desk)
		}},
		{"the file gone", func() { os.Remove(desk) }},
	} {
		tc.undo()
		cx = codex(home)
		if !cx.Joined() {
			t.Fatalf("%s: no longer joined:\n%s", tc.name, read())
		}
		if !cx.DeskMissing() {
			t.Errorf("%s: not missing", tc.name)
		}
		d := cx.Drift()
		if d == nil || d.Kind != "unwired" || !strings.Contains(d.Detail, "model_catalog_json") {
			t.Errorf("%s: the Agents page says connected: %+v\n%s", tc.name, d, read())
		}
		// Reconnect names it again
		if err := cx.Reapply(); err != nil {
			t.Fatalf("%s: reapply: %v", tc.name, err)
		}
		if c, _ := edit.GetTOMLTop(cfg, "model_catalog_json"); !strings.HasSuffix(c, "magpie-desktop-models.json") {
			t.Fatalf("%s: reconnected, no list named:\n%s", tc.name, read())
		}
		if b, err := os.ReadFile(desk); err != nil || string(b) != list {
			t.Fatalf("%s: reconnected, the app's list: %q %v", tc.name, b, err)
		}
		if d := cx.Drift(); d != nil || cx.DeskMissing() {
			t.Fatalf("%s: reconnected: drift %+v, missing %v", tc.name, d, cx.DeskMissing())
		}
		if !cx.Joined() {
			t.Fatalf("%s: reconnected, not joined:\n%s", tc.name, read())
		}
	}

	// the Codex app not found for a moment (an update replacing it) took
	// the list out at a sync; found again, it is missing, and the next
	// sync names it again with a new time, which restarts the app's
	// app-server for it (CodexAppDesk)
	app = false
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(read(), "model_catalog_json") || !cx.DeskAt().IsZero() {
		t.Fatalf("no app: the list stays named:\n%s", read())
	}
	if cx.DeskMissing() || cx.Drift() != nil {
		t.Fatal("no app here: nothing is missing")
	}
	app = true
	if !cx.DeskMissing() {
		t.Fatal("the app back: the list isn't missing")
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "magpie-desktop-models.json") || cx.DeskAt().IsZero() || cx.DeskMissing() {
		t.Fatalf("synced, the list not named again (at %v):\n%s", cx.DeskAt(), read())
	}

	// a model_catalog_json of the user's own is theirs: nothing missing
	if err := edit.SetTOMLTop(cfg, edit.KV{Path: "model_catalog_json", Value: filepath.Join(dir, "mine.json")}); err != nil {
		t.Fatal(err)
	}
	if cx.DeskMissing() || cx.Drift() != nil {
		t.Fatalf("their own list: missing %v, drift %+v", cx.DeskMissing(), cx.Drift())
	}
}

// A Codex joined where the CLI alone reads its config has no list for an
// app to miss: the base URL hands the CLI magpie's models.
func TestCodexDeskListNotMissingForTheCLI(t *testing.T) {
	home, read := codexHome(t, chatGPTAuth, `model = "gpt-5.5"`+"\n")
	app := false
	codexAppReads(t, &app)
	list := `{"models":[{"slug":"gpt-5.5"},{"slug":"fake/m1"}]}`
	deskListIs(t, &list)
	cx := codex(home)
	if ok, err := cx.Join(); err != nil || !ok {
		t.Fatalf("join: %v %v", ok, err)
	}
	if strings.Contains(read(), "model_catalog_json") {
		t.Fatalf("the CLI alone, a list named:\n%s", read())
	}
	if cx.DeskMissing() || cx.Drift() != nil {
		t.Fatalf("the CLI alone: missing %v, drift %+v", cx.DeskMissing(), cx.Drift())
	}
}
