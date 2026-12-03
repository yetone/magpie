package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/yetone/magpie/internal/proc"
)

// runeAppPlist is the Info.plist OpenCode (Rune)'s build-app.sh writes
// (anomalyco/opencode-rune apps/desktop/scripts/build-app.sh), with a
// dev-channel release's version, cut to the keys around the ones read.
const runeAppPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleName</key><string>OpenCode (Rune)</string>
  <key>CFBundleDisplayName</key><string>OpenCode (Rune)</string>
  <key>CFBundleIdentifier</key><string>anomaly.opencode-rune</string>
  <key>CFBundleExecutable</key><string>opencode-desktop</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>0.0.0-dev-1873</string>
  <key>CFBundleVersion</key><string>1873</string>
</dict></plist>
`

// openCodeAppPlist is OpenCode Desktop's (Electron, electron-builder's
// keys for appId ai.opencode.desktop, productName OpenCode), cut likewise.
const openCodeAppPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDisplayName</key>
	<string>OpenCode</string>
	<key>CFBundleExecutable</key>
	<string>OpenCode</string>
	<key>CFBundleIdentifier</key>
	<string>ai.opencode.desktop</string>
	<key>CFBundleShortVersionString</key>
	<string>2.4.4</string>
</dict>
</plist>
`

// openCodeDesktopMac is a Mac with no opencode CLI and no OpenCode app,
// whatever runs the test; it gives the home and the app folder.
func openCodeDesktopMac(t *testing.T) (home, apps string) {
	t.Helper()
	judgeFor(t, "darwin")
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("PATH", t.TempDir())
	apps = t.TempDir()
	wasFolders, wasSpot, wasOS, wasReg := appFolders, spotlightApps, linuxAppOS, windowsRegisteredApp
	appFolders = func() []string { return []string{apps} }
	spotlightApps = func(string) []string { return nil }
	linuxAppOS = "darwin"
	windowsRegisteredApp = func(string) (string, string) { return "", "" }
	t.Cleanup(func() {
		appFolders, spotlightApps, linuxAppOS, windowsRegisteredApp = wasFolders, wasSpot, wasOS, wasReg
	})
	return home, apps
}

func openCodeInstallOffered(a *Agent) bool {
	for _, x := range installsOf([]*Agent{a}, "darwin", "") {
		if x.ID == "opencode" {
			return true
		}
	}
	return false
}

// Norethcy on X: with OpenCode (Rune), the Rust desktop app, on a Mac and
// no opencode CLI, OpenCode's row said "CLI not found" with no switch, no
// model could be set and the Library's skills skipped it. The app runs its
// own opencode on ~/.config/opencode, so it holds the folder: the row is
// on, with the app's version, no CLI install offered, and its bundled
// CLI's version says which OpenCode's words the config is written in.
func TestOpenCodeRuneHoldsTheConfig(t *testing.T) {
	home, apps := openCodeDesktopMac(t)
	// the real one, which TestMain fakes
	wasVersion := openCodeVersion
	openCodeVersion = openCodeVersionHere
	t.Cleanup(func() { openCodeVersion = wasVersion })
	writeT(t, filepath.Join(home, ".config", "opencode", "opencode.json"), "{}")
	a := opencode(home, filepath.Join(home, ".config"))
	a.Bin = "magpie-test-gone-opencode"
	// judged by the bundles in the app folders on a Mac only (cliHeld)
	if !a.Detected() || a.CLIMissing() != (runtime.GOOS == "darwin") || a.HasApp() {
		t.Fatalf("a config, no CLI, no app: detected %v, missing %v, app %v", a.Detected(), a.CLIMissing(), a.HasApp())
	}

	installApp(t, apps, "OpenCode (Rune).app", runeAppPlist)
	if !a.Detected() || a.CLIMissing() || openCodeInstallOffered(a) {
		t.Fatalf("Rune: detected %v, missing %v, offered %v", a.Detected(), a.CLIMissing(), openCodeInstallOffered(a))
	}
	if c, ok := a.CLI(); !ok || c.App != "0.0.0-dev-1873" || c.Version != "" {
		t.Fatalf("Rune's version: %+v %v", c, ok)
	}
	if v := openCodeVersion(); v != "" {
		t.Fatalf("no bundled CLI yet, version %q", v)
	}
	res := filepath.Join(apps, "OpenCode (Rune).app", "Contents", "Resources")
	writeT(t, filepath.Join(res, "opencode-cli.version"), "2.4.4\n")
	if v := openCodeVersion(); v != "2.4.4" || !openCodeTwo(here(home)) {
		t.Fatalf("the bundled CLI's version: %q, two %v", v, openCodeTwo(here(home)))
	}

	// another app of that name is not OpenCode's
	os.RemoveAll(filepath.Join(apps, "OpenCode (Rune).app"))
	installApp(t, apps, "OpenCode (Rune).app", strings.Replace(runeAppPlist, "anomaly.opencode-rune", "com.example.rune", 1))
	writeT(t, filepath.Join(res, "opencode-cli.version"), "9.9.9\n")
	if a.HasApp() || OpenCodeDesktopCLIVersion() != "" {
		t.Fatalf("another bundle id: app %v, version %q", a.HasApp(), OpenCodeDesktopCLIVersion())
	}
	// nor is a WSL distro's OpenCode the Mac's app's
	os.RemoveAll(filepath.Join(apps, "OpenCode (Rune).app"))
	installApp(t, apps, "OpenCode (Rune).app", runeAppPlist)
	if (&Agent{ID: "opencode@wsl:Ubuntu", WSL: "Ubuntu", Bin: "opencode"}).HasApp() {
		t.Fatal("a WSL twin has the app")
	}
}

