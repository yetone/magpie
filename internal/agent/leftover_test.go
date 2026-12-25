package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/proc"
)

// King_ FuFu on Discord (Windows, 0.1.6133): DeepSeek Harness, Antigravity
// CLI and ZCode uninstalled, each still listed as detected, in the GUI and
// `magpie ls`, by the folder its uninstall left behind. What says an agent
// is installed is its program; a folder alone is a leftover wherever
// magpie can tell the program is gone.

// standApps makes this machine one with no desktop app at all, whatever it
// has installed: no app folder, no Spotlight, no registry, no Store.
func standApps(t *testing.T) {
	t.Helper()
	wasF, wasS, wasReg, wasStore := appFolders, spotlightApps, windowsRegisteredApp, windowsStorePackages
	t.Cleanup(func() {
		appFolders, spotlightApps, windowsRegisteredApp, windowsStorePackages = wasF, wasS, wasReg, wasStore
	})
	appFolders = func() []string { return nil }
	spotlightApps = func(string) []string { return nil }
	windowsRegisteredApp = func(string) (string, string) { return "", "" }
	windowsStorePackages = func() []string { return nil }
}

// registerApp stands in for the registry with exe's folder registered
// under guid, as electron-builder's installer does wherever the user
// installed the app.
func registerApp(t *testing.T, guid, exe string) {
	t.Helper()
	writeT(t, exe, "MZ")
	windowsRegisteredApp = func(g string) (string, string) {
		if g == guid {
			return filepath.Dir(exe), "1.0.0"
		}
		return "", ""
	}
	t.Cleanup(func() { windowsRegisteredApp = func(string) (string, string) { return "", "" } })
}

// zcodeByFolder makes ZCode found by its ~/.zcode alone, as on Linux,
// whose build is an AppImage installed nowhere, for a test about what
// magpie does with ZCode's files rather than how it finds the app.
func zcodeByFolder(t *testing.T) {
	t.Helper()
	wasOS, wasR := zcodeOS, removedOS
	t.Cleanup(func() { zcodeOS, removedOS = wasOS, wasR })
	zcodeOS, removedOS = "linux", "linux"
}

// DeepSeek Harness on Windows: ~\.dsh with neither dsh nor DeepSeek
// Harness Desktop is a leftover there too. The app registers itself under
// its guid wherever it is installed (#2325), so its absence can be told;
// before, any agent with a desktop app was never gone on Windows (#2300).
// The app, installed anywhere, still keeps dsh's row. #2300 and #2304
// (from v0.1.1239) were a dsh.cmd the app put in a folder of the user's
// pick: the app's registry key now tells it is here, and proc.FindTool
// reads the registry's PATH and fnm's Node (5b4da5bee) for the dsh.cmd.
func TestCLIMissingDshLeftOnWindows(t *testing.T) {
	home := syncHome(t)
	t.Setenv("PATH", t.TempDir())
	standApps(t)
	judgeFor(t, "windows")
	dir := filepath.Join(home, ".dsh")
	writeT(t, filepath.Join(dir, "profiles", "desktop", "cordis.patch.yml"), dshDesktopPatch)
	writeT(t, filepath.Join(dir, "profiles", "desktop", "package.json"), "{}\n")
	dsh := &Agent{ID: "dsh", Name: "DeepSeek Harness", Bin: "magpie-test-gone-dsh", Dir: dir, Path: filepath.Join(dir, "profiles", "desktop", "cordis.patch.yml")}
	if !dsh.Detected() {
		t.Fatal("~\\.dsh not detected")
	}
	if !dsh.CLIMissing() {
		t.Fatal("~\\.dsh with no dsh and no DeepSeek Harness Desktop not taken for a leftover on Windows")
	}
	missing := false
	for _, x := range installsOf([]*Agent{dsh}, "windows", "") {
		missing = missing || x.ID == "dsh" && x.Missing
	}
	if !missing {
		t.Fatal("dsh, its folder left, not offered again on Windows")
	}
	judgeFor(t, "darwin")
	if !dsh.CLIMissing() {
		t.Fatal("~/.dsh with no dsh and no app not gone when judged for a Mac")
	}
	judgeFor(t, "windows")

	// the app in %LOCALAPPDATA%\Programs, then in a folder of the user's
	// that only the registry names, then a build of its other names
	programs := filepath.Join(home, "AppData", "Local", "Programs")
	appFolders = func() []string { return []string{programs} }
	exe := filepath.Join(programs, "DeepSeek Harness", "DeepSeek Harness.exe")
	writeT(t, exe, "MZ")
	if dsh.CLIMissing() {
		t.Fatal("DeepSeek Harness Desktop in Programs: ~\\.dsh taken for a leftover")
	}
	os.Remove(exe)
	registerApp(t, "1bf39983-50d0-5fe0-9ef4-cece76f67c5e", filepath.Join(home, "D", "tools", "dsh", "DeepSeek Harness.exe"))
	if dsh.CLIMissing() {
		t.Fatal("DeepSeek Harness Desktop registered in a folder of the user's: ~\\.dsh taken for a leftover")
	}
	registerApp(t, "4a513c97-f710-5eb4-97f6-b8e556e2c341", filepath.Join(home, "D", "next", "DSH NEXT.exe"))
	if dsh.CLIMissing() {
		t.Fatal("DSH NEXT registered: ~\\.dsh taken for a leftover")
	}

	// an app known only by its folder under Programs (MiniMax Code's) may
	// be anywhere else, so its agent's folder is still never gone there
	if (desktopApp{win: filepath.Join("MiniMax Code", "MiniMax Code.exe")}).toldOnWindows() {
		t.Fatal("an app with no registry key or Store package taken as told on Windows")
	}
	if !desktopApps["dsh"].toldOnWindows() || !desktopApps["codex"].toldOnWindows() {
		t.Fatal("DeepSeek Harness's or Codex's app not told on Windows")
	}
}

