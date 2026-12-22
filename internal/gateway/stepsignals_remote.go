package gateway

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// Reads that go through another shell: ssh's remote command, cmd.exe's /c
// line and a PowerShell -Command script, as an agent probing a Windows
// computer over ssh sends them (Pluviophile on Discord: dir, Get-ChildItem
// and a program's --version, each failing on a path that isn't there).
// Each is read conservatively: whatever this can't tell only looks counts
// as a run, as before.

// sshRemote is the command ssh runs on the other computer, the words
// after its options and host joined as ssh joins them; false when there is
// none (a login) or an option could run something here (ProxyCommand,
// LocalCommand) or isn't known.
func sshRemote(args []string) (string, bool) {
	const (
		flags  = "46AaCgKkqTtvXxYnf"
		values = "bcEeFIiJlmopS"
	)
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		o := args[0][1:]
		args = args[1:]
		if o == "-" {
			break
		}
		if o == "" {
			return "", false
		}
		for i := 0; i < len(o); i++ {
			c := o[i]
			if strings.IndexByte(flags, c) >= 0 {
				continue
			}
			if strings.IndexByte(values, c) < 0 {
				return "", false
			}
			v := o[i+1:]
			if v == "" {
				if len(args) == 0 {
					return "", false
				}
				v, args = args[0], args[1:]
			}
			if c == 'o' && !sshQuietOption(v) {
				return "", false
			}
			break
		}
	}
	// the host, then the command; an option after the host is ssh's too
	if len(args) < 2 || strings.HasPrefix(args[1], "-") {
		return "", false
	}
	return strings.Join(args[1:], " "), true
}

// sshQuietOption: a -o setting that runs nothing on this computer.
func sshQuietOption(v string) bool {
	key, _, _ := strings.Cut(strings.TrimSpace(v), "=")
	key, _, _ = strings.Cut(key, " ")
	return slices.Contains([]string{
		"batchmode", "connecttimeout", "connectionattempts", "stricthostkeychecking",
		"userknownhostsfile", "globalknownhostsfile", "loglevel", "serveraliveinterval",
		"serveralivecountmax", "tcpkeepalive", "port", "user", "hostname", "identityfile",
		"identitiesonly", "passwordauthentication", "pubkeyauthentication",
		"kbdinteractiveauthentication", "preferredauthentications", "numberofpasswordprompts",
		"requesttty", "compression", "addressfamily", "checkhostip", "hashknownhosts",
		"updatehostkeys", "visualhostkey",
	}, strings.ToLower(key))
}

// cmdSlashC is the line cmd.exe runs for /c after its other switches;
// false for /k (it stays open) or no /c.
func cmdSlashC(args []string) (string, bool) {
	for i, a := range args {
		switch l := strings.ToLower(a); {
		case l == "/c":
			line := strings.Join(args[i+1:], " ")
			return line, strings.TrimSpace(line) != ""
		case l == "/d" || l == "/q" || l == "/s" || l == "/a" || l == "/u" ||
			strings.HasPrefix(l, "/e:") || strings.HasPrefix(l, "/f:") || strings.HasPrefix(l, "/v:"):
		default:
			return "", false
		}
	}
	return "", false
}

// cmdReads are cmd.exe's commands and programs that only look.
var cmdReads = []string{"dir", "type", "where", "echo", "echo.", "findstr", "tree", "ver",
	"whoami", "hostname", "cd", "chdir", "more", "tasklist", "systeminfo"}

// cmdLineRetrieval is whether every command of a cmd.exe line only looks:
// a redirect, a block or an escape keeps its output a signal.
func cmdLineRetrieval(line string, depth int) bool {
	line = strings.TrimSpace(line)
	if depth > maxCommandDepth || len(line) > maxRetrievalBytes {
		return false
	}
	// cmd /c drops the line's first and last quote
	if len(line) >= 2 && line[0] == '"' && line[len(line)-1] == '"' {
		line = line[1 : len(line)-1]
	}
	line = dropQuietRedirects(line)
	var segs []string
	var cur strings.Builder
	quoted := false
	for _, c := range line {
		switch {
		case c == '"':
			quoted = !quoted
			cur.WriteRune(c)
		case !quoted && (c == '&' || c == '|' || c == '\n' || c == '\r'):
			segs = append(segs, cur.String())
			cur.Reset()
		case !quoted && strings.ContainsRune("<>()^", c):
			return false
		default:
			cur.WriteRune(c)
		}
	}
	segs = append(segs, cur.String())
	n := 0
	for _, s := range segs {
		w := cmdWords(s)
		if len(w) == 0 {
			continue
		}
		n++
		if !cmdRetrieval(w, depth) {
			return false
		}
	}
	return n > 0
}

// cmdWords is a cmd.exe command's words, split at spaces outside double
// quotes, the quotes dropped.
func cmdWords(s string) []string {
	var out []string
	var w strings.Builder
	in, quoted := false, false
	for _, c := range s {
		switch {
		case c == '"':
			quoted, in = !quoted, true
		case !quoted && (c == ' ' || c == '\t'):
			if in {
				out = append(out, w.String())
				w.Reset()
				in = false
			}
		default:
			w.WriteRune(c)
			in = true
		}
	}
	if in {
		out = append(out, w.String())
	}
	return out
}

