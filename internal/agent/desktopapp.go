package agent

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	syncatomic "sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
)

// An agent that is a desktop app as well as a CLI has the app's version shown
// beside the CLI's (#1334, laacmilan: with Codex's CLI and its app both
// installed, the Agents page showed only the CLI's version). Both read the
// same settings, so one row stands for both.

// desktopApp is the macOS bundle an agent's desktop app is known by: its
// bundle id, and the names it has been installed under. OpenAI's Codex app
// is ChatGPT.app (com.openai.codex) since it took ChatGPT's name; the bundle
// id tells it from the ChatGPT chat app (com.openai.chat) of the same name.
// win is its executable under %LOCALAPPDATA%\Programs, where a per-user
// installer puts it on Windows. store and publisher identify a Microsoft
// Store package by its package name and publisher id. guid is the key an
// electron-builder installer registers the app under for the current user
// (HKCU\Software\<guid>'s InstallLocation, and its Uninstall entry's
// DisplayVersion): its installer lets the user pick another folder. more
// are the app's other builds, each under a bundle id of its own (CodeBuddy's
// China build beside its international one). linux is the folder the
// vendor's own Linux packages install the app to; onLinux finds an app
// others package for Linux (linuxApp).
type desktopApp struct {
	id        string
	names     []string
	win       string
	winHas    string
	winNot    string
	store     string
	publisher string
	guid      string
	linux     string
	onLinux   *linuxApp
	more      []desktopApp
}

