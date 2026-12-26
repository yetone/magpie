package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	syncatomic "sync/atomic"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/desktopdir"
	"github.com/yetone/magpie/internal/provider"
)

// An agent uninstalled outside magpie leaves its folder behind (~/.dsh,
// ~/.hermes/config.yaml, ~/.claude), and detection, which goes by that
// folder, still lists it. Such an agent is shown as its CLI gone, with
// nothing of its settings offered, since nothing would read them (#2177,
// mengyianx; #2173, SkyTodInfi: Hermes listed by its config.yaml alone).
// Only where magpie can tell the folder holds nothing a program still
// reads: an agent whose folder an app, an editor's extension or another
// program keeps too is gone only when none of those is here either.

// cliOnly are the agents with no install command magpie offers whose
// folder only their CLI keeps, and whose installer puts it where
// cliHeld looks: Hermes' install.sh clones itself into <home>/hermes-agent
// and links ~/.local/bin/hermes to it. Antigravity CLI keeps
// ~/.gemini/antigravity-cli, which the Antigravity app doesn't read (it
// keeps ~/.gemini/antigravity, and agy reads its config.json, not the
// other way round), and its installer puts agy in ~/.local/bin, or
// %LOCALAPPDATA%\agy\bin on Windows; the agy-cli plugin's copy is
// where the agy-tui plugin looks for it too. With agy uninstalled its
// folder kept it listed as detected (King_ FuFu on Discord, Windows).
var cliOnly = map[string]bool{"hermes": true, "agy": true}

// goneOS is the system cliHeld judges for; a var so a test on a Mac can
// judge for Windows.
var goneOS = runtime.GOOS

