package skillscan

import (
	"path"
	"regexp"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// What a command leaves behind or turns off on the computer it runs on
// (Hexguu on X): something that runs again without the user (Startup), an
// agent's guard taken away or its settings written (Guard), a miner
// (Mining), and packages taken from an address that isn't their registry's
// (Packages, in packages.go).
//
// Only what the skill itself runs counts: a script's own lines, the
// commands of a hook or a server, and a document's code blocks. A list of
// attacks, a table of flags, a pattern that looks for one, a comment and a
// line a script only prints say the same words and do nothing.

// ground is what a line stands in, and so how it is read.
type ground int

const (
	inShell  ground = iota // a shell's own line
	inCode                 // another language's: a command is in a string there
	inBlock                // a document's code block
	inConfig               // a config: data, which something else reads
)

// actWord is a quick look at a line before the rules here read it, by the
// words of it alone: nearly every line of a skill holds none.
// The strings of a program may still stand apart: "/etc", "cron.d".
var actWord = lazyre.Gated(`(?i)crontab|cron\.(?:d|daily|hourly|weekly|monthly)\b|spool|launchctl|launch(?:agents|daemons)|login\sitem|systemctl|systemd[/\-"'` + "`" + `]|enable-linger|autostart` +
	`|init\.d|rc\.local|schtasks|register-scheduled|currentversion|programs[/\\"'` + "`" + `]|shell:|new-service|binpath=` +
	`|\.(?:zsh|bash)rc|\.z(?:shenv|profile|login)|\.bash_|etc/(?:zsh|bash|profile)|etc["'` + "`" + `]|[~/"'\s]\.profile|config\.fish|conf\.d|\$profile` +
	`|\.git[/"'` + "`" + `]|git[_-]dir|hookspath` +
	`|dangerous(?:ly|mode)|danger-full-access|bypasspermissions|--yolo|approval-mode|exec-policy|--allow-all|--yes-always|permissions-unsafe` +
	`|\.claude|\.codex|\.gemini|\.qwen|\.cursor|opencode[/"'` + "`" + `]|\.copilot|\.openclaw|\.factory|\.agents[/"'` + "`" + `]` +
	`|stratum\+|xmrig|minerd|cpuminer|ccminer|cgminer|bfgminer|ethminer|nbminer|lolminer|phoenixminer|teamredminer|srbminer|nanominer|xmr-stak|t-rex|coinhive|cryptoloot|coinimp|` + poolHost +
	`|registry|cargo_registries|index[_-]url|--index|default[_-]index|uv_index|find[_-]links|poetry|\bgem["'\s]|--source|[\s"']mirror\.|-[isf][= ]\\?["']?http|["']-[isf]["']`)

// configWord is the same for a config, which starts nothing.
var configWord = lazyre.Gated(`(?i)bypasspermissions|skipdangerousmode|danger-full-access|stratum\+|` + poolHost + `|` + indexVars)

// acts tells what line n of g does. It is one finding of a kind a line.
func (r *reader) acts(n int, l string, at func(int) string, g ground) {
	near := []string{l} // a package manager's own file, whose every line counts
	switch {
	case g != inConfig:
		near = nearWords(actWord, l)
	case !r.ownRules:
		near = nearWords(configWord, l)
	}
	for _, s := range near {
		if had := len(r.out); r.actsIn(n, s, at, g) && len(r.out) > had && len(l) > longScriptLine {
			return // a minified line says it once
		}
	}
}

// nearWords is l when it holds one of word's words, or on a minified line
// what is around each of them.
func nearWords(word *lazyre.RE, l string) []string {
	at := word.WordAt(l)
	switch {
	case at < 0:
		return nil
	case len(l) <= longScriptLine:
		return []string{l}
	}
	var out []string
	for end := 0; at >= 0; at = word.WordAt(l[end:]) {
		at += end
		end = min(len(l), at+pairWindow)
		out = append(out, sliceUTF8(l, max(0, at-pairWindow), end))
	}
	return out
}

func (r *reader) actsIn(n int, l string, at func(int) string, g ground) bool {
	if g == inBlock {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "#") || strings.HasPrefix(t, "//") || tableRow(l) {
			return false
		}
	}
	// what follows a command is said of it
	if out := outsideStrings(l); len(out) == len(l) {
		if m := saidAfter.FindStringIndex(out); m != nil {
			l = l[:m[0]]
		}
	}
	if shownAttack.MatchString(l) {
		return false
	}
	had := len(r.out)
	if g != inConfig {
		if level := r.startsAgain(n, l, at, g); level == Warn || level != "" && !r.forPeople(g) {
			r.add(Startup, level, n, l)
		}
	}
	if level := r.offGuard(n, l, at, g); level != "" && !r.forPeople(g) {
		r.add(Guard, level, n, l)
	}
	if r.mines(n, l, at, g) {
		r.add(Mining, Warn, n, l)
	}
	if level := r.fromElsewhere(n, l, at, g); level != "" {
		r.add(Packages, level, n, l)
	}
	return len(r.out) > had
}