var desktopApps = map[string]desktopApp{
	// On Linux OpenAI's chatgpt package (a deb, an rpm and an Arch
	// package, in preview since 08-11) installs the app to /usr/lib/chatgpt:
	// ChatGPT, with its codex in resources and its version in
	// resources/linux-package-metadata.json (26.1027.30824's deb, seen in
	// the WSL distro magpie-desktop). Its app-server reads ~/.codex, as the
	// CLI does (pota on Discord: no account switch for it on Linux).
	"codex": {id: "com.openai.codex", names: []string{"ChatGPT.app", "Codex.app"}, store: "OpenAI.Codex", publisher: "2p2nqsd0c76g0", linux: "/usr/lib/chatgpt"},
	// DeepSeek Harness Desktop (0.2.0-rc.2's DeepSeek Harness.app,
	// com.deepseek.dsh) reads ~/.dsh as the CLI does — its own profile,
	// profiles/desktop, beside the CLI's — and needs no CLI: its terminal
	// command is optional (star on Discord: 未找到 CLI with the desktop app
	// in use). On Windows its installer (electron-builder's per-user NSIS,
	// productName DeepSeek Harness) puts it under %LOCALAPPDATA%\Programs
	// by default; the folder can be changed ("Choose an empty folder or the
	// registered DeepSeek Harness installation folder"), and the installer
	// registers it under HKCU\Software\1bf39983-… (#2279, read from
	// 0.2.0-rc.2's dsh-latest-windows-x64.exe installer script). DeepSeek
	// publishes no Linux build; its electron-builder config (0.2.2-rc.1)
	// has an AppImage target, productName DeepSeek Harness, executable
	// deepseek-harness and the dsh:// scheme. The AUR's
	// deepseek-harness-desktop builds it into
	// /usr/lib/deepseek-harness-desktop, with a deepseek-harness-desktop
	// script in /usr/bin and deepseek-ai-dsh-desktop.desktop (xianhongtao
	// on Discord: ~/.dsh shown as "CLI not found" and wired as the web
	// profile with that app in use); deepseek-harness-desktop-bin unpacks a
	// .deb of it into /opt/DeepSeek Harness, electron-builder's folder.
	//
	// The community's DSH NEXT and DSH Desktop (github.com/anywhere-labs/
	// dsh-desktop, dshdesktop.cn; not DeepSeek's) are Electron shells
	// around the same dsh runtime, on the same home and profile: ~/.dsh,
	// profiles/desktop (dsh-desktop-next/src/data-directory.ts and
	// desktop-contract.ts's DEFAULT_PROFILE; dsh-plugin-desktop's
	// product-identity.ts), so they are dsh's app too (tresgrosplan on X:
	// DSH NEXT not detected). DSH NEXT 2.0.24-next's arm64 dmg holds DSH
	// NEXT.app, ai.deepseek.dsh.desktop.next, with the dsh it runs in
	// Contents/Resources/app/package.json (dshAppVersion). Their package.json
	// build: per-user NSIS installers under %LOCALAPPDATA%\Programs, the
	// folder changeable, registered under the UUID v5 of the appId; a deb
	// into /opt/<productName> with executableName dsh-desktop-next and
	// dsh-desktop, and no scheme of their own. DSH Desktop Beta
	// (ai.deepseek.dsh.desktop.beta) is left out: it keeps ~/.dsh-beta.
	"dsh": {id: "com.deepseek.dsh", names: []string{"DeepSeek Harness.app"}, win: filepath.Join("DeepSeek Harness", "DeepSeek Harness.exe"), guid: "1bf39983-50d0-5fe0-9ef4-cece76f67c5e",
		onLinux: &linuxApp{dirs: []string{"/usr/lib/deepseek-harness-desktop", "/opt/DeepSeek Harness"}, exe: "deepseek-harness", name: "DeepSeek Harness", scheme: "dsh"},
		more: []desktopApp{
			{id: "ai.deepseek.dsh.desktop.next", names: []string{"DSH NEXT.app"}, win: filepath.Join("DSH NEXT", "DSH NEXT.exe"), guid: "4a513c97-f710-5eb4-97f6-b8e556e2c341",
				onLinux: &linuxApp{dirs: []string{"/opt/DSH NEXT"}, exe: "dsh-desktop-next", name: "DSH NEXT"}},
			{id: "ai.deepseek.dsh.desktop", names: []string{"DSH Desktop.app"}, win: filepath.Join("DSH Desktop", "DSH Desktop.exe"), winNot: dshDesktopMarker, guid: "85820364-4c28-594e-b046-8896b3669248",
				onLinux: &linuxApp{dirs: []string{"/opt/DSH Desktop"}, exe: "dsh-desktop", name: "DSH Desktop", not: dshDesktopMarker}},
		}},
	// DataElement's DSH Desktop (github.com/dataelement/dsh-desktop, 0.12.1:
	// appId io.dsh.desktop, productName DSH Desktop, executableName
	// dsh-desktop) runs its own DSH on <userConfigDir>/dsh-desktop/harness
	// (dshdesktop.go) and never reads ~/.dsh. Its bundle name, Windows
	// default folder and Linux /opt folder collide with anywhere-labs's
	// DSH Desktop above: macOS tells them apart by bundle id; Windows and
	// Linux by its NSIS guid (UUID v5 of io.dsh.desktop) and
	// resources/dsh-desktop.patch.yml, which only DataElement's build ships.
	"dsh-desktop": {id: "io.dsh.desktop", names: []string{"DSH Desktop.app"}, win: filepath.Join("DSH Desktop", "DSH Desktop.exe"), winHas: dshDesktopMarker, guid: "63aba052-5613-58ee-9049-667734229a73",
		onLinux: &linuxApp{dirs: []string{"/opt/DSH Desktop"}, exe: "dsh-desktop", name: "DSH Desktop", has: dshDesktopMarker}},
	// DS Bot's desktop app (app/electron-builder.yml, 0.3.0: appId
	// io.github.fei2411.dsbot, productName DS Bot, DS Bot.app; DeepSeek
	// Bot, its name before) runs a DSH of its own on its data folder
	// (dsbot.go) and needs no CLI. On Windows its per-user NSIS installer
	// puts it under %LOCALAPPDATA%\Programs by default, lets the folder be
	// changed, and registers it under the guid its config names.
	"ds-bot": {id: "io.github.fei2411.dsbot", names: []string{"DS Bot.app", "DeepSeek Bot.app"}, win: filepath.Join("DS Bot", "DS Bot.exe"), guid: "32c46dfc-ed78-5d41-85a4-a3c7f083f2e0"},
	// PenguinHarness's desktop app (packages/desktop's electron-builder.yml,
	// desktop 0.2.17: appId com.prismshadow.penguinharness, productName
	// PenguinHarness) runs its own server on the CLI's data root,
	// ~/.penguin/data (app-identity.ts: "the release profile shares the
	// CLI's root by design"), and needs no CLI: it links
	// /usr/local/bin/penguin only when the user lets it (cli-install.ts),
	// and with no such link magpie took ~/.penguin for a leftover
	// (rankyurky_80676 on Discord: the app not detected). On Windows its
	// assisted NSIS installer puts it under %LOCALAPPDATA%\Programs by
	// default and lets the folder be changed; guid is the key
	// electron-builder registers it under, the UUID v5 of the appId in its
	// namespace, as dsh's above is of com.deepseek.dsh. Linux's deb links
	// /usr/bin/penguin, so Bin finds it there.
	// mu's desktop app (desktop/packages/desktop/electron-builder.yml,
	// qybaihe/mu b71cd18: appId io.github.qybaihe.mu, productName and
	// executable mu) carries mu-agent itself (resources/harness) and runs
	// it on the CLI's agent folder (MU_AGENT_DIR, kyrn/naming.ts), so it
	// needs no CLI. Windows' assisted NSIS installer and its guid as
	// penguin's below; Linux's deb puts it in /opt/mu (v0.3.9's
	// mu-0.3.9-linux-amd64.deb), whose /usr/bin/mu link is no mu-agent
	// (notMuAgent).
	"mu": {id: "io.github.qybaihe.mu", names: []string{"mu.app"}, win: filepath.Join("mu", "mu.exe"), guid: "8be59721-9051-5f2b-8372-96932fdbf5da",
		onLinux: &linuxApp{dirs: []string{"/opt/mu"}, exe: "mu", name: "mu", scheme: "mu"}},
	// Craft Agents (apps/electron/electron-builder.yml, 0.15.8: appId
	// com.lukilabs.craft-agent, productName Craft Agents) reads its config
	// folder on its own (craftagents.go). Its NSIS installer is one-click
	// and per user, so electron-builder names the folder under
	// %LOCALAPPDATA%\Programs after the package, @craft-agent/electron
	// with its "/" taken out (getWindowsInstallationDirName; the README's
	// own path); guid is the UUID v5 of the appId, as dsh's above.
	"craft-agents": {id: "com.lukilabs.craft-agent", names: []string{"Craft Agents.app"}, win: filepath.Join("@craft-agentelectron", "Craft Agents.exe"), guid: "61dc82ee-e3b9-557b-98c4-20b9178a0f78"},
	// Tuanjie Cowork (2.1.6-stable: Tuanjie Cowork.app,
	// dev.codelycowork.desktop, a Tauri app) reads ~/.codely on its own
	// (tuanjiecowork.go). Its Windows build is a Tauri NSIS installer, whose
	// per-user folder isn't under %LOCALAPPDATA%\Programs, so on Windows
	// it is found by its ~/.codely folder alone.
	"tuanjie-cowork": {id: "dev.codelycowork.desktop", names: []string{"Tuanjie Cowork.app"}},
	// Kun (electron-builder.config.cjs, 0.4.5: appId
	// com.xingyuzhong.deepseekgui from its DeepSeek GUI days, productName
	// Kun, package kun-gui). Its Windows installer is a per-user assisted
	// NSIS one, so it goes to %LOCALAPPDATA%\Programs\Kun unless the user
	// picks another folder; guid is the UUID v5 of the appId, as dsh's
	// above. Its deb installs /opt/Kun, with the kun:// scheme.
	"kun": {id: "com.xingyuzhong.deepseekgui", names: []string{"Kun.app"}, win: filepath.Join("Kun", "Kun.exe"), guid: "af3c880c-15f8-5a1f-a7e8-6e299ab90803",
		onLinux: &linuxApp{dirs: []string{"/opt/Kun"}, exe: "kun-gui", name: "Kun", scheme: "kun"}},
	// cc-haha's desktop app, Claude Code Haha (NanmiCoder/cc-haha's
	// desktop/package.json): electron-builder, appId
	// com.claude-code-haha.desktop. Its Windows installer is an assisted
	// per-user NSIS one, so it goes to %LOCALAPPDATA%\Programs\Claude Code
	// Haha unless the user picks another folder; guid is the UUID v5 of the
	// appId, as dsh's above. Its deb installs /opt/Claude Code Haha, whose
	// executable is the package's name.
	"cc-haha": {id: "com.claude-code-haha.desktop", names: []string{"Claude Code Haha.app"}, win: filepath.Join("Claude Code Haha", "Claude Code Haha.exe"), guid: "f01cf2f0-8fe7-55b9-af4b-027bcf9c2cfe",
		onLinux: &linuxApp{dirs: []string{"/opt/Claude Code Haha"}, exe: "claude-code-desktop", name: "Claude Code Haha"}},
	"penguin": {id: "com.prismshadow.penguinharness", names: []string{"PenguinHarness.app"}, win: filepath.Join("PenguinHarness", "PenguinHarness.exe"), guid: "8bb9acb7-2bdc-596b-9669-7b014ab1c47f"},
	// The CodeBuddy IDE (Tencent's VS Code fork, 4.12.2: CodeBuddy.app,
	// com.tencent.codebuddy, from codebuddy.ai; CodeBuddy CN.app,
	// com.tencent.codebuddycn, from codebuddy.cn) reads the CodeBuddy Code
	// CLI's ~/.codebuddy/models.json for models of one's own (codebuddy.go)
	// and needs no CLI. Its Windows install folder isn't known here, so on
	// Windows only the rule that a desktop app's folder is never gone holds.
	// Antigravity's app (antigravity.go), not Antigravity IDE
	// (com.google.antigravity-ide). On Windows Google's
	// Antigravity-x64.exe (2.32.1 from antigravity.google/download) is
	// electron-builder's per-user NSIS installer, package antigravity: a
	// real 2.30.0 install on the Windows box is
	// %LOCALAPPDATA%\Programs\antigravity\Antigravity.exe, registered
	// under HKCU's Uninstall\121a0be4-… (the UUID v5 of
	// com.google.antigravity, as dsh's) with its DisplayVersion. A fresh
	// install writes no ~/.gemini/antigravity, so with only the file its
	// backend writes the app went unfound there (JJasonsun on Discord).
	// Linux has only a tarball to unpack anywhere, which writes no desktop
	// entry: there the file its backend writes finds it.
	"antigravity": {id: "com.google.antigravity", names: []string{"Antigravity.app"}, win: filepath.Join("antigravity", "Antigravity.exe"), guid: "121a0be4-63bd-531e-acf8-fc3924c7e984"},
	// MiniMax Code Desktop (3.1.10: MiniMax Code.app, com.minimax.agent.cn
	// from filecdn.minimax.chat, com.minimax.agent from file.cdn.minimax.io;
	// app-identity.js) runs the mcode runtime on ~/.minimax/config.yaml, as
	// the CLI does, and needs no CLI. Its Windows installer is
	// electron-builder's NSIS ("MiniMax Code Setup 3.1.10.exe"), whose
	// per-user default is %LOCALAPPDATA%\Programs\<productName>; that
	// folder is the default's, not read from an install.
	"minimax-code": {id: "com.minimax.agent.cn", names: []string{"MiniMax Code.app"}, win: filepath.Join("MiniMax Code", "MiniMax Code.exe"),
		more: []desktopApp{{id: "com.minimax.agent", names: []string{"MiniMax Code.app"}}}},
	// Vibe Desktop, Mistral Vibe's desktop app (vibe.go), from Mistral's
	// own builds (storage.googleapis.com/mistralai-ci-desktop-app, the
	// Homebrew cask mistral-vibe-app's source): 1.3.0's Vibe.app,
	// ai.mistral.lechat.desktop, team 8FQF64XL6Y, package le-chat-desktop.
	// Its Windows installer, vibe-1.3.0-setup.exe, is electron-builder's
	// one-click per-user NSIS: its script installs to
	// %LOCALAPPDATA%\Programs\le-chat-desktop\Vibe.exe and registers
	// HKCU\Software\102a3a1f-… (the UUID v5 of the appId, as dsh's).
	// There is no Linux build.
	"vibe": {id: "ai.mistral.lechat.desktop", names: []string{"Vibe.app"}, win: filepath.Join("le-chat-desktop", "Vibe.exe"), guid: "102a3a1f-fbe2-52e4-bb21-8e6b977cc08e"},
	// Nowledge Mem (0.10.121: Nowledge Mem.app, co.nowledge.mem.desktop, a
	// Tauri app) keeps its config folder only once it has been opened.
	"nowledge-mem": {id: "co.nowledge.mem.desktop", names: []string{"Nowledge Mem.app"}},
	"codebuddy": {id: "com.tencent.codebuddy", names: []string{"CodeBuddy.app"},
		more: []desktopApp{{id: "com.tencent.codebuddycn", names: []string{"CodeBuddy CN.app"}}}},
	// The apps magpie is added to by an import link, each found by its
	// data folder, which an uninstall leaves behind (macAppRemoved).
	// Cindy 0.1.94's brand identity: com.xd.cindycn for its cn build (data
	// in Cindy), com.xd.cindy for its global one (CindyGlobal), both
	// Cindy.app. AionUi's and Cherry Studio's from their electron-builder.yml.
	"cindy": {id: "com.xd.cindycn", names: []string{"Cindy.app"},
		more: []desktopApp{{id: "com.xd.cindy", names: []string{"Cindy.app"}}}},
	"aionui":       {id: "com.aionui.app", names: []string{"AionUi.app"}},
	"cherrystudio": {id: "com.kangfenmao.CherryStudio", names: []string{"Cherry Studio.app"}},
	// Orca (orca.go; v1.4.281's config/electron-builder.config.cjs: appId
	// com.stablyai.orca, productName Orca, the orca:// scheme). Its
	// Windows installer is a one-click per-user NSIS one, so it goes to
	// %LOCALAPPDATA%\Programs\orca (package.json's name) with
	// executableName Orca, registered under the UUID v5 of the appId. Its
	// deb and rpm install /opt/Orca, executableName orca-ide, not orca:
	// GNOME's screen reader has that name.
	"orca": {id: "com.stablyai.orca", names: []string{"Orca.app"}, win: filepath.Join("orca", "Orca.exe"), guid: "2b325ec9-0ed1-575f-ad70-e08307aee879",
		onLinux: &linuxApp{dirs: []string{"/opt/Orca"}, exe: "orca-ide", name: "Orca", scheme: "orca"}},
	// OpenCode Desktop and OpenCode (Rune), each with opencode's CLI
	// inside (opencode_desktop.go)
	"opencode": openCodeDesktop,
	// ZCode (Zhipu's, zcode.go): 4.2.0's ZCode.app (dev.zcode.app) on a
	// Mac, and its Windows installer, electron-builder's NSIS
	// (ZhipuAI.ZCode in winget, ProductCode the UUID v5 of that appId),
	// puts ZCode.exe in %LOCALAPPDATA%\Programs\ZCode for the user, or a
	// folder of theirs. Its Linux build is an AppImage, installed nowhere.
	// Before it was Electron it was Tauri's Z Code.app (ai.z.zcode, 0.9.1),
	// which keeps ~/.zcode too.
	"zcode": {id: "dev.zcode.app", names: []string{"ZCode.app"}, win: filepath.Join("ZCode", "ZCode.exe"), guid: "268ce9e6-a30b-5890-ad18-d4b3ebba5377",
		more: []desktopApp{{id: "ai.z.zcode", names: []string{"Z Code.app"}}}},
}

