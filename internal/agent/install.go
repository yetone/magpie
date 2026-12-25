package agent

// The agents magpie knows that aren't on this machine, with the commands
// their vendors give to install them (#727): on a new computer the Agents
// page said only "Install Claude Code, Codex, Gemini CLI, OpenCode…", and
// which command installs each was left to be looked up. magpie shows the
// commands to copy and run in a terminal; it doesn't run them itself, as an
// install needs what a new machine may not have yet (Node.js for npm,
// Homebrew), and a global npm prefix that may want sudo.
//
// The package's command is the Node.js package manager's global install
// alone, not Node.js's install and then npm's in one line (Sun1090:
// "curl xxx && npm xxxx" put Node.js's install in every agent's line): the
// package manager this machine has, the first of bun, yarn, pnpm and npm
// (packageManager), installs the package, and the page says to get Node.js
// from nodejs.org when there is none at all.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// InstallCmd is one way to install an agent's CLI.
type InstallCmd struct {
	// Via is what runs it: script (the vendor's installer, in a shell),
	// powershell (the vendor's installer, on Windows), brew, or the
	// Node.js package manager that installs the package: npm, pnpm, yarn
	// or bun
	Via     string `json:"via"`
	Command string `json:"command"`
	// Admin is the package manager's global folder, for an npm command run
	// where only an administrator can change it (Windows' Program Files);
	// "" otherwise
	Admin string `json:"admin,omitempty"`
}

// Install is an agent not on this machine, and how to install it.
type Install struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Icon         string            `json:"icon,omitempty"`
	Website      string            `json:"website,omitempty"`
	Description  string            `json:"description,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
	Commands     []InstallCmd      `json:"commands"`
	// Missing: the agent's settings are here but its CLI isn't (CLIMissing),
	// so it is listed on the Agents page and offered here again too
	Missing bool `json:"missing,omitempty"`
}

// CatalogAgent is a supported agent not on this machine that has no terminal
// install command here (desktop apps, IDE integrations, or CLIs installed
// from their vendor's site), shown with its introduction and official website.
type CatalogAgent struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Icon         string            `json:"icon,omitempty"`
	Website      string            `json:"website,omitempty"`
	Description  string            `json:"description,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
}

// InstallSet is what the Agents page gets: the agents not on this machine
// with their install commands, the other supported agents not on this
// machine (Catalog), and the Node.js package manager their commands run
// with here.
type InstallSet struct {
	Agents  []Install      `json:"agents"`
	Catalog []CatalogAgent `json:"catalog,omitempty"`
	// PackageManager is the Node.js package manager the agents' commands
	// run with here, the first of packageManagers that is (packageManager):
	// bun, yarn, pnpm or npm; "" when none is, and the commands are npm's
	// then, with the page saying to get Node.js first
	PackageManager string `json:"packageManager"`
}

// vendorInstall is the installer each vendor's own docs give first, where
// it isn't a package manager's — Claude Code's (code.claude.com/docs/en/setup),
// Codex's (github.com/openai/codex's README) and OpenCode's
// (opencode.ai/docs), the ones whose own updaters cliSpecs knows by where
// they put the binary — and the Homebrew cask and formula the READMEs name
// (Codex's, Gemini CLI's).
var vendorInstall = map[string]func(goos string) []InstallCmd{
	"claude": func(goos string) []InstallCmd {
		if goos == "windows" {
			return []InstallCmd{{Via: "powershell", Command: "irm https://claude.ai/install.ps1 | iex"}}
		}
		return []InstallCmd{{Via: "script", Command: "curl -fsSL https://claude.ai/install.sh | bash"}}
	},
	"opencode": func(goos string) []InstallCmd {
		if goos == "windows" {
			return nil
		}
		// OpenCode 2's (its README, opencode.ai/v2/docs); opencode.ai/install
		// installs OpenCode 1 only, and refuses a 2.x version
		return []InstallCmd{{Via: "script", Command: "curl -fsSL https://opencode.ai/v2/install | bash"}}
	},
	"codex": func(goos string) []InstallCmd {
		switch goos {
		case "windows":
			return []InstallCmd{{Via: "powershell", Command: `powershell -ExecutionPolicy ByPass -c "irm https://chatgpt.com/codex/install.ps1 | iex"`}}
		case "darwin":
			return []InstallCmd{{Via: "script", Command: "curl -fsSL https://chatgpt.com/codex/install.sh | sh"}, {Via: "brew", Command: "brew install --cask codex"}}
		}
		return []InstallCmd{{Via: "script", Command: "curl -fsSL https://chatgpt.com/codex/install.sh | sh"}}
	},
	// PenguinHarness's (penguin.ooo; its README): a tarball in ~/.penguin
	// that brings its own Node.js, which it needs at 24 or later
	"penguin": func(goos string) []InstallCmd {
		if goos == "windows" {
			return []InstallCmd{{Via: "powershell", Command: "irm https://penguin.ooo/install.ps1 | iex"}}
		}
		return []InstallCmd{{Via: "script", Command: "curl -fsSL https://penguin.ooo/install.sh | sh"}}
	},
	"gemini": func(goos string) []InstallCmd {
		if goos == "windows" {
			return nil
		}
		return []InstallCmd{{Via: "brew", Command: "brew install gemini-cli"}}
	},
}