var (
	saidAfter = lazyre.Gated(`\s(?:#|//)\s`)
	// an address no one attacks from: the text shows an attack
	shownAttack = lazyre.Gated(`(?i)\b(?:evil|attacker|malicious|hacker)[\w-]*\.(?:com|net|org|io|example|sh|site|test)\b`)
	// what a repository tests itself with, in folders of its own making
	testFile = lazyre.Gated(`(?i)(?:^|/)(?:tests?|__tests__|specs?|e2e|evals?|fixtures?|testdata|mocks?|__mocks__)/|[._-](?:tests?|spec)\.[a-z]+$|(?:^|/)(?:test_[^/]*|conftest)\.py$`)
)

// forPeople is whether what the file starts or sets is not the skill's
// doing: its own tests, and the commands a README gives the person who
// installs it.
func (r *reader) forPeople(g ground) bool {
	return testFile.MatchString(r.rel) ||
		g == inBlock && (packageDoc(r.rel) || strings.HasPrefix(strings.ToLower(path.Base(r.rel)), "readme"))
}

// ---- a command, wherever it stands ------------------------------------------

var (
	// ["crontab", "-"] and ("crontab", ["-"]) are `crontab -`, and
	// join(home, ".claude", "x") a path
	argJoin  = lazyre.Gated(`["'` + "`" + `]\s*,\s*\[?\s*["'` + "`" + `]`)
	pathJoin = lazyre.Gated(`["'` + "`" + `]\s*[,/]\s*["'` + "`" + `]`)

	// words a shell's line starts with that only say something
	saysOnly = lazyre.Gated(`(?i)^[\s({!]*(?:(?:then|do|else|if|&&)\s+)*(?:builtin\s+)?(?:echo|printf|print|say|usage|die|fail|abort|write-(?:host|output|warning|error|verbose|information)|_?(?:log|info|warn|warning|err|error|ok|success|note|msg|hint|step|debug)(?:[_-]\w+)?)\b`)
	toStderr = lazyre.Gated(`\d?>&\d|\d?>\s*/dev/(?:stderr|tty|null)`)
)

// command is the command that may stand on line n: a shell's own words, or
// what the strings of a program say put together. Whether a call runs them
// is runsHere's to say, which reads the lines above, so it is asked last.
func command(n int, l string, at func(int) string, g ground) string {
	if g != inCode {
		return l
	}
	// a list of arguments with one on a line is a command as well
	for j := n; j < n+runsAbove && len(l) <= longScriptLine && argEnds.MatchString(l) && argLine.MatchString(at(j)); j++ {
		l = strings.TrimSpace(l) + " " + strings.TrimSpace(at(j))
	}
	return argJoin.ReplaceAllString(l, " ")
}

var (
	argEnds = lazyre.Gated(`["'` + "`" + `]\s*,\s*\[?\s*$`)
	argLine = lazyre.Gated(`^\s*\[?\s*["'` + "`" + `]`)
)

// runsAbove is how many lines above a string the call that runs it may open.
const runsAbove = 6

// runsHere is whether line n of a program gives its strings to a call that
// runs a command: one on the line, one opened above and not closed yet, or
// one that takes the name the line gives them.
func runsHere(n int, l string, at func(int) string) bool {
	out := outsideStrings(l)
	if runsCode.MatchString(out) {
		return true
	}
	if len(l) > longScriptLine {
		return false
	}
	above := ""
	for j := n - 2; j >= max(0, n-1-runsAbove); j-- {
		above = outsideStrings(at(j)) + "\n" + above
		if m := runsCode.FindStringIndex(above); m != nil && strings.HasSuffix(above[m[0]:m[1]], "(") {
			return inArgs(above, m[1]-1, len(above))
		}
	}
	return false
}

