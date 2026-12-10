// Package clientapp names the app a process is part of, by what the
// system registered of it when it was installed: a Mac app's bundle, a
// Linux desktop entry, a Windows Start menu shortcut or the program's
// version information, and that app's icon. The gateway names a caller
// that says nothing of itself by it (TJHHHH on Discord: a local app's
// calls were "other"; an installed app registers its name and icon, a
// portable one the user names).
package clientapp

import (
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// App is an app as the system shows it.
type App struct {
	// Name as the system shows it: "Cherry Studio".
	Name string
	// Icon is its picture, PNG, ICO or SVG, under maxIcon; nil when none
	// was found.
	Icon []byte
}

const maxIcon = 1 << 20

// Of is the app process pid is part of. A runtime or an interpreter (node,
// python, bun) is no app, nor a program the system has no app for: the
// process that started it is asked, up to four, and a shell, a terminal,
// a browser, a proxy or the system's own ends it with nothing: a script
// run from a terminal is the user's own, not the terminal's, and a page's
// or an extension's call is the browser's process. magpie's own processes
// are never an app. false when nothing names one.
func Of(pid int) (App, bool) {
	for range 4 {
		if pid <= 1 {
			return App{}, false
		}
		exe, err := executable(pid)
		if err != nil || exe == "" || proc.IsMagpie(exe) || proc.IsForwarder(exe) {
			return App{}, false
		}
		w := word(exe)
		if stops[w] {
			return App{}, false
		}
		if !runtimes[w] {
			if a, ok := appOf(exe); ok {
				n := strings.ToLower(a.Name)
				if stops[n] {
					return App{}, false
				}
				if !runtimes[word(n)] {
					return a, true
				}
			}
		}
		pid = after(pid)
	}
	return App{}, false
}

// executable, after and readApp are proc.Executable, next and appOfExe,
// vars so tests give a tree of processes and apps of their own.
var (
	executable = proc.Executable
	after      = next
	readApp    = appOfExe
)

// next is the process to ask after pid: the one macOS holds responsible
// for it (the app an XPC service or a helper runs for), else its parent.
func next(pid int) int {
	if r := proc.Responsible(pid); r > 1 && r != pid {
		return r
	}
	return proc.Parent(pid)
}

// word is a program's name as stops and runtimes list it: its file's
// name, lower-cased, without ".exe" and without a version at its end
// ("python3.12" is "python").
func word(exe string) string {
	n := strings.ToLower(filepath.Base(strings.ReplaceAll(exe, `\`, "/")))
	n = strings.TrimSuffix(n, ".exe")
	if t := strings.TrimRight(n, "0123456789.-"); t != "" {
		n = t
	}
	return n
}

// runtimes run another's program: the program, or what started it, is the
// app. Their names, as word reads them, and as their app bundles name them
// (Python.app).
var runtimes = set("node", "nodejs", "bun", "deno", "python", "pythonw", "py", "ruby", "perl", "php", "java", "javaw",
	"dotnet", "go", "uv", "uvx", "npx", "npm", "pnpm", "yarn", "tsx", "ts-node", "curl", "wget", "env", "nohup",
	"sudo", "timeout", "xargs", "make", "osascript", "electron", "wscript", "cscript", "rundll")

// stops end the search with nothing: a shell, a terminal or a multiplexer
// (a script run there is the user's own), a browser (a page or an
// extension, named by its Origin), a forwarder or proxy (the caller is
// elsewhere) and the system's own.
var stops = set(
	"sh", "bash", "zsh", "fish", "dash", "ksh", "tcsh", "csh", "nu", "elvish", "xonsh", "pwsh", "powershell", "powershell_ise", "cmd",
	"login", "sshd", "ssh", "tmux", "tmux: server", "screen", "zellij", "mosh-server",
	"terminal", "iterm", "iterm2", "warp", "warp-terminal", "ghostty", "kitty", "alacritty", "wezterm", "wezterm-gui", "hyper", "tabby",
	"windowsterminal", "windows terminal", "wt", "conhost", "openconsole", "gnome-terminal", "gnome-terminal-server", "konsole",
	"xterm", "xfce4-terminal", "tilix", "terminator", "foot", "st", "urxvt", "rxvt", "kgx", "ptyxis", "console",
	"launchd", "init", "systemd", "explorer", "services", "svchost", "wininit", "winlogon", "runtimebroker", "sihost",
	"safari", "google chrome", "google chrome canary", "chrome", "chromium", "chromium-browser", "msedge", "microsoft edge",
	"firefox", "firefox developer edition", "firefox nightly", "arc", "brave", "brave browser", "opera", "vivaldi", "orion",
	"zen", "zen browser", "dia", "comet", "thorium", "yandex", "librewolf", "waterfox", "floorp", "sogouexplorer", "360se", "qqbrowser",
	"socat", "nc", "ncat", "cloudflared", "ngrok", "frpc", "tailscaled", "tailscale", "caddy", "nginx", "haproxy", "envoy",
	"mitmproxy", "mitmdump", "proxychains", "clash", "mihomo", "sing-box", "v2ray", "xray", "surge", "stash", "charles", "proxyman", "fiddler",
)

func set(ws ...string) map[string]bool {
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

// apps are the apps read for a program, by its path, for ten minutes: a
// program's app changes when it is installed again, not between calls.
var apps struct {
	sync.Mutex
	m map[string]kept
}

type kept struct {
	app App
	ok  bool
	at  time.Time
}

const keepFor = 10 * time.Minute

// appOf is the app exe belongs to (appOfExe), kept for keepFor.
func appOf(exe string) (App, bool) {
	apps.Lock()
	k, ok := apps.m[exe]
	apps.Unlock()
	if ok && time.Since(k.at) < keepFor {
		return k.app, k.ok
	}
	a, found := readApp(exe)
	if found {
		a.Name = strings.TrimSpace(a.Name)
		found = a.Name != ""
		if len(a.Icon) > maxIcon {
			a.Icon = nil
		}
	}
	apps.Lock()
	if apps.m == nil || len(apps.m) > 512 {
		apps.m = map[string]kept{}
	}
	apps.m[exe] = kept{app: a, ok: found, at: time.Now()}
	apps.Unlock()
	return a, found
}