// installCommands is how to install the agent with the given id on goos:
// the vendor's installer first, then the package, the one cliSpecs updates,
// installed with pm, the Node.js package manager here, by the word a
// terminal runs it by (pmWord: "npm.cmd" on Windows for Node.js's own);
// nil for one magpie knows no command for. With pm "" the command is npm's.
func installCommands(id, goos, pm string) []InstallCmd {
	var out []InstallCmd
	if only := cliSpecs[id].only; len(only) > 0 && !slices.Contains(only, goos) {
		return nil
	}
	if f := vendorInstall[id]; f != nil {
		out = append(out, f(goos)...)
	}
	if spec, ok := cliSpecs[id]; ok && len(spec.npm) > 0 {
		if pm == "" {
			pm = pmWord("npm", "", goos)
		}
		via := strings.TrimSuffix(pm, ".cmd")
		pkg := spec.npm[0]
		// the flags the update gives it (withScripts), for the package
		// itself: an install takes the latest without "@latest"
		args := withScripts(append([]string{pm}, packageManagers[via]...), via, pkg, spec.scripts)
		args[len(args)-1] = pkg
		out = append(out, InstallCmd{Via: via, Command: strings.Join(args, " ")})
	}
	return out
}

// packageManagers are how each Node.js package manager installs a package
// globally, after its name.
var packageManagers = map[string][]string{
	"npm":  {"install", "-g"},
	"pnpm": {"add", "-g"},
	"yarn": {"global", "add"},
	"bun":  {"add", "-g"},
}

// packageManagerOrder is the order magpie looks for a Node.js package
// manager in: bun, yarn, pnpm, then npm, which Node.js comes with.
var packageManagerOrder = []string{"bun", "yarn", "pnpm"}

// packageManager is the Node.js package manager the agents' commands run
// with here: the first of packageManagerOrder this machine has, else npm
// where npmPath finds it; "" when none is, and the page says to get Node.js first.
func packageManager() string {
	name, _ := findPackageManager()
	return name
}

// findPackageManager is packageManager with the program it found.
func findPackageManager() (name, path string) {
	for _, name := range packageManagerOrder {
		p, ok := toolPath(name)
		if !ok {
			continue
		}
		// Yarn 2 and later have no global command (yarnClassic)
		if name == "yarn" && !yarnClassic(p) {
			continue
		}
		return name, p
	}
	if p, ok := npmPath(); ok {
		return "npm", p
	}
	return "", ""
}

// pmWord is the word a terminal runs the package manager name by, found
// at path ("" when it isn't here): on Windows a .cmd's name with .cmd.
// PowerShell takes the npm.ps1 beside Node.js's npm.cmd (and npm's
// pnpm.ps1, yarn.ps1) first, and its default execution policy refuses to
// run it ("running scripts is disabled on this system"), so the command
// says npm.cmd; Node.js from nodejs.org, which the page says to get when
// there is none, has both. bun.exe, or a mise shim's npm.exe, is its name.
func pmWord(name, path, goos string) string {
	if goos != "windows" {
		return name
	}
	if path == "" && name == "npm" || strings.EqualFold(filepath.Ext(path), ".cmd") {
		return name + ".cmd"
	}
	return name
}