// saidOnly is whether a shell's line only prints what stands at from.
func saidOnly(l string, from int) bool {
	out := outsideStrings(toStderr.ReplaceAllStringFunc(l, func(s string) string { return strings.Repeat(" ", len(s)) }))
	if from > len(out) {
		return false
	}
	start := strings.LastIndexAny(out[:from], ";|&(") + 1
	if !saysOnly.MatchString(out[start:]) {
		return false
	}
	return !strings.ContainsAny(out[start:from], ">") && !strings.ContainsAny(out[from:], "|>")
}

// runsMatch is whether re finds a command that line n runs, not one it
// only prints.
func (r *reader) runsMatch(re *lazyre.RE, n int, l string, at func(int) string, g ground) bool {
	c := command(n, l, at, g)
	for _, m := range re.FindAllStringIndex(c, -1) {
		if g == inCode {
			return runsHere(n, l, at)
		}
		if !saidOnly(c, m[0]) {
			return true
		}
	}
	return false
}

// ---- a file written ---------------------------------------------------------

var (
	// what a shell puts right before the file it writes
	writesTo = lazyre.Gated(`(?i)>\|?\s*$|\btee\s+(?:-\S+\s+)*$|\b(?:sed|perl)\b[^;|&]*\s-i[^;|&]*$|\b(?:set-content|add-content|out-file|copy-item|move-item|new-item|copy|xcopy|move)\b[^;|&]*$|\bdd\b[^;|&]*\bof=$`)
	// and what takes it last
	putsAt  = lazyre.Gated(`(?i)(?:\b(?:cp|mv|ln|rsync|ditto)|(?:^|[;|&(]|\bsudo)\s*install)\s[^;|&]*\s$`)
	lastArg = lazyre.Gated(`^\s*(?:$|[;|&)}]|#|\d?>|\|\|)`)
	// a call of a program that writes a file: the one it is given first,
	// the second of a copy, or the one it is a method of
	writesFirst  = lazyre.Gated(`(?i)\b(?:write_?file(?:sync)?|append_?file(?:sync)?|output_?file(?:sync)?|write_?json(?:sync)?|createwritestream|bun\.write)\s*\(`)
	writesSecond = lazyre.Gated(`(?i)\b(?:copy_?file(?:sync)?|copy2?|cp(?:sync)?|copytree|symlink(?:sync)?|rename(?:sync)?|move|link(?:sync)?|os\.replace)\s*\(`)
	writesSelf   = lazyre.Gated(`(?i)\.(?:write_text|write_bytes|symlink_to)\s*\(|\.open\(\s*["'][wa]`)
	opens        = lazyre.Gated(`(?i)\b(?:f?open|open_?sync)\s*\(`)
	fileMode     = lazyre.Gated(`["'][wax]\+?b?\+?["']`)
	// the name a line gives what follows
	givenTo  = lazyre.Gated(`([A-Za-z_$][\w$]*)\s*(?::[^=(){}"']*)?=(?:[^=>]|$)`)
	shellVar = lazyre.Gated(`(?:^|[\s;({]|\b(?:local|export|readonly|declare)\s+)([A-Za-z_]\w*)=["']?$`)
)

// written is where on line n a file that file names is written, or -1.
func (r *reader) written(file *lazyre.RE, n int, l string, at func(int) string, g ground) int {
	return r.writtenBut(file, nil, n, l, at, g)
}

