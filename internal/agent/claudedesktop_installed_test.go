package agent

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/desktopdir"
)

// Claude Desktop installed on Windows and not yet opened has none of its
// folders, so it wasn't listed (#1482): Squirrel's setup has put
// %LOCALAPPDATA%\AnthropicClaude\claude.exe there, the MSIX its package
// folder. Either is Desktop installed; a leftover AnthropicClaude folder
// without its claude.exe is not.
func TestClaudeDesktopInstalledNotOpened(t *testing.T) {
	old := desktopdir.OS
	desktopdir.OS = "windows"
	t.Cleanup(func() { desktopdir.OS = old })
	for _, tc := range []struct {
		name string
		make []string
		dir  bool
		want bool
	}{
		{"nothing", nil, false, false},
		{"Squirrel's setup", []string{"AnthropicClaude", "claude.exe"}, false, true},
		{"an uninstall's leftover", []string{"AnthropicClaude", "packages"}, true, false},
		{"the MSIX", []string{"Packages", "Claude_pzs8sxrjxfjjc"}, true, true},
		{"the Store's MSIX", []string{"Packages", "AnthropicPBC.Claude_fnn82j28hfe8t"}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, _ := desktopSandbox(t)
			local := filepath.Join(home, "AppData", "Local")
			if tc.make != nil {
				p := filepath.Join(append([]string{local}, tc.make...)...)
				if tc.dir {
					os.MkdirAll(p, 0o755)
				} else {
					desktopWrite(t, p, "")
				}
			}
			if got := claudeDesktop(home).Detected(); got != tc.want {
				t.Fatalf("Claude Desktop listed: %v, want %v", got, tc.want)
			}
		})
	}
}

// alien_jambob on X (Windows 11): Claude Desktop uninstalled leaves
// %APPDATA%\Claude behind with its claude_desktop_config.json, and magpie
// still listed Desktop. On Windows only its program says it is here: the
// Squirrel claude.exe, the MSIX's package folder, or the package in the
// AppX registry. One still on magpie stays listed, to be turned off.
func TestClaudeDesktopUninstalledLeftover(t *testing.T) {
	old := desktopdir.OS
	desktopdir.OS = "windows"
	t.Cleanup(func() { desktopdir.OS = old })
	oldPkgs := windowsStorePackages
	t.Cleanup(func() { windowsStorePackages = oldPkgs })
	for _, tc := range []struct {
		name  string
		pkgs  []string
		wired bool
		exe   bool
		want  bool
	}{
		{"only the leftover", nil, false, false, false},
		{"Squirrel's claude.exe", nil, false, true, true},
		{"the package registered", []string{"Claude_1.0.3218.0_x64__pzs8sxrjxfjjc"}, false, false, true},
		{"the Store's package registered", []string{"AnthropicPBC.Claude_1.0.3218.0_x64__fnn82j28hfe8t"}, false, false, true},
		{"a resource package alone", []string{"Claude_1.0.3218.0_neutral_split.scale-125_pzs8sxrjxfjjc"}, false, false, false},
		{"another app's package", []string{"ClaudeLike_1.0.0.0_x64__abc"}, false, false, false},
		{"still on magpie", nil, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pkgs := tc.pkgs
			windowsStorePackages = func() []string { return pkgs }
			home, _ := desktopSandbox(t)
			roaming := filepath.Join(home, "AppData", "Roaming", "Claude")
			desktopWrite(t, filepath.Join(roaming, "claude_desktop_config.json"), `{"mcpServers": {}}`)
			desktopWrite(t, filepath.Join(roaming, "Local State"), `{}`)
			local := filepath.Join(home, "AppData", "Local")
			os.MkdirAll(filepath.Join(local, "Claude-3p"), 0o755)
			if tc.exe {
				desktopWrite(t, filepath.Join(local, "AnthropicClaude", "claude.exe"), "")
			}
			if tc.wired {
				desktopWrite(t, filepath.Join(local, "Claude-3p", "configLibrary", "_meta.json"),
					`{"appliedId":"`+desktopProfileID+`","entries":[{"id":"`+desktopProfileID+`","name":"magpie"}]}`)
			}
			if got := claudeDesktop(home).Detected(); got != tc.want {
				t.Fatalf("Claude Desktop listed: %v, want %v", got, tc.want)
			}
			if tc.wired {
				return
			}
			if got := DesktopApp(home, roaming, filepath.Join(roaming, "claude_desktop_config.json")).Detected(); got != tc.want {
				t.Fatalf("the library's Claude Desktop listed: %v, want %v", got, tc.want)
			}
		})
	}
}

