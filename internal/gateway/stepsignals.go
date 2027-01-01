package gateway

// A turn's tool results, read for a sign that the model the turn is on is
// stuck: the same failure twice, a critical one, or a failure while the
// agent has gone a long way into the turn without changing a file. The
// patterns, the retrieval exemption, the failure fingerprint and the
// score are ported from NVIDIA's Switchyard (Apache-2.0, at 435d3b9:
// crates/libsy/src/algorithms/util/tool_signals.rs and stage.rs; see
// THIRD_PARTY_NOTICES), whose stage router moves an agent's step up to
// its capable model on them. magpie reads them only to move a turn up its
// smart group's ladder (stepUp); nothing is asked of a model for it.

import (
	"encoding/json"
	"math"
	"path"
	"slices"
	"strings"
)

const (
	sevSoft     = 0.3
	sevHard     = 0.7
	sevCritical = 1.0
	// stepWindow is how many of the turn's latest tool results and calls
	// are looked at: an error stays a signal for a few steps, not one
	stepWindow = 3
	// stallDepth is how many messages into the turn going without a
	// change to a file is a stall rather than finding its way
	stallDepth = 8
	// stepScoreGain, stepUnit, stepProduction and stepCleanProduction
	// weigh the score as Switchyard's stage router does (SCORE_GAIN,
	// SIGNAL_UNIT, PRODUCTION_WEIGHT, CLEAN_PRODUCTION_WEIGHT)
	stepScoreGain       = 5.0
	stepUnit            = 0.10
	stepProduction      = 1.5
	stepCleanProduction = 1.2
	// stepThreshold is the score over which the signals are sure enough
	// (Switchyard's default confidence threshold, 0.5): one hard error
	// alone scores 0.46 and stays, an error in a stall 0.61 to 0.76
	stepThreshold = 0.5
)

// errorPatterns are what a tool's output says when it failed, lowercased:
// any of a pattern's words fires it.
var errorPatterns = []struct {
	name  string
	sev   float64
	words []string
}{
	{"oom", sevCritical, []string{"out of memory", "memoryerror", "cannot allocate memory"}},
	// "actively refused" is Windows' refusal as a Go or .NET program says
	// it there ("No connection could be made because the target machine
	// actively refused it", WSAECONNREFUSED); Python and Node name theirs
	{"connection_refused", sevHard, []string{"connection refused", "connectionrefusederror", "econnrefused", "actively refused"}},
	{"traceback", sevHard, []string{"traceback (most recent call last)"}},
	{"import_error", sevHard, []string{"modulenotfounderror:", "importerror:", "no module named "}},
	{"cmd_not_found", sevHard, []string{"command not found", "/usr/bin/env: "}},
	{"assertion", sevHard, []string{"assertionerror"}},
	{"value_error", sevHard, []string{"valueerror:"}},
	{"syntax_error", sevHard, []string{"syntaxerror:"}},
	{"timeout", sevHard, []string{"timed out", "timeouterror", "timeout expired", "deadline exceeded"}},
	// "file does not exist" is Claude Code's Read; a read is exempt (missingFile)
	{"no_such_file", sevHard, []string{"filenotfounderror:", "no such file or directory", "file does not exist"}},
	{"exit_nonzero", sevSoft, []string{"returned non-zero"}},
}

// Tool names by what a call does, lowercased; an MCP tool's is the part
// after its server's (mcp__server__tool).
var (
	writeTools    = []string{"write", "create_file", "new_file", "write_file"}
	editTools     = []string{"edit", "multiedit", "notebookedit", "str_replace", "str_replace_based_edit_tool", "apply_patch", "text_editor", "patch"}
	editorTools   = []string{"str_replace_based_edit_tool", "text_editor"} // command "view" only reads
	readToolNames = []string{"read", "view", "read_file", "search_files", "glob", "grep", "find", "ls"}
	planTools     = []string{"todowrite", "todo_write", "todo", "update_plan", "todo_list"}
	shellTools    = []string{"bash", "shell_command", "shell", "local_shell_call", "terminal", "exec_command", "exec", "powershell"}
)