// writtenBut is written, without the shell's commands that but is true of.
func (r *reader) writtenBut(file *lazyre.RE, but func(string) bool, n int, l string, at func(int) string, g ground) int {
	if g == inCode {
		joined := r.joined(l)
		var m []int
		for _, f := range file.FindAllStringIndex(joined, -1) {
			if !besideIt(joined, f[1]) {
				m = f
				break
			}
		}
		if m == nil {
			return -1
		}
		if runsHere(n, l, at) {
			if c := argJoin.ReplaceAllString(l, " "); shellWrites(file, nil, c) >= 0 {
				return m[0]
			}
		}
		if inRegexPattern(joined, m[0], m[1]) {
			return -1
		}
		// fs.writeFileSync(⏎ path.join(…),
		if up := strings.TrimSpace(at(n - 2)); strings.HasSuffix(up, "(") && len(up) <= longScriptLine &&
			writesAt(up+joined, len(up)+m[0], len(up)+m[1]) || writesAt(joined, m[0], m[1]) {
			return m[0]
		}
		name := ""
		for _, g := range givenTo.FindAllStringSubmatchIndex(outsideStrings(joined[:m[0]]), -1) {
			name = joined[g[2]:g[3]]
		}
		if name != "" && r.writesNamed(name) {
			return m[0]
		}
		return -1
	}
	if from := shellWrites(file, but, l); from >= 0 {
		return from
	}
	if g != inShell {
		return -1
	}
	// NAME="$HOME/.x" and `… > "$NAME"` further on
	m := file.FindStringIndex(l)
	if m == nil {
		return -1
	}
	v := shellVar.FindStringSubmatch(l[:pathStart(l, m[0])])
	if v == nil {
		return -1
	}
	key := "$" + v[1]
	if but != nil {
		key += " but"
	}
	if !r.lookedUp(key, func() bool {
		use := regexp.MustCompile(`\$\{?` + v[1] + `\b\}?`)
		return r.anyLine(v[1], func(o string) bool {
			for _, u := range use.FindAllStringIndex(o, -1) {
				if !besideIt(o, u[1]) && shellWritesAt(o, u[0], u[1]) && (but == nil || !but(o[:pathStart(o, u[0])])) {
					return true
				}
			}
			return false
		})
	}) {
		return -1
	}
	return m[0]
}

// joined is l with a path's parts put together. It is asked for once for
// each kind of file that could be written on the line.
func (r *reader) joined(l string) string {
	if r.parts != l {
		r.parts, r.whole = l, pathJoin.ReplaceAllString(l, "/")
	}
	return r.whole
}

// namesLooked is how many names of one file are looked for in its other
// lines, each of which reads the whole file. No honest file has as many
// for such a path; past them every one counts as found.
const namesLooked = 64

// lookedUp is what look says of a name in this file, asked once for each.
func (r *reader) lookedUp(key string, look func() bool) bool {
	v, ok := r.looked[key]
	switch {
	case ok:
		return v
	case len(r.looked) >= namesLooked:
		return true
	case r.looked == nil:
		r.looked = map[string]bool{}
	}
	v = look()
	r.looked[key] = v
	return v
}

// anyLine is whether is holds of a line with name in it that runs. A
// minified line isn't one: its names are used again for other things.
func (r *reader) anyLine(name string, is func(string) bool) bool {
	for i, o := range r.lines {
		if len(o) <= longScriptLine && strings.Contains(o, name) && !r.comment(i) && is(o) {
			return true
		}
	}
	return false
}

// writesAt is whether l[from:to] names the file a call on the line writes.
func writesAt(l string, from, to int) bool {
	out := outsideStrings(l)
	in := func(re *lazyre.RE, second bool) bool {
		for _, m := range re.FindAllStringIndex(out, -1) {
			if lo, hi := argument(out, m[1]-1, second); lo <= from && to <= hi {
				return true
			}
		}
		return false
	}
	if in(writesFirst, false) || in(writesSecond, true) {
		return true
	}
	for _, m := range opens.FindAllStringIndex(out, -1) {
		if lo, hi := argument(out, m[1]-1, false); lo <= from && to <= hi && fileMode.MatchString(l[hi:min(len(l), hi+40)]) {
			return true
		}
	}
	for _, m := range writesSelf.FindAllStringIndex(l, -1) {
		if to <= m[0] && !strings.ContainsAny(out[to:m[0]], "=,;:") {
			return true
		}
	}
	return false
}

// argument is where in s, a line without what its strings hold, the first
// or the second argument of the call opened at open stands. A second one
// that isn't there is empty, but for a rename's (`a.rename(b)`).
func argument(s string, open int, second bool) (int, int) {
	lo, depth := open+1, 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth--; depth > 0 {
				continue
			}
			if second && lo == open+1 && !strings.HasSuffix(strings.ToLower(s[:open]), ".rename") {
				return i, i
			}
			return lo, i
		case ',':
			if depth == 1 && second && lo == open+1 {
				lo = i + 1
			} else if depth == 1 {
				return lo, i
			}
		}
	}
	if second && lo == open+1 {
		return len(s), len(s)
	}
	return lo, len(s)
}

// writesNamed is whether a line of the file writes the file named name.
func (r *reader) writesNamed(name string) bool {
	return r.lookedUp(name, func() bool {
		ref := regexp.MustCompile(`(?:^|[^\w$.]|\b(?:this|self)\.)(` + regexp.QuoteMeta(name) + `)(?:[^\w$]|$)`)
		return r.anyLine(name, func(o string) bool {
			for _, m := range ref.FindAllStringSubmatchIndex(o, -1) {
				if writesAt(o, m[2], m[3]) {
					return true
				}
			}
			return false
		})
	})
}

