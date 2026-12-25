package library

import (
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/lazyre"
)

// A Claude Code command hook may have its arguments apart from its command
// ("exec form"): {"command": "bash", "args": ["-c", "…"]}. command is then a
// program started with no shell, each of args one argument exactly as
// written (code.claude.com/docs/en/hooks). No other agent here reads args:
// Codex's hook has no such field (codex-rs hooks 0.180) and Antigravity's
// docs name none. Such a hook without them is a program with nothing to do
// but read its stdin, where an agent writes the hook's JSON: the user's
// prompt, a tool's input and output. A bare "bash" runs that as a script. So
// a hook that has args is carried as one command line with them in it
// (hookLine), and where they can't be, it is not carried at all.

// hookRead is what reading a plugin's hooks keeps from one of its files to
// the next: how many there were, for their names, those with args, and
// those only Claude Code runs (plugin_claude.go).
type hookRead struct {
	n    int
	args []argHook
	own  []ownHook
}

// argHook is a hook of a plugin that has args. bare is the command a magpie
// that didn't read args made of it, line the one it is, "" when it can't be
// written (why).
type argHook struct {
	name, event, matcher string
	bare, line, why      string
}

// hookArgs sets x's command to the whole line the hook hm runs, raw its
// command as written: false when hm's args can't be in one, and why. A hook
// with no args is left as it is.
func (r *hookRead) hookArgs(x *Hook, hm map[string]any, raw, bundle string, wrap func(string) string) (string, bool) {
	if _, ok := hm["args"]; !ok {
		return "", true
	}
	line, why := hookLine(hm, raw, bundle)
	if line != "" && wrap != nil {
		line = wrap(line)
	}
	r.args = append(r.args, argHook{name: x.Name, event: x.Event, matcher: x.Matcher, bare: x.Command, line: line, why: why})
	x.Command = line
	return why, why == ""
}

// hookLine is the command line of a hook with args, its command and each of
// them one word, the plugin's folders resolved in both. It is "" and why
// when they can't be written so.
func hookLine(hm map[string]any, raw, bundle string) (line, why string) {
	args, ok := hookArgList(hm)
	if !ok {
		return "", "its args aren't a list of texts, and without them its command would run as something else"
	}
	sub := pluginSub(bundle)
	words := make([]string, 0, 1+len(args))
	for i, s := range append([]string{raw}, args...) {
		w, ok := hookWord(sub(pluginEnvRefs(s, bundle)), i == 0)
		if !ok {
			if cmdOS != "windows" {
				return "", "a command line can't hold one of its args"
			}
			return "", "its args can't be written as one command line that every shell on Windows reads alike"
		}
		words = append(words, w)
	}
	return strings.Join(words, " "), ""
}