// What a shell command does, lowercased: writing goes before editing, and
// either before reading.
var (
	shellWrites = []string{"cat >", "cat >>", "echo >", "echo >>", "tee ", "printf >", "printf >>", "> /", ">> /", "<< 'eof'", "<<eof", "<<'eof'", "<< eof"}
	pyWrites    = []string{"write_text(", "writelines(", ".write("}
	jsWrites    = []string{"writefilesync(", "writefile(", "appendfilesync(", "appendfile("}
	shellEdits  = []string{"sed -i", "sed --in-place", "awk -i inplace", "awk 'inplace=1'", "perl -i", "perl -p -i", "perl -pi"}
	shellReads  = []string{"cat /", "cat ./", "cat ../", "grep ", "ls ", "ls -", "find ", "head ", "tail ", "wc ", "diff ", "which ", "ps ", "df ", "du ", "stat ", "file ", "less ", "more "}
	readProgs   = []string{"cat", "rg", "nl", "jq", "pwd", "tree", "sed", "grep", "ls", "find", "head", "tail", "wc", "diff", "which", "ps", "df", "du", "stat", "file", "less", "more", "readlink", "realpath", "basename", "dirname", "printenv"}
	gitReads    = []string{"status", "diff", "log", "show", "show-ref", "rev-parse", "ls-files", "ls-remote", "ls-tree", "grep", "blame", "merge-base", "check-ignore", "tag"}
)

// callEffect is what a tool call does.
type callEffect int

const (
	effectOther callEffect = iota // a command whose effect isn't known: a build, a test run
	effectWrite
	effectEdit
	effectRead
	effectPlan
)

// turnSteps is what a turn's tool calls and results say so far.
type turnSteps struct {
	Severity float64  // the worst failure among the latest results
	Patterns []string // what it was, its pattern names
	Repeated bool     // one failure came back among the latest results
	Depth    int      // messages since the turn began, its own included
	// Written: the latest calls wrote or edited a file (production)
	Written float64
	Reads   bool // the latest calls read or planned
	Results int  // tool results the turn has
}

// stepsOf reads the turn a request is in, from where it began (turnBegun).
// It runs on each request of a turn held on its easy rule, so only the
// latest calls and results are read: their arguments parsed, their text
// matched, a long text by its head and tail (stepText).
func stepsOf(req *Request, at turnAt) turnSteps {
	var out turnSteps
	if req == nil || at.msg >= len(req.Messages) {
		return out
	}
	var calls, results []*Part
	byID := map[string]*Part{}
	for n := at.msg; n < len(req.Messages); n++ {
		m := req.Messages[n]
		parts := m.Parts
		if n == at.msg {
			parts = parts[min(at.part, len(parts)):]
		}
		for i := range parts {
			p := &parts[i]
			switch {
			case p.Kind == ToolCall && m.Role == "assistant":
				calls = append(calls, p)
				if p.ID != "" {
					byID[p.ID] = p
				}
			case p.Kind == ToolResult:
				results = append(results, p)
			}
		}
	}
	out.Depth = len(req.Messages) - at.msg
	out.Results = len(results)
	// the latest results, newest first, until the window is full: a read's
	// result holds its place but is no failure (its output is the file),
	// unless the read itself failed, and a missing file never is (reads of
	// one are as common where a task goes well)
	type result struct {
		text string
		err  bool
	}
	var window []result
	for i := len(results) - 1; i >= 0 && len(window) < stepWindow; i-- {
		r := results[i]
		text := stepText(r.Text)
		if c := byID[r.CallID]; c != nil && r.CallID != "" {
			if name, cmd, ok := callNamed(c); ok && retrievalCall(name, cmd) &&
				(missingFile(text) || !r.IsError && !shellFailed(text)) {
				if text != "" {
					window = append(window, result{})
				}
				continue
			}
		}
		if text != "" || r.IsError {
			window = append(window, result{text, r.IsError})
		}
	}
	var seen []string
	for i := len(window) - 1; i >= 0; i-- {
		r := window[i]
		sev, pats := classifyToolText(r.text)
		if r.err {
			sev = max(sev, sevHard) // a failure the agent marked is at least hard
		}
		if sev > out.Severity {
			out.Severity, out.Patterns = sev, pats
		}
		if f, ok := failurePrint(r.text, sev, pats, r.err); ok {
			out.Repeated = out.Repeated || slices.Contains(seen, f)
			seen = append(seen, f)
		}
	}
	var made, ops int
	for _, c := range calls[max(0, len(calls)-stepWindow):] {
		kind := effectOther
		if name, cmd, ok := callNamed(c); ok {
			kind = effectOf(name, cmd)
			if retrievalCall(name, cmd) {
				kind = effectRead
			}
		}
		switch kind {
		case effectWrite, effectEdit:
			made++
			ops++
		case effectRead, effectPlan:
			ops++
			out.Reads = true
		}
	}
	if ops > 0 {
		out.Written = float64(made) / float64(ops)
	}
	return out
}