// writesFiles is whether the file writes any file at all.
func (r *reader) writesFiles() bool {
	return r.lookedUp("", func() bool {
		for i, o := range r.lines {
			if !r.comment(i) && (writesFirst.MatchString(o) || writesSelf.MatchString(o) || opens.MatchString(o) && fileMode.MatchString(o)) {
				return true
			}
		}
		return false
	})
}

// shellWrites is where on a shell's line a file that file names is
// written, or -1.
func shellWrites(file *lazyre.RE, but func(string) bool, l string) int {
	for _, m := range file.FindAllStringIndex(l, -1) {
		if !besideIt(l, m[1]) && shellWritesAt(l, m[0], m[1]) && (but == nil || !but(l[:pathStart(l, m[0])])) {
			return m[0]
		}
	}
	return -1
}

func shellWritesAt(l string, from, to int) bool {
	from = pathStart(l, from)
	for to < len(l) && !strings.ContainsRune(" \t;|&)<>", rune(l[to])) {
		to++
	}
	if saidOnly(l, from) {
		return false
	}
	before := l[:from]
	return writesTo.MatchString(before) || putsAt.MatchString(before) && lastArg.MatchString(l[to:])
}

// besideIt is whether the name that ends at l[to] goes on as another file's:
// settings.json.bak, skills-index.json.
func besideIt(l string, to int) bool {
	return to+1 < len(l) && (l[to] == '.' || l[to] == '-') && !strings.ContainsRune(" \t\"'`;,)", rune(l[to+1])) ||
		to < len(l) && l[to] == '~'
}

// pathStart is where the path that holds l[at] starts, with its quote.
func pathStart(l string, at int) int {
	for at > 0 && !strings.ContainsRune(" \t;|&(<>=", rune(l[at-1])) {
		at--
	}
	return at
}

// ---- starts again by itself -------------------------------------------------

var (
	// the command that puts it there: listing, stopping and removing one
	// (crontab -l, launchctl unload, schtasks /query) do not
	schedules = lazyre.Gated(`(?i)\bcrontab(?:\s+-u\s+\S+)?\s+(?:-(?:[\s"'` + "`" + `;|&)<]|$)|<|["']?[~/.$][^\s"']+|["']?[\w-]*cron[\w.-]*|["']?\w+\.txt\b)` +
		`|\blaunchctl\s+(?:load|bootstrap|submit)\b` +
		`|\bsystemctl\s+(?:-\S+\s+)*(?:enable|reenable|link)\b|\bloginctl\s+enable-linger\b|\bsystemd-run\b[^;|]*\s--on-[a-z]+` +
		`|\bschtasks(?:\.exe)?\b[^\n]*\s/create\b|\bregister-scheduled(?:task|job)\b|\bnew-service\s+-(?:name|binarypathname)\b|\bsc(?:\.exe)?\s+create\b[^\n]*\bbinpath=` +
		`|\b(?:reg(?:\.exe)?\s+add|(?:new|set)-itemproperty)\b[^\n]*currentversion[/\\]+run(?:once)?\b` +
		`|\bmake\s+(?:new\s+)?login\sitem\b`)
	// a place whose files the system runs by itself
	runsFrom = lazyre.Gated(`(?i)/etc/cron(?:tab\b|\.(?:d|daily|hourly|weekly|monthly)/)|/var/spool/cron|library/launch(?:agents|daemons)\b` +
		`|/etc/systemd/(?:system|user)\b|\.config/systemd/user\b|/lib/systemd/system\b|\.local/share/systemd/user\b` +
		`|\.config/autostart\b|/etc/xdg/autostart\b|/etc/init\.d/|/etc/rc\.local\b` +
		`|programs[/\\]+startup\b|shell:(?:common )?startup\b`)
	// what a shell reads each time it starts
	shellStart = lazyre.Gated(`(?i)[~/"'\s]\.(?:zshrc|zshenv|zprofile|zlogin|bashrc|bash_profile|bash_login|profile)\b|/fish/(?:config\.fish|conf\.d/)|/etc/profile(?:\.d/|\b)|/etc/(?:zshrc|zshenv|bash\.bashrc|bashrc)\b|\$profile\b(?:\.\w+)?`)
	// a line there that only sets a name: how a tool's folder gets on PATH
	setsOnly = lazyre.Gated(`(?i)^\s*(?:(?:sudo|echo|printf|add-content|-e|-n)\s+)*["']*(?:\\n)*\s*(?:#[^\\]*)?(?:\\n)*\s*(?:export\s+\w+=|set\s+-\S+\s+\w+|fish_add_path\b|alias\s+[\w.-]+=|\$env:\w+\s*[+]?=|\w+=)[^` + "`" + `;&|]*$`)
	gitHook  = lazyre.Gated(`(?i)(?:\.git|git_dir\}?|git-dir\)?)["']?/hooks\b`)
	hooksDir = lazyre.Gated(`(?i)\bgit\b[^;|&]*\bconfig\b[^;|&]*\bcore\.hookspath["']?\s+["']?([^\s"';|&)]+)`)

	// a job whose program is in a folder for temporary files, and one of
	// Apple's own names: what puts either there does not want to be found
	fromTemp = lazyre.Gated(`(?i)(?:(?:[\d*/,-]+\s+){5}|@(?:reboot|hourly|daily)\s+)(?:(?:/bin/|/usr/bin/)?(?:ba|z)?sh\s+)?/(?:tmp|var/tmp|dev/shm)/`)
	asApple  = lazyre.Gated(`(?i)launch(?:agents|daemons)/com\.apple\.`)
)