// hookArgList is a hook's args: false when they aren't a list of texts.
func hookArgList(hm map[string]any) ([]string, bool) {
	list, ok := hm["args"].([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, v := range list {
		s, ok := v.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

var (
	plainWord = lazyre.New(`^[A-Za-z0-9_./:@%+,-]+$`)
	// a hook's line on Windows is read by Git Bash, PowerShell or cmd,
	// which agree on little more than this
	plainWordWindows = lazyre.New(`^[A-Za-z0-9_-]+$`)
	plainExeWindows  = lazyre.New(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
)

// hookWord is s as one word of a command line, which no shell reads anything
// in; false when it can't be. command is whether it is the program.
func hookWord(s string, command bool) (string, bool) {
	if strings.ContainsRune(s, 0) || command && strings.TrimSpace(s) == "" {
		return "", false
	}
	if cmdOS != "windows" {
		if plainWord.MatchString(s) {
			return s, true
		}
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'", true
	}
	if command {
		// PowerShell takes a quoted first word as a text to print
		return s, plainExeWindows.MatchString(s)
	}
	if plainWordWindows.MatchString(s) {
		return s, true
	}
	// in double quotes: a variable of each shell, an escape, and what
	// PowerShell reads as a double quote too
	if strings.ContainsAny(s, "\"%$`!\r\n\u201c\u201d\u201e") || strings.Contains(s, `\\`) || strings.HasSuffix(s, `\`) {
		return "", false
	}
	return `"` + s + `"`, true
}

// hookText is what a hook of an agent's file runs, for the page: its
// command, and its args as a shell would be given them.
func hookText(hm map[string]any) string {
	cmd, _ := hm["command"].(string)
	args, _ := hookArgList(hm)
	if strings.TrimSpace(cmd) == "" || len(args) == 0 {
		return cmd
	}
	for _, a := range args {
		if !plainWord.MatchString(a) {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		cmd += " " + a
	}
	return cmd
}

// ---- the plugins installed -----------------------------------------------------

// pluginHooks is what the files of an installed plugin say of its hooks, of
// what Claude Code alone runs of it, and of what isn't carried.
type pluginHooks struct {
	args []argHook
	// commands are those of every hook in them
	commands []string
	claude   []ClaudePart
	left     []PluginLeft
}

// pluginHooksRead keeps them by the plugin's folder and the files installed
// in it (nativeToken): load reads them, and that is often.
var pluginHooksRead sync.Map

func hooksOfPlugin(b *Plugin) (pluginHooks, bool) {
	if b.Pending {
		return pluginHooks{}, false // not fetched here yet
	}
	dir := pluginDir(b.Name)
	key := dir + "\x00" + nativeToken(b)
	if v, ok := pluginHooksRead.Load(key); ok {
		return v.(pluginHooks), true
	}
	pl, err := readPlugin(dir, b.Name, b.Name, nil)
	if err != nil {
		return pluginHooks{}, false // read again the next time
	}
	r := pluginHooks{args: pl.hookArgs, claude: pl.claude, left: pl.left}
	for _, h := range pl.hooks {
		r.commands = append(r.commands, h.Command)
	}
	pluginHooksRead.Store(key, r)
	return r, true
}

// wholeTo is whether agent id reads the plugin's own files as Claude Code
// does. Codex runs a hook's command without its args, so a plugin that has
// such a hook goes to it in parts, the args in the hook's command.
func (b *Plugin) wholeTo(id string) bool {
	if id != "codex" {
		return true
	}
	r, ok := hooksOfPlugin(b)
	return ok && len(r.args) == 0
}

// readsStdin are the programs that run what is on their stdin when they are
// given nothing else.
var readsStdin = []string{"sh", "bash", "zsh", "dash", "ksh", "fish", "ash", "pwsh", "powershell", "cmd", "node", "bun", "deno", "python",
	"python3", "py", "ruby", "perl", "php", "osascript", "lua", "tclsh"}

// healHookArgs gives the hooks of the plugins installed by a magpie that
// left a hook's args out their whole command, from the plugin's own files.
// One whose args can't be in a command line goes, and so does a bare shell
// or interpreter those files don't have: a marketplace's own entry named it,
// with the args only an update of the plugin reads again.
func (l *Library) healHookArgs() {
	var gone []string
	for _, b := range l.Plugins {
		var hooks []*Hook
		for _, h := range l.Hooks {
			if h != nil && h.Bundle == b.Name && slices.Contains(b.Hooks, h.Name) {
				hooks = append(hooks, h)
			}
		}
		if len(hooks) == 0 {
			continue
		}
		r, ok := hooksOfPlugin(b)
		if !ok {
			continue
		}
		drop := func(h *Hook, why string) {
			_, ev, own := strings.Cut(h.Event, ":")
			if !own {
				ev = h.Event
			}
			gone = append(gone, h.Name)
			b.Hooks = slices.DeleteFunc(slices.Clone(b.Hooks), func(n string) bool { return n == h.Name })
			b.Left = append(slices.Clone(b.Left), PluginLeft{What: ev + " hook", Why: why})
		}
		done, used := map[*Hook]bool{}, make([]bool, len(r.args))
		// by its name, and for one given another by its event
		for _, same := range []func(*Hook, argHook) bool{
			func(h *Hook, a argHook) bool { return h.Name == a.name },
			func(h *Hook, a argHook) bool { return h.Event == a.event && h.Matcher == a.matcher },
		} {
			for i, a := range r.args {
				for _, h := range hooks {
					if used[i] || done[h] || h.Command != a.bare || !same(h, a) {
						continue
					}
					used[i], done[h] = true, true
					if a.line == "" {
						drop(h, a.why)
					} else {
						h.Command = a.line
					}
				}
			}
		}
		for _, h := range hooks {
			exe := h.Command[strings.LastIndexAny(h.Command, `/\`)+1:]
			exe = strings.TrimSuffix(strings.ToLower(exe), ".exe")
			if !done[h] && !strings.ContainsAny(h.Command, " \t\n") && slices.Contains(readsStdin, exe) && !slices.Contains(r.commands, h.Command) {
				drop(h, "magpie kept its command without its args: update the plugin to have it back")
			}
		}
	}
	if len(gone) > 0 {
		l.Hooks = slices.DeleteFunc(l.Hooks, func(h *Hook) bool { return h != nil && slices.Contains(gone, h.Name) })
		l.dropProjectHooks(gone)
	}
}