// Antigravity CLI: ~/.gemini/antigravity-cli is agy's alone, and magpie
// offers no install command for it (#7584), so only cliOnly makes its
// folder with no agy a leftover. agy where its installers put it, on PATH
// or not, keeps it.
func TestCLIMissingAgy(t *testing.T) {
	home := syncHome(t)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_DATA_HOME", "")
	standApps(t)
	writeT(t, filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"), "{}\n")
	for _, goos := range []string{"darwin", "linux", "windows"} {
		judgeFor(t, goos)
		agy := agyIn(place{home: home})
		if !agy.Detected() || !agy.CLIMissing() {
			t.Fatalf("%s: agy's folder alone: detected %v, missing %v", goos, agy.Detected(), agy.CLIMissing())
		}
		// nothing to install it with: not offered, though gone
		for _, x := range installsOf([]*Agent{agy}, goos, "") {
			t.Fatalf("%s: agy offered: %+v", goos, x)
		}
	}
	for _, at := range []string{
		filepath.Join(home, ".local", "bin", exe("agy")),
		filepath.Join(home, ".gemini", "bin", exe("agy")),
		filepath.Join(home, "AppData", "Local", "agy", "bin", "agy.exe"),
		filepath.Join(home, ".local", "share", "magpie-agy-cli", "agy"),
		filepath.Join(home, "AppData", "Local", "magpie-agy-cli", "agy.exe"),
	} {
		writeT(t, at, "#!/bin/sh\n")
		os.Chmod(at, 0o755)
		if agyIn(place{home: home}).CLIMissing() {
			t.Errorf("agy at %s taken for a leftover", at)
		}
		os.Remove(at)
	}
	// the Antigravity app's own folder is no sign of agy
	os.RemoveAll(filepath.Join(home, ".gemini", "antigravity-cli"))
	writeT(t, filepath.Join(home, ".gemini", "antigravity", "mcp_config.json"), "{}\n")
	if agy := agyIn(place{home: home}); agy.Detected() {
		t.Fatal("the Antigravity app's folder taken for agy")
	}
}

// ZCode is a desktop app: on Windows and a Mac the app says it is
// installed, never the ~/.zcode its uninstall leaves; on Linux, whose
// build is an AppImage installed nowhere, the folder still does.
func TestZCodeFoundByItsApp(t *testing.T) {
	home := syncHome(t)
	t.Setenv("PATH", t.TempDir())
	apps := filepath.Join(home, "Applications")
	programs := filepath.Join(home, "AppData", "Local", "Programs")
	standApps(t)
	wasOS, wasR := zcodeOS, removedOS
	t.Cleanup(func() { zcodeOS, removedOS = wasOS, wasR })
	for _, goos := range []string{"darwin", "windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			zcodeOS, removedOS = goos, goos
			appFolders = func() []string { return nil }
			switch goos {
			case "darwin":
				appFolders = func() []string { return []string{apps} }
			case "windows":
				appFolders = func() []string { return []string{programs} }
			}
			if zcode(home).Detected() {
				t.Fatal("found with nothing there")
			}
			dir := zcode(home).Dir
			writeT(t, filepath.Join(dir, "v2", "config.json"), "{}\n")
			t.Cleanup(func() { os.RemoveAll(dir) })
			if got := zcode(home).Detected(); got != (goos == "linux") {
				t.Fatalf("by its ~/.zcode alone: %v", got)
			}
			if goos == "linux" {
				return
			}
			var app []string
			switch goos {
			case "darwin":
				plantApp(t, apps, "ZCode.app", "dev.zcode.app")
				app = append(app, filepath.Join(apps, "ZCode.app"))
			case "windows":
				app = append(app, filepath.Join(programs, "ZCode"))
				writeT(t, filepath.Join(programs, "ZCode", "ZCode.exe"), "MZ")
			}
			if !zcode(home).Detected() {
				t.Fatal("its app with its folder not found")
			}
			for _, p := range app {
				os.RemoveAll(p)
			}
			if zcode(home).Detected() {
				t.Fatal("found by its folder once its app was gone")
			}
			switch goos {
			case "darwin":
				// Tauri's Z Code.app before it was Electron; a bundle of
				// that name with another id is no ZCode
				plantApp(t, apps, "ZCode.app", "com.example.other")
				if zcode(home).Detected() {
					t.Fatal("another app's ZCode.app taken for ZCode")
				}
				os.RemoveAll(filepath.Join(apps, "ZCode.app"))
				plantApp(t, apps, "Z Code.app", "ai.z.zcode")
				t.Cleanup(func() { os.RemoveAll(filepath.Join(apps, "Z Code.app")) })
			case "windows":
				// installed for all users, or to a folder of the user's
				registerApp(t, "268ce9e6-a30b-5890-ad18-d4b3ebba5377", filepath.Join(home, "D", "ZCode", "ZCode.exe"))
			}
			if !zcode(home).Detected() {
				t.Fatal("its other build, or its registered folder, not found")
			}
		})
	}
}