// removedOS is the system macAppRemoved judges for; a var so a test on
// another one can ask for a Mac's answer.
var removedOS = runtime.GOOS

// macAppRemoved says the desktop app of agent id is gone from this Mac: no
// bundle of any of its builds in the app folders, or where Spotlight has
// one. An app found by its data folder alone (Cindy, AionUi, Cherry
// Studio) leaves the folder, and its database with magpie in it, behind
// when it is uninstalled, and its row stayed on the Agents page, added,
// with nothing to take it off (Alex on Discord, 11-25: Cindy). Never said
// elsewhere: where these apps install on Windows and Linux is a path
// magpie hasn't checked, and the folder is taken as it was.
func macAppRemoved(id string) bool {
	app, ok := desktopApps[id]
	return ok && removedOS == "darwin" && !slices.ContainsFunc(app.builds(), macBundle)
}

// appFolders are where apps are installed; a var so tests can point it
// elsewhere: /Applications and ~/Applications on macOS, %LOCALAPPDATA%\Programs
// on Windows. Store packages are read from the current user's AppX registry.
var appFolders = func() []string {
	switch runtime.GOOS {
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return proc.SystemDirs("/Applications")
		}
		return macAppFolders(home)
	case "windows":
		if local := appdir.Getenv("LOCALAPPDATA"); local != "" {
			return []string{filepath.Join(local, "Programs")}
		}
	}
	return nil
}