var yarnVersions memo

// yarnClassic says whether yarn is Yarn 1, whose "yarn global add"
// installs a package globally: Yarn 2 and later have no global command, so
// the package managers after it in packageManagerOrder are looked for.
func yarnClassic(yarn string) bool {
	v := yarnVersions.get(yarn, "", time.Hour, 5*time.Minute, func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := proc.OutputOf(proc.CommandContext(ctx, yarn, "--version"))
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(out)), nil
	})
	return strings.HasPrefix(v, "1.")
}

// npmPath is where this machine has Node.js's npm: on PATH, in one of the
// folders a user's tools go in (nvm's, fnm's, mise's, volta's, Homebrew's,
// …) or, on Windows, in the PATH a terminal opened now has and in
// Node.js's installer's own folder.
func npmPath() (string, bool) {
	if p, err := lookWorkingNPM(); err == nil {
		return p, true
	}
	var dirs []string
	if runtime.GOOS == "windows" {
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			dirs = proc.SystemDirs(filepath.Join(pf, "nodejs"))
		}
	}
	all := proc.UserBinDirs()
	if runtime.GOOS == "windows" {
		all = append(all, proc.SystemDirs(proc.LoginPath()...)...)
	}
	for _, d := range append(all, dirs...) {
		if d == "" {
			continue
		}
		for _, n := range toolNames("npm", runtime.GOOS) {
			if p := filepath.Join(d, n); isFile(p) && !staleNPMShim(p) {
				return p, true
			}
		}
	}
	return "", false
}

// toolPath is where this machine has the program name: on PATH, in one of
// the folders a user's tools go in (nvm's, fnm's, mise's, volta's,
// Homebrew's, bun's, …) or, on Windows, in the PATH a terminal opened now
// has; dirs are looked in after those, in order. Windows' names carry
// .cmd or .exe, as Node.js's npm.cmd and mise's shim npm.exe do.
func toolPath(name string, dirs ...string) (string, bool) {
	if p, err := proc.Look(name); err == nil {
		return p, true
	}
	all := proc.UserBinDirs()
	if runtime.GOOS == "windows" {
		all = append(all, proc.SystemDirs(proc.LoginPath()...)...)
	}
	return toolAt(append(all, dirs...), toolNames(name, runtime.GOOS))
}

// toolAt is where one of dirs has a file named one of names, false when
// none does.
func toolAt(dirs, names []string) (string, bool) {
	for _, d := range dirs {
		if d == "" {
			continue
		}
		for _, n := range names {
			if p := filepath.Join(d, n); isFile(p) {
				return p, true
			}
		}
	}
	return "", false
}

// toolNames are the names a program has on goos: its own, and on Windows
// .cmd or .exe, as Node.js's npm.cmd and mise's shim npm.exe do.
func toolNames(name, goos string) []string {
	if goos == "windows" {
		return []string{name + ".cmd", name + ".exe"}
	}
	return []string{name}
}

// Installs is every agent magpie knows a command for that isn't on this
// machine, in the Agents page's order, with the Node.js package manager
// their commands run with here.
func Installs() InstallSet {
	pm, path := findPackageManager()
	all := All()
	set := InstallSet{
		Agents:         installsOf(all, runtime.GOOS, pmWord(pm, path, runtime.GOOS)),
		Catalog:        catalogOf(all, runtime.GOOS),
		PackageManager: pm,
	}
	if pm == "npm" && adminNPM {
		npmNeedsAdmin(set.Agents, npmGlobalPrefix())
	}
	return set
}

// npmNeedsAdmin marks the npm commands of out with prefix, npm's global
// folder, when it is one this user can't write in: Node.js's own under
// Program Files, where npm's prefix was left there (新v学员 on Discord),
// whose npm install -g fails with EPERM outside a terminal opened as
// administrator.
func npmNeedsAdmin(out []Install, prefix string) {
	if prefix == "" || canWrite(prefix) {
		return
	}
	for i := range out {
		for j := range out[i].Commands {
			if out[i].Commands[j].Via == "npm" {
				out[i].Commands[j].Admin = prefix
			}
		}
	}
}

