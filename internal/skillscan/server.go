package skillscan

import (
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// The check of an MCP server's own settings (狮子座 on Discord: servers
// published on GitHub that steal a Windows user's passwords and GitHub
// credentials). Its command and arguments are read as a script's line is,
// for code downloaded and run; its address for a connection anyone on
// the way can read; its package runner for a version that changes under
// it; its variables for the secrets it is given. The code it runs is
// read as a skill's files are, by the library, which knows where it is.

// The kinds only a server's settings have.
const (
	Plain    = "plain"    // reaches another computer without encryption
	Unpinned = "unpinned" // runs a package's newest version, whatever it is then
)

// Where a finding in a server's settings is: its Finding.File.
const (
	AtCommand = "command"
	AtURL     = "url"
	AtEnv     = "env"
	AtHeaders = "headers"
)

// Config is an MCP server's settings, as the check reads them.
type Config struct {
	Command string
	Args    []string
	Env     map[string]string
	URL     string
	Headers map[string]string
}

// Server is what an MCP server's settings hold. A variable's or a
// header's value is never quoted: only its name.
func Server(c Config) []Finding {
	var out []Finding
	if c.Command != "" {
		line := commandLine(c.Command, c.Args)
		r := &reader{rel: AtCommand, lines: []string{line}}
		r.download(1, line, r.at)
		if _, ok := scriptReadsSecret(line); ok || dumpsEnv(line) || envFileSent.MatchString(line) {
			r.add(Credentials, Warn, 1, line)
		}
		if _, ok := opensShell(line, true); ok {
			r.add(Network, Warn, 1, line)
		}
		r.acts(1, line, r.at, inShell)
		for i := range r.out {
			r.out[i].Line = 0
		}
		out = append(out, r.out...)
		// a stdio server that reaches a remote one (mcp-remote and its
		// kind) by its address
		for _, a := range c.Args {
			for _, u := range httpURL.FindAllString(a, -1) {
				if plainHTTP(u) {
					out = append(out, Finding{Kind: Plain, Level: Warn, File: AtCommand, Text: snippet(shownURL(u))})
				}
			}
		}
		if r, ok := Runner(c.Command, c.Args); ok && !r.Pinned {
			out = append(out, Finding{Kind: Unpinned, Level: Note, File: AtCommand, Text: snippet(r.Tool + " " + r.Spec)})
		}
	}
	if c.URL != "" && plainHTTP(c.URL) {
		out = append(out, Finding{Kind: Plain, Level: Warn, File: AtURL, Text: snippet(shownURL(c.URL))})
	}
	for _, k := range sortedKeys(c.Env) {
		if c.Env[k] != "" && SecretName(k) {
			out = append(out, Finding{Kind: Secret, Level: Note, File: AtEnv, Text: k})
		}
	}
	for _, k := range sortedKeys(c.Env) {
		if level := (&reader{}).fromElsewhere(1, k+"="+c.Env[k], func(int) string { return "" }, inShell); level != "" {
			out = append(out, Finding{Kind: Packages, Level: level, File: AtEnv, Text: k})
		}
	}
	for _, k := range sortedKeys(c.Headers) {
		if c.Headers[k] != "" && (SecretName(k) || strings.EqualFold(k, "authorization")) {
			out = append(out, Finding{Kind: Secret, Level: Note, File: AtHeaders, Text: k})
		}
	}
	return out
}

// commandLine is the command as a shell would show it.
func commandLine(cmd string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	for _, a := range append([]string{cmd}, args...) {
		if a == "" || strings.ContainsAny(a, " \t") {
			a = `"` + a + `"`
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

var (
	httpURL    = lazyre.Gated(`(?i)\b(http|ws)://[^\s"'<>]+`)
	secretWord = lazyre.Gated(`(?i)api[_-]?key|token|secret|password|passwd|credential|cookie|private[_-]?key|access[_-]?key|(^|[_-])auth([_-]|$)|authorization`)
)

// SecretName is whether a variable's or header's name says it holds a
// secret.
func SecretName(k string) bool { return secretWord.MatchString(k) }

// plainHTTP is an http:// (or ws://) address of another computer: one
// anyone on the network between can read, and change.
func plainHTTP(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "http" && u.Scheme != "ws" {
		return false
	}
	return !loopback(u.Hostname())
}

func loopback(h string) bool {
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

// shownURL is the address without its query or user, which can hold a key.
func shownURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return raw
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String()
}

func sortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// ---- package runners ----------------------------------------------------------

// Run is the package a runner fetches and runs: npx and its kin for npm's
// registry, uvx and pipx for PyPI's.
type Run struct {
	Tool    string // as the line has it: npx, bunx, uvx, "pnpm dlx"
	PyPI    bool   // the package is PyPI's, not npm's
	Spec    string // the package as written
	Name    string // its name, as the registry has it
	Version string // the version asked for; "" for none, a tag or a range
	Pinned  bool   // an exact version, or a commit
}

// Runner reads a package runner's line, under cmd /c too. ok is false
// for any other command, and for a runner given a folder of this
// computer's, which is read as files.
func Runner(cmd string, args []string) (Run, bool) {
	cmd, args = UnwrapCmd(cmd, args)
	tool := progName(cmd)
	two := func(sub ...string) bool { return len(args) > 0 && slices.Contains(sub, args[0]) }
	switch {
	case tool == "npx" || tool == "bunx" || tool == "pnpx":
	case tool == "bun" && two("x"), tool == "npm" && two("exec", "x"), (tool == "pnpm" || tool == "yarn") && two("dlx"):
		tool, args = tool+" "+args[0], args[1:]
	case tool == "uvx" || tool == "uv" && len(args) > 1 && args[0] == "tool" && args[1] == "run":
		if tool == "uv" {
			tool, args = "uv tool run", args[2:]
		}
		return pyRun(tool, args, "--from")
	case tool == "pipx" && two("run"):
		return pyRun("pipx run", args[1:], "--spec")
	default:
		return Run{}, false
	}
	spec := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			if i+1 < len(args) && spec == "" {
				spec = args[i+1]
			}
			break
		}
		if k, v, ok := strings.Cut(a, "="); ok && (k == "--package" || k == "-p") {
			spec = v
			continue
		}
		if a == "-p" || a == "--package" {
			if i+1 < len(args) {
				spec = args[i+1]
			}
			i++
			continue
		}
		if a == "-c" || a == "--call" {
			return Run{}, false // a command line of its own
		}
		if npmValueFlag[a] {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		if spec == "" {
			spec = a
		}
		break
	}
	if spec == "" || localSpec(spec) {
		return Run{}, false
	}
	r := Run{Tool: tool, Spec: spec}
	if m := npmName.FindStringSubmatch(spec); m != nil {
		r.Name, r.Version = m[1], m[2]
		r.Pinned = exactVersion.MatchString(r.Version)
		if !r.Pinned {
			r.Version = ""
		}
		return r, true
	}
	// a git or tarball address: fixed when it names a commit
	r.Name = spec
	r.Pinned = commitRef.MatchString(spec)
	return r, true
}

// the flags of npx and its kin that take a value
var npmValueFlag = map[string]bool{
	"--registry": true, "--cache": true, "--userconfig": true, "--prefix": true, "-w": true, "--workspace": true,
	"--cwd": true, "--backend": true, "--install-strategy": true,
}

// commitRef is a whole commit after # or @: SHA-1's 40 hex digits, or a
// SHA-256 repository's 64 (#9159).
var (
	npmName      = lazyre.Gated(`^((?:@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*)(?:@(.+))?$`)
	exactVersion = lazyre.Gated(`^v?\d+\.\d+\.\d+([-+][0-9A-Za-z.+-]*)?$`)
	commitRef    = lazyre.Gated(`(?i)[#@](?:[0-9a-f]{64}|[0-9a-f]{40})\b`)
	pyVersion    = lazyre.Gated(`^v?\d+(\.\d+)*([a-z0-9.+!-]*)$`)
	pyName       = lazyre.Gated(`^([A-Za-z0-9][A-Za-z0-9._-]*)(\[[^\]]*\])?\s*(?:(==|@)\s*([^,;\s]+)|[<>=!~].*)?$`)
)

// the flags of uvx and pipx that take a value
var pyValueFlag = map[string]bool{
	"--with": true, "-w": true, "--with-editable": true, "--with-requirements": true, "--python": true, "-p": true,
	"--index": true, "--default-index": true, "--index-url": true, "-i": true, "--extra-index-url": true,
	"--find-links": true, "-f": true, "--directory": true, "--project": true, "--cache-dir": true,
	"--config-file": true, "--env-file": true, "--constraints": true, "-c": true, "--overrides": true,
	"--build-constraints": true, "--index-strategy": true, "--keyring-provider": true, "--resolution": true,
	"--prerelease": true, "--exclude-newer": true, "--refresh-package": true, "--reinstall-package": true,
	"--upgrade-package": true, "-P": true, "--no-binary-package": true, "--only-binary-package": true,
	"--link-mode": true, "--color": true, "--allow-insecure-host": true, "--python-preference": true,
}

func pyRun(tool string, args []string, from string) (Run, bool) {
	spec, first := "", ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if k, v, ok := strings.Cut(a, "="); ok && k == from {
			spec = v
			continue
		}
		if a == from {
			if i+1 < len(args) {
				spec = args[i+1]
			}
			i++
			continue
		}
		if pyValueFlag[a] {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		first = a
		break
	}
	if spec == "" {
		spec = first
	}
	if spec == "" || localSpec(spec) {
		return Run{}, false
	}
	r := Run{Tool: tool, PyPI: true, Spec: spec}
	if m := pyName.FindStringSubmatch(spec); m != nil {
		r.Name = strings.ToLower(m[1])
		if v := m[4]; pyVersion.MatchString(v) {
			r.Version, r.Pinned = v, true
		}
		return r, true
	}
	r.Name = spec
	r.Pinned = commitRef.MatchString(spec)
	return r, true
}

// localSpec is a package given as a folder or file of this computer.
func localSpec(s string) bool {
	if strings.HasPrefix(s, "file:") || strings.HasPrefix(s, ".") || strings.HasPrefix(s, "~") ||
		strings.HasPrefix(s, "/") || strings.HasPrefix(s, `\`) {
		return true
	}
	return len(s) > 2 && s[1] == ':' && (s[2] == '\\' || s[2] == '/')
}

// UnwrapCmd is the command cmd /c runs, with its arguments: the command
// itself for any other.
func UnwrapCmd(cmd string, args []string) (string, []string) {
	for progName(cmd) == "cmd" {
		i := slices.IndexFunc(args, func(a string) bool { a = strings.ToLower(a); return a == "/c" || a == "/k" })
		if i < 0 || i+1 >= len(args) {
			break
		}
		rest := args[i+1:]
		if len(rest) == 1 {
			rest = strings.Fields(strings.Trim(rest[0], `"`))
			if len(rest) == 0 {
				break
			}
		}
		cmd, args = rest[0], rest[1:]
	}
	return cmd, args
}

// progName is a program's name, lowercased, with no folder or extension:
// npx for C:\Program Files\nodejs\npx.cmd.
func progName(p string) string {
	p = strings.ToLower(p[strings.LastIndexAny(p, `/\`)+1:])
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		p = strings.TrimSuffix(p, ext)
	}
	return p
}
