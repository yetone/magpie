package agent

import (
	"os"
	"path/filepath"
	"strings"
	syncatomic "sync/atomic"

	"github.com/yetone/magpie/internal/proc"
)

// OpenCode's desktop apps need no opencode on PATH: each ships its own
// opencode CLI and runs it on the same ~/.config/opencode the CLI reads.
// With only an app installed, OpenCode's row said "CLI not found" and
// offered nothing (Norethcy on X: OpenCode (Rune) on a Mac, no model to
// pick, no skills). Both are found as OpenCode's desktop app (HasApp),
// which holds its folder (cliHeld) and is a sign it is here (opencode's
// sign) before it has made the folder.
//
// OpenCode Desktop, anomalyco/opencode packages/desktop (Electron, v2.4.4's
// electron-builder.config.ts): OpenCode, OpenCode Beta and OpenCode Dev,
// appId ai.opencode.desktop[.beta|.dev], the CLI in resources as
// opencode-cli beside opencode-cli.version. Its one-click per-user NSIS
// installs to %LOCALAPPDATA%\Programs\<appId>\<productName>.exe
// (resources/windows/installer.nsh; before, every channel shared
// Programs\@opencodedesktop), registered under the UUID v5 of the appId.
// Its deb and rpm install /opt/<productName>, its executable the appId
// without a trailing .desktop.
//
// OpenCode (Rune), anomalyco/opencode-rune (Rust): OpenCode (Rune).app,
// anomaly.opencode-rune, the CLI in Contents/Resources
// (apps/desktop/scripts/build-app.sh). On Windows
// %LOCALAPPDATA%\Programs\OpenCode Rune[ Stable| Beta]\opencode-desktop.exe
// (crates/win-install: the name without its parentheses), the CLI beside
// it. On Linux /usr/bin/opencode-rune, the CLI in /usr/share/opencode-rune,
// and a desktop entry named OpenCode (Rune) for its opencode-rune[-stable|
// -beta] links (apps/desktop/scripts/package-linux.sh).
var openCodeDesktop = desktopApp{
	id: "ai.opencode.desktop", names: []string{"OpenCode.app"},
	win: filepath.Join("ai.opencode.desktop", "OpenCode.exe"), guid: "d074f30d-5f88-5885-b075-be1348cc7676",
	onLinux: &linuxApp{dirs: []string{"/opt/OpenCode"}, exe: "ai.opencode", name: "OpenCode", scheme: "opencode"},
	more: []desktopApp{
		{win: filepath.Join("@opencodedesktop", "OpenCode.exe")},
		{id: "ai.opencode.desktop.beta", names: []string{"OpenCode Beta.app"},
			win: filepath.Join("ai.opencode.desktop.beta", "OpenCode Beta.exe"), guid: "2e1ed2cc-b17a-5964-94e2-e2fb97abadd2",
			onLinux: &linuxApp{dirs: []string{"/opt/OpenCode Beta"}, exe: "ai.opencode.desktop.beta", name: "OpenCode Beta", scheme: "opencode"}},
		{id: "ai.opencode.desktop.dev", names: []string{"OpenCode Dev.app"},
			win: filepath.Join("ai.opencode.desktop.dev", "OpenCode Dev.exe"), guid: "b82a3793-6cb8-5d2a-9ed8-4e6f2297ac4b",
			onLinux: &linuxApp{dirs: []string{"/opt/OpenCode Dev"}, exe: "ai.opencode.desktop.dev", name: "OpenCode Dev", scheme: "opencode"}},
		{id: "anomaly.opencode-rune", names: []string{"OpenCode (Rune).app"},
			win:     filepath.Join("OpenCode Rune", "opencode-desktop.exe"),
			onLinux: &linuxApp{name: "OpenCode (Rune)", scheme: "opencode-rune"}},
		{id: "anomaly.opencode-rune.stable", win: filepath.Join("OpenCode Rune Stable", "opencode-desktop.exe"),
			onLinux: &linuxApp{name: "OpenCode (Rune)", scheme: "opencode-rune-stable"}},
		{id: "anomaly.opencode-rune.beta", win: filepath.Join("OpenCode Rune Beta", "opencode-desktop.exe"),
			onLinux: &linuxApp{name: "OpenCode (Rune)", scheme: "opencode-rune-beta"}},
	},
}

// openCodeDesktopCLIDirs are the folders OpenCode's desktop apps keep
// their opencode CLI in, as each app looks for its own: a Mac bundle's
// Contents/Resources, the Windows app's folder and its resources, /opt's
// resources and /usr/share/opencode-rune on Linux.
func openCodeDesktopCLIDirs() []string {
	var dirs []string
	for _, b := range openCodeDesktop.builds() {
		for _, bundle := range macBundles(b) {
			// another app's bundle under the name isn't OpenCode's
			if info, ok := bundleInfo(bundle); ok && info.hasID && info.id == b.id {
				dirs = append(dirs, filepath.Join(bundle, "Contents", "Resources"))
			}
		}
		if b.win != "" {
			for _, dir := range appFolders() {
				// a folder the app folder's listing hasn't (appFolder)
				// has no version file: on a Mac each build's two
				// Windows paths were read in each app folder, 28
				// failed opens a state poll
				if !appFolder(dir).may(b.win) {
					continue
				}
				d := filepath.Join(dir, filepath.Dir(b.win))
				dirs = append(dirs, filepath.Join(d, "resources"), d)
			}
			if d, _ := b.registered(); d != "" {
				dirs = append(dirs, filepath.Join(d, "resources"), d)
			}
		}
		if b.onLinux != nil && linuxAppOS != "darwin" && linuxAppOS != "windows" {
			for _, d := range proc.SystemDirs(b.onLinux.dirs...) {
				dirs = append(dirs, filepath.Join(d, "resources"))
			}
		}
	}
	if linuxAppOS != "darwin" && linuxAppOS != "windows" {
		dirs = append(dirs, proc.SystemDirs("/usr/share/opencode-rune")...)
	}
	return dirs
}

// openCodeVersionReads counts the version files OpenCodeDesktopCLIVersion
// tried, for a test.
var openCodeVersionReads syncatomic.Int64

// OpenCodeDesktopCLIVersion is the version of the opencode CLI an OpenCode
// desktop app here runs, from the opencode-cli.version its build writes
// beside it (each app reads it so, rather than run the CLI); "" when none
// is here. The first one found counts.
func OpenCodeDesktopCLIVersion() string {
	for _, d := range openCodeDesktopCLIDirs() {
		openCodeVersionReads.Add(1)
		b, err := os.ReadFile(filepath.Join(d, "opencode-cli.version"))
		if err != nil {
			continue
		}
		if v := strings.TrimSpace(string(b)); v != "" && len(v) < 64 {
			return v
		}
	}
	return ""
}
