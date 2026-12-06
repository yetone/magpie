package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// wxkwxk666 on X: Serves Fast ticked for a provider's model in magpie,
// and the Codex app still showed no Fast button for it. The list handed
// the app had the model's fast tier, but the app-server reads its list
// only as it starts, and a model's speeds changing was no new list for
// it (DeskAt, DeskList), so the running app kept the list without the
// tier. A model gaining or losing a speed is a new list; the same speeds
// with other text, or in another order, are not.
func TestCodexDesktopListSpeedsAreANewList(t *testing.T) {
	home, _ := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, `model = "gpt-5.5"`+"\n")
	app := true
	codexAppReads(t, &app)
	list := `{"models":[{"slug":"gpt-6-sol","priority":1},{"slug":"relay/kimi-k3","priority":2,"service_tiers":[]}]}`
	deskListIs(t, &list)
	cx := codex(home)
	if ok, err := cx.Join(); err != nil || !ok {
		t.Fatalf("join: %v %v", ok, err)
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	at, names := cx.DeskAt(), cx.DeskList()
	if at.IsZero() || names == "" {
		t.Fatalf("not named: %v %q", at, names)
	}
	step := func(why string, newList bool) {
		t.Helper()
		if err := cx.Sync(); err != nil {
			t.Fatal(err)
		}
		again, read := cx.DeskAt(), cx.DeskList()
		if newList && (!again.After(at) || read == names) {
			t.Fatalf("%s: named at %v (was %v), list %q (was %q): want a new list", why, again, at, read, names)
		}
		if !newList && (!again.Equal(at) || read != names) {
			t.Fatalf("%s: named at %v (was %v), list %q (was %q): want the same list", why, again, at, read, names)
		}
		at, names = again, read
	}

	// Serves Fast ticked: the entry gains the priority tier
	list = `{"models":[{"slug":"gpt-6-sol","priority":1},{"slug":"relay/kimi-k3","priority":2,` +
		`"service_tiers":[{"id":"priority","name":"Fast","description":"1.5x speed"}],"additional_speed_tiers":["fast"]}]}`
	step("Fast ticked", true)
	// the same speeds, the tier's text and their order otherwise
	list = `{"models":[{"slug":"gpt-6-sol","priority":1},{"slug":"relay/kimi-k3","priority":2,` +
		`"additional_speed_tiers":["fast"],"service_tiers":[{"id":"priority","name":"Fast","description":"faster"}]}]}`
	step("the same speeds", false)
	// and unticked: the tier goes
	list = `{"models":[{"slug":"gpt-6-sol","priority":1},{"slug":"relay/kimi-k3","priority":2,"service_tiers":[]}]}`
	step("Fast unticked", true)
}

// The same for what magpie tells the copies of Codex it leaves to the user
// and the CLI's daemon it restarts (changedAt over listedModels): a model
// gaining Fast is a change a copy opened before misses, while a stash the
// magpie before this one wrote, without the speeds, over the files as they
// are, is no change.
func TestCodexStaleForAModelsSpeeds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip(staleOnWindows)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEX_HOME", "")
	dir := filepath.Join(home, ".codex")
	os.MkdirAll(dir, 0o755)
	cfg := filepath.Join(dir, "config.toml")
	desk := filepath.Join(dir, "magpie-desktop-models.json")
	os.WriteFile(cfg, []byte("model = \"gpt-6-sol\"\nopenai_base_url = \"http://127.0.0.1:3425/backend-api/codex\"\nmodel_catalog_json = \""+tomlString(desk)+"\"\n\n"+
		"[model_providers.magpie]\nname = \"magpie\"\nbase_url = \"http://127.0.0.1:3425/v1\"\n"), 0o600)
	fast := `{"slug":"gpt-6-sol","visibility":"list","priority":1,"service_tiers":[{"id":"priority","name":"Fast"}],"additional_speed_tiers":["fast"]}`
	write := func(kimi string) {
		os.WriteFile(desk, []byte(`{"models":[`+fast+`,`+kimi+`]}`), 0o644)
	}
	write(`{"slug":"relay/kimi-k3","visibility":"list","priority":2,"service_tiers":[]}`)
	then := time.Now().Add(-2 * time.Hour)
	os.Chtimes(cfg, then, then)
	os.Chtimes(desk, then, then)

	was := running
	t.Cleanup(func() { running = was })
	running = func(string) []runningProc {
		// the Codex app, opened an hour ago
		return []runningProc{{time.Hour, "/Applications/Codex.app/Contents/Resources/codex app-server --listen stdio://"}}
	}
	a := codex(home)
	if n := a.Stale(); n != 0 {
		t.Fatalf("opened after the list was written: %d stale, want 0", n)
	}

	// the magpie before this one stashed its digest without the speeds,
	// over the files as they are (each model's slug and visibility, as it
	// read them): no change
	var before strings.Builder
	codexWiring(&before, cfg)
	before.WriteString("\nmagpie-desktop-models.json:gpt-6-sol list,relay/kimi-k3 list")
	old := sha256.Sum256([]byte(before.String()))
	stash(map[string]string{"codex.started": hex.EncodeToString(old[:8]) + " " + strconv.FormatInt(then.UnixNano(), 10)})
	if n := codex(home).Stale(); n != 0 {
		t.Fatalf("the stash of the magpie before, nothing changed since: %d stale, want 0", n)
	}

	// Serves Fast ticked for relay/kimi-k3: the app opened before lacks it
	write(`{"slug":"relay/kimi-k3","visibility":"list","priority":2,"service_tiers":[{"id":"priority","name":"Fast"}],"additional_speed_tiers":["fast"]}`)
	if n := codex(home).Stale(); n != 1 {
		t.Fatalf("a model's Fast added: %d stale, want 1", n)
	}
}