// macAppFolders are the folders a Mac keeps apps in: /Applications and
// home's Applications. /Applications goes through proc.SystemDirs, so in a
// test binary testenv isolated it lies under the test's home: tests read
// the developer's own /Applications, and on a Mac with DeepSeek Harness.app
// installed dsh's CLI was never missing (#1823, mdwsk88). Every reader of a
// Mac's installed apps takes its folders from here.
//
// What it gives is shared, so read only: discovery asks for them dozens of
// times each time the agents are listed, and each made them again (three
// allocations), so the last home's are kept, for the root SystemDirs had.
func macAppFolders(home string) []string {
	root := proc.SystemRoot()
	if f := lastMacFolders.Load(); f != nil && f.home == home && f.root == root {
		return f.dirs
	}
	dirs := slices.Clip(append(proc.SystemDirs("/Applications"), filepath.Join(home, "Applications")))
	lastMacFolders.Store(&macFolders{home: home, root: root, dirs: dirs})
	return dirs
}

// macFolders are macAppFolders' last answer, for its home and the root
// SystemDirs had.
type macFolders struct {
	home, root string
	dirs       []string
}

var lastMacFolders syncatomic.Pointer[macFolders]

// windowsStorePackages lists the package full names registered for the
// current user on Windows, nil elsewhere; a var so a test can give its own.
// In a test binary testenv isolated it is none: the AppX registry is the
// machine's own, which no home or PATH a test stages takes away, so on a
// Windows machine with the Codex app installed every package's tests saw
// Codex's app and codex's CLI was never gone there (#2254, ggbdpq). Only
// agent's own TestMain stood in for it before.
var windowsStorePackages = storePackages

