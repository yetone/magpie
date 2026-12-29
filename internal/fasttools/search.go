package fasttools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/uncpath"
)

const (
	maxQueries = 20
	// a file bigger than this isn't searched: a bundle, a lock file, data
	maxSearchFile = 2 << 20
	// files listed at most: a home folder given as cwd isn't walked whole
	maxListed = 200000
	lineCut   = 240
)

type query struct {
	Kind       string `json:"kind"`
	Pattern    string `json:"pattern"`
	Path       string `json:"path"`
	Glob       string `json:"glob"`
	IgnoreCase bool   `json:"ignoreCase"`
	Context    int    `json:"context"`
	Max        int    `json:"max"`
}

func batchSearch(raw json.RawMessage) (string, error) {
	var a struct {
		Cwd     string  `json:"cwd"`
		Queries []query `json:"queries"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", fmt.Errorf("arguments: %w", err)
	}
	if len(a.Queries) == 0 {
		return "", fmt.Errorf("no queries")
	}
	if len(a.Queries) > maxQueries {
		return "", fmt.Errorf("%d queries: at most %d in one call", len(a.Queries), maxQueries)
	}
	dir, err := root(a.Cwd)
	if err != nil {
		return "", err
	}
	// the files are listed once, for every query that needs them
	var files []string
	var listErr error
	var listOnce sync.Once
	list := func() ([]string, error) {
		listOnce.Do(func() { files, listErr = listFiles(dir) })
		return files, listErr
	}
	out := make([]string, len(a.Queries))
	var wg sync.WaitGroup
	for i, q := range a.Queries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := runQuery(dir, q, list)
			head := fmt.Sprintf("## %d. %s %s", i+1, q.Kind, q.Pattern)
			if q.Path != "" {
				head += " in " + q.Path
			}
			if q.Glob != "" {
				head += " (" + q.Glob + ")"
			}
			if err != nil {
				out[i] = head + "\nerror: " + err.Error()
				return
			}
			out[i] = head + "\n" + res
		}()
	}
	wg.Wait()
	// each query gets a fair part of the room, so the first one's many
	// matches don't push out the rest
	share := outCap / len(out)
	for i, s := range out {
		if len(s) > share && share > 200 {
			out[i] = capTo(s, share)
		}
	}
	return strings.Join(out, "\n\n"), nil
}

// capTo cuts s to about n bytes at a line's end, saying how many lines were left.
func capTo(s string, n int) string {
	cut := n
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	if i := strings.LastIndexByte(s[:cut], '\n'); i > 0 {
		cut = i
	}
	rest := strings.Count(s[cut:], "\n")
	return s[:cut] + fmt.Sprintf("\n… %d more lines (narrow it with path, glob or max)", rest)
}

func runQuery(dir string, q query, list func() ([]string, error)) (string, error) {
	most := q.Max
	if most <= 0 {
		most = 40
	}
	most = min(most, 200)
	switch q.Kind {
	case "git":
		return gitQuery(dir, q.Pattern)
	case "glob":
		files, err := list()
		if err != nil {
			return "", err
		}
		re, err := globRE(q.Pattern)
		if err != nil {
			return "", err
		}
		var hit []string
		n := 0
		for _, f := range scoped(files, q) {
			if re.MatchString(f) || !strings.Contains(q.Pattern, "/") && re.MatchString(f[strings.LastIndexByte(f, '/')+1:]) {
				n++
				if len(hit) < most {
					hit = append(hit, f)
				}
			}
		}
		if n == 0 {
			return "no files", nil
		}
		s := strings.Join(hit, "\n")
		if n > len(hit) {
			s += fmt.Sprintf("\n… %d files in all", n)
		}
		return s, nil
	case "text", "regex":
		m, err := buildLineMatcher(q)
		if err != nil {
			return "", fmt.Errorf("regex: %w", err)
		}
		files, err := list()
		if err != nil {
			return "", err
		}
		return grep(dir, scoped(files, q), m, most, min(max(q.Context, 0), 5)), nil
	}
	return "", fmt.Errorf("kind %q: text, regex, glob or git", q.Kind)
}

// scoped is the files under q's path and matching q's glob.
func scoped(files []string, q query) []string {
	p := strings.Trim(filepath.ToSlash(q.Path), "/")
	p = strings.TrimPrefix(p, "./")
	var g *regexp.Regexp
	if q.Glob != "" && q.Kind != "glob" {
		g, _ = globRE(q.Glob)
	}
	if (p == "" || p == ".") && g == nil {
		return files
	}
	var out []string
	for _, f := range files {
		if p != "" && p != "." && f != p && !strings.HasPrefix(f, p+"/") {
			continue
		}
		if g != nil && !g.MatchString(f) && (strings.Contains(q.Glob, "/") || !g.MatchString(f[strings.LastIndexByte(f, '/')+1:])) {
			continue
		}
		out = append(out, f)
	}
	return out
}

type hit struct {
	file  string
	lines []string // already formatted
	n     int      // matches in the file
}

type lineMatcher struct {
	re         *regexp.Regexp
	lit        []byte // exact literal (when re == nil && !ignoreCase)
	litLower   []byte // lowercase ASCII literal (when re == nil && ignoreCase)
	ignoreCase bool
	needsLF    bool // normalize \r\n -> \n before regex matching
}

func isASCIIString(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func buildLineMatcher(q query) (lineMatcher, error) {
	if q.Kind == "text" && q.Pattern != "" && strings.IndexAny(q.Pattern, "\r\n") < 0 {
		if !q.IgnoreCase {
			return lineMatcher{lit: []byte(q.Pattern)}, nil
		}
		if isASCIIString(q.Pattern) {
			low := make([]byte, len(q.Pattern))
			for i := range len(q.Pattern) {
				c := q.Pattern[i]
				if 'A' <= c && c <= 'Z' {
					c += 'a' - 'A'
				}
				low[i] = c
			}
			return lineMatcher{litLower: low, ignoreCase: true}, nil
		}
	}
	pat := q.Pattern
	if q.Kind == "text" {
		pat = regexp.QuoteMeta(pat)
	}
	if q.IgnoreCase {
		pat = "(?i)" + pat
	}
	// ^ and $ are a line's: a file is first matched whole, so it is
	// skipped only when no line of it can match
	re, err := regexp.Compile("(?m)" + pat)
	if err != nil {
		return lineMatcher{}, err
	}
	return lineMatcher{re: re, needsLF: true}, nil
}

// containsFoldASCII says b holds lower, lower-case ASCII, in any case.
//
// Each case of its first letter is looked for again only once its last
// place is passed. Looked for from every place anew, a file of 2 MB with
// the one case in every byte and the other nowhere took 24 s.
func containsFoldASCII(b, lower []byte) bool {
	n := len(lower)
	if n == 0 {
		return true
	}
	if len(b) < n {
		return false
	}
	starts := b[:len(b)-n+1]
	next := func(c byte, from int) int {
		if k := bytes.IndexByte(starts[from:], c); k >= 0 {
			return from + k
		}
		return len(starts)
	}
	first, upper := lower[0], lower[0]
	lo, up := next(first, 0), len(starts)
	if 'a' <= first && first <= 'z' {
		upper = first - 'a' + 'A'
		up = next(upper, 0)
	}
	for {
		i := min(lo, up)
		if i == len(starts) {
			return false
		}
		match := true
		for j := 1; j < n; j++ {
			c := b[i+j]
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != lower[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
		if i == lo {
			lo = next(first, i+1)
		} else {
			up = next(upper, i+1)
		}
	}
}

func (m lineMatcher) matchBytes(b []byte) bool {
	if m.re != nil {
		return m.re.Match(b)
	}
	if m.ignoreCase {
		return containsFoldASCII(b, m.litLower)
	}
	return bytes.Contains(b, m.lit)
}

func (m lineMatcher) matchLine(l string) bool {
	if m.re != nil {
		return m.re.MatchString(l)
	}
	if m.ignoreCase {
		return containsFoldASCII([]byte(l), m.litLower)
	}
	return strings.Contains(l, string(m.lit))
}

// grep searches files side by side, keeping them in their listed order.
func grep(dir string, files []string, m lineMatcher, most, ctx int) string {
	hits := make([]*hit, len(files))
	var next atomic.Int64
	var found atomic.Int64
	limit := int64(most * 4)
	nFiles := int64(len(files))
	workers := min(runtime.NumCPU(), len(files))
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var buf []byte
			for {
				if found.Load() >= limit {
					return
				}
				i := next.Add(1) - 1
				if i >= nFiles {
					return
				}
				var h *hit
				h, buf = grepFile(dir, files[i], m, ctx, buf)
				if h != nil {
					hits[i] = h
					found.Add(int64(h.n))
				}
			}
		}()
	}
	wg.Wait()
	var b strings.Builder
	shownN, total, inFiles := 0, 0, 0
	for _, h := range hits {
		if h == nil {
			continue
		}
		total += h.n
		inFiles++
		for _, l := range h.lines {
			if shownN >= most {
				break
			}
			b.WriteString(l)
			b.WriteByte('\n')
			if !strings.HasPrefix(l, "  ") && l != "--" {
				shownN++
			}
		}
	}
	if total == 0 {
		return "no matches"
	}
	if total > shownN {
		fmt.Fprintf(&b, "… %d matches in %d files", total, inFiles)
		if next.Load() < nFiles {
			b.WriteString(" (search stopped early)")
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

func grepFile(dir, rel string, m lineMatcher, ctx int, buf []byte) (*hit, []byte) {
	p := filepath.Join(dir, filepath.FromSlash(rel))
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxSearchFile {
		return nil, buf
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, buf
	}
	defer f.Close()
	sz := int(fi.Size())
	if cap(buf) < sz+1 {
		buf = make([]byte, 0, max(sz+1, 32<<10))
	}
	b := buf[:0]
	for {
		if len(b) == cap(b) {
			if len(b) > maxSearchFile {
				return nil, buf
			}
			nb := make([]byte, len(b), min(cap(b)*2, maxSearchFile+1))
			copy(nb, b)
			b, buf = nb, nb
		}
		n, rerr := f.Read(b[len(b):cap(b)])
		b = b[:len(b)+n]
		if len(b) > maxSearchFile {
			return nil, buf
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, buf
		}
	}
	if bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		return nil, buf
	}
	// a CRLF line's $ is before its \r; skip allocating when no \r or literal match
	if m.needsLF && bytes.IndexByte(b, '\r') >= 0 {
		b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	}
	if !m.matchBytes(b) {
		return nil, buf
	}
	lines := strings.Split(string(b), "\n")
	h := &hit{file: rel}
	last := -1
	for i, l := range lines {
		if !m.matchLine(l) {
			continue
		}
		h.n++
		if ctx > 0 {
			from := max(i-ctx, last+1)
			if last >= 0 && from > last+1 {
				h.lines = append(h.lines, "--")
			}
			for j := from; j < i; j++ {
				h.lines = append(h.lines, fmt.Sprintf("  %s:%d- %s", rel, j+1, cutLine(lines[j])))
			}
		}
		h.lines = append(h.lines, fmt.Sprintf("%s:%d: %s", rel, i+1, cutLine(l)))
		last = i
		if ctx > 0 {
			for j := i + 1; j <= min(i+ctx, len(lines)-1); j++ {
				if m.matchLine(lines[j]) {
					break
				}
				h.lines = append(h.lines, fmt.Sprintf("  %s:%d- %s", rel, j+1, cutLine(lines[j])))
				last = j
			}
		}
	}
	return h, buf
}

func cutLine(l string) string {
	l = strings.TrimRight(l, "\r")
	if len(l) <= lineCut {
		return l
	}
	cut := lineCut
	for cut > 0 && !utf8Start(l[cut]) {
		cut--
	}
	return l[:cut] + "…"
}

// skipDirs aren't walked when the folder isn't a git checkout.
var skipDirs = []string{".git", "node_modules", ".hg", ".svn", ".venv", "venv", "__pycache__", ".next", ".turbo", ".cache", "target", "dist", "build", ".gradle", ".idea", "Pods", "DerivedData"}

// listFiles is the files under dir, slash-separated and relative: what git
// tracks and doesn't ignore in a checkout, the folder walked otherwise.
func listFiles(dir string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := gitOutput(ctx, dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err == nil {
		var files []string
		for _, f := range bytes.Split(out, []byte{0}) {
			if len(f) > 0 {
				files = append(files, string(f))
			}
			if len(files) >= maxListed {
				break
			}
		}
		// a file git still lists but that's deleted isn't searched
		return slices.Compact(files), nil
	}
	var files []string
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir {
				return err
			}
			return nil
		}
		if d.IsDir() {
			if p != dir && slices.Contains(skipDirs, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		r, _ := filepath.Rel(dir, p)
		files = append(files, filepath.ToSlash(r))
		if len(files) >= maxListed {
			return fs.SkipAll
		}
		return nil
	})
	return files, err
}

// globRE is glob as a regexp over a slash-separated path: * and ? within a
// name, ** across folders, {a,b} for either.
func globRE(glob string) (*regexp.Regexp, error) {
	glob = strings.TrimPrefix(filepath.ToSlash(glob), "./")
	var b strings.Builder
	b.WriteString("^")
	inBrace := false
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch {
		case c == '*' && i+1 < len(glob) && glob[i+1] == '*':
			i++
			if i+1 < len(glob) && glob[i+1] == '/' {
				i++
				b.WriteString("(?:.*/)?")
			} else {
				b.WriteString(".*")
			}
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		case c == '{':
			inBrace = true
			b.WriteString("(?:")
		case c == '}' && inBrace:
			inBrace = false
			b.WriteString(")")
		case c == ',' && inBrace:
			b.WriteString("|")
		case c == '[':
			j := strings.IndexByte(glob[i:], ']')
			if j < 0 {
				b.WriteString(`\[`)
				continue
			}
			cls := glob[i+1 : i+j]
			if strings.HasPrefix(cls, "!") {
				cls = "^" + cls[1:]
			}
			b.WriteString("[" + cls + "]")
			i += j
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil, fmt.Errorf("glob %q: %w", glob, err)
	}
	return re, nil
}

// gitRead are the git commands a git query runs: ones that only read.
var gitRead = []string{"status", "diff", "log", "show", "blame", "ls-files", "grep", "branch", "rev-parse", "shortlog", "describe", "ls-tree", "cat-file", "merge-base", "reflog", "tag"}

// gitNever are options that would have a read-only command write a file or
// run a program: a pager, an external diff, a text conversion. neverIn
// reads a word against them the way git does.
var gitNever = []string{"--output", "-O", "--open-files-in-pager", "--ext-diff", "--textconv", "--filters", "--exec", "--upload-pack"}

// neverIn is the option of gitNever that w is to git sub: written whole, cut
// short (git takes --open-files for --open-files-in-pager), or, for grep,
// behind other letters (-nO"cmd" is -n and -O"cmd").
func neverIn(sub, w string) string {
	if !strings.HasPrefix(w, "--") {
		if strings.HasPrefix(w, "-O") {
			return "-O"
		}
		if sub != "grep" || !strings.HasPrefix(w, "-") {
			return ""
		}
		for _, c := range w[1:] {
			if c == 'O' {
				return "-O"
			}
			if strings.ContainsRune("efmABC", c) {
				return "" // what follows is that option's value
			}
		}
		return ""
	}
	k, _, _ := strings.Cut(w, "=")
	if k == "--" || k == "--text" && sub != "cat-file" {
		return "" // --text is an option of its own, but cat-file's --textconv
	}
	for _, n := range gitNever {
		if strings.HasPrefix(n, k) {
			return n
		}
	}
	return ""
}

// strangersIn is why git isn't given w: it names a file on a stranger's
// computer (uncpath), by itself, as an option's value (--file=…, -f…) or
// behind a pathspec's signs (:(top)…). "" when it may be.
func strangersIn(w string) string {
	why := uncpath.Refusal(w)
	switch {
	case why != "":
	case strings.HasPrefix(w, "--"):
		if _, v, ok := strings.Cut(w, "="); ok {
			return strangersIn(v)
		}
	case strings.HasPrefix(w, "-"):
		for i := 2; i < len(w) && why == "" && isLetter(w[i-1]); i++ {
			why = uncpath.Refusal(w[i:])
		}
	case strings.HasPrefix(w, ":"):
		if i := strings.IndexAny(w, `/\`); i > 0 {
			why = uncpath.Refusal(w[i:])
		}
	}
	return why
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// gitListing are the options branch and tag take only to list; a word that
// isn't an option names a branch or tag to make, unless one of listWith
// says it is a pattern or a commit to list by.
var (
	gitListing = map[string][]string{
		"branch": {"-a", "--all", "-r", "--remotes", "-v", "-vv", "--verbose", "-l", "--list", "--contains", "--no-contains", "--merged", "--no-merged", "--points-at", "--show-current", "--sort", "--format", "--no-color", "--column", "--no-column", "-i", "--ignore-case"},
		"tag":    {"-l", "--list", "-n", "--contains", "--no-contains", "--merged", "--no-merged", "--points-at", "--sort", "--format", "--no-color", "--column", "--no-column", "-i", "--ignore-case"},
	}
	listWith = []string{"-l", "--list", "--contains", "--no-contains", "--merged", "--no-merged", "--points-at", "--sort", "--format"}
)

// onlyListing says why git sub args would change something, for branch,
// tag and reflog, which list but can also make, move and delete.
func onlyListing(sub string, args []string) error {
	if sub == "reflog" {
		if len(args) > 0 && slices.Contains([]string{"expire", "delete", "drop", "write"}, args[0]) {
			return fmt.Errorf("git reflog %s: only listing", args[0])
		}
		return nil
	}
	allowed, ok := gitListing[sub]
	if !ok {
		return nil
	}
	pattern := false
	for _, w := range args {
		k, _, _ := strings.Cut(w, "=")
		if slices.Contains(listWith, k) {
			pattern = true
		}
	}
	for _, w := range args {
		if !strings.HasPrefix(w, "-") {
			if !pattern {
				return fmt.Errorf("git %s %s: only listing (add --list to list by a pattern)", sub, w)
			}
			continue
		}
		k, _, _ := strings.Cut(w, "=")
		if !slices.Contains(allowed, k) && !(sub == "tag" && strings.HasPrefix(w, "-n")) {
			return fmt.Errorf("git %s %s: only listing", sub, w)
		}
	}
	return nil
}

// listed is git sub's args with the command told to list, whatever git
// makes of a word in them: --sort and --format name no pattern, so
// "branch --sort=refname x" would make a branch x, and a reflog command
// this list doesn't know could change something.
func listed(sub string, args []string) []string {
	first := ""
	if len(args) > 0 {
		first = args[0]
	}
	switch sub {
	case "branch":
		if len(args) == 1 && first == "--show-current" {
			return args // git refuses it beside --list
		}
		return append([]string{"--list"}, args...)
	case "tag":
		return append([]string{"--list"}, args...)
	case "reflog":
		if first == "list" || first == "exists" {
			return args
		}
		if first == "show" {
			args = args[1:]
		}
		// show takes log's options, -p too
		return append([]string{"show", "--no-ext-diff", "--no-textconv"}, args...)
	}
	return args
}

func gitQuery(dir, args string) (string, error) {
	words, err := splitWords(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(args), "git ")))
	if err != nil {
		return "", err
	}
	if len(words) == 0 {
		return "", fmt.Errorf("no git command")
	}
	sub := words[0]
	if !slices.Contains(gitRead, sub) {
		return "", fmt.Errorf("git %s: only read-only commands (%s)", sub, strings.Join(gitRead, ", "))
	}
	// the words after a -- too: it may be another option's value
	// (grep -e -- -Ocmd), which ends nothing
	for _, w := range words[1:] {
		if neverIn(sub, w) != "" {
			return "", fmt.Errorf("git %s %s: not in a read-only search", sub, w)
		}
		if why := strangersIn(w); why != "" {
			if sub == "grep" { // it can't be told from a pattern ("// TODO")
				why += ". To search for it as text, use a query of kind text or regex"
			}
			return "", fmt.Errorf("git %s %s: %s", sub, w, why)
		}
	}
	if err := onlyListing(sub, words[1:]); err != nil {
		return "", err
	}
	full := []string{sub}
	switch sub {
	case "diff", "log", "show":
		full = append(full, "--no-ext-diff", "--no-textconv", "--no-color")
	case "blame":
		full = append(full, "--no-textconv")
	}
	if sub == "grep" {
		full = append(full, "-n", "--no-color")
	}
	full = append(full, listed(sub, words[1:])...)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if why := uncpath.GitLedAway(dir); why != "" {
		return "", fmt.Errorf("the folder's .git leads elsewhere: magpie %s", why)
	}
	out, err := proc.CombinedOutputOf(gitCommand(ctx, dir, full...))
	s := strings.TrimRight(string(out), "\n")
	if err != nil {
		if s == "" {
			return "", err
		}
		if sub == "grep" && strings.TrimSpace(s) == "" {
			return "no matches", nil
		}
		return "", fmt.Errorf("%v: %s", err, s)
	}
	if s == "" {
		return "(nothing)", nil
	}
	return s, nil
}

// gitCommand is git with args in dir. A folder that is itself laid out as a
// repository (HEAD, objects, refs) isn't taken for one: a project can hold
// such a folder among its files, and its config names programs git runs.
func gitCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := proc.CommandContext(ctx, "git", append([]string{"--no-pager", "-c", "safe.bareRepository=explicit", "-C", dir}, args...)...)
	cmd.Env = gitEnv()
	return cmd
}

// gitOutput is what gitCommand prints. git isn't started where the folder's
// .git leads to a stranger's computer (uncpath.GitLedAway).
func gitOutput(ctx context.Context, dir string, args ...string) ([]byte, error) {
	if why := uncpath.GitLedAway(dir); why != "" {
		return nil, fmt.Errorf("the folder's .git leads elsewhere: magpie %s", why)
	}
	return proc.OutputOf(gitCommand(ctx, dir, args...))
}

// gitEnv is git's environment with nothing that would run a program.
func gitEnv() []string {
	env := []string{"GIT_PAGER=cat", "PAGER=cat", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0"}
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		switch k {
		case "GIT_PAGER", "PAGER", "GIT_EXTERNAL_DIFF", "GIT_TERMINAL_PROMPT", "GIT_OPTIONAL_LOCKS", "GIT_EDITOR", "GIT_SSH_COMMAND":
			continue
		}
		env = append(env, e)
	}
	return env
}

// splitWords reads s as a shell would its words: '…' and "…" quote, a
// backslash escapes the next character. Nothing is expanded.
func splitWords(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	in := false
	var q byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case q != 0:
			if c == q {
				q = 0
			} else if c == '\\' && q == '"' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			} else {
				cur.WriteByte(c)
			}
		case c == '\'' || c == '"':
			q = c
			in = true
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			in = true
		case c == ' ' || c == '\t' || c == '\n':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		case strings.IndexByte("|;&<>`$", c) >= 0:
			return nil, fmt.Errorf("git arguments are words only, not shell (%q)", string(c))
		default:
			cur.WriteByte(c)
			in = true
		}
	}
	if q != 0 {
		return nil, fmt.Errorf("an unclosed quote")
	}
	if in {
		words = append(words, cur.String())
	}
	return words, nil
}