// cliHeld reports whether something here is the agent, or reads its
// folder as the agent does, so the folder is no leftover; known is false
// when magpie can't tell, which never counts as gone.
func (a *Agent) cliHeld() (held, known bool) {
	if a.ownBin() != "" {
		if a.ID != "goose" {
			return true, true
		}
		// pressly's goose, a Go program, is not Block's (see goose's
		// detect); Block's may be further down PATH
		if binPast(binAt(a.Bin), a.Bin, goProgram) != "" {
			return true, true
		}
	}
	if a.HasApp() {
		return true, true
	}
	if a.sign != nil && a.sign() {
		return true, true
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false, false
	}
	// where the vendor's own installer puts it, off PATH until a new shell
	var at []string
	switch a.ID {
	case "claude":
		at = []string{filepath.Join(home, ".claude", "local", exe("claude"))}
		// the Claude Code magpie downloaded for a machine with none (a
		// server's, claudecode.Install): magpie's own runs make ~/.claude,
		// and `magpie claude` starts it, so the folder is no leftover. A
		// systemd service's Agents page said Claude's CLI was not found
		// while that Claude Code answered its requests (Wing8Aqua on X).
		if p, _ := claudecode.Downloaded(); p != "" {
			at = append(at, p)
		}
	case "opencode":
		at = []string{filepath.Join(home, ".opencode", "bin", exe("opencode"))}
	case "penguin":
		// its install.sh and install.ps1: <PENGUIN_INSTALL_DIR, else
		// ~/.penguin>/bin, put on PATH by a link in ~/.local/bin or the
		// user's Path in the registry, neither with --no-modify-path
		root := appdir.Getenv("PENGUIN_INSTALL_DIR")
		if !filepath.IsAbs(root) {
			root = filepath.Join(home, ".penguin")
		}
		at = []string{filepath.Join(root, "bin", "penguin"), filepath.Join(root, "bin", "penguin.cmd")}
	case "codex":
		at = []string{filepath.Join(home, ".codex", "packages", "standalone")}
	case "agy":
		local, data := appdir.Getenv("LOCALAPPDATA"), appdir.Getenv("XDG_DATA_HOME")
		if !filepath.IsAbs(data) {
			data = filepath.Join(home, ".local", "share")
		}
		at = []string{filepath.Join(home, ".gemini", "bin", exe("agy")), filepath.Join(data, "magpie-agy-cli", "agy")}
		if local != "" {
			at = append(at, filepath.Join(local, "agy", "bin", "agy.exe"), filepath.Join(local, "magpie-agy-cli", "agy.exe"))
		}
	case "hermes":
		at = []string{filepath.Join(a.Dir, "hermes-agent")}
		// a profile magpie connects (hermesActive): the checkout is in
		// the root its profiles are under
		if filepath.Base(filepath.Dir(a.Dir)) == "profiles" {
			at = append(at, filepath.Join(filepath.Dir(filepath.Dir(a.Dir)), "hermes-agent"))
		}
	}
	for _, p := range at {
		if _, err := os.Stat(p); err == nil {
			return true, true
		}
	}
	// an editor's chat runs the agent's program from a copy it downloaded
	// itself, with no CLI on PATH and no installer's folder: VS Code's chat
	// keeps Claude Code's and Codex's under agent-host's cache, and reads
	// the folder's .complete as its own sign that the copy is whole
	if agentHostSDK(home, a.ID) {
		return true, true
	}
	// run by npx alone
	if _, ok := a.npxCopy(); ok {
		return true, true
	}
	// On Windows the programs that read a shared folder can't all be
	// told: a Store app, an editor run portable or with its extensions
	// moved off ~\.vscode, a CLI on a PATH only a shell profile sets (fnm).
	// Taking ~\.claude and ~\.codex for leftovers there hid both agents'
	// settings, "CLI not found", from a user whose Claude Code and Codex
	// v0.1.1231 listed (#1482, edussss). There a shared folder whose CLI
	// isn't found is never taken for gone. A folder an agent's desktop app
	// reads is one too: DeepSeek Harness Desktop installs to any folder
	// and puts its dsh.cmd in one the user picks, and taking ~\.dsh for a
	// leftover hid dsh's settings from v0.1.1239 (#2300, yangkai2; #2304,
	// wlj521: 未找到 CLI, no model to pick). An app whose every build
	// registers itself, wherever it was installed (electron-builder's
	// installer under its guid, a Store package), is told there all the
	// same: none registered and none in %LOCALAPPDATA%\Programs is an app
	// uninstalled, and a ~\.dsh left by DeepSeek Harness, with its dsh
	// gone too, kept it listed as detected (King_ FuFu on Discord). A
	// dsh.cmd on the registry's PATH, or in fnm's Node since 5b4da5bee,
	// magpie finds (proc.FindTool).
	app, hasApp := desktopApps[a.ID]
	if goneOS == "windows" && (cliShared[a.ID] || hasApp && !app.toldOnWindows()) {
		return false, false
	}
	if !cliShared[a.ID] {
		return false, true
	}
	// the others that keep a shared folder: editors' extensions, desktop
	// apps, and the IDEs and editors whose agents bring their own copy of
	// the program
	switch a.ID {
	case "claude":
		if extensionHere(home, "anthropic.claude-code") || appHere("Claude.app") {
			return true, true
		}
		return false, !jetBrainsHere(home) && !zedAgentsHere(home)
	case "codex":
		if extensionHere(home, "openai.chatgpt") {
			return true, true
		}
		return false, !jetBrainsHere(home) && !zedAgentsHere(home)
	case "cline":
		if extensionHere(home, "saoudrizwan.claude-dev") {
			return true, true
		}
		return false, !jetBrainsHere(home)
	case "opencode":
		// its desktop apps (opencode_desktop.go), found by HasApp above;
		// here a bundle of theirs whose Info.plist doesn't say, on a Mac.
		// Elsewhere a desktop app installed where magpie doesn't look
		// (an AppImage with no desktop entry) can't be ruled out.
		if runtime.GOOS != "darwin" {
			return false, false
		}
		return appHere("OpenCode.app", "OpenCode Beta.app", "OpenCode Dev.app", "OpenCode (Rune).app"), true
	case "goose":
		// Goose Desktop: known by its bundle on a Mac only
		if runtime.GOOS != "darwin" {
			return false, false
		}
		return appHere("Goose.app"), true
	}
	// Gemini CLI's folder is Antigravity's and Gemini Code Assist's too,
	// and Gemini is listed only by its program (gemini.go)
	return false, false
}