// Asked on X: can a data folder left after uninstalling fool magpie into
// listing Claude Desktop? On a Mac it could: Claude.app dragged to the
// Trash leaves ~/Library/Application Support/Claude and Claude-3p, and
// either kept Desktop listed. There only Claude.app says it is here, found
// where the isolated Desktop finds it (the app folders, a folder one level
// down, Spotlight), installed and never opened too; Claude Magpie's copy
// of it is not the user's Desktop. One still on magpie stays listed, to
// be turned off. On Linux, with no build of Anthropic's to look for, the
// folders still tell.
func TestClaudeDesktopMacLeftover(t *testing.T) {
	old := desktopdir.OS
	t.Cleanup(func() { desktopdir.OS = old })
	wasF, wasS := appFolders, spotlightApps
	t.Cleanup(func() { appFolders, spotlightApps = wasF, wasS })
	// Spotlight's one ask has Desktop's bundle id in it, so a Claude.app
	// kept somewhere else is found
	if !slices.Contains(spotlightIDs(), claudeDesktopApp.id) {
		t.Fatalf("Spotlight isn't asked for %s: %v", claudeDesktopApp.id, spotlightIDs())
	}
	for _, tc := range []struct {
		name    string
		app     string // where Claude.app is, under the test's home
		id      string
		spot    bool // found only by Spotlight
		folders bool // Desktop's folders, left or in use
		wired   bool
		want    bool
	}{
		{name: "only the leftover", folders: true},
		{name: "nothing"},
		{name: "in /Applications", app: "Apps/Claude.app", folders: true, want: true},
		{name: "installed, never opened", app: "Apps/Claude.app", want: true},
		{name: "one level down", app: "Apps/AI/Claude.app", folders: true, want: true},
		{name: "where only Spotlight finds it", app: "Downloads/Claude.app", spot: true, folders: true, want: true},
		{name: "another vendor's Claude.app", app: "Apps/Claude.app", id: "com.example.claude", folders: true},
		{name: "Claude Magpie's copy alone", app: "Applications/Claude Magpie.app/Contents/Helpers/Claude.app", spot: true, folders: true},
		{name: "still on magpie", folders: true, wired: true, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			desktopdir.OS = "darwin"
			home, _ := desktopSandbox(t)
			apps := filepath.Join(home, "Apps")
			appFolders = func() []string { return []string{apps} }
			var spot []string
			spotlightApps = func(id string) []string {
				if id == claudeDesktopApp.id {
					return spot
				}
				return nil
			}
			if tc.app != "" {
				id := tc.id
				if id == "" {
					id = claudeDesktopApp.id
				}
				b := filepath.Join(home, filepath.FromSlash(tc.app))
				macApp(t, filepath.Dir(b), filepath.Base(b), id, "Claude")
				if tc.spot {
					spot = []string{b}
				}
			}
			d := desktopdir.Find("darwin", home, os.Getenv)
			if tc.folders {
				desktopWrite(t, filepath.Join(d.Data, "claude_desktop_config.json"), `{"mcpServers": {}}`)
				desktopWrite(t, filepath.Join(d.Data, "Local State"), `{}`)
				os.MkdirAll(d.ThreeP, 0o755)
			}
			if tc.wired {
				desktopWrite(t, filepath.Join(d.ThreeP, "configLibrary", "_meta.json"),
					`{"appliedId":"`+desktopProfileID+`","entries":[{"id":"`+desktopProfileID+`","name":"magpie"}]}`)
			}
			if got := claudeDesktop(home).Detected(); got != tc.want {
				t.Fatalf("Claude Desktop listed: %v, want %v", got, tc.want)
			}
			if tc.wired {
				return
			}
			if got := DesktopApp(home, d.Data, filepath.Join(d.Data, "claude_desktop_config.json")).Detected(); got != tc.want {
				t.Fatalf("the library's Claude Desktop listed: %v, want %v", got, tc.want)
			}
			// Linux: no Claude.app to look for, its folders tell
			desktopdir.OS = "linux"
			x := desktopdir.Find("linux", home, os.Getenv)
			if tc.folders {
				os.MkdirAll(x.Data, 0o755)
			}
			if got := claudeDesktop(home).Detected(); got != tc.folders {
				t.Fatalf("on Linux Claude Desktop listed: %v, want %v (its folder there: %v)", got, tc.folders, tc.folders)
			}
		})
	}
}