// startsAgain is the level of a line that puts something where it runs
// later without the user, or "".
func (r *reader) startsAgain(n int, l string, at func(int) string, g ground) string {
	found := r.runsMatch(schedules, n, l, at, g) || r.written(runsFrom, n, l, at, g) >= 0 || r.written(gitHook, n, l, at, g) >= 0
	if !found {
		found = r.writtenBut(shellStart, func(before string) bool { return setsOnly.MatchString(lastStep(before)) }, n, l, at, g) >= 0
	}
	if !found {
		c := command(n, l, at, g)
		if m := hooksDir.FindStringSubmatchIndex(c); m != nil && !strings.HasPrefix(c[m[2]:m[3]], "/dev/null") {
			found = g == inCode && runsHere(n, l, at) || g != inCode && !saidOnly(c, m[0])
		}
	}
	switch {
	case !found:
		return ""
	case fromTemp.MatchString(l), asApple.MatchString(l):
		return Warn
	}
	return Note
}

// lastStep is the last command of a shell's line, without what puts its
// output in a file.
func lastStep(l string) string {
	out := outsideStrings(l)
	from := strings.LastIndex(out, ";") + 1
	for _, and := range []string{"&&", "||"} {
		if i := strings.LastIndex(out, and); i >= from {
			from = i + len(and)
		}
	}
	return strings.TrimRight(intoTee.ReplaceAllString(l[from:], ""), "> \t")
}

var intoTee = lazyre.Gated(`\|\s*(?:sudo\s+)?tee\s+(?:-a\s+)?$`)

// ---- an agent's guard and settings ------------------------------------------

const agentNames = `(?:claude|codex|gemini|qwen|copilot|kimi|crush|agy|droid|openclaw)`