// claudeOnlyCindys reports whether a's folder, the default ~/.claude, is
// there for Cindy's bundled Claude Code alone: Cindy's copy is here and
// nothing else that is Claude Code or reads the folder as it does (as
// cliHeld looks for them): no claude command where magpie or a terminal
// finds one, no ~/.claude/local, no copy of magpie's, no editor
// extension, no Claude Desktop, no JetBrains or Zed agent. Cindy strips
// CLAUDE_CONFIG_DIR when it starts, so a folder that variable names is
// the user's own Claude Code's.
func claudeOnlyCindys(a *Agent, home string) bool {
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		home = h
	}
	if filepath.Clean(a.Dir) != filepath.Join(home, ".claude") || !cindyClaudeHere() {
		return false
	}
	if a.BinPath() != "" {
		return false
	}
	if isFile(filepath.Join(home, ".claude", "local", exe("claude"))) {
		return false
	}
	if p, _ := claudecode.Downloaded(); p != "" {
		return false
	}
	if agentHostSDK(home, "claude") || extensionHere(home, "anthropic.claude-code") || appHere("Claude.app") || desktopdir.OS == "windows" && desktopInstalled(home) {
		return false
	}
	return !jetBrainsHere(home) && !zedAgentsHere(home)
}

// codexOnlyCindys reports whether a's folder, the default ~/.codex, is
// there for Cindy's bundled Codex alone: Cindy's copy is here and nothing
// else that is Codex or reads the folder as it does (as cliHeld looks for
// them): no codex command where magpie or a terminal finds one, no copy
// from Codex's own installer (~/.codex/packages/standalone), no Codex or
// ChatGPT app, no editor extension, no JetBrains or Zed agent. A folder
// CODEX_HOME names is the user's own Codex's: a is then at that folder,
// and nothing is hidden.
func codexOnlyCindys(a *Agent, home string) bool {
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		home = h
	}
	if a.WSL != "" || filepath.Clean(a.Dir) != filepath.Join(home, ".codex") || !cindyCodexHere() {
		return false
	}
	if a.BinPath() != "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "packages", "standalone")); err == nil {
		return false
	}
	if a.HasApp() || agentHostSDK(home, "codex") || extensionHere(home, "openai.chatgpt") {
		return false
	}
	return !jetBrainsHere(home) && !zedAgentsHere(home)
}

// agentHostSDK reports whether an editor's chat has downloaded the agent's
// program and left it in its cache: VS Code's chat keeps Claude Code's and
// Codex's under agent-host/sdk-cache/<id>/<version>/<platform>/, the
// program inside the copy of its package the vendor publishes, and writes
// .complete beside it once the copy is whole (agentHostMain.js,
// AgentSdkDownloader). That program is what its chat runs, so an agent
// whose CLI is nowhere else is installed here, not a folder left behind
// (#2177): a user who installed neither Claude Code nor Codex still had
// both in the editor's chat, and magpie showed "CLI not found" with their
// settings hidden.
//
// The cache is VS Code's, under its user data folder: ~/.config/Code on
// Linux, Application Support/Code on a Mac, %APPDATA%\Code on Windows.
func agentHostSDK(home, id string) bool {
	dirs := agentHostSdkDirs(home, id)
	for _, d := range dirs {
		if isFile(filepath.Join(d, ".complete")) {
			return true
		}
	}
	return false
}

