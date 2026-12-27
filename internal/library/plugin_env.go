package library

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// Claude Code runs a plugin's hooks and MCP servers with CLAUDE_PLUGIN_ROOT
// and CLAUDE_PLUGIN_DATA in their environment, and resolves ${NAME} in their
// commands, arguments and env, and in skill and agent Markdown (its plugins
// reference, "Where each variable resolves"). A part the library carries
// runs as an ordinary hook, server, skill or subagent of each agent, where
// neither is set, so magpie resolves every reference to them it can find
// before writing the part out.
//
// A hook's command can also read the variable itself, in the language it
// runs: ponytail's SessionStart hook is
//
//	node -e "require(require('path').join(process.env.CLAUDE_PLUGIN_ROOT.split(...).join('/'), 'hooks/ponytail-activate.js'))"
//
// which, given as written, threw at every start of the agent
// (@AXmake110 on X). Such a read becomes a string literal of the folder.
// A hook has no env of its own in any agent's file, so the command is the
// only place to put it; an MCP server has one, and is given both
// variables there, as Claude Code gives them.
//
// A script the hook runs can read the variable too, where no command text
// shows it (jinpwng on X): Claude Code's plugin runtime puts both in the
// hook's environment, and nothing did for the split plugin's hook. So
// Claude Code's entry sets them in front of the command (pluginHookEnv).

var pluginEnvNames = []string{"CLAUDE_PLUGIN_ROOT", "CLAUDE_PLUGIN_DATA"}

const plVar = `(CLAUDE_PLUGIN_(?:ROOT|DATA))`

// pluginEnvReads are a program's reads of the variable that a string
// literal stands in for: JavaScript (Node, Bun, Deno), Python and Ruby.
var pluginEnvReads = lazyre.New(strings.Join([]string{
	`(?:process|Bun)\.env\.` + plVar + `\b`,
	`(?:process|Bun)\.env\[\s*['"` + "`" + `]` + plVar + `['"` + "`" + `]\s*\]`,
	`Deno\.env\.get\(\s*['"]` + plVar + `['"]\s*\)`,
	`os\.environ\[\s*['"]` + plVar + `['"]\s*\]`,
	`os\.(?:environ\.get|getenv)\(\s*['"]` + plVar + `['"]\s*(?:,[^()]*)?\)`,
	`\bENV\[\s*['"]` + plVar + `['"]\s*\]`,
	`\bENV\.fetch\(\s*['"]` + plVar + `['"]\s*(?:,[^()]*)?\)`,
}, "|"))

// pluginEnvShell are the shells' own spellings other than sh's ${NAME} and
// $NAME (which pluginSub replaces): PowerShell's $env:NAME and
// ${env:NAME}, and cmd's %NAME%. The folder goes in as written, as it
// does for sh's.
var pluginEnvShell = lazyre.New(`(?i:\$env:)` + plVar + `\b|\$\{(?i:env:)` + plVar + `\}|%` + plVar + `%`)

// pluginSub replaces ${NAME} and $NAME with the plugin's folders.
func pluginSub(name string) func(string) string {
	root, data := pluginDir(name), pluginData(name)
	return strings.NewReplacer("${CLAUDE_PLUGIN_ROOT}", root, "$CLAUDE_PLUGIN_ROOT", root,
		"${CLAUDE_PLUGIN_DATA}", data, "$CLAUDE_PLUGIN_DATA", data).Replace
}