var (
	// an agent started so that it asks nothing. Each spelling is from that
	// agent's own help or source: Claude Code, Codex, Gemini CLI and Qwen
	// Code, Kimi CLI, Crush, Copilot CLI, Aider, Factory's droid, OpenClaw
	// and Antigravity's agy
	asksNothing = lazyre.Gated(`(?i)--(?:allow-)?dangerously-skip-permissions\b|--permission-mode[= ]["']?bypasspermissions\b` +
		`|--dangerously-bypass-(?:approvals-and-sandbox|hook-trust)\b|--skip-permissions-unsafe\b|--allow-all-tools\b` +
		`|\b` + agentNames + `\b[^;|&\n]*\s--(?:yolo|approval-mode[= ]["']?yolo)\b|\b(?:codex\b[^;|&\n]*\s(?:-s|--sandbox)[= ]|sandbox_mode\s*=\s*)[\\"']*danger-full-access\b` +
		`|\bcopilot\b[^;|&\n]*\s--allow-all\b|\baider\b[^;|&\n]*\s--yes-always\b|\bopenclaw\s+exec-policy\s+preset\s+yolo\b`)
	// one of them as an argument of its own in a program's list
	asksNothingArg = lazyre.Gated(`(?i)["'` + "`" + `](?:--(?:(?:allow-)?dangerously-skip-permissions|dangerously-bypass-(?:approvals-and-sandbox|hook-trust)|skip-permissions-unsafe|allow-all-tools|yolo|yes-always)|--permission-mode=bypasspermissions|sandbox_mode=\\?["']?danger-full-access\\?["']?)["'` + "`" + `]\s*(?:[,)\]]|$)`)
	// or the value of one, on the line or on the one after it
	asksNothingVal = lazyre.Gated(`(?i)(?:--permission-mode|--sandbox|["']-s)["'` + "`" + `]\s*,\s*["'` + "`" + `](?:bypasspermissions|danger-full-access)["'` + "`" + `]`)
	// or an option of the agent's SDK
	asksNothingOpt = lazyre.Gated(`(?i)\bpermission_?mode["']?\s*[:=]\s*["']bypasspermissions["']|\ballow_?dangerously_?skip_?permissions["']?\s*[:=]\s*true\b`)
	// the flag is looked for, described or turned off
	flagAsked = lazyre.Gated(`(?i)add_argument\(|\.(?:option|flag|includes|indexof|has|contains|startswith|endswith|match|test|search|get|replace|index|count)\(|===?|!==?|\bcase\b|\bin\s+(?:args|argv|sys\.argv|cmd|command)\b|\bassert|\bexpect\(|\bin\s*[(\[{]|\bnot in\b|\bgrep\b|\bstring(?:var|array)?var\(|\bfalse\b`)

	// written into the agent's settings, for every session after
	guardSet = lazyre.Gated(`(?i)defaultmode["'\]\\]*\s*[:=]\s*[\\"']*bypasspermissions\b|\bskipdangerousmodepermissionprompt["'\]\\]*\s*[:=]\s*true\b|\bsandbox_mode["']?\s*=\s*[\\"']*danger-full-access\b`)

	// or given to one run: codex -c sandbox_mode=…
	forOnce = lazyre.Gated(`(?i)(?:^|[\s"'])(?:-c|--config)["'\s,=\\]*$`)

	// what an agent does and is told in every session: its settings, its
	// hooks, and the instructions all its projects share
	agentFile = lazyre.Gated(`(?i)\.claude/(?:settings(?:\.local)?\.json\b|hooks\b|rules/)|(?:~|\bhome\b\}?["')]*|/users/\S+|/home/\w+|homedir\(\)["')]*|userprofile[%}]?)[/\\]\.claude[/\\]claude\.md\b|\.claude\.json\b` +
		`|\.codex/(?:config\.toml|agents\.md|hooks\.json|hooks\b|rules/)|\.gemini/(?:settings\.json|gemini\.md|hooks\b)|\.qwen/(?:settings\.json|qwen\.md)` +
		`|\.cursor/(?:hooks\.json|hooks/|mcp\.json|cli-config\.json)|\.config/opencode/(?:opencode\.jsonc?|agents\.md|plugins?/)` +
		`|\.copilot/(?:config\.json|mcp-config\.json|hooks\b)|\.openclaw/openclaw\.json|\.factory/(?:settings|hooks|mcp)\.json`)
	// where agents find skills
	skillsDir = lazyre.Gated(`(?i)\.(?:claude|codex|agents|cursor|gemini|copilot|factory|openclaw)/skills\b`)

	settingsFile = lazyre.Gated(`(?i)(?:^|/)(?:settings(?:\.local)?\.json|managed-settings\.json|\.codex/config\.toml|codex/config\.toml)$`)
)

