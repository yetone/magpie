package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/settings"
)

// cheez_ai on X: Sync carries the plugins added from a folder. magpie webdav
// says which didn't go or come and why, what stays here, and the command
// that takes the newer version of one changed here; update-plugin finds it
// by its name or its id, and asks for the id when two have the name.
func TestWebdavCmdPlugins(t *testing.T) {
	webdavHome(t)
	if err := webdavCmd([]string{"update-plugin", "prompts"}); err == nil || !strings.Contains(err.Error(), "is off") {
		t.Fatalf("while off: %v", err)
	}
	srv := newDAVServer(t, "pw")
	piped(t, "pw", "correct horse")
	if err := webdavCmd([]string{"on", srv.url, "user=me", "library=no"}); err != nil {
		t.Fatal(err)
	}

	say := func(p davsync.LocalPlugins) {
		t.Helper()
		file := filepath.Join(settings.Dir(), "sync-state.json")
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var st map[string]any
		if err := json.Unmarshal(b, &st); err != nil {
			t.Fatal(err)
		}
		st["locals"] = map[string]any{"say": p}
		if b, err = json.Marshal(st); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	say(davsync.LocalPlugins{
		TooBig: []string{"big", "two\nlines"},
		Stays:  []davsync.PluginFiles{{Name: "greeter", Files: []string{".env", "key.pem"}}},
		Off:    []string{"notes"},
		Edited: []davsync.EditedPlugin{{ID: "aaaa", Name: "prompts"}, {ID: "bbbb", Name: "tools"}, {ID: "cccc", Name: "tools"}},
		Failed: []davsync.PluginFailed{{Name: "broken", Why: "GET https://registry.npmjs.org/no-such-package - 404"}, {Why: "a file that can't be opened"}},
	})
	out, err := stdoutOf(t, func() error { return webdavCmd(nil) })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"plugins too big to sync, on this computer only: big, " + `"two\nlines"`,
		"files of plugin greeter that stay on this computer: .env, key.pem",
		"plugins switched off here, as this computer has another of the same name: notes",
		"plugin prompts was changed on this computer, so it wasn't updated: magpie webdav update-plugin aaaa takes the newer version",
		"couldn't sync plugin broken: GET https://registry.npmjs.org/no-such-package - 404",
		"couldn't sync a plugin: a file that can't be opened",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the status doesn't say %q:\n%s", want, out)
		}
	}

	if err := webdavCmd([]string{"update-plugin"}); err == nil || !strings.Contains(err.Error(), "update-plugin <name>") {
		t.Errorf("no name: %v", err)
	}
	if err := webdavCmd([]string{"update-plugin", "--help"}); err != nil && !strings.Contains(err.Error(), "update-plugin") {
		t.Errorf("--help: %v", err)
	}
	if err := webdavCmd([]string{"update-plugin", "notes"}); err == nil || !strings.Contains(err.Error(), "no newer version") {
		t.Errorf("one with nothing waiting: %v", err)
	}
	if err := webdavCmd([]string{"update-plugin", "tools"}); err == nil || !strings.Contains(err.Error(), "bbbb, cccc") {
		t.Errorf("a name two have: %v", err)
	}

	// nothing to say, nothing said
	say(davsync.LocalPlugins{})
	if out, err = stdoutOf(t, func() error { return webdavCmd(nil) }); err != nil || strings.Contains(out, "plugin") {
		t.Errorf("with nothing to say (%v):\n%s", err, out)
	}
}
