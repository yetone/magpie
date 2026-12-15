package agent

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/desktopdir"
	"github.com/yetone/magpie/internal/edit"
)

// jtbbtnt54249 on X: the Desktop Extensions the user installed signed in
// with Anthropic were gone on magpie. 3p mode loads extensions from
// Claude-3p, which has none, can't install any, and loads none unless
// isDesktopExtensionEnabled is on (off by default in 3p). Switching on
// copies each one with its settings and seeds the policy; Sync copies one
// installed later and doesn't bring back one taken out in 3p mode; off
// puts Claude-3p back as it was. Run with both layouts: on Windows the
// extensions are in %APPDATA%\Claude, not %LOCALAPPDATA%\Claude.
func TestClaudeDesktopCarriesTheExtensions(t *testing.T) {
	for _, goos := range []string{"darwin", "windows"} {
		t.Run(goos, func(t *testing.T) {
			home, _ := desktopSandbox(t)
			old := desktopdir.OS
			desktopdir.OS = goos
			t.Cleanup(func() { desktopdir.OS = old })
			p := desktopUsualSets(goos, home, os.Getenv)[0]
			if goos == "windows" {
				desktopWrite(t, filepath.Join(home, "AppData", "Local", "AnthropicClaude", "claude.exe"), "")
			} else {
				macApp(t, filepath.Join(home, "Applications"), "Claude.app", claudeDesktopApp.id, "Claude")
			}
			data := filepath.Dir(p.mcpFrom)
			if goos == "windows" && data == p.dir {
				t.Fatalf("Windows extensions read from %s, the folder the mode is written in", data)
			}
			ext := func(root, id, version string) {
				desktopWrite(t, filepath.Join(root, "Claude Extensions", id, "manifest.json"), `{"name":"`+id+`","version":"`+version+`","server":{"type":"node","entry_point":"server/index.js"}}`)
				desktopWrite(t, filepath.Join(root, "Claude Extensions", id, "server", "index.js"), "// "+id+" "+version)
			}
			ext(data, "ant.dir.gh.filesystem", "0.2.0")
			desktopWrite(t, filepath.Join(data, "Claude Extensions Settings", "ant.dir.gh.filesystem.json"), `{"isEnabled":true,"userConfig":{"allowed_directories":["/Users/me/code"]}}`)
			desktopWrite(t, filepath.Join(data, "extensions-installations.json"), `{"extensions":{"ant.dir.gh.filesystem":{"id":"ant.dir.gh.filesystem","version":"0.2.0"}}}`)
			before := desktopTree3p(p)

			a := claudeDesktop(home)
			if err := a.Field("provider").Set("magpie"); err != nil {
				t.Fatal(err)
			}
			got3p := func(rel string) string {
				b, _ := os.ReadFile(filepath.Join(p.dir3p, rel))
				return string(b)
			}
			for _, rel := range []string{
				filepath.Join("Claude Extensions", "ant.dir.gh.filesystem", "manifest.json"),
				filepath.Join("Claude Extensions", "ant.dir.gh.filesystem", "server", "index.js"),
				filepath.Join("Claude Extensions Settings", "ant.dir.gh.filesystem.json"),
			} {
				want, _ := os.ReadFile(filepath.Join(data, rel))
				if got := got3p(rel); got != string(want) {
					t.Fatalf("Claude-3p's %s: %q, want %q", rel, got, want)
				}
			}
			if v, _ := edit.GetJSONRaw(p.prof, "isDesktopExtensionEnabled"); v != "true" {
				t.Fatalf("isDesktopExtensionEnabled in magpie's profile: %q", v)
			}

			// one installed since comes along at the next Sync; one taken
			// out in 3p mode stays out
			ext(data, "ant.dir.notes", "1.0.0")
			os.RemoveAll(filepath.Join(p.dir3p, "Claude Extensions", "ant.dir.gh.filesystem"))
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			if got3p(filepath.Join("Claude Extensions", "ant.dir.notes", "manifest.json")) == "" {
				t.Fatal("Sync didn't carry an extension installed since")
			}
			if got3p(filepath.Join("Claude Extensions", "ant.dir.gh.filesystem", "manifest.json")) != "" {
				t.Fatal("Sync brought back an extension taken out in 3p mode")
			}
			// updated where it was installed: the copy follows, and the
			// one taken out stays out
			ext(data, "ant.dir.notes", "1.1.0")
			ext(data, "ant.dir.gh.filesystem", "0.3.0")
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			if got3p(filepath.Join("Claude Extensions", "ant.dir.gh.filesystem", "manifest.json")) != "" {
				t.Fatal("Sync brought back an updated extension taken out in 3p mode")
			}
			if got := got3p(filepath.Join("Claude Extensions", "ant.dir.notes", "server", "index.js")); got != "// ant.dir.notes 1.1.0" {
				t.Fatalf("the updated extension's copy: %q", got)
			}

			if err := a.Field("provider").Set(""); err != nil {
				t.Fatal(err)
			}
			if after := desktopTree3p(p); !reflect.DeepEqual(after, before) {
				t.Fatalf("off left Claude-3p:\n%v\nwas:\n%v", after, before)
			}
		})
	}
}

// A Claude-3p extension of the same id, put there by the user, and a
// policy the user set themselves are theirs.
func TestClaudeDesktopExtensionsKeepTheUsersOwn(t *testing.T) {
	home, _ := desktopSandbox(t)
	old := desktopdir.OS
	desktopdir.OS = "darwin"
	t.Cleanup(func() { desktopdir.OS = old })
	macApp(t, filepath.Join(home, "Applications"), "Claude.app", claudeDesktopApp.id, "Claude")
	p := desktopUsualSets("darwin", home, os.Getenv)[0]
	data := filepath.Dir(p.mcpFrom)
	desktopWrite(t, filepath.Join(data, "Claude Extensions", "x", "manifest.json"), `{"version":"1"}`)
	desktopWrite(t, filepath.Join(data, "Claude Extensions", "y", "manifest.json"), `{"version":"1"}`)
	desktopWrite(t, filepath.Join(p.dir3p, "Claude Extensions", "x", "manifest.json"), `{"version":"mine"}`)
	desktopWrite(t, p.prof, `{"isDesktopExtensionEnabled":false}`)
	a := claudeDesktop(home)
	if err := a.Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(p.dir3p, "Claude Extensions", "x", "manifest.json")
	if b, _ := os.ReadFile(mine); string(b) != `{"version":"mine"}` {
		t.Fatalf("Claude-3p's own extension written over: %s", b)
	}
	if _, err := os.Stat(filepath.Join(p.dir3p, "Claude Extensions", "y", "manifest.json")); err != nil {
		t.Fatalf("y not carried: %v", err)
	}
	if v, _ := edit.GetJSONRaw(p.prof, "isDesktopExtensionEnabled"); v != "false" {
		t.Fatalf("the user's policy: %q", v)
	}
	if err := a.Field("provider").Set(""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(mine); string(b) != `{"version":"mine"}` {
		t.Fatalf("off took Claude-3p's own extension: %s", b)
	}
	if _, err := os.Stat(filepath.Join(p.dir3p, "Claude Extensions", "y")); err == nil {
		t.Fatal("off left the carried y")
	}
}

// desktopTree3p is every file and folder under the set's Claude-3p.
func desktopTree3p(p desktopPaths) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(p.dir3p, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			out[path] = "/"
			return nil
		}
		b, _ := os.ReadFile(path)
		out[path] = string(b)
		return nil
	})
	return out
}