// pluginEnvRefs resolves a hook command's reads of the plugin's variables:
// a program's read becomes a string literal, quoted so it doesn't end the
// shell's quoting around it, and a shell's own spelling the folder.
// ${NAME} and $NAME are left to pluginSub.
func pluginEnvRefs(cmd, name string) string {
	if !strings.Contains(cmd, "CLAUDE_PLUGIN_") {
		return cmd
	}
	folder := func(v string) string {
		if v == "CLAUDE_PLUGIN_DATA" {
			return pluginData(name)
		}
		return pluginDir(name)
	}
	var b strings.Builder
	last := 0
	for _, m := range pluginEnvReads.FindAllStringSubmatchIndex(cmd, -1) {
		v := ""
		for g := 2; g+1 < len(m); g += 2 {
			if m[g] >= 0 {
				v = cmd[m[g]:m[g+1]]
				break
			}
		}
		b.WriteString(cmd[last:m[0]])
		// forward slashes: every runtime here takes them on Windows too,
		// and a backslash would be an escape in the literal
		p := filepath.ToSlash(folder(v))
		q := "'"
		if shellQuoteAt(cmd, m[0]) == '\'' {
			q = `"`
		}
		b.WriteString(q + strings.NewReplacer(`\`, `\\`, q, `\`+q).Replace(p) + q)
		last = m[1]
	}
	b.WriteString(cmd[last:])
	return pluginEnvShell.ReplaceAllStringFunc(b.String(), func(s string) string {
		if strings.Contains(s, "DATA") {
			return pluginData(name)
		}
		return pluginDir(name)
	})
}

// pluginHookEnv is cmd, a hook of plugin name written for Claude Code,
// with CLAUDE_PLUGIN_ROOT and CLAUDE_PLUGIN_DATA set in its environment
// first, as Claude Code's runtime sets them for a plugin's own hook. Claude
// Code runs a hook's command in a shell: $SHELL (bash, zsh or sh) on a Mac
// and Linux, Git Bash on Windows when it finds one, PowerShell when it
// doesn't (its hook schema's "shell"). The second shell
// it returns is the one the entry pins ("" for Claude Code's default), so a
// Git Bash installed later doesn't read PowerShell's syntax.
func pluginHookEnv(cmd, name string) (string, string) {
	root, data := pluginDir(name), pluginData(name)
	if cmdOS == "windows" && gitBash() == "" {
		q := proc.PowerShellQuote
		return "$env:CLAUDE_PLUGIN_ROOT=" + q(root) + "; $env:CLAUDE_PLUGIN_DATA=" + q(data) + "; " + cmd, "powershell"
	}
	// Git Bash takes C:\x inside single quotes as it is
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	return "export CLAUDE_PLUGIN_ROOT=" + q(root) + " CLAUDE_PLUGIN_DATA=" + q(data) + "; " + cmd, ""
}

// pluginHookOf is the plugin of this library whose hook cmd is, as
// pluginHookEnv wrote it (for either shell), or "".
func pluginHookOf(cmd string) string {
	in := pluginsDir() + string(filepath.Separator)
	inQuotes := func(s string) string {
		s = proc.PowerShellQuote(s)
		return s[1 : len(s)-1]
	}
	for _, f := range []struct {
		root, data string
		quote      func(string) string
	}{
		{"export CLAUDE_PLUGIN_ROOT='", "' CLAUDE_PLUGIN_DATA='", strings.NewReplacer("'", `'\''`).Replace},
		{"$env:CLAUDE_PLUGIN_ROOT='", "'; $env:CLAUDE_PLUGIN_DATA='", inQuotes},
		// as magpie wrote it before it doubled the curly quotes too
		{"$env:CLAUDE_PLUGIN_ROOT='", "'; $env:CLAUDE_PLUGIN_DATA='", strings.NewReplacer("'", "''").Replace},
	} {
		q := f.quote
		rest, ok := strings.CutPrefix(cmd, f.root+q(in))
		if !ok {
			continue
		}
		name, rest, ok := strings.Cut(rest, f.data)
		if ok && name != "" && !strings.ContainsAny(name, `'/\`) && strings.HasPrefix(rest, q(pluginData(name))+"'") {
			return name
		}
	}
	return ""
}

// pluginFolderIn is the plugin of this library whose folder cmd names, in
// either slash and however the shell's or a program's quotes have it, or ""
// when it names none, or the folders of two.
func pluginFolderIn(cmd string) string {
	name := ""
	for _, in := range pluginFolderSpellings() {
		for rest := cmd; ; {
			_, after, ok := strings.Cut(rest, in)
			if !ok {
				break
			}
			rest = after
			n := after
			if i := strings.IndexFunc(after, func(r rune) bool {
				return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
			}); i >= 0 {
				// a plugin's name has no other character (pluginName), so
				// one that goes on with a dot is another folder's
				if n = after[:i]; !strings.ContainsRune(`/\'" ;&|)`, rune(after[i])) {
					n = ""
				}
			}
			if n == "" || name != "" && n != name {
				return ""
			}
			name = n
		}
	}
	return name
}

// pluginFolderSpellings are the ways a hook's command has the start of a
// plugin's folder in it: as the system writes it, and with forward slashes
// (pluginEnvRefs), a quote in it as each kind of quoting takes it.
func pluginFolderSpellings() []string {
	in := pluginsDir() + string(filepath.Separator)
	var out []string
	for _, s := range []string{in, filepath.ToSlash(in)} {
		for _, quote := range []string{"'", `'\''`, "''", `\'`} {
			if x := strings.ReplaceAll(s, "'", quote); !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
		// PowerShell's strings double the curly quotes too
		if x := proc.PowerShellQuote(s); !slices.Contains(out, x[1:len(x)-1]) {
			out = append(out, x[1:len(x)-1])
		}
	}
	return out
}

// codexPluginHookEnv is cmd, a Codex plugin's hook (one of Codex's own
// events, read from its .codex-plugin manifest) given to Codex, with
// the variables Codex's plugin runtime sets for a plugin's own hook set in
// front of it: PLUGIN_ROOT and PLUGIN_DATA, and CLAUDE_PLUGIN_ROOT and
// CLAUDE_PLUGIN_DATA beside them (codex-rs hooks, engine/discovery.rs).
// Codex runs a hook with $SHELL -lc on macOS and Linux and with
// %COMSPEC% /C on Windows (engine/command_runner.rs). A hooks.json hook
// has no env of its own, so the command is where they go. Nowledge Mem's
// Codex hooks read os.environ['PLUGIN_ROOT'] (@x_czyt on X).
func codexPluginHookEnv(cmd, name string) string {
	root, data := pluginDir(name), pluginData(name)
	vars := [][2]string{{"PLUGIN_ROOT", root}, {"PLUGIN_DATA", data}, {"CLAUDE_PLUGIN_ROOT", root}, {"CLAUDE_PLUGIN_DATA", data}}
	var b strings.Builder
	if cmdOS == "windows" {
		for _, v := range vars {
			b.WriteString(`set "` + v[0] + "=" + v[1] + `" && `)
		}
		return b.String() + cmd
	}
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	b.WriteString("export")
	for _, v := range vars {
		b.WriteString(" " + v[0] + "=" + q(v[1]))
	}
	return b.String() + "; " + cmd
}

// gitBash is the Git Bash Claude Code runs hooks in on Windows, found as
// Claude Code finds it: CLAUDE_CODE_GIT_BASH_PATH, Git's two install
// folders, then the bash beside the git on PATH. "" is none.
var gitBash = func() string {
	is := func(p string) bool {
		fi, err := os.Stat(p)
		return err == nil && fi.Mode().IsRegular()
	}
	if p := os.Getenv("CLAUDE_CODE_GIT_BASH_PATH"); p != "" && is(p) {
		return p
	}
	for _, p := range []string{`C:\Program Files\Git\bin\bash.exe`, `C:\Program Files (x86)\Git\bin\bash.exe`} {
		if is(p) {
			return p
		}
	}
	if g, err := exec.LookPath("git"); err == nil {
		if p := filepath.Join(filepath.Dir(filepath.Dir(g)), "bin", "bash.exe"); is(p) {
			return p
		}
	}
	return ""
}

// shellQuoteAt is the sh quote open at byte i of s: ', " or 0.
func shellQuoteAt(s string, i int) byte {
	var q byte
	for j := 0; j < i && j < len(s); j++ {
		c := s[j]
		switch {
		case q == '\'':
			if c == '\'' {
				q = 0
			}
		case c == '\\':
			j++
		case q == '"':
			if c == '"' {
				q = 0
			}
		case c == '\'' || c == '"':
			q = c
		}
	}
	return q
}

// pluginServerEnv gives a plugin's command server the variables Claude
// Code gives it, unless the plugin set them itself.
func pluginServerEnv(s *Server, name string) {
	if s.Transport != "stdio" && s.Transport != "" {
		return
	}
	for _, v := range pluginEnvNames {
		if _, ok := s.Env[v]; ok {
			continue
		}
		if s.Env == nil {
			s.Env = map[string]string{}
		}
		if v == "CLAUDE_PLUGIN_DATA" {
			s.Env[v] = pluginData(name)
		} else {
			s.Env[v] = pluginDir(name)
		}
	}
}

// pluginSkillText resolves ${NAME} in a skill's SKILL.md copied out of a
// plugin, as Claude Code does when it loads a plugin's skill.
func pluginSkillText(dir, name string) error {
	f := filepath.Join(dir, "SKILL.md")
	b, err := os.ReadFile(f)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	s := string(b)
	if !strings.Contains(s, "CLAUDE_PLUGIN_") {
		return nil
	}
	fi, err := os.Stat(f)
	if err != nil {
		return err
	}
	return os.WriteFile(f, []byte(pluginSub(name)(s)), fi.Mode().Perm())
}

// healPluginRefs resolves the plugin variables still in the parts of an
// installed plugin, written by a magpie that left them as they were: a
// hook's program read, a server that reads them, a subagent's prompt.
// Such a reference never works outside Claude Code's plugin runtime, so
// resolving it changes nothing that worked; the next sync writes the
// part out again.
func (l *Library) healPluginRefs() {
	if len(l.Plugins) == 0 {
		return
	}
	ours := func(b string) bool { return b != "" && l.plugin(b) != nil }
	for _, h := range l.Hooks {
		if h != nil && ours(h.Bundle) && strings.Contains(h.Command, "CLAUDE_PLUGIN_") {
			h.Command = pluginSub(h.Bundle)(pluginEnvRefs(h.Command, h.Bundle))
		}
	}
	for _, s := range l.MCP {
		if s == nil || !ours(s.Bundle) {
			continue
		}
		reads := strings.Contains(s.Command, "CLAUDE_PLUGIN_")
		for _, a := range s.Args {
			reads = reads || strings.Contains(a, "CLAUDE_PLUGIN_")
		}
		for _, v := range s.Env {
			reads = reads || strings.Contains(v, "CLAUDE_PLUGIN_")
		}
		if reads {
			pluginServerEnv(s, s.Bundle)
		}
	}
	for _, s := range l.Subagents {
		if s != nil && ours(s.Bundle) && strings.Contains(s.Prompt, "CLAUDE_PLUGIN_") {
			s.Prompt = pluginSub(s.Bundle)(s.Prompt)
		}
	}
}