// ZCode run in a terminal with no app: the community's build for Windows
// (npm's zcode-app-cli) shares the app's ~/.zcode, and ZCode wasn't listed
// with that alone (惜萱 on Discord). Its zcode command says it is here,
// wherever magpie finds a user's commands, or the program MAGPIE_ZCODE_BIN
// names; with the command gone the ~/.zcode it leaves is a leftover on
// Windows and a Mac as the app's is.
func TestZCodeFoundByItsCommand(t *testing.T) {
	file := "zcode"
	if runtime.GOOS == "windows" {
		file = "zcode.cmd"
	}
	for _, goos := range []string{"darwin", "windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			home := syncHome(t)
			bin := t.TempDir()
			t.Setenv("PATH", bin)
			t.Setenv("MAGPIE_ZCODE_BIN", "")
			standApps(t)
			wasOS, wasR := zcodeOS, removedOS
			t.Cleanup(func() { zcodeOS, removedOS = wasOS, wasR })
			zcodeOS, removedOS = goos, goos
			appFolders = func() []string { return nil }
			look := func(what string, want bool) {
				t.Helper()
				proc.Forget()
				if got := zcode(home).Detected(); got != want {
					t.Fatalf("%s: detected %v, want %v", what, got, want)
				}
			}
			put := func(p string) {
				t.Helper()
				writeT(t, p, "#!/bin/sh\nexit 0\n")
				if err := os.Chmod(p, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			look("nothing there", false)
			put(filepath.Join(bin, file))
			look("its command on PATH, not run yet", true)
			writeT(t, filepath.Join(zcode(home).Dir, "v2", "provider_config.json"), "{}\n")
			look("its command, run", true)
			if err := os.Remove(filepath.Join(bin, file)); err != nil {
				t.Fatal(err)
			}
			if goos != "linux" {
				look("its folder once the command is gone", false)
			}
			if err := os.RemoveAll(zcode(home).Dir); err != nil {
				t.Fatal(err)
			}
			look("both gone", false)
			// a build kept off PATH, under a name of its own
			own := filepath.Join(home, "tools", "my-"+file)
			t.Setenv("MAGPIE_ZCODE_BIN", own)
			look("MAGPIE_ZCODE_BIN names nothing", false)
			put(own)
			look("MAGPIE_ZCODE_BIN's program", true)
			if got := ZCodeCLI(); got != own {
				t.Fatalf("its command is %q, want %q", got, own)
			}
		})
	}
}

// PenguinHarness's desktop app registers itself, so since 3283926f71 its
// ~\.penguin is judged on Windows too, and a penguin CLI its own installer
// put in <install>\bin is found off PATH: with -NoModifyPath (or
// --no-modify-path) that folder is on no PATH, and a terminal opened
// before the install has none either.
func TestPenguinInstallerFolderHoldsItOnWindows(t *testing.T) {
	for _, goos := range []string{"windows", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			home := syncHome(t)
			t.Setenv("PATH", t.TempDir())
			t.Setenv("PENGUIN_HOME", "")
			t.Setenv("PENGUIN_INSTALL_DIR", "")
			standApps(t)
			judgeFor(t, goos)
			mkdirT(t, filepath.Join(home, ".penguin", "data", "default_project"))
			a := penguin(home)
			a.Bin = "magpie-test-gone-penguin"
			if !a.Detected() || !a.CLIMissing() {
				t.Fatalf("~/.penguin with no penguin: detected %v, missing %v", a.Detected(), a.CLIMissing())
			}
			name := "penguin"
			if goos == "windows" {
				name = "penguin.cmd"
			}
			writeT(t, filepath.Join(home, ".penguin", "bin", name), "@echo off\r\n")
			if a.CLIMissing() {
				t.Fatalf("penguin in ~/.penguin/bin/%s not found", name)
			}
			// PENGUIN_INSTALL_DIR moves it
			other := filepath.Join(home, "tools", "penguin")
			t.Setenv("PENGUIN_INSTALL_DIR", other)
			if !a.CLIMissing() {
				t.Fatal("~/.penguin/bin read with PENGUIN_INSTALL_DIR set elsewhere")
			}
			writeT(t, filepath.Join(other, "bin", name), "@echo off\r\n")
			if a.CLIMissing() {
				t.Fatal("penguin in PENGUIN_INSTALL_DIR's bin not found")
			}
		})
	}
}