// callNamed is a call's tool name, lowercased, an MCP tool's without its
// server's (mcp__server__tool), and its command field; false for Codex's
// exec of JavaScript (input, no command), which is code, not a shell.
func callNamed(c *Part) (string, any, bool) {
	name := strings.ToLower(c.Name)
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		if _, tool, ok := strings.Cut(rest, "__"); ok && tool != "" {
			name = tool
		}
	}
	args := stepArgs(c.Args)
	if name == "exec" && args["command"] == nil && args["cmd"] == nil && args["input"] != nil {
		return name, nil, false
	}
	return name, commandOf(args), true
}

// stepTextMax bounds what of a tool's output is matched: its head, where
// a traceback begins, and its tail, where a command says how it ended.
const stepTextMax = 64 << 10

func stepText(t string) string {
	if len(t) <= stepTextMax {
		return t
	}
	h := stepTextMax / 2
	return strings.ToValidUTF8(t[:h], "") + "\n" + strings.ToValidUTF8(t[len(t)-h:], "")
}

// score is Switchyard's stage score: a failure, and a stall deep in the
// turn with no file changed, lean up; changing files leans down.
func (s turnSteps) score() float64 {
	deep := s.Depth >= stallDepth && s.Written == 0 // spinning or exploring: one of them
	raw := s.Severity / sevHard
	if deep {
		raw++
	}
	raw -= stepProduction * s.Written
	if s.Written > 0 && s.Severity == 0 {
		raw -= stepCleanProduction
	}
	return math.Tanh(stepScoreGain * stepUnit * raw)
}

// settled is whether the turn's latest tool rounds show its plan being
// carried out: enough results to judge by, files written or edited among
// the latest calls, and nothing failing among the latest results, which
// Switchyard's score leans down on (clean production). Reads alone say
// nothing either way: a hard turn often reads before it changes anything.
func (s turnSteps) settled() bool {
	return s.Results >= stepWindow && s.Severity == 0 && s.Written > 0 && s.score() < -stepThreshold
}

// stuck is why the turn should move up, or "": the same failure twice
// ("repeated"), one no retry gets past on the same model ("critical"), or
// a failure deep in a turn that changes nothing ("stalled").
func (s turnSteps) stuck() string {
	switch {
	case s.Repeated:
		return "repeated"
	case s.Severity >= sevCritical:
		return "critical"
	case s.score() > stepThreshold:
		return "stalled"
	}
	return ""
}

// stepArgs is a call's arguments as an object; Responses sends them as a
// JSON string.
func stepArgs(raw json.RawMessage) map[string]any {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	if s, ok := v.(string); ok {
		if json.Unmarshal([]byte(s), &v) != nil {
			return nil
		}
	}
	m, _ := v.(map[string]any)
	return m
}

// commandOf is a call's command field, a line or argv words: agents name
// it command, cmd or input.
func commandOf(args map[string]any) any {
	for _, k := range []string{"command", "cmd", "input"} {
		if v, ok := args[k]; ok {
			return v
		}
	}
	return nil
}

// commandText is a command field as one lowercased line.
func commandText(v any) string {
	switch c := v.(type) {
	case string:
		return strings.ToLower(c)
	case []any:
		var w []string
		for _, x := range c {
			if s, ok := x.(string); ok {
				w = append(w, s)
			}
		}
		return strings.ToLower(strings.Join(w, " "))
	}
	return ""
}

// effectOf is what a call does, by its tool's name and, for a shell, its
// command.
func effectOf(name string, cmd any) callEffect {
	switch {
	case slices.Contains(writeTools, name):
		return effectWrite
	case slices.Contains(editorTools, name) && isView(cmd):
		return effectRead
	case slices.Contains(editTools, name):
		return effectEdit
	case slices.Contains(readToolNames, name):
		return effectRead
	case slices.Contains(planTools, name):
		return effectPlan
	}
	c := commandText(cmd)
	if !slices.Contains(shellTools, name) || c == "" {
		return effectOther
	}
	switch {
	case containsAny(c, shellWrites) || shellWrite(c),
		strings.Contains(c, "python") && containsAny(c, pyWrites),
		runsProgram(c, "node") && containsAny(c, jsWrites):
		return effectWrite
	case containsAny(c, shellEdits) || shellEdit(c) || runsProgram(c, "patch") || runsProgram(c, "apply_patch"):
		return effectEdit
	case containsAny(c, shellReads) || shellRead(c):
		return effectRead
	}
	return effectOther
}