// OpenCode Desktop installed and never opened has made no
// ~/.config/opencode yet: OpenCode is listed for it all the same.
func TestOpenCodeDesktopBeforeItsConfig(t *testing.T) {
	home, apps := openCodeDesktopMac(t)
	a := opencode(home, filepath.Join(home, ".config"))
	a.Bin = "magpie-test-gone-opencode"
	if a.Detected() {
		t.Fatal("nothing here, detected")
	}
	for _, name := range []string{"OpenCode.app", "OpenCode Beta.app", "OpenCode Dev.app", "OpenCode (Rune).app"} {
		plist := openCodeAppPlist
		switch name {
		case "OpenCode Beta.app":
			plist = strings.Replace(plist, "ai.opencode.desktop", "ai.opencode.desktop.beta", 1)
		case "OpenCode Dev.app":
			plist = strings.Replace(plist, "ai.opencode.desktop", "ai.opencode.desktop.dev", 1)
		case "OpenCode (Rune).app":
			plist = runeAppPlist
		}
		installApp(t, apps, name, plist)
		if !a.Detected() || a.CLIMissing() || openCodeInstallOffered(a) {
			t.Fatalf("%s: detected %v, missing %v, offered %v", name, a.Detected(), a.CLIMissing(), openCodeInstallOffered(a))
		}
		os.RemoveAll(filepath.Join(apps, name))
	}
}

// On Windows OpenCode Desktop's one-click installer puts it in
// %LOCALAPPDATA%\Programs\<appId> (in @opencodedesktop before), with the
// CLI in resources; Rune's in Programs\OpenCode Rune, the CLI beside it.
func TestOpenCodeDesktopOnWindows(t *testing.T) {
	home, apps := openCodeDesktopMac(t)
	judgeFor(t, "windows")
	linuxAppOS = "windows"
	a := opencode(home, filepath.Join(home, ".config"))
	a.Bin = "magpie-test-gone-opencode"
	for _, exe := range []string{
		filepath.Join("ai.opencode.desktop", "OpenCode.exe"),
		filepath.Join("@opencodedesktop", "OpenCode.exe"),
		filepath.Join("ai.opencode.desktop.beta", "OpenCode Beta.exe"),
		filepath.Join("ai.opencode.desktop.dev", "OpenCode Dev.exe"),
		filepath.Join("OpenCode Rune", "opencode-desktop.exe"),
		filepath.Join("OpenCode Rune Stable", "opencode-desktop.exe"),
		filepath.Join("OpenCode Rune Beta", "opencode-desktop.exe"),
	} {
		if a.Detected() {
			t.Fatalf("before %s, detected", exe)
		}
		writeTestFile(t, filepath.Join(apps, exe), "MZ", 0o755)
		if !a.Detected() || !a.HasApp() || a.CLIMissing() {
			t.Fatalf("%s: detected %v, app %v, missing %v", exe, a.Detected(), a.HasApp(), a.CLIMissing())
		}
		os.RemoveAll(filepath.Join(apps, filepath.Dir(exe)))
	}

	writeTestFile(t, filepath.Join(apps, "ai.opencode.desktop", "resources", "opencode-cli.version"), "2.4.4", 0o644)
	if v := OpenCodeDesktopCLIVersion(); v != "2.4.4" {
		t.Fatalf("Electron's resources: %q", v)
	}
	os.RemoveAll(filepath.Join(apps, "ai.opencode.desktop"))
	writeTestFile(t, filepath.Join(apps, "OpenCode Rune", "opencode-cli.version"), "2.5.0", 0o644)
	if v := OpenCodeDesktopCLIVersion(); v != "2.5.0" {
		t.Fatalf("beside Rune's exe: %q", v)
	}

	// installed elsewhere, found by the key the installer registered
	os.RemoveAll(filepath.Join(apps, "OpenCode Rune"))
	elsewhere := t.TempDir()
	writeTestFile(t, filepath.Join(elsewhere, "OpenCode.exe"), "MZ", 0o755)
	windowsRegisteredApp = func(guid string) (string, string) {
		if guid == "d074f30d-5f88-5885-b075-be1348cc7676" {
			return elsewhere, "2.4.4"
		}
		return "", ""
	}
	if !a.Detected() || a.AppVersion() != "2.4.4" {
		t.Fatalf("registered: detected %v, version %q", a.Detected(), a.AppVersion())
	}
}