func cmdRetrieval(words []string, depth int) bool {
	program := strings.ToLower(strings.TrimPrefix(words[0], "@"))
	if i := strings.LastIndexAny(program, `\/`); i >= 0 {
		program = program[i+1:]
	}
	program = strings.TrimSuffix(strings.TrimSuffix(program, ".exe"), ".com")
	args := words[1:]
	switch program {
	case "cmd":
		line, ok := cmdSlashC(args)
		return ok && cmdLineRetrieval(line, depth+1)
	case "powershell", "pwsh":
		script, ok := psCommand(args)
		return ok && psRetrieval(script, depth+1)
	case "set":
		return !slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "=") })
	}
	if slices.Contains(cmdReads, program) {
		return true
	}
	return len(args) == 1 && helpFlag(args[0])
}

// quietRedirect is a redirect that writes no file: errors onto the
// output, or either to nowhere.
var quietRedirect = lazyre.New(`(?i)([0-9*]?>&1|[0-9*]?>\s*(?:\$null|nul))([\s;|&"']|$)`)

func dropQuietRedirects(s string) string { return quietRedirect.ReplaceAllString(s, " ${2}") }

// helpFlag: a program asked only what it is or how it is used.
func helpFlag(a string) bool {
	return a == "--help" || a == "--version" || a == "/?"
}

// psCommand is the script of powershell -Command after its other
// switches; false for -File, -EncodedCommand or one it doesn't know.
func psCommand(args []string) (string, bool) {
	for i := 0; i < len(args); i++ {
		switch o := strings.ToLower(args[i]); o {
		case "-noprofile", "-nop", "-noninteractive", "-noni", "-nologo", "-sta", "-mta":
		case "-executionpolicy", "-ep", "-ex", "-exec", "-outputformat", "-of", "-inputformat", "-if",
			"-windowstyle", "-w", "-workingdirectory", "-wd":
			i++
		default:
			if len(o) < 2 || !strings.HasPrefix("-command", o) {
				return "", false
			}
			script := strings.Join(args[i+1:], " ")
			return script, strings.TrimSpace(script) != ""
		}
	}
	return "", false
}

// psReads are PowerShell's cmdlets and aliases that only look; none of
// them writes a file or runs one.
var psReads = []string{
	"get-content", "gc", "cat", "type", "get-childitem", "gci", "ls", "dir", "get-item", "gi",
	"get-itemproperty", "gp", "test-path", "resolve-path", "rvpa", "split-path", "join-path",
	"select-object", "select", "select-string", "sls", "write-host", "write-output", "echo",
	"out-string", "out-host", "measure-object", "measure", "sort-object", "sort", "where-object",
	"where", "format-list", "fl", "format-table", "ft", "format-wide", "fw", "get-command", "gcm",
	"get-location", "gl", "pwd", "set-location", "sl", "cd", "get-process", "gps", "ps",
	"get-service", "gsv", "get-filehash", "get-date", "get-psdrive", "get-host",
}

// psPreludes are the settings a script sets before it reads, to what.
var (
	psPreludes  = []string{"[console]::outputencoding", "[console]::inputencoding", "$outputencoding", "$progresspreference", "$erroractionpreference", "$warningpreference"}
	psStatic    = lazyre.New(`^\[[a-z0-9_.]+\]::[a-z0-9_]+$`)
	psSplitter  = strings.NewReplacer("&&", ";", "||", ";", "|", ";", "\n", ";", "\r", ";", `"`, " ", "'", " ", "&", " & ", "=", " = ")
	psCallsOnly = []string{".exe", ".cmd", ".bat", ".com"}
)

// psRetrieval is whether every statement of a PowerShell script only
// looks. Its quotes aren't read: a script passed through ssh and cmd.exe
// keeps few of them as written. So any parenthesis, brace, backtick or
// redirect but 2>&1 is a run, and a statement is a read cmdlet with any
// arguments, a setting from psPreludes, a variable, or a program asked
// only --help or --version.
func psRetrieval(script string, depth int) bool {
	if depth > maxCommandDepth || len(script) > maxRetrievalBytes {
		return false
	}
	s := dropQuietRedirects(script)
	if strings.ContainsAny(s, "`(){}<>") || strings.Contains(s, "--%") {
		return false
	}
	n := 0
	for _, st := range strings.Split(psSplitter.Replace(s), ";") {
		w := strings.Fields(st)
		if len(w) == 0 {
			continue
		}
		n++
		if !psStatement(w) {
			return false
		}
	}
	return n > 0
}

func psStatement(w []string) bool {
	if slices.Contains(w[1:], "&") {
		return false
	}
	first := strings.ToLower(w[0])
	switch {
	case first == "&":
		// & C:\Program Files\x\x.exe --help: the words before the flag are
		// one path, which names a program
		if len(w) < 3 || !helpFlag(strings.ToLower(w[len(w)-1])) {
			return false
		}
		p := strings.ToLower(strings.Join(w[1:len(w)-1], " "))
		return !strings.HasPrefix(p, "-") && (len(w) == 3 || slices.ContainsFunc(psCallsOnly, func(ext string) bool { return strings.HasSuffix(p, ext) }))
	case len(w) == 3 && w[1] == "=":
		v := strings.ToLower(w[2])
		return slices.Contains(psPreludes, first) &&
			(psStatic.MatchString(v) || slices.Contains([]string{"silentlycontinue", "stop", "continue", "ignore"}, v))
	case slices.Contains(psReads, first):
		return true
	case len(w) == 1 && strings.HasPrefix(first, "$"):
		return true
	}
	return len(w) == 2 && helpFlag(strings.ToLower(w[1]))
}