func isView(cmd any) bool {
	s, ok := cmd.(string)
	return ok && strings.EqualFold(s, "view")
}

func containsAny(s string, subs []string) bool {
	return slices.ContainsFunc(subs, func(x string) bool { return strings.Contains(s, x) })
}

// retrievalCall is whether a call's output is what it read: a read tool,
// an editor's view, or a shell command every part of which only looks
// (a PowerShell tool's script is read as psRetrieval reads one).
func retrievalCall(name string, cmd any) bool {
	if slices.Contains(readToolNames, name) || slices.Contains(editorTools, name) && isView(cmd) {
		return true
	}
	if name == "powershell" {
		c, ok := cmd.(string)
		return ok && psRetrieval(c, 0)
	}
	if !slices.Contains(shellTools, name) {
		return false
	}
	switch c := cmd.(type) {
	case string:
		return shellRetrieval(c, 0)
	case []any:
		var w []string
		size := 0
		for _, x := range c {
			s, ok := x.(string)
			if !ok {
				return false
			}
			size += len(s) + 1
			w = append(w, s)
		}
		return size <= maxRetrievalBytes && retrievalCommand(w, 0)
	}
	return false
}

const (
	maxRetrievalBytes = 16 << 10
	maxCommandDepth   = 20
)

// quotedRunes calls f with each unescaped rune of a command, its byte
// index and the quote it is in (0 for none).
func quotedRunes(command string, f func(i int, c rune, quote rune)) {
	var quote rune
	escaped := false
	for i, c := range command {
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		around := quote
		if quote == c {
			quote = 0
		} else if quote == 0 && (c == '\'' || c == '"') {
			quote = c
		}
		f(i, c, around)
	}
}

// shellSegments splits a command line at its unquoted separators.
func shellSegments(command string) []string {
	var out []string
	start := 0
	cut := func(end int) {
		if s := strings.TrimSpace(command[start:end]); s != "" {
			out = append(out, s)
		}
		start = end + 1
	}
	quotedRunes(command, func(i int, c, quote rune) {
		if quote == 0 && (c == '\n' || c == ';' || c == '|' || c == '&') {
			cut(i)
		}
	})
	cut(len(command))
	return out
}