func storePackages() []string {
	if proc.Isolated() {
		return nil
	}
	return installedWindowsStorePackages()
}

// windowsStorePackageRoot is the registered install folder of a Store
// package, empty when it cannot be read or the process is test-isolated
var windowsStorePackageRoot = storePackageRoot

func storePackageRoot(pkg string) string {
	if proc.Isolated() {
		return ""
	}
	return installedWindowsStorePackageRoot(pkg)
}

// windowsRegisteredApp is the folder and version an installer registered
// the app with guid under on Windows (registeredIn), "" elsewhere or when
// none is; a var so tests never read the machine's own registry.
var windowsRegisteredApp = registeredWindowsApp

// registryRead is a string value of a key under a Windows registry hive
// ("HKCU" or "HKLM"), "" when there is none.
type registryRead func(hive, key, name string) string

// registeredIn is the folder and version an electron-builder installer
// registered the app with guid under, read through read. It writes
// Software\<guid>'s InstallLocation and an Uninstall\<guid> entry, under
// HKCU for a per-user install and HKLM for one for all users; that entry's
// InstallLocation, else the folder of its DisplayIcon (the app's exe,
// ",0" after it) or UninstallString, is the folder when the first is
// missing. DeepSeek Harness Desktop installed to D:\tools\dsh was found by
// neither %LOCALAPPDATA%\Programs nor HKCU's InstallLocation alone (#2325,
// cjyrainbow).
func registeredIn(guid string, read registryRead) (dir, version string) {
	uninstall := `Software\Microsoft\Windows\CurrentVersion\Uninstall\` + guid
	for _, hive := range []string{"HKCU", "HKLM"} {
		at := read(hive, `Software\`+guid, "InstallLocation")
		if at == "" {
			at = read(hive, uninstall, "InstallLocation")
		}
		for _, name := range []string{"DisplayIcon", "UninstallString"} {
			if at != "" {
				break
			}
			at = registeredExeDir(read(hive, uninstall, name))
		}
		if at = strings.Trim(strings.TrimSpace(at), `"`); at != "" {
			return at, read(hive, uninstall, "DisplayVersion")
		}
	}
	return "", ""
}

// registeredExeDir is the folder of the program a registry value names
// ("D:\tools\dsh\DeepSeek Harness.exe,0", "\"…\Uninstall X.exe\" /currentuser"),
// "" when it names none.
func registeredExeDir(v string) string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, `"`) {
		if end := strings.Index(v[1:], `"`); end >= 0 {
			v = v[1 : 1+end]
		}
	} else if i := strings.LastIndex(strings.ToLower(v), ".exe"); i >= 0 {
		v = v[:i+len(".exe")]
	}
	if !strings.HasSuffix(strings.ToLower(v), ".exe") {
		return ""
	}
	i := strings.LastIndexAny(v, `\/`)
	if i <= 0 {
		return ""
	}
	return v[:i]
}

var (
	plistIDRe      = lazyre.New(`<key>CFBundleIdentifier</key>\s*<string>([^<]+)</string>`)
	plistVersionRe = lazyre.New(`<key>CFBundleShortVersionString</key>\s*<string>([^<]+)</string>`)
)

// macBundle reports whether app's bundle is in one of appFolders, under one
// of its names: with its bundle id, or an Info.plist that isn't XML (a
// binary one says nothing either way, and the name is the app's own).
func macBundle(app desktopApp) bool {
	for _, bundle := range macBundles(app) {
		info, ok := bundleInfo(bundle)
		if ok && (!info.hasID || info.id == app.id) {
			return true
		}
	}
	return false
}

// plistInfo is what an Info.plist says of its bundle: its id and version,
// each when it says one.
type plistInfo struct {
	id, version       string
	hasID, hasVersion bool
}

// bundleInfo reads bundle's Info.plist, false when there is none. The
// Agents page reads every desktop app's on every poll, so what a file said
// is kept while its size and modification time stay, and a time too recent
// to tell two writes apart is read again (racyDir).
func bundleInfo(bundle string) (plistInfo, bool) {
	p := filepath.Join(bundle, "Contents", "Info.plist")
	mod, size, ok := statStamp(p)
	if !ok {
		return plistInfo{}, false
	}
	plists.Lock()
	k, ok := plists.m[p]
	plists.Unlock()
	if ok && k.mod.Equal(mod) && k.size == size && time.Since(mod) > racyDir {
		return k.info, true
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return plistInfo{}, false
	}
	var info plistInfo
	if id := plistIDRe.FindSubmatch(b); id != nil {
		info.id, info.hasID = strings.TrimSpace(string(id[1])), true
	}
	if v := plistVersionRe.FindSubmatch(b); v != nil {
		info.version, info.hasVersion = strings.TrimSpace(string(v[1])), true
	}
	plists.Lock()
	if plists.m == nil {
		plists.m = map[string]keptPlist{}
	}
	plists.m[p] = keptPlist{mod: mod, size: size, info: info}
	plists.Unlock()
	return info, true
}