// The appId's UUID v5 in electron-builder's namespace is the key its NSIS
// installer registers under, as Vibe's and Orca's.
func TestOpenCodeDesktopGUIDs(t *testing.T) {
	ns := uuid.MustParse("50e065bc-3134-11e6-9bab-38c9862bdaf3") // electron-builder's
	for _, b := range openCodeDesktop.builds() {
		if b.guid == "" {
			continue
		}
		if got := uuid.NewSHA1(ns, []byte(b.id)).String(); got != b.guid {
			t.Errorf("%s: guid %s, want %s", b.id, b.guid, got)
		}
	}
}

// On Linux OpenCode Desktop's deb and rpm install /opt/OpenCode, and
// Rune's /usr/bin/opencode-rune with a desktop entry for its scheme and
// the CLI in /usr/share/opencode-rune.
func TestOpenCodeDesktopOnLinux(t *testing.T) {
	home := dshLinuxSandbox(t)
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	a := opencode(home, filepath.Join(home, ".config"))
	a.Bin = "magpie-test-gone-opencode"
	if a.Detected() || a.HasApp() {
		t.Fatalf("nothing here: detected %v, app %v", a.Detected(), a.HasApp())
	}

	opt := proc.SystemDirs("/opt/OpenCode")[0]
	t.Cleanup(func() { os.RemoveAll(opt) })
	writeTestFile(t, filepath.Join(opt, "ai.opencode"), "\x7fELF", 0o755)
	writeTestFile(t, filepath.Join(opt, "resources", "app.asar"), "asar", 0o644)
	writeTestFile(t, filepath.Join(opt, "resources", "opencode-cli.version"), "2.4.4", 0o644)
	if !a.Detected() || !a.HasApp() || OpenCodeDesktopCLIVersion() != "2.4.4" {
		t.Fatalf("/opt/OpenCode: detected %v, app %v, version %q", a.Detected(), a.HasApp(), OpenCodeDesktopCLIVersion())
	}
	os.RemoveAll(opt)

	if runtime.GOOS == "windows" {
		// a Linux program on PATH isn't found on a Windows host, which
		// wants a PATHEXT extension (TestDshLinuxDesktopEntry)
		return
	}
	entries := proc.SystemDirs("/usr/share/applications")[0]
	share := proc.SystemDirs("/usr/share/opencode-rune")[0]
	t.Cleanup(func() { os.RemoveAll(entries); os.RemoveAll(share) })
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	writeTestFile(t, filepath.Join(bin, "opencode-rune"), "\x7fELF", 0o755)
	entry := "[Desktop Entry]\nType=Application\nName=OpenCode (Rune)\nExec=opencode-rune %u\nIcon=opencode-rune\nStartupWMClass=opencode-rune\nMimeType=x-scheme-handler/opencode-rune;\n"
	writeTestFile(t, filepath.Join(entries, "opencode-rune.desktop"), entry, 0o644)
	writeTestFile(t, filepath.Join(share, "opencode-cli.version"), "2.5.0\n", 0o644)
	if !a.Detected() || !a.HasApp() || OpenCodeDesktopCLIVersion() != "2.5.0" {
		t.Fatalf("Rune: detected %v, app %v, version %q", a.Detected(), a.HasApp(), OpenCodeDesktopCLIVersion())
	}
	// another app's entry under the name is not Rune
	os.Remove(filepath.Join(bin, "opencode-rune"))
	if a.HasApp() {
		t.Fatal("an entry whose program is gone taken for the app")
	}
}