// shellSplit is a segment's words as a POSIX shell reads them; false for
// an unclosed quote or a trailing backslash.
func shellSplit(s string) ([]string, bool) {
	var out []string
	var w strings.Builder
	in, quote, escaped := false, rune(0), false
	for _, c := range s {
		switch {
		case escaped:
			w.WriteRune(c)
			escaped, in = false, true
		case quote == '\'':
			if c == '\'' {
				quote = 0
			} else {
				w.WriteRune(c)
			}
		case quote == '"':
			switch c {
			case '"':
				quote = 0
			case '\\':
				escaped = true
			default:
				w.WriteRune(c)
			}
		case c == '\\':
			escaped, in = true, true
		case c == '\'' || c == '"':
			quote, in = c, true
		case c == ' ' || c == '\t' || c == '\n':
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
	if quote != 0 || escaped {
		return nil, false
	}
	if in {
		out = append(out, w.String())
	}
	return out, true
}

// shellRetrieval is whether every part of a command line only looks:
// substitutions and redirects keep their output a signal.
func shellRetrieval(command string, depth int) bool {
	if len(command) > maxRetrievalBytes {
		return false
	}
	bad := false
	quotedRunes(command, func(_ int, c, quote rune) {
		if quote != '\'' && (c == '$' || c == '`') || quote == 0 && strings.ContainsRune("<>(){}#", c) {
			bad = true
		}
	})
	if bad {
		return false
	}
	segs := shellSegments(command)
	if len(segs) == 0 {
		return false
	}
	for _, s := range segs {
		w, ok := shellSplit(s)
		if !ok || !retrievalCommand(w, depth) {
			return false
		}
	}
	return true
}

func shortFlag(word string, flags string) bool {
	return strings.HasPrefix(word, "-") && !strings.HasPrefix(word, "--") && strings.ContainsAny(word, flags)
}

func skipOptions(args []string, takesValue []string) []string {
	for len(args) > 0 {
		o := args[0]
		if !strings.HasPrefix(o, "-") || o == "-" {
			break
		}
		args = args[1:]
		if o == "--" {
			break
		}
		if slices.Contains(takesValue, o) && len(args) > 0 {
			args = args[1:]
		}
	}
	return args
}

func skipAssignments(words []string) []string {
	for len(words) > 0 {
		name, _, ok := strings.Cut(words[0], "=")
		if !ok || name == "" || !(name[0] == '_' || name[0] >= 'a' && name[0] <= 'z' || name[0] >= 'A' && name[0] <= 'Z') ||
			strings.IndexFunc(name, func(c rune) bool {
				return !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9')
			}) >= 0 {
			break
		}
		words = words[1:]
	}
	return words
}

// wrapperArgs are the command words after a launcher's options, false
// for a program that launches none (env -S splits a line of its own).
func wrapperArgs(program string, args []string) ([]string, bool) {
	var opts []string
	switch program {
	case "sudo":
		opts = []string{"-u", "-g", "-h", "-p", "-C", "-T", "--user", "--group", "--host"}
	case "env":
		if slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--split-string") || shortFlag(a, "S") }) {
			return nil, false
		}
		opts = []string{"-u", "--unset", "-C", "--chdir"}
	case "command", "nohup":
	case "exec":
		opts = []string{"-a"}
	case "time":
		opts = []string{"-f", "--format", "-o", "--output"}
	case "timeout":
		opts = []string{"-s", "--signal", "-k", "--kill-after"}
	case "xargs":
		opts = []string{"-n", "--max-args", "-P", "--max-procs", "-I", "--replace", "-d", "--delimiter", "-L", "--max-lines", "-s", "--max-chars"}
	default:
		return nil, false
	}
	rest := skipOptions(args, opts)
	if program == "timeout" && len(rest) > 0 {
		rest = rest[1:]
	}
	return rest, true
}

// retrievalCommand is whether one command's words only look.
func retrievalCommand(words []string, depth int) bool {
	if depth > maxCommandDepth {
		return false
	}
	words = skipAssignments(words)
	if len(words) == 0 {
		return false
	}
	program, args := words[0], words[1:]
	// the standard bin folders hold the real programs; any other path
	// (./test) names a script
	for _, dir := range []string{"/bin/", "/sbin/", "/usr/bin/", "/usr/sbin/", "/usr/local/bin/", "/opt/homebrew/bin/"} {
		if p, ok := strings.CutPrefix(program, dir); ok {
			program = p
			break
		}
	}
	if rest, ok := wrapperArgs(program, args); ok {
		return program == "env" && len(rest) == 0 || retrievalCommand(rest, depth+1)
	}
	switch program {
	case "bash", "sh", "dash", "zsh", "ksh":
		return len(args) >= 2 && shortFlag(args[0], "c") && shellRetrieval(args[1], depth+1)
	case "git":
		return gitRetrieval(args)
	case "ssh":
		remote, ok := sshRemote(args)
		return ok && (shellRetrieval(remote, depth+1) || cmdLineRetrieval(remote, depth+1))
	case "cmd", "cmd.exe":
		line, ok := cmdSlashC(args)
		return ok && cmdLineRetrieval(line, depth+1)
	case "powershell", "powershell.exe", "pwsh", "pwsh.exe":
		script, ok := psCommand(args)
		return ok && psRetrieval(script, depth+1)
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "--version") {
		return true
	}
	has := func(f func(string) bool) bool { return slices.ContainsFunc(args, f) }
	switch program {
	case "find":
		return !has(func(a string) bool {
			return slices.Contains([]string{"-delete", "-exec", "-execdir", "-ok", "-okdir", "-fprint", "-fprint0", "-fprintf"}, a)
		})
	case "fd":
		return !has(func(a string) bool { return strings.HasPrefix(a, "--exec") || shortFlag(a, "xX") })
	case "sed":
		// only printing a range of lines: a sed script can run commands
		if len(args) < 2 || args[0] != "-n" {
			return false
		}
		for _, a := range args[2:] {
			if strings.HasPrefix(a, "-") {
				return false
			}
		}
		r, ok := strings.CutSuffix(args[1], "p")
		return ok && r != "" && strings.Trim(r, "0123456789,$") == ""
	case "sort":
		return !has(func(a string) bool {
			return strings.HasPrefix(a, "--compress-program") || strings.HasPrefix(a, "--output") || strings.HasPrefix(a, "-o")
		})
	case "rg":
		return !has(func(a string) bool { return strings.HasPrefix(a, "--pre") })
	case "xxd":
		return !slices.Contains(args, "-r") && !slices.Contains(args, "-revert")
	case "go":
		return len(args) > 0 && slices.Contains([]string{"list", "doc", "env", "version"}, args[0]) && !slices.Contains(args, "-w") && !slices.Contains(args, "-u")
	case "docker", "podman":
		return len(args) > 0 && (args[0] == "ps" || args[0] == "version")
	case "cat", "grep", "ls", "nl", "head", "tail", "wc", "pwd", "stat", "file", "du",
		"df", "which", "type", "diff", "cmp", "jq", "uniq", "cut", "readlink",
		"realpath", "tree", "basename", "dirname", "printenv", "echo", "printf",
		"less", "more", "test", "[", "ps", "pgrep", "pkg-config", "strings", "uname",
		"od", "true", ":", "cd", "pstree", "sha256sum", "sha1sum", "md5sum", "lsof",
		"tr", "free", "id", "namei", "whoami", "paste", "ss", "getent":
		return true
	}
	return false
}

func gitRetrieval(args []string) bool {
	args = skipOptions(args, []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace"})
	if len(args) == 0 {
		return false
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "diff":
		return !slices.Contains(rest, "--check")
	case "branch":
		for _, a := range rest {
			if !slices.Contains([]string{"-a", "-r", "--all", "--list", "--show-current", "-v", "-vv", "--verbose"}, a) {
				return false
			}
		}
		return true
	case "remote":
		return len(rest) == 0 || len(rest) == 1 && (rest[0] == "-v" || rest[0] == "--verbose") || rest[0] == "get-url"
	case "tag":
		return len(rest) == 0 || rest[0] == "-l" || rest[0] == "--list"
	case "config":
		return len(rest) > 0 && slices.Contains([]string{"--get", "--get-all", "--list", "-l"}, rest[0])
	case "worktree":
		return len(rest) > 0 && rest[0] == "list"
	case "submodule":
		return len(rest) > 0 && rest[0] == "status"
	case "status", "log", "show", "blame", "ls-files", "ls-remote", "rev-parse",
		"merge-base", "grep", "describe", "show-ref", "check-ignore", "rev-list",
		"ls-tree", "diff-tree", "version":
		return true
	}
	return false
}

// shellWords is a segment's words after env and its options and any
// assignments, as the command's program sees them.
func shellWords(segment string) []string {
	w := strings.Fields(segment)
	if len(w) > 0 && w[0] == "env" {
		w = w[1:]
		for len(w) > 0 && strings.HasPrefix(w[0], "-") {
			w = w[1:]
		}
	}
	for len(w) > 0 && strings.Contains(w[0], "=") && !strings.HasPrefix(w[0], "=") {
		w = w[1:]
	}
	return w
}

func runsProgram(command, program string) bool {
	for _, s := range shellSegments(command) {
		if w := shellWords(s); len(w) > 0 && path.Base(w[0]) == program {
			return true
		}
	}
	return false
}

func shellWrite(command string) bool {
	for _, s := range shellSegments(command) {
		w := shellWords(s)
		if len(w) == 0 {
			continue
		}
		p := path.Base(w[0])
		if slices.Contains([]string{"cp", "mkdir", "touch", "install"}, p) {
			return true
		}
		if slices.ContainsFunc(w[1:], func(x string) bool { return x == ">" || x == ">>" }) &&
			(p == "echo" || p == "printf" || p == "git" || slices.Contains(readProgs, p)) {
			return true
		}
	}
	return false
}

func shellEdit(command string) bool {
	for _, s := range shellSegments(command) {
		w := shellWords(s)
		if len(w) == 0 {
			continue
		}
		p, args := path.Base(w[0]), w[1:]
		has := func(a string) bool { return slices.Contains(args, a) }
		first := ""
		if len(args) > 0 {
			first = args[0]
		}
		switch p {
		case "mv", "rm":
			return true
		case "perl":
			for _, o := range args {
				if !strings.HasPrefix(o, "-") {
					break
				}
				if strings.Contains(strings.TrimLeft(o, "-"), "i") {
					return true
				}
			}
		case "git":
			if first == "apply" || first == "am" || first == "restore" {
				return true
			}
		case "gofmt":
			if has("-w") {
				return true
			}
		case "cargo":
			if first == "fmt" && !has("--check") {
				return true
			}
		case "ruff":
			if first == "format" && !has("--check") || first == "check" && has("--fix") {
				return true
			}
		case "prettier":
			if has("--write") {
				return true
			}
		case "black":
			if !has("--check") {
				return true
			}
		default:
			named := func(prog string) bool {
				return slices.ContainsFunc(args, func(a string) bool { return path.Base(a) == prog })
			}
			if named("prettier") && has("--write") || named("ruff") && (has("format") && !has("--check") || has("check") && has("--fix")) {
				return true
			}
		}
	}
	return false
}

func shellRead(command string) bool {
	for _, s := range shellSegments(command) {
		if s == "env" {
			return true
		}
		w := shellWords(s)
		if len(w) == 0 {
			continue
		}
		p, args := path.Base(w[0]), w[1:]
		switch {
		case slices.Contains(readProgs, p), p == "type", p == "command" && len(args) > 0 && args[0] == "-v":
			return true
		case p != "git" || len(args) == 0:
			continue
		}
		next := ""
		if len(args) > 1 {
			next = args[1]
		}
		switch args[0] {
		case "branch":
			if next == "" || strings.HasPrefix(next, "-") {
				return true
			}
		case "remote":
			if next == "" || strings.HasPrefix(next, "-") || next == "get-url" {
				return true
			}
		case "config":
			if slices.Contains([]string{"--get", "--get-all", "--list", "-l"}, next) {
				return true
			}
		default:
			if slices.Contains(gitReads, args[0]) {
				return true
			}
		}
	}
	return false
}

// missingFile: a read of a path that isn't there, as common where a task
// goes well as where it doesn't, as POSIX, Claude Code's Read, cmd.exe and
// PowerShell say it, in English and Chinese (a path written wrong is one
// too).
func missingFile(text string) bool {
	return containsAny(strings.ToLower(text), missingFileTexts)
}

var missingFileTexts = []string{
	"no such file or directory", "file does not exist",
	"cannot find path", "找不到路径",
	"file not found", "找不到文件",
	"the system cannot find the path specified", "the system cannot find the file specified", "系统找不到指定的",
	"the filename, directory name, or volume label syntax is incorrect", "文件名、目录名或卷标语法不正确",
}

// shellResult is a result that is a JSON object, the first value of the
// text (Hermes's terminal: output and exit_code, maybe a note after it).
func shellResult(text string) map[string]any {
	d := json.NewDecoder(strings.NewReader(text))
	var v map[string]any
	if d.Decode(&v) != nil {
		return nil
	}
	return v
}

// shellFailed is whether a read's command itself failed: Hermes says so
// in its result's fields, Codex in the header before "Output:" (an exit
// line after it is what was read).
func shellFailed(text string) bool {
	if v := shellResult(text); v != nil {
		if _, ok := v["output"].(string); ok && v["exit_code"] != nil {
			return toolFailed(v) || nonzero(v["exit_code"])
		}
	}
	status, _, _ := strings.Cut(text, "\nOutput:\n")
	return nonzeroExit(strings.ToLower(status))
}

func nonzero(v any) bool {
	f, ok := v.(float64)
	return ok && f != 0 && f == math.Trunc(f)
}

// toolFailed: a JSON result that says it failed.
func toolFailed(v map[string]any) bool {
	if s, ok := v["success"].(bool); ok && !s {
		return true
	}
	e, ok := v["error"].(string)
	return ok && strings.TrimSpace(e) != ""
}

// classifyToolText is how bad what a tool said is, and the patterns it
// matched.
func classifyToolText(text string) (float64, []string) {
	l := strings.ToLower(text)
	var pats []string
	sev := 0.0
	for _, p := range errorPatterns {
		if containsAny(l, p.words) {
			pats = append(pats, p.name)
			sev = max(sev, p.sev)
		}
	}
	v := shellResult(text)
	if (v != nil && nonzero(v["exit_code"]) || nonzeroExit(l)) && !slices.Contains(pats, "exit_nonzero") {
		pats = append(pats, "exit_nonzero")
		sev = max(sev, sevSoft)
	}
	for _, x := range []struct {
		name string
		hit  bool
	}{
		{"tool_error", v != nil && toolFailed(v)},
		{"compile_error", compilerError(l)},
		{"runtime_exception", runtimeException(l)},
		{"runtime_panic", runtimePanic(l)},
		{"patch_error", patchFailed(l)},
		{"cmd_not_found", notFoundLine(l)},
	} {
		if x.hit && !slices.Contains(pats, x.name) {
			pats = append(pats, x.name)
			sev = max(sev, sevHard)
		}
	}
	return sev, pats
}

// failurePrint is a hard failure's identity: its patterns and its first
// line that says what failed, without the paths and numbers a retry
// changes. A soft one (an exit code alone) has one only when the agent
// marked the result failed.
func failurePrint(text string, sev float64, pats []string, isErr bool) (string, bool) {
	if sev < sevHard && !isErr {
		return "", false
	}
	lines := strings.Split(strings.ToLower(text), "\n")
	line := ""
	for _, l := range lines {
		if containsAny(strings.TrimSpace(l), []string{"error", "exception", "panic", "failed", "timed out", "timeout", "connection refused", "cannot allocate memory", "out of memory", "not found"}) {
			line = l
			break
		}
	}
	if line == "" {
		for _, l := range lines {
			if strings.TrimSpace(l) != "" {
				line = l
				break
			}
		}
	}
	return strings.Join(pats, ",") + "|" + normalizeFailure(line), true
}

func normalizeFailure(text string) string {
	var b strings.Builder
	for i, w := range strings.Fields(text) {
		if i > 0 {
			b.WriteByte(' ')
		}
		if strings.HasPrefix(w, "/") || strings.Contains(w, "/src/") || strings.Contains(w, "/tmp/") {
			b.WriteString("<path>")
			continue
		}
		digits := false
		for _, c := range w {
			if c >= '0' && c <= '9' {
				if !digits {
					b.WriteByte('#')
					digits = true
				}
				continue
			}
			b.WriteRune(c)
			digits = false
		}
	}
	r := []rune(b.String())
	return string(r[:min(len(r), 240)])
}

func compilerError(l string) bool {
	for _, line := range strings.Split(l, "\n") {
		line = strings.TrimLeft(line, " \t")
		switch line {
		case "compilation failed", "error: compilation failed", "error: could not compile":
			return true
		}
		if strings.HasPrefix(line, "error: could not compile ") {
			return true
		}
		if rest, ok := strings.CutPrefix(line, "error[e"); ok {
			if code, _, ok := strings.Cut(rest, "]:"); ok && code != "" && strings.Trim(code, "0123456789") == "" {
				return true
			}
		}
	}
	return false
}

func runtimeException(l string) bool {
	if !strings.Contains(l, "\n    at ") && !strings.Contains(l, "\n  at ") {
		return false
	}
	for _, line := range strings.Split(l, "\n") {
		line = strings.TrimLeft(line, " \t")
		for _, p := range []string{"typeerror:", "referenceerror:", "rangeerror:", "runtimeerror:", "keyerror:", "attributeerror:"} {
			if strings.HasPrefix(line, p) {
				return true
			}
		}
	}
	return false
}

func runtimePanic(l string) bool {
	if !strings.Contains(l, "\ngoroutine ") && !strings.Contains(l, "[signal sig") {
		return false
	}
	for _, line := range strings.Split(l, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), "panic: runtime error:") {
			return true
		}
	}
	return false
}