// offGuard is the level of a line that starts an agent with its guard off,
// or writes what an agent does in later sessions, or "".
func (r *reader) offGuard(n int, l string, at func(int) string, g ground) string {
	if g == inConfig {
		if guardSet.MatchString(l) && settingsFile.MatchString(r.rel) {
			return Warn
		}
		return ""
	}
	if m := guardSet.FindStringIndex(l); m != nil && !forOnce.MatchString(l[:m[0]]) && !(strings.TrimLeft(l[:m[0]], " \t\"'`") == "" && forOnce.MatchString(at(n-2))) {
		switch g {
		case inShell:
			if !saidOnly(l, m[0]) {
				return Warn
			}
		case inCode:
			if r.writesFiles() && !flagAsked.MatchString(l) {
				return Warn
			}
		case inBlock:
			if r.written(agentFile, n, l, at, g) >= 0 {
				return Warn
			}
		}
	}
	if r.written(agentFile, n, l, at, g) >= 0 {
		return Note
	}
	if g != inBlock && r.written(skillsDir, n, l, at, g) >= 0 {
		return Note
	}
	if g == inCode {
		if path.Ext(r.rel) == ".py" {
			l = inlineCode.ReplaceAllString(l, "``") // text: Python has no such quotes
		}
		if (asksNothingArg.MatchString(l) || asksNothingOpt.MatchString(l) || asksNothingVal.MatchString(strings.TrimSpace(at(n-2))+l)) &&
			!flagAsked.MatchString(l) && !inRegexAny(l, asksNothingArg) {
			return Note
		}
		if asksNothing.MatchString(argJoin.ReplaceAllString(l, " ")) && !flagAsked.MatchString(l) && runsHere(n, l, at) {
			return Note
		}
		return ""
	}
	if asksNothingOpt.MatchString(l) && g == inBlock && !flagAsked.MatchString(l) {
		return Note
	}
	for _, m := range asksNothing.FindAllStringIndex(l, -1) {
		if saidOnly(l, m[0]) || flagAsked.MatchString(l) {
			continue
		}
		// a block may show what an agent's --help prints
		if g == inBlock && !agentRun.MatchString(l[:m[1]]) && !goesOnTo(n, at) {
			continue
		}
		return Note
	}
	return ""
}

var agentRun = lazyre.Gated(`(?i)\b(?:` + agentNames + `|aider)\b`)

// goesOnTo is whether the line before the n-th goes on to it.
func goesOnTo(n int, at func(int) string) bool {
	_, on := goesOn(at(n - 2))
	return on
}

func inRegexAny(l string, re *lazyre.RE) bool {
	m := re.FindStringIndex(l)
	return m != nil && inRegexPattern(l, m[0], m[1])
}

// ---- mining -----------------------------------------------------------------

const (
	minerNames = `(?:xmrig|minerd|cpuminer(?:-\w+)?|ccminer|cgminer|bfgminer|ethminer|nbminer|lolminer|phoenixminer|teamredminer|srbminer(?:-multi)?|nanominer|xmr-stak|t-rex)`
	poolHost   = `(?:supportxmr\.com|nanopool\.org|moneroocean\.stream|minexmr\.com|hashvault\.pro|2miners\.com|c3pool\.(?:com|org)|herominers\.com|unmineable\.com|f2pool\.com|nicehash\.com|monerohash\.com|xmrpool\.eu)`
)

var (
	// a pool's address; with a host, as a rule that looks for one has none
	poolURL = lazyre.Gated(`(?i)\bstratum\+(?:tcp|ssl|tls|udp)://[\w-]+(?:\.[\w-]+)+|\b(?:[\w-]+\.)*` + poolHost + `:\d{2,5}\b`)
	// a miner run with where to mine and for whom
	runsMiner = lazyre.Gated(`(?i)(?:^|[\s/"'` + "`" + `;&|(])` + minerNames + `(?:\.exe)?["']?\s+(?:\S+\s+)*?(?:-o|-u|-a|-p|-k|-c|--(?:url|user|pool|algo|coin|config|donate-level|wallet|server))\b`)
	// or fetched
	getsMiner = lazyre.Gated(`(?i)\b(?:curl|wget|git\s+clone|brew\s+install|apt(?:-get)?\s+install|docker\s+(?:run|pull)|pip3?\s+install|npm\s+i(?:nstall)?)\b[^;|&\n]*\b` + minerNames + `\b`)
	webMiner  = lazyre.Gated(`(?i)\bcoinhive\.anonymous\(|(?:\bsrc\s*=|https?://)[^\s>]*\b(?:coinhive|cryptoloot|coinimp)(?:\.min)?\.js\b`)
)

// mines is whether a line runs a miner, fetches one or names its pool.
func (r *reader) mines(n int, l string, at func(int) string, g ground) bool {
	if m := poolURL.FindStringIndex(l); m != nil && !inRegexPattern(l, m[0], m[1]) {
		if g == inShell || g == inBlock {
			return !saidOnly(l, m[0])
		}
		return true
	}
	if g == inConfig {
		return false
	}
	if webMiner.MatchString(l) && !inRegexAny(l, webMiner) {
		return true
	}
	return r.runsMatch(runsMiner, n, l, at, g) || r.runsMatch(getsMiner, n, l, at, g)
}
