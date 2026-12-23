package skillscan

import (
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// This file tells a download that is run from one that is read: what a
// `curl … |` ends in, through the programs that only pass it on (`base64
// -d`, `tee`), and whether an interpreter there has code of its own.

var (
	fetchCommand = lazyre.Gated(`(?i)\b(curl|wget)\b`)
	pipeToShell  = lazyre.Gated(`(?i)\b(curl|wget)\b[^|\n]*\|\s*(sudo\s+)?(-\S+\s+)*(ba|z|da|k|fi)?sh\b`)
	// a program run from an address in place of its code: `bash -c "$(curl
	// …)"`, `eval "$(curl …)"`, `source <(curl …)`. curl's name
	// alone in `…` is prose ("Bash `curl` commands"): it downloads nothing
	shellOfFetch = lazyre.Gated("(?i)\\b((ba|z|da|k|a|fi)?sh|python[0-9.]*|node|perl|ruby|php|bun)\\s+(-\\S+\\s+)*[\"'\\\\]*(\\$\\(|`)\\s*(sudo\\s+)?(curl|wget)\\b[^`)]" +
		"|\\beval\\s+[\"'\\\\]*(\\$\\(|`)\\s*(sudo\\s+)?(curl|wget)\\b[^`)]" +
		`|<\(\s*(sudo\s+)?(curl|wget)\b`)
	// code of its own that runs what it reads
	runsStdin = lazyre.Gated("\\b(exec|eval|execSync|popen|Popen|instance_eval|class_eval|runInThisContext|runInNewContext|new\\s+Function)\\s*\\(" +
		`|\bsystem\s*\(\s*[^)\s]` +
		`|\b(eval|exec|system)\s+(<|STDIN\b|\$stdin\b|ARGF\b|gets\b|join\b|do\b|\$_)` +
		"|\\$\\(\\s*cat\\s*-?\\s*\\)|`\\s*cat\\s*-?\\s*`")

	shellName  = lazyre.Gated(`^((ba|z|da|k|a|fi|c|tc)?sh|pwsh|powershell|\$\{?shell\}?)$`)
	pythonName = lazyre.Gated(`^(python|pypy)[0-9.]*$`)
	assignment = lazyre.Gated(`^[A-Za-z_]\w*=`)
)

// interp is how an interpreter's short options read.
type interp struct {
	own   string // followed by its code, a module or a script
	takes string // followed by a value: the rest of the word, or the next
	rest  string // followed by a value in the same word only
	sub   bool   // has commands: `run`, whose script may be `-`
}

var (
	pythonArgs  = interp{own: "cm", takes: "WX"}
	interpreter = map[string]interp{
		"node":      {own: "epc", takes: "rC"},
		"tsx":       {own: "ep", takes: "r"},
		"ts-node":   {own: "ep", takes: "rPO"},
		"perl":      {own: "eE", takes: "I", rest: "MmixFCDd"},
		"ruby":      {own: "e", takes: "IrEC", rest: "xWKTFi"},
		"php":       {own: "rRfF", takes: "dcz"},
		"lua":       {own: "e", takes: "l"},
		"osascript": {own: "e", takes: "ls"},
		"rscript":   {own: "e"},
		"bun":       {own: "ep", takes: "rc", sub: true},
		"deno":      {takes: "cL", sub: true},
	}
	// long options with code or a script after them, and those with a value
	longOwn = wordSet(`--eval --print --check --run --file --process-code --test`)
	// `--title x` and `--title=x` are the same
	longTakes = wordSet(`--require --import --loader --experimental-loader --conditions --env-file --title
		--input-type --preload --cwd --config --define --import-map --lock --ext --cert --location --seed
		--encoding --php-ini --check-hash-based-pycs`)
	// modules of python's that run what they read
	stdinModules = wordSet(`code asyncio IPython ptpython bpython`)
	// what an interpreter calls its standard input
	stdinNames = wordSet(`- /dev/stdin /dev/fd/0 /proc/self/fd/0`)
	// programs whose output is what they read, whole, changed or in part
	passesOn = wordSet(`base64 base32 gunzip gzip zcat gzcat xz unxz xzcat bzip2 bunzip2 bzcat zstd zstdcat uncompress
		funzip bsdtar tar tee cat tac rev sed gsed awk gawk mawk grep egrep fgrep rg head tail tr cut sort uniq xxd od
		openssl gpg jq yq iconv dos2unix envsubst pv sponge uudecode strings`)
	// programs that run the one named after them, by the short options of
	// theirs that take a value
	runsNext = map[string]string{
		"sudo": "ugCcDhpRrTtU", "doas": "uC", "env": "uSC", "exec": "a", "command": "", "nohup": "", "time": "fo",
		"nice": "n", "ionice": "cnp", "timeout": "ks", "stdbuf": "ioe", "setsid": "", "busybox": "", "npx": "p", "bunx": "",
	}
)

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// goesOnMost is how many lines a command is read over.
const goesOnMost = 12

// wholeCommand is line l, the n-th (from 1), with the lines its command
// goes on to: after a `\` at its end (PowerShell's "`"), or a `|`. A
// table's rows end with one too, and begin with one.
func wholeCommand(n int, l string, at func(int) string) string {
	if !fetchCommand.MatchString(l) && !strings.Contains(l, "64") {
		return l
	}
	for j := n; j < n+goesOnMost; j++ {
		t := strings.TrimRight(l, " \t\r")
		next := strings.TrimSpace(at(j))
		switch {
		case strings.HasSuffix(t, `\`), strings.HasSuffix(t, " `"):
			t = t[:len(t)-1]
		case strings.HasSuffix(t, "|") && next != "" && next[0] != '|' && !tableRow(l):
		default:
			return l
		}
		l = t + " " + next
	}
	return l
}

// commandBefore is the lines before the n-th whose command goes on to it.
func commandBefore(n int, at func(int) string) string {
	s := ""
	for j := n - 2; j >= max(0, n-goesOnMost); j-- {
		t := strings.TrimRight(at(j), " \t\r")
		if !strings.HasSuffix(t, `\`) && (!strings.HasSuffix(t, "|") || tableRow(t)) {
			break
		}
		s = t[:len(t)-1] + " " + s
	}
	return s
}

func tableRow(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "|") }

// fetchRuns is a line that downloads code and runs it in one go.
func fetchRuns(l string) bool {
	return pipedToCode(l) >= 0 || shellOfFetch.MatchString(l) || psOfFetch.MatchString(l) || winFetch.MatchString(l)
}

// pipeWindow is how far after a download its pipe is looked for past
// quotes; the first `|` of all is looked for in the whole line.
const pipeWindow = 2 << 10

// pipedToCode is where on l a download is piped into a shell or an
// interpreter that runs it, or -1. `curl … | python3 -m json.tool` or
// `| node -e '…'` has its own code and reads the download as data.
func pipedToCode(l string) int {
	if m := pipeToShell.FindStringIndex(l); m != nil {
		return m[0]
	}
	if !strings.Contains(l, "|") {
		return -1
	}
	if !tableRow(l) {
		if m := fetchPiped.FindStringIndex(l); m != nil {
			return m[0]
		}
	}
	p := pipedOn(l)
	ms := fetchCommand.FindAllStringIndex(l, -1)
	for i, m := range ms {
		raw := strings.IndexByte(l[m[1]:], '|')
		if raw < 0 {
			return -1
		}
		raw += m[1]
		if i+1 < len(ms) && raw > ms[i+1][0] {
			continue // the next one's pipe
		}
		if p.runsAt(raw + 1) {
			return m[0]
		}
		// the first may be in a quoted header or body, or a quote may be
		// an apostrophe: both are tried
		if q := nextPipe(l[m[1]:min(len(l), m[1]+pipeWindow)], true); q >= 0 && p.runsAt(m[1]+q+1) {
			return m[0]
		}
	}
	return -1
}

// piped is a line whose pipelines are followed, each part of one once: a
// line may be a megabyte of minified script.
type piped struct {
	l string
	// through is whether a pipeline is followed past the programs that
	// pass on what they read
	through bool
	read    map[int]bool // the parts looked at, by where they start
	stdin   int          // where the last runsStdin on l is, when asked
	asked   bool
}

func pipedOn(l string) *piped {
	return &piped{l: l, through: !tableRow(l), read: map[int]bool{}, stdin: -1}
}

// runsAt is whether the pipeline that goes on at l[at:] runs what is piped
// into it.
func (p *piped) runsAt(at int) bool {
	for !p.read[at] {
		p.read[at] = true
		name, args := commandOf(strings.TrimPrefix(p.l[at:], "&"))
		in, ok := interpreter[name]
		if !ok && pythonName.MatchString(name) {
			in, ok = pythonArgs, true
		}
		switch {
		case shellName.MatchString(name), stdinNames[name]:
			return true
		case name == "source" || name == ".":
			w, _, given := nextWord(args)
			return stdinNames[w] || !given && name == "source" // fish's
		case ok && (p.stdinRunAfter(len(p.l)-len(args)) || in.runsPiped(args)):
			return true
		case !ok && !passesOn[name]:
			return false
		}
		next := nextPipe(args, false)
		if !p.through || next < 0 {
			return false
		}
		at = len(p.l) - len(args) + next + 1
	}
	return false
}

// stdinRunAfter is whether code at or after l[at:] runs what it reads.
func (p *piped) stdinRunAfter(at int) bool {
	if !p.asked {
		p.asked = true
		if ms := runsStdin.FindAllStringIndex(p.l, -1); len(ms) > 0 {
			p.stdin = ms[len(ms)-1][0]
		}
	}
	return p.stdin >= at
}

// commandOf is the program s runs, by its name alone, and what follows
// it: `sudo -E /usr/bin/python3.12 -u` is python3.12, with " -u".
func commandOf(s string) (name, args string) {
	runner, takes, value := "", "", false
	for {
		s = strings.TrimLeft(s, " \t({")
		if strings.HasPrefix(s, `"$`) || strings.HasPrefix(s, `"/`) {
			s = s[1:]
		}
		end := strings.IndexAny(s, " \t\r\n\"'`;|&<>(),")
		if end < 0 {
			end = len(s)
		}
		// in a string of JSON or a script, `node\"` and `node\n` end it too
		if i := strings.IndexByte(s[:end], '\\'); i > 0 && (i == end-1 || isProgram(s[:i])) {
			end = i
		}
		w := s[:end]
		if w == "" {
			return "", s
		}
		s = s[end:]
		switch {
		case value:
			value = false
			continue
		case assignment.MatchString(w):
			continue
		case runner != "" && len(w) > 1 && w[0] == '-':
			value = w[1] != '-' && strings.IndexByte(takes, w[len(w)-1]) >= 0
			continue
		case runner == "timeout" && w[0] >= '0' && w[0] <= '9':
			continue
		}
		name = strings.ToLower(w[strings.LastIndexAny(w, `/\`)+1:])
		name = strings.TrimSuffix(name, ".exe")
		if t, ok := runsNext[name]; ok {
			runner, takes = name, t
			continue
		}
		return name, s
	}
}

// isProgram is whether w is the name of one that runs or passes on what
// is piped into it.
func isProgram(w string) bool {
	w = strings.ToLower(w)
	_, in := interpreter[w]
	return in || shellName.MatchString(w) || pythonName.MatchString(w) || passesOn[w]
}

// runsPiped is whether an interpreter given args runs what is piped into
// it, having no code of its own.
func (in interp) runsPiped(args string) bool {
	value, module := false, false
	for {
		w, rest, ok := nextWord(args)
		if !ok {
			return true
		}
		args = rest
		switch {
		case module:
			return stdinModules[w]
		case value:
			value = false
		case stdinNames[w]:
			return true
		case w == "--", in.sub && w == "run":
		case strings.HasPrefix(w, "--"):
			name, _, given := strings.Cut(w, "=")
			if longOwn[name] {
				return false
			}
			value = !given && longTakes[name]
		case w[0] == '-':
		cluster:
			for i := 1; i < len(w); i++ {
				last := i == len(w)-1
				switch c := w[i]; {
				case c == 'm' && in.own == pythonArgs.own:
					if !last {
						return stdinModules[w[i+1:]]
					}
					module = true
				case strings.IndexByte(in.own, c) >= 0:
					return false
				case strings.IndexByte(in.takes, c) >= 0:
					value = last
					break cluster
				case strings.IndexByte(in.rest, c) >= 0:
					break cluster
				}
			}
		default:
			return in.sub && w == "repl"
		}
	}
}

// nextWord is the first word of a command's arguments s and what follows
// it, past what it redirects (`2>/dev/null`); false when the command ends
// before one: at a `|`, a `;`, a comment, or the quote that ends the
// string the command is in.
func nextWord(s string) (w, rest string, ok bool) {
	target := false
	for {
		t := strings.TrimLeft(s, " \t\r")
		spaced := len(t) < len(s) || target
		s = t
		if s == "" || strings.IndexByte("|;)\n#", s[0]) >= 0 || strings.HasPrefix(s, `\n`) {
			return "", s, false
		}
		if s[0] == '&' && !strings.HasPrefix(s, "&>") {
			return "", s, false
		}
		if n := len(s) - len(strings.TrimLeft(s, "0123456789")); n < len(s) && (s[n] == '<' || s[n] == '>') || s[0] == '&' {
			s = strings.TrimLeft(s[n:], "<>&")
			target = true
			continue
		}
		switch q := quoteAt(s); {
		case q > 0:
			end := closing(s, q)
			if !spaced || end < 0 {
				return "", s, false
			}
			w, s = s[q:end], s[end+q:]
			if w == "" {
				w = `""`
			}
		case s == `\`:
			return "", s, false
		default:
			end := strings.IndexAny(s, " \t\r\n\"'`;|&<>)")
			if end < 0 {
				end = len(s)
			}
			if end == 0 {
				return "", s, false
			}
			w, s = s[:end], s[end:]
			// `\"` ends the word as `"` does
			if len(w) > 1 && s != "" && quoteAt(w[len(w)-1:]+s) == 2 {
				w, s = w[:len(w)-1], `\`+s
			}
		}
		if !target {
			return w, s, true
		}
		target = false
	}
}

// quoteAt is the length of the quote s begins with, `"` or `\"`, or 0.
func quoteAt(s string) int {
	n := 0
	if strings.HasPrefix(s, `\`) {
		n = 1
	}
	if len(s) > n && strings.IndexByte("\"'`", s[n]) >= 0 {
		return n + 1
	}
	return 0
}

// closing is where the quote s begins with, q long, is closed, or -1.
func closing(s string, q int) int {
	if q == 2 {
		if j := strings.Index(s[2:], s[:2]); j >= 0 {
			return 2 + j
		}
		return -1
	}
	for i := 1; i < len(s); i++ {
		if s[i] == s[0] {
			return i
		}
		if s[i] == '\\' && s[0] != '\'' {
			i++
		}
	}
	return -1
}

// nextPipe is where s, the rest of a command, is piped on, or -1: past
// what it quotes, and only when past is set past a `;` or `&&`.
func nextPipe(s string, past bool) int {
	open := [256]bool{} // quotes that nothing after closes
	for i := 0; i < len(s); i++ {
		if q := quoteAt(s[i:]); q > 0 {
			c := s[i+q-1]
			if q == 2 {
				c |= 0x80
			}
			if !open[c] {
				if end := closing(s[i:], q); end >= 0 {
					i += end + q - 1
					continue
				}
				open[c] = true
			}
			i += q - 1
			continue
		}
		switch s[i] {
		case '|':
			if i+1 < len(s) && s[i+1] == '|' {
				if !past {
					return -1
				}
				i++
				continue
			}
			return i
		case ';', '\n':
			if !past {
				return -1
			}
		case '&':
			redirects := i > 0 && (s[i-1] == '>' || s[i-1] == '<') || i+1 < len(s) && s[i+1] == '>'
			if !past && !redirects {
				return -1
			}
		}
	}
	return -1
}