var plists struct {
	sync.Mutex
	m map[string]keptPlist
}

type keptPlist struct {
	mod  time.Time
	size int64
	info plistInfo
}

// macBundles are where app's bundle may be on a Mac, the likeliest first:
// under one of its names in appFolders, or in a folder of theirs one level
// down (sungoku keeps DeepSeek Harness.app in /Applications/AI, and magpie
// 0.1.1253 said 未找到 CLI, #2325), then wherever Spotlight knows its bundle
// id to be (spotlightApps), as Zed's is found (zedAppPath). A caller still
// reads each one's Info.plist.
func macBundles(app desktopApp) []string {
	out := inAppFolders(appFolders(), app.names...)
	if app.id != "" {
		for _, p := range spotlightApps(app.id) {
			if strings.HasSuffix(p, ".app") && !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// inAppFolders are the paths names may have in dirs, a Mac's app folders:
// in each, then in each folder of its one level down that is no bundle
// itself (/Applications/AI/DeepSeek Harness.app, #2325). A path its
// folder's listing (appFolder) has no entry for is left out: every desktop
// app asks on every Agents read, and its callers stat each path they are
// given, ~120 stats a window's state poll for bundles that aren't there,
// and as many more for the folders themselves.
func inAppFolders(dirs []string, names ...string) []string {
	var out []string
	for _, dir := range dirs {
		l := appFolder(dir)
		for _, name := range names {
			if l.may(name) {
				out = append(out, filepath.Join(dir, name))
			}
		}
		for _, sub := range l.subs {
			sl := appFolder(sub)
			for _, name := range names {
				if sl.may(name) {
					out = append(out, filepath.Join(sub, name))
				}
			}
		}
	}
	return out
}

// appListing is what an app folder has: the names of its entries, folded
// to lower case (a Mac's and Windows' volumes match a name in any case),
// and its folders that are no bundle (subs), the ones inAppFolders looks
// one level down in.
type appListing struct {
	read  bool            // names were listed
	gone  bool            // there is no folder: nothing is under it
	names map[string]bool // read: every entry, lower case
	subs  []string
}

// may reports whether rel, a path under the folder, may be there: its first
// element is one of the folder's entries, or the folder couldn't be listed.
// A name that isn't ASCII is always said to be: a Mac's volume matches
// another normal form of it (é as one or two code points), which a listing
// gives as it was written.
func (l *appListing) may(rel string) bool {
	if l.gone {
		return false
	}
	if !l.read {
		return true
	}
	if i := strings.IndexAny(rel, `/\`); i >= 0 {
		rel = rel[:i]
	}
	var buf [96]byte
	if len(rel) > len(buf) {
		return true
	}
	b := buf[:len(rel)]
	for i := 0; i < len(rel); i++ {
		c := rel[i]
		if c >= 0x80 {
			return true
		}
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		b[i] = c
	}
	return l.names[string(b)]
}

// appFolder is dir's listing. Every desktop app asks on every Agents read,
// and /Applications holds hundreds of entries, so the listing is kept while
// dir's modification time stays: adding, removing or renaming an entry
// changes it. A time too recent to tell two changes apart is not trusted,
// as git treats a racily clean index. While a request holds the catalog
// (provider.Held) dir is looked at once, not once an app.
func appFolder(dir string) *appListing {
	appSubs.Lock()
	key, ok := appSubs.keys[dir]
	if !ok {
		if appSubs.keys == nil {
			appSubs.keys = map[string]string{}
		}
		key = "agent app folder\x00" + dir
		appSubs.keys[dir] = key
	}
	appSubs.Unlock()
	return provider.Held(key, func() *appListing { return listAppFolder(dir) })
}

// appFolderLooks counts listAppFolder's looks, for a test.
var appFolderLooks syncatomic.Int64

// listAppFolder is appFolder's listing, read now or kept.
func listAppFolder(dir string) *appListing {
	appFolderLooks.Add(1)
	st, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &appListing{gone: true}
		}
		return &appListing{}
	}
	mod := st.ModTime()
	appSubs.Lock()
	k, ok := appSubs.m[dir]
	appSubs.Unlock()
	if ok && k.mod.Equal(mod) && time.Since(mod) > racyDir {
		return k.l
	}
	if !st.IsDir() {
		return &appListing{gone: true}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return &appListing{}
	}
	l := &appListing{read: true, names: make(map[string]bool, len(entries))}
	for _, e := range entries {
		n := e.Name()
		l.names[strings.ToLower(n)] = true
		if !e.IsDir() || strings.HasSuffix(n, ".app") || strings.HasPrefix(n, ".") {
			continue
		}
		l.subs = append(l.subs, filepath.Join(dir, n))
	}
	appSubs.Lock()
	if appSubs.m == nil {
		appSubs.m = map[string]keptListing{}
	}
	appSubs.m[dir] = keptListing{mod: mod, l: l}
	appSubs.Unlock()
	return l
}

// racyDir is how recent a folder's change may be for appFolder to list it
// again rather than trust what it kept.
const racyDir = 2 * time.Second

var appSubs struct {
	sync.Mutex
	m    map[string]keptListing
	keys map[string]string // appFolder's held key, by folder
}

type keptListing struct {
	mod time.Time
	l   *appListing
}

// spotlightApps are the bundles Spotlight has with bundle id id, on a Mac;
// none elsewhere. A var so tests never ask this machine's Spotlight.
var spotlightApps = spotlightBundles

// spotlight keeps Spotlight's answer for every bundle id desktopApps
// names, asked in one mdfind (13 one by one took ~0.7s, each request that
// came after spotlightFresh waiting on them under the lock). An answer
// older than spotlightFresh is still given while one goroutine asks
// again, so only the first ask after start waits.
var spotlight struct {
	sync.Mutex
	m       map[string][]string
	at      time.Time
	asking  bool
	settled chan struct{}
}

const spotlightFresh = 5 * time.Minute

// spotlightSandbox is testenv.Marker, which agent can't import: set in a
// test binary testenv isolated, where this Mac's Spotlight would find the
// developer's own apps (#1823) from every package that asks for one.
const spotlightSandbox = "MAGPIE_TEST_SANDBOX"

// spotlightIDs are the bundle ids of every desktop app magpie knows,
// Claude Desktop's among them (desktopMacApp).
func spotlightIDs() []string {
	ids := []string{claudeDesktopApp.id}
	for _, app := range desktopApps {
		for _, b := range app.builds() {
			if b.id != "" && !slices.Contains(ids, b.id) {
				ids = append(ids, b.id)
			}
		}
	}
	slices.Sort(ids)
	return ids
}

// spotlightAttr separates a path from its bundle id in mdfind -attr's
// lines: "/Applications/ChatGPT.app   kMDItemCFBundleIdentifier = com.openai.codex".
const spotlightAttr = "   kMDItemCFBundleIdentifier = "

// spotlightAsk asks Spotlight once for the bundles of ids, by id; nil
// when mdfind failed, so the answer before it stays.
var spotlightAsk = func(ids []string) map[string][]string {
	q := make([]string, len(ids))
	for i, id := range ids {
		q[i] = "kMDItemCFBundleIdentifier == '" + id + "'"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := proc.OutputOf(proc.CommandContext(ctx, "mdfind", "-attr", "kMDItemCFBundleIdentifier", strings.Join(q, " || ")))
	if err != nil {
		return nil
	}
	return spotlightParse(string(out), ids)
}

// spotlightParse reads mdfind -attr kMDItemCFBundleIdentifier's lines
// into the paths of each of ids.
func spotlightParse(out string, ids []string) map[string][]string {
	m := make(map[string][]string, len(ids))
	for _, id := range ids {
		m[id] = nil
	}
	for _, line := range strings.Split(out, "\n") {
		i := strings.LastIndex(line, spotlightAttr)
		if i < 0 {
			continue
		}
		p, id := strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+len(spotlightAttr):])
		// an app dragged to the Trash, as a Mac app is uninstalled,
		// is still in Spotlight: it isn't installed
		if _, ok := m[id]; ok && p != "" && !inTrash(p) {
			m[id] = append(m[id], p)
		}
	}
	return m
}

func spotlightBundles(id string) []string {
	if runtime.GOOS != "darwin" || os.Getenv(spotlightSandbox) != "" {
		return nil
	}
	return spotlightKept(id)
}

// spotlightKept is id's bundles from the kept answer, asking Spotlight
// (spotlightAsk) for the first or when it is older than spotlightFresh.
func spotlightKept(id string) []string {
	spotlight.Lock()
	if spotlight.m != nil {
		if time.Since(spotlight.at) >= spotlightFresh && !spotlight.asking {
			spotlight.asking = true
			go spotlightRefresh()
		}
		paths := spotlight.m[id]
		spotlight.Unlock()
		return paths
	}
	// the first ask: wait for it, once for every caller
	if !spotlight.asking {
		spotlight.asking = true
		spotlight.settled = make(chan struct{})
		go spotlightRefresh()
	}
	settled := spotlight.settled
	spotlight.Unlock()
	<-settled
	spotlight.Lock()
	defer spotlight.Unlock()
	return spotlight.m[id]
}

// spotlightRefresh asks Spotlight for every known id and keeps the answer.
func spotlightRefresh() {
	m := spotlightAsk(spotlightIDs())
	spotlight.Lock()
	defer spotlight.Unlock()
	if m != nil || spotlight.m == nil {
		if m == nil {
			m = map[string][]string{}
		}
		spotlight.m = m
	}
	spotlight.at = time.Now()
	spotlight.asking = false
	if spotlight.settled != nil {
		close(spotlight.settled)
		spotlight.settled = nil
	}
}

// inTrash reports whether p is in a Mac's Trash: the user's ~/.Trash, or
// a volume's .Trashes.
func inTrash(p string) bool {
	return strings.Contains(p, "/.Trash/") || strings.Contains(p, "/.Trashes/")
}

// AppVersion is the version of the agent's desktop app installed here, ""
// for an agent without one magpie knows, one not installed, or an Info.plist
// that doesn't say (a binary one isn't read).
func (a *Agent) AppVersion() string {
	app, ok := desktopApps[a.ID]
	if !ok || a.WSL != "" {
		return ""
	}
	for _, b := range app.builds() {
		if v := b.version(); v != "" {
			return v
		}
	}
	return ""
}

// builds are app and its other builds (more), the first one first.
func (app desktopApp) builds() []desktopApp {
	return append([]desktopApp{app}, app.more...)
}

// version is the version of app installed here, "" when it isn't or doesn't
// say (see AppVersion).
func (app desktopApp) version() string {
	for _, bundle := range macBundles(app) {
		info, ok := bundleInfo(bundle)
		if !ok || !info.hasID || !info.hasVersion || info.id != app.id {
			continue
		}
		return info.version
	}
	if app.store != "" {
		if v := storeAppVersion(windowsStorePackages(), app.store, app.publisher); v != "" {
			return v
		}
	}
	if dir, v := app.registered(); dir != "" {
		return v
	}
	return app.linuxVersion()
}

// linuxDir is the folder the app's Linux package installed it to, ""
// when it isn't there. Through proc.SystemDirs, so a test binary testenv
// isolated never reads the machine's own /usr/lib.
func (app desktopApp) linuxDir() string {
	if app.linux == "" {
		return ""
	}
	dir := proc.SystemDirs(app.linux)[0]
	if !isFile(filepath.Join(dir, "resources", "linux-package-metadata.json")) {
		return ""
	}
	return dir
}

var linuxPackageVersionRe = lazyre.New(`"version"\s*:\s*"([^"]+)"`)

// linuxVersion is the version of the app's Linux package, from its
// resources/linux-package-metadata.json ({"codexAppBrand":"chatgpt",
// "codexBuildFlavor":"prod","version":"26.1027.30824"}); "" when it isn't
// installed or doesn't say.
func (app desktopApp) linuxVersion() string {
	dir := app.linuxDir()
	if dir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(dir, "resources", "linux-package-metadata.json"))
	if err != nil {
		return ""
	}
	if m := linuxPackageVersionRe.FindSubmatch(b); m != nil {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}

// registered is the folder the app's installer registered, where its
// executable is, and the version it registered; "" when there is none.
func (app desktopApp) registered() (dir, version string) {
	if app.guid == "" || app.win == "" {
		return "", ""
	}
	dir, version = windowsRegisteredApp(app.guid)
	if dir == "" || !isFile(filepath.Join(dir, filepath.Base(app.win))) {
		return "", ""
	}
	return dir, strings.TrimSpace(version)
}

// storeAppVersion finds the newest version of an app among Microsoft Store
// package full names (name_version_architecture_resourceid_publisher). Only
// the main package counts, the one with no resource id: the AppX registry
// keeps a resource package (…_neutral_split.scale-125_…) of a version the
// main package has moved past, so one is no sign the app is installed.
func storeAppVersion(packages []string, name, publisher string) string {
	_, version := storeAppPackage(packages, name, publisher)
	return version
}

// storeAppPackage also keeps the package full name so its registered
// install folder can be read without enumerating WindowsApps
func storeAppPackage(packages []string, name, publisher string) (matched, found string) {
	prefix, suffix := name+"_", "_"+publisher
	var newest [4]uint64
	for _, pkg := range packages {
		if !strings.HasPrefix(pkg, prefix) || !strings.HasSuffix(pkg, suffix) {
			continue
		}
		fields := strings.Split(strings.TrimSuffix(strings.TrimPrefix(pkg, prefix), suffix), "_")
		if len(fields) != 3 || fields[2] != "" {
			continue
		}
		parts := strings.Split(fields[0], ".")
		if len(parts) != len(newest) {
			continue
		}
		var version [4]uint64
		valid := true
		for i, part := range parts {
			var err error
			version[i], err = strconv.ParseUint(part, 10, 16)
			if err != nil {
				valid = false
				break
			}
		}
		if valid && (found == "" || slices.Compare(version[:], newest[:]) > 0) {
			newest, matched, found = version, pkg, fields[0]
		}
	}
	return matched, found
}

// toldOnWindows reports whether Windows can tell app isn't installed:
// each of its builds is registered wherever the user installed it, under
// its guid (registered) or as a Store package. A build known only by its
// folder under %LOCALAPPDATA%\Programs may be anywhere else (cliHeld).
func (app desktopApp) toldOnWindows() bool {
	return !slices.ContainsFunc(app.builds(), func(b desktopApp) bool {
		return b.store == "" && (b.guid == "" || b.win == "")
	})
}

// HasApp reports whether the agent's desktop app is installed here: its
// bundle on macOS (AppVersion), its executable on Windows: under
// %LOCALAPPDATA%\Programs, or in the folder its installer registered; on
// Linux the folder its package installed (desktopApp.linux), or one a
// packager's install or an AppImage's desktop entry names (linuxApp).
func (a *Agent) HasApp() bool {
	app, ok := desktopApps[a.ID]
	return ok && a.WSL == "" && slices.ContainsFunc(app.builds(), desktopApp.installed)
}

// installed reports whether app is installed on this machine (see HasApp).
func (app desktopApp) installed() bool {
	if app.version() != "" || app.linuxDir() != "" || app.onLinux.installed() {
		return true
	}
	if app.win == "" {
		return false
	}
	for _, dir := range appFolders() {
		if appFolder(dir).may(app.win) && isFile(filepath.Join(dir, app.win)) {
			instDir := filepath.Dir(filepath.Join(dir, app.win))
			if (app.winHas == "" || isFile(filepath.Join(instDir, app.winHas))) &&
				(app.winNot == "" || !isFile(filepath.Join(instDir, app.winNot))) {
				return true
			}
		}
	}
	dir, _ := app.registered()
	return dir != ""
}