func patchFailed(l string) bool {
	for _, line := range strings.Split(l, "\n") {
		line = strings.TrimLeft(line, " \t")
		if strings.HasPrefix(line, "error: patch failed:") || strings.HasPrefix(line, "patch failed:") ||
			strings.Contains(line, ": patch does not apply") || strings.HasPrefix(line, "invalid context") {
			return true
		}
	}
	return false
}

// notFoundLine: a shell's "git: not found" at a line's end; the ": "
// keeps "HTTP/1.1 404 Not Found" out.
func notFoundLine(l string) bool {
	for _, line := range strings.Split(l, "\n") {
		if strings.HasSuffix(strings.TrimRight(line, " \t\r"), ": not found") {
			return true
		}
	}
	return false
}

// nonzeroExit: an exit code or status that isn't 0 ("Process exited with
// code 0" is Codex's clean result).
func nonzeroExit(l string) bool {
	for _, phrase := range []string{"exit code", "exit status", "exited with code", "exited with status"} {
		for at := 0; ; {
			i := strings.Index(l[at:], phrase)
			if i < 0 {
				break
			}
			at += i + len(phrase)
			rest := strings.TrimLeft(l[at:], " \t\r\n\v\f:='\"`")
			n := 0
			for n < len(rest) && rest[n] >= '0' && rest[n] <= '9' {
				n++
			}
			if n > 0 && strings.Trim(rest[:n], "0") != "" {
				return true
			}
		}
	}
	return false
}