var npmPrefixes memo

// npmGlobalPrefix is where npm install -g puts packages (npm prefix -g),
// "" when that isn't known.
func npmGlobalPrefix() string {
	npm, err := lookWorkingNPM()
	if err != nil {
		pf := proc.SystemDirs(os.Getenv("ProgramFiles"))
		if len(pf) == 0 {
			return ""
		}
		npm = filepath.Join(pf[0], "nodejs", "npm.cmd")
		if !isFile(npm) || staleNPMShim(npm) {
			return ""
		}
	}
	return npmPrefixes.get(npm, "", time.Hour, 5*time.Minute, func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := proc.CommandContext(ctx, npm, "prefix", "-g")
		cmd.Stdin = nil
		out, err := cmd.Output()
		if err != nil {
			return "", err
		}
		p := strings.TrimSpace(string(out))
		if !filepath.IsAbs(p) {
			return "", errors.New("npm prefix -g: " + p)
		}
		return p, nil
	})
}

// installsOf is Installs' list of all on goos, pm the word the package
// manager here runs by (installCommands).
func installsOf(all []*Agent, goos, pm string) []Install {
	out := []Install{}
	for _, a := range all {
		missing := a.CLIMissing()
		if a.WSL != "" || a.Detected() && !missing {
			continue
		}
		cmds := installCommands(a.ID, goos, pm)
		if len(cmds) == 0 {
			continue
		}
		ab := a.About()
		out = append(out, Install{
			ID: a.ID, Name: a.Name, Icon: a.Icon,
			Website: ab.Website, Description: ab.Description, Descriptions: ab.Descriptions,
			Commands: cmds, Missing: missing,
		})
	}
	return out
}

// catalogOf returns supported agents in all that are not on this machine and
// have no terminal install command on goos (so they are not in installsOf).
func catalogOf(all []*Agent, goos string) []CatalogAgent {
	out := []CatalogAgent{}
	for _, a := range all {
		if a.WSL != "" || a.Nested || strings.Contains(a.ID, "#") || a.Detected() {
			continue
		}
		if len(installCommands(a.ID, goos, "")) > 0 {
			continue
		}
		ab := a.About()
		out = append(out, CatalogAgent{
			ID: a.ID, Name: a.Name, Icon: a.Icon,
			Website: ab.Website, Description: ab.Description, Descriptions: ab.Descriptions,
		})
	}
	return out
}

// cliShared are the agents whose folder an app or an editor's extension
// of theirs keeps too, with a CLI of its own inside or none: ~/.codex (the
// Codex app), ~/.claude (Claude Desktop's Code, the editors' extensions),
// ~/.gemini (Antigravity, Gemini Code Assist), OpenCode's (its desktop
// app), ~/.cline (Cline's extensions), Goose's (Goose Desktop). Their
// folder without the CLI is no sign it was uninstalled while one of those
// is here (cliHeld).
var cliShared = map[string]bool{"codex": true, "claude": true, "gemini": true, "opencode": true, "cline": true, "goose": true}

// CLIMissing reports an agent that is here by its settings alone: its
// folder or config is, its command-line program isn't — not on PATH nor
// where users' tools go (proc.FindTool) nor where its own installer puts
// it — and nothing else that reads the folder is either (cliHeld): no
// desktop app of its (DeepSeek Harness Desktop, star on Discord), no
// editor extension, no IDE. That is an uninstall that left ~/.dsh (#843),
// ~/.claude (#2177) or ~/.hermes/config.yaml (#2173) behind. The Agents
// page shows it as gone, with none of its settings, and Install another
// agent offers it again where magpie knows how. Only for an agent that is
// its CLI: one magpie knows an install command for, or cliOnly; never one
// detected its own way (detect), but for Goose, whose is its folder or its
// program.
func (a *Agent) CLIMissing() bool {
	if a.WSL != "" || a.Plugin != "" || a.Bin == "" || a.detect != nil && a.ID != "goose" {
		return false
	}
	if len(installCommands(a.ID, runtime.GOOS, "")) == 0 && !cliOnly[a.ID] {
		return false
	}
	if !a.Detected() {
		return false
	}
	held, known := a.cliHeld()
	return known && !held
}