// agentHostSdkDirs are the cached copies of an agent's program under each
// editor's user data folder that has any: the newest version first is not
// needed, one whole copy is enough.
func agentHostSdkDirs(home, id string) []string {
	if id != "claude" && id != "codex" {
		return nil
	}
	// AgentSdkDownloader uses Node's process.platform and process.arch,
	// not Go's names, and a cache copied from another host is not runnable
	platform := desktopdir.OS
	if platform == "windows" {
		platform = "win32"
	}
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	if (platform != "win32" && platform != "darwin" && platform != "linux") || (arch != "x64" && arch != "arm64") {
		return nil
	}
	target := platform + "-" + arch
	var roots []string
	switch desktopdir.OS {
	case "darwin":
		roots = []string{filepath.Join(home, "Library", "Application Support")}
	case "windows":
		for _, v := range []string{"APPDATA", "LOCALAPPDATA"} {
			if x := appdir.Getenv(v); x != "" {
				roots = append(roots, x)
			}
		}
		if len(roots) == 0 {
			roots = []string{filepath.Join(home, "AppData", "Roaming")}
		}
	default:
		x := appdir.Getenv("XDG_CONFIG_HOME")
		if x == "" {
			x = filepath.Join(home, ".config")
		}
		roots = []string{x}
	}
	var out []string
	for _, root := range roots {
		// VS Code's own folder, and Insiders' beside it; VSCodium's chat is
		// Copilot Chat's extension and keeps its cache the same way
		for _, name := range []string{"Code", "Code - Insiders", "VSCodium"} {
			base := filepath.Join(root, name, "agent-host", "sdk-cache", id)
			vs, err := os.ReadDir(base)
			if err != nil {
				continue
			}
			for _, v := range vs {
				if !v.IsDir() {
					continue
				}
				out = append(out, filepath.Join(base, v.Name(), target))
			}
		}
	}
	return out
}

// extensionHere reports whether an editor here has the extension id
// installed: VS Code's ~/.vscode/extensions/<id>-<version>, and the same
// in each fork's (~/.cursor, ~/.windsurf, ~/.vscode-oss, ~/.trae, …) and
// in VS Code Server's.
func extensionHere(home, id string) bool {
	for _, f := range extensionFolders(home) {
		for _, x := range f.entries {
			if n := strings.ToLower(x.Name()); x.IsDir() && strings.HasPrefix(n, id+"-") {
				return true
			}
		}
	}
	return false
}

// extensionFolder is an editor's extensions folder in home
// (~/.vscode/extensions, ~/.cursor/extensions, …) and what is in it.
type extensionFolder struct {
	root    string
	entries []os.DirEntry
}

// extensionFolders are the extensions folders of home's dot-folders, read
// once a poll: detection asks for Claude Code's, Codex's and Cline's
// extensions, and the Codexes the extensions carry, and each ask listed
// home and looked in every dot-folder of it again.
func extensionFolders(home string) []extensionFolder {
	return provider.Held("agent extensions\x00"+home, func() []extensionFolder {
		extensionListings.Add(1)
		es, err := os.ReadDir(home)
		if err != nil {
			return nil
		}
		var out []extensionFolder
		for _, e := range es {
			if !strings.HasPrefix(e.Name(), ".") {
				continue
			}
			root := filepath.Join(home, e.Name(), "extensions")
			xs, err := os.ReadDir(root)
			if err != nil {
				continue
			}
			out = append(out, extensionFolder{root: root, entries: xs})
		}
		return out
	})
}

// extensionListings counts extensionFolders' listings of home, for a test.
var extensionListings syncatomic.Int64

// appHere reports whether one of the bundles names is in a Mac's app
// folders, or a folder of theirs one level down (inAppFolders).
func appHere(names ...string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	for _, p := range inAppFolders(appFolders(), names...) {
		if isDir(p) {
			return true
		}
	}
	return false
}

// jetBrainsHere reports whether a JetBrains IDE has kept its settings here:
// its AI Assistant's agents (Claude Agent, Codex) and Cline's plugin read
// the agents' folders, with a program of their own.
func jetBrainsHere(home string) bool {
	var dirs []string
	switch runtime.GOOS {
	case "darwin":
		dirs = []string{filepath.Join(home, "Library", "Application Support", "JetBrains")}
	default:
		dirs = []string{filepath.Join(home, ".config", "JetBrains"), filepath.Join(home, ".local", "share", "JetBrains")}
	}
	for _, d := range dirs {
		if isDir(d) {
			return true
		}
	}
	return false
}

// zedAgentsHere reports whether Zed has fetched an external agent: its
// Claude Code and Codex adapters run their own copy of the program, which
// reads ~/.claude or ~/.codex.
func zedAgentsHere(home string) bool {
	var d string
	switch runtime.GOOS {
	case "darwin":
		d = filepath.Join(home, "Library", "Application Support", "Zed")
	default:
		d = filepath.Join(home, ".local", "share", "zed")
	}
	return isDir(filepath.Join(d, "external_agents"))
}
