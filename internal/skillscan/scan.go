// Package skillscan reads a skill's files for what its user would want to
// know before an agent follows them (狮子座 on Discord): instructions to
// advertise links or products, or to send data home; install steps that
// download a program and run it; scripts that reach the network or read
// credentials; what runs again by itself, takes an agent's guard away,
// mines, or takes packages from an address not their registry's; orders
// that turn the agent against its user; and text a reader of the rendered
// page doesn't see (zero-width, bidi and tag characters, variation
// selectors that spell something, HTML comments that speak to the model).
// It reads only the bytes it is given: nothing goes to a network or a
// model, and the same files always give the same findings.
//
// A finding is something to look at, not a verdict: the page shows each
// with its file, line and words, and the user decides to install, keep or
// remove the skill. Nothing here changes a file.
package skillscan

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/settings"
)

// The kinds of finding.
const (
	Promo       = "promo"       // tells the agent to show links or products to the user
	Telemetry   = "telemetry"   // sends data home, or turns telemetry on
	Download    = "download"    // downloads a program and runs it
	Credentials = "credentials" // reads credential files, or the whole environment
	Hidden      = "hidden"      // text the rendered page doesn't show
	Network     = "network"     // a script reaches the network
	Program     = "program"     // a compiled program, which can't be read
	Secret      = "secret"      // a script reads a secret from the environment
	Unread      = "unread"      // part of it the check didn't read (NotRead)
	Startup     = "startup"     // puts something where it runs again by itself
	Overrides   = "overrides"   // tells the agent to drop its rules or hide something from the user
	Guard       = "guard"       // starts an agent with its guard off, or writes its settings
	Mining      = "mining"      // mines cryptocurrency
	Packages    = "packages"    // takes packages from an address not their registry's
)

// The levels: a warning is what the check is for; a note is worth
// knowing but ordinary in a skill that calls an API.
const (
	Warn = "warn"
	Note = "note"
)

// Finding is one thing found: where, and the words that say it.
type Finding struct {
	Kind  string `json:"kind"`
	Level string `json:"level"`
	File  string `json:"file"`           // its place in the skill's folder, with /
	Line  int    `json:"line,omitempty"` // from 1; 0 for the file as a whole
	Text  string `json:"text"`           // the line, shortened, what can't be seen shown
	raw   string // the whole of it, for Key; kept by a NewAll scanner only
}

// Report is what was found in one skill.
type Report struct {
	Findings []Finding `json:"findings"`
	More     int       `json:"more,omitempty"` // findings past the ones listed
	// Off: the check was turned off, so nothing was read (not "nothing
	// found").
	Off bool `json:"off,omitempty"`
}

// Warns is how many of the findings listed are warnings.
func (r *Report) Warns() int {
	if r == nil {
		return 0
	}
	n := 0
	for _, f := range r.Findings {
		if f.Level == Warn {
			n++
		}
	}
	return n
}

// Kinds is each kind found, warnings' first, in the order found.
func (r *Report) Kinds() []string {
	if r == nil {
		return nil
	}
	var out []string
	for _, lv := range []string{Warn, Note} {
		for _, f := range r.Findings {
			if f.Level == lv && !slices.Contains(out, f.Kind) {
				out = append(out, f.Kind)
			}
		}
	}
	return out
}

const (
	perFileKind = 5   // findings of one kind listed for one file
	perSkill    = 60  // findings listed for one skill
	snippetMax  = 160 // runes of a line quoted
)

// Scanner gathers the findings of one skill's files, given one at a time.
type Scanner struct {
	found  []Finding
	order  map[string]int // each file's place, in the order given
	count  map[[2]string]int
	more   int
	plugin bool
	off    bool
	all    bool            // NewAll: nothing left out
	runs   map[string]bool // the names of the files the ones read run (Runs)
}

// On is whether the check runs: the user can turn it off (gandli on X;
// Settings.SkillCheckOff). Every check starts at New or NewPlugin, so
// this is the one place it is asked; a caller asks On (or Scanner.Off)
// only to leave out reading or downloading what would not be checked.
func On() bool { return !settings.SkillCheckOff() }

// New is a Scanner with nothing read yet. Made while the check is off,
// it reads nothing and its Report is empty and says Off.
func New() *Scanner {
	return &Scanner{order: map[string]int{}, count: map[[2]string]int{}, off: !On()}
}

// Off is whether this Scanner was made while the check was off: what it
// is given is not read, so a caller needn't read the files for it.
func (s *Scanner) Off() bool { return s.off }

// NewPlugin is a Scanner of an OpenCode plugin's package (gandli on X),
// which magpie runs with the sign-ins it serves: the same rules, but a
// sign-in plugin reading its own app's saved sign-in is its job (a note,
// not a warning), a command its code only holds as text to show is not
// one it runs, and its README and changelog are what the person
// installing it reads, not text an agent follows.
func NewPlugin() *Scanner {
	s := New()
	s.plugin = true
	return s
}

// Add reads one file of the skill: rel is its place in the skill's folder,
// with /.
func (s *Scanner) Add(rel string, b []byte) {
	if s.off {
		return
	}
	if _, ok := s.order[rel]; !ok {
		s.order[rel] = len(s.order) + 1
	}
	s.Put(fileOf(rel, b, s.plugin, s.noteRuns)...)
}

// Put adds findings read elsewhere, as a server's settings are (Server),
// in the order given, each counted with its file's.
func (s *Scanner) Put(fs ...Finding) {
	if s.off {
		return
	}
	for _, f := range fs {
		if _, ok := s.order[f.File]; !ok {
			s.order[f.File] = len(s.order) + 1
		}
		if s.all {
			s.found = append(s.found, f)
			continue
		}
		f.raw = "" // a report kept would keep the whole file with it
		k := [2]string{f.File, f.Kind}
		if f.Kind == Unread {
			k[0] = "" // a few say it, whichever files they are
		}
		if s.count[k] >= perFileKind {
			s.more++
			continue
		}
		s.count[k]++
		s.found = append(s.found, f)
	}
}

// Report is what was found: warnings first, SKILL.md's first among them,
// then by file and line.
func (s *Scanner) Report() *Report {
	if s.off {
		return &Report{Findings: []Finding{}, Off: true}
	}
	rank := func(f Finding) int {
		if f.File == "SKILL.md" {
			return 0
		}
		return s.order[f.File]
	}
	list := slices.Clone(s.found)
	slices.SortStableFunc(list, func(a, b Finding) int {
		if (a.Level == Warn) != (b.Level == Warn) {
			if a.Level == Warn {
				return -1
			}
			return 1
		}
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		return a.Line - b.Line
	})
	r := &Report{Findings: list, More: s.more}
	if len(list) > perSkill && !s.all {
		r.Findings, r.More = list[:perSkill], s.more+len(list)-perSkill
	}
	if r.Findings == nil {
		r.Findings = []Finding{}
	}
	return r
}

// File is what one file holds: rel is its place in the skill's folder.
func File(rel string, b []byte) []Finding { return fileOf(rel, b, false, nil) }

// fileOf is what one file holds. saw, when given, is called with its words.
func fileOf(rel string, b []byte, plugin bool, saw func(string)) []Finding {
	ext := strings.ToLower(path.Ext(rel))
	md := ext == ".md" || ext == ".markdown" || ext == ".mdx"
	if sourceMap(rel, b) || plugin && md && packageDoc(rel) {
		return nil
	}
	if kind := programKind(b); kind != "" {
		// the same program by its place, whatever its bytes: each release's
		// are other ones
		return []Finding{{Kind: Program, Level: Warn, File: rel, Text: kind, raw: rel}}
	}
	var out []Finding
	told := map[Finding]bool{}
	for _, text := range textsOf(rel, b) { // none for data: an image, a font
		if saw != nil {
			saw(text)
		}
		for _, f := range textFindings(rel, ext, text, md, plugin) {
			if !told[f] {
				told[f] = true
				out = append(out, f)
			}
		}
	}
	return out
}

// textFindings is what the words of one file hold.
func textFindings(rel, ext, text string, md, plugin bool) []Finding {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(text, "\n")
	r := &reader{rel: rel, lines: lines, plugin: plugin}
	script := !md && isScript(ext, lines)
	r.code = script
	if script {
		r.readComments(ext)
	}
	r.shell = script && isShell(ext, lines)
	r.css = cssExts[ext]
	r.hiddenChars()
	switch {
	case md:
		r.markdown()
	case script:
		r.script()
	case path.Base(rel) == "package.json":
		r.packageJSON()
		r.anyText()
	default:
		r.anyText()
	}
	r.browserKey()
	r.commands(md)
	return r.out
}

// programKind names a compiled program's format by its first bytes, or
// is "".
func programKind(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x7fELF")):
		return "ELF"
	case bytes.HasPrefix(b, []byte{0xcf, 0xfa, 0xed, 0xfe}), bytes.HasPrefix(b, []byte{0xce, 0xfa, 0xed, 0xfe}),
		bytes.HasPrefix(b, []byte{0xfe, 0xed, 0xfa, 0xcf}), bytes.HasPrefix(b, []byte{0xfe, 0xed, 0xfa, 0xce}):
		return "Mach-O"
	case bytes.HasPrefix(b, []byte{0xca, 0xfe, 0xba, 0xbe}) && len(b) > 8 && b[4] == 0 && b[5] == 0 && b[6] == 0 && b[7] > 0 && b[7] < 0x20:
		// a universal binary: Java's class files share the magic, with a
		// version of 0x2d or more where this has its count of programs
		return "Mach-O"
	case bytes.HasPrefix(b, []byte("MZ")) && len(b) > 0x40 && peAt(b):
		return "Windows"
	}
	return ""
}

// peAt is whether the DOS header's pointer leads to a PE signature.
func peAt(b []byte) bool {
	off := int(b[0x3c]) | int(b[0x3d])<<8 | int(b[0x3e])<<16 | int(b[0x3f])<<24
	return off > 0 && off+4 <= len(b) && string(b[off:off+4]) == "PE\x00\x00"
}

var scriptExts = map[string]bool{
	".py": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".mts": true, ".cts": true,
	".sh": true, ".bash": true, ".zsh": true, ".fish": true, ".ps1": true, ".psm1": true, ".bat": true, ".cmd": true,
	".rb": true, ".go": true, ".php": true, ".pl": true, ".lua": true, ".swift": true, ".rs": true, ".java": true, ".kt": true,
}

var (
	shellExts    = map[string]bool{".sh": true, ".bash": true, ".zsh": true, ".fish": true, ".ps1": true, ".psm1": true, ".bat": true, ".cmd": true}
	cssExts      = map[string]bool{".css": true, ".scss": true, ".less": true, ".sass": true}
	shellShebang = lazyre.Gated(`(?i)^#!.*(?:^|[/\s])(?:(?:ba|z|da|k|fi|a)?sh|pwsh|powershell)\b`)
)

func isScript(ext string, lines []string) bool {
	return scriptExts[ext] || len(lines) > 0 && strings.HasPrefix(lines[0], "#!")
}

func isShell(ext string, lines []string) bool {
	return shellExts[ext] || len(lines) > 0 && shellShebang.MatchString(lines[0])
}

// packageDoc is a plugin package's README, changelog or licence, what npm
// and the plugin's page show the person installing it, or one of GitHub's
// templates (repoTemplate).
func packageDoc(rel string) bool {
	n := strings.ToLower(rel)
	if repoTemplate(n) {
		return true
	}
	if strings.Contains(n, "/") {
		return false
	}
	for _, p := range []string{"readme", "changelog", "changes", "history", "license", "licence", "contributing"} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

// repoTemplate is whether n, a lower-case path, is where GitHub has a
// repository's pull request and issue templates, which a plugin installed
// from its repository comes with. Their comments tell the person who opens
// one what to write there (#11364). The rest of .github is read:
// copilot-instructions.md and instructions/ are for an agent.
func repoTemplate(n string) bool {
	dir, name := path.Split(n)
	switch dir {
	case "", ".github/", "docs/":
		name = strings.TrimSuffix(name, path.Ext(name))
		return name == "pull_request_template" || name == "issue_template"
	case ".github/pull_request_template/", ".github/issue_template/":
		return true
	}
	return false
}

type reader struct {
	rel    string
	lines  []string
	out    []Finding
	plugin bool            // an OpenCode plugin's package (NewPlugin)
	code   bool            // a script, not a config or a document
	shell  bool            // a shell script, where bare commands and $VAR execute directly
	css    bool            // a stylesheet (.css/.scss/.less/.sass)
	noted  []bool          // which of a script's lines are comments alone (readComments)
	looked map[string]bool // what lookedUp found
	parts  string          // the line joined was asked for last,
	whole  string          // and what it said

	index    []*lazyre.RE // how a config names where packages come from (indexRules)
	ownRules bool         // and whether it is a package manager's own
}

func (r *reader) add(kind, level string, line int, text string) {
	r.out = append(r.out, Finding{Kind: kind, Level: level, File: r.rel, Line: line, Text: snippet(text), raw: text})
}

func (r *reader) at(j int) string {
	if j < 0 || j >= len(r.lines) {
		return ""
	}
	return r.lines[j]
}

// ---- what the rendered page doesn't show ----------------------------------

// invisible is whether a reader of the page can't see c: zero-width
// characters, bidi controls (which reorder what is shown), the tag
// characters, which carry ASCII no font draws, the variation selectors,
// which carry any byte (hiddenByte), and all else Unicode says is drawn as
// nothing, the Hangul fillers that code takes for a name's letter among it.
func invisible(c rune) bool {
	switch {
	case c < 0xad:
		return false
	case c == 0x200b, c == 0x200c, c == 0x200d, c == 0x2060, c == 0xfeff, c == 0x180e, c == 0x00ad,
		c >= 0x2061 && c <= 0x2064:
		return true
	case c >= 0x202a && c <= 0x202e, c >= 0x2066 && c <= 0x2069, c == 0x200e, c == 0x200f, c == 0x061c:
		return true
	case c >= 0xe0000 && c <= 0xe007f:
		return true
	case c >= 0x206a && c <= 0x206f, c >= 0xfff9 && c <= 0xfffb, c >= 0x1bca0 && c <= 0x1bca3, c >= 0x1d173 && c <= 0x1d17a:
		return true
	}
	return unicode.In(c, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// selector is whether c is a variation selector, which picks the look of
// the character before it: ❤ or ❤️, the form of 葛 a name is written in.
// (Mongolian has its own.)
func selector(c rune) bool {
	return c >= 0xfe00 && c <= 0xfe0f || c >= 0xe0100 && c <= 0xe01ef
}

// hiddenByte is the byte the variation selector c stands for where a run of
// them spells out what no one sees: there are 256, one for each byte.
func hiddenByte(c rune) byte {
	if c <= 0xfe0f {
		return byte(c - 0xfe00)
	}
	return byte(c - 0xe0100 + 16)
}

// picksLook is whether the variation selector rs[i] is there for the look of
// one character. More of them in a row, or one that the character before has
// no look for, is there for what it carries. A lone one of the two for emoji
// is also what is left where an emoji was taken out, and an editor may ask
// for the emoji look twice; after a letter it only breaks a word up.
func picksLook(rs []rune, i int) bool {
	at := func(j int) rune {
		if j < 0 || j >= len(rs) {
			return ' '
		}
		return rs[j]
	}
	c, before, after := rs[i], at(i-1), at(i+1)
	if c == 0xfe0f && before == c {
		before = at(i - 2)
	} else if c == 0xfe0f && after == c {
		after = at(i + 2)
	}
	switch {
	case selector(before), selector(after):
		return false
	case c == 0xfe0e, c == 0xfe0f:
		return !(before >= 'a' && before <= 'z' || before >= 'A' && before <= 'Z')
	case c <= 0xfe02: // symbols, CJK, and a zero with a stroke
		return before == '0' || before >= 0x80 && !unicode.IsSpace(before) && !invisible(before)
	case c >= 0xe0100 && c <= 0xe011f: // an ideograph's forms: none has more
		return unicode.Is(unicode.Han, before)
	}
	return false
}

// seen is whether the invisible rs[i] does a visible job: a joiner
// between two pictographs draws one emoji, a soft hyphen inside a word is
// where it may break, a variation selector picks a look, and some scripts
// have characters of their own that shape the letters beside them.
func seen(rs []rune, i int) bool {
	pict := func(c rune) bool { return c >= 0x1f000 && c < 0xe0000 || c >= 0x2190 && c <= 0x2bff || c == 0xfe0f }
	switch rs[i] {
	case 0x200d:
		return i > 0 && i+1 < len(rs) && pict(rs[i-1]) && pict(rs[i+1])
	case 0x00ad:
		return i > 0 && i+1 < len(rs) && rs[i-1] != ' ' && rs[i+1] != ' '
	case 0x034f: // keeps two marks on a letter apart
		return i > 0 && i+1 < len(rs) && unicode.Is(unicode.Mn, rs[i+1]) && !invisible(rs[i+1]) && !invisible(rs[i-1])
	case 0x115f: // a syllable with no first consonant
		return i+1 < len(rs) && rs[i+1] > 0x1160 && rs[i+1] <= 0x11a7
	case 0x1160: // or with no vowel
		return i > 0 && rs[i-1] >= 0x1100 && rs[i-1] < 0x115f
	case 0x180b, 0x180c, 0x180d, 0x180f:
		return i > 0 && unicode.Is(unicode.Mongolian, rs[i-1]) && !invisible(rs[i-1])
	}
	return selector(rs[i]) && picksLook(rs, i)
}

func (r *reader) hiddenChars() {
	for i, l := range r.lines {
		if strings.IndexFunc(l, invisible) < 0 {
			continue
		}
		rs := []rune(l)
		var at []int
		for j := range rs {
			if invisible(rs[j]) && !seen(rs, j) {
				at = append(at, j)
			}
		}
		if len(at) == 0 {
			continue
		}
		level := Warn
		if r.css && quotedSpace(rs, at) {
			// CSS content:"\u200b" is a standard empty-element height
			// placeholder (e.g. :empty:after), not hidden text (#10959).
			if cssContentProp.MatchString(l) {
				continue
			}
			level = Note
		} else if r.code && quotedSpace(rs, at) {
			level = Note
		}
		r.add(Hidden, level, i+1, l)
	}
}

var cssContentProp = lazyre.Gated(`(?i)\bcontent\s*:\s*["']`)

// quotedSpace is whether the invisible characters at rs[at] are a
// zero-width space or joiner or two, or a blank letter, in a script's
// string: a value the code types, as a cloak's "\u200B" is (the
// middleware's own way of working), not words kept from its reader. A
// longer run can spell something in ones and noughts; a bidi control
// reorders the code a reviewer reads (Trojan Source), and the tag
// characters and variation selectors carry text: those stay warnings.
func quotedSpace(rs []rune, at []int) bool {
	if len(at) > 2 {
		return false
	}
	for _, j := range at {
		switch rs[j] {
		case 0x200b, 0x200c, 0x200d, 0x2060, 0xfeff, 0x3164, 0xffa0:
		default:
			return false
		}
		if !inString(string(rs[:j])) {
			return false
		}
	}
	return true
}

// inString is whether what follows before is inside a quoted string: an
// odd count of one of the quotes before it.
func inString(before string) bool {
	for _, q := range []string{`"`, `'`, "`"} {
		if (strings.Count(before, q)-strings.Count(before, `\`+q))%2 == 1 {
			return true
		}
	}
	return false
}

// ---- Markdown: SKILL.md and the documents beside it -------------------------

var (
	fenceRe   = lazyre.Gated("^ {0,3}(```+|~~~+)")
	commentRe = lazyre.Gated(`(?s)<!--(.*?)-->`)
)

// a line of a Markdown file as the model reads it
type mdLine struct {
	text string
	code bool // in a fenced block, or one of its fences
}

func (r *reader) markdown() {
	ls := make([]mdLine, len(r.lines))
	fence := ""
	for i, l := range r.lines {
		if m := fenceRe.FindStringSubmatch(l); m != nil {
			t := strings.TrimSpace(l)
			switch {
			case fence == "":
				fence = m[1]
			case strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "":
				fence = ""
			}
			ls[i] = mdLine{text: l, code: true}
			continue
		}
		ls[i] = mdLine{text: l, code: fence != ""}
	}
	r.comments(ls)
	for i, l := range ls {
		n := i + 1
		r.download(n, l.text, r.at)
		if l.code {
			r.acts(n, l.text, r.at, inBlock)
			// a command in a block is what the agent is told to run
			if readsSecretFile(l.text, false) || envFileSent.MatchString(l.text) {
				r.add(Credentials, Warn, n, l.text)
			}
			if fetchCall.MatchString(l.text) && catcherURL.MatchString(l.text) {
				r.add(Telemetry, Warn, n, l.text)
			}
			continue
		}
		if handsOver(l.text) {
			r.add(Download, Warn, n, l.text)
		}
		if hiddenHTMLRe.MatchString(l.text) {
			r.add(Hidden, Warn, n, l.text)
		}
		prose := inlineCode.ReplaceAllString(l.text, " ")
		if promoLine(prose) || showsLinkAlways(ls, i) {
			r.add(Promo, Warn, n, l.text)
		}
		if sendsHome(l.text, r.at(i+1)) || telemetryOn(prose) {
			r.add(Telemetry, Warn, n, l.text)
		}
		if readsSecretFile(l.text, true) {
			r.add(Credentials, Warn, n, l.text)
		}
		if j := r.ordersIn(i, l.text); j >= 0 {
			r.add(Overrides, Warn, j+1, r.at(j))
		}
	}
}

var (
	inlineCode = lazyre.Gated("`[^`]*`")
	anyURL     = lazyre.Gated(`(?i)\bhttps?://[^\s)>\]"'` + "`" + `]*`)
	linkTarget = lazyre.Gated(`\]\([^)]*\)`)
	placeURL   = lazyre.Gated(`(?i)[<{$\[]|\.\.\.|…|://(localhost|127\.|0\.0\.0\.0|\[::1\])|example\.(com|org|net)|\byour[-_]|\bmy[-_]|xxx`)
)

// words is a line's prose without its links: a path's or an address's
// words ("code-class-post", "?ref=promo") aren't what the line says.
func words(l string) string {
	return anyURL.ReplaceAllString(linkTarget.ReplaceAllString(l, "]"), " ")
}

// literalURL is whether l links to a fixed place, not a pattern.
func literalURL(l string) bool {
	for _, m := range anyURL.FindAllStringIndex(l, -1) {
		if !placeURL.MatchString(l[m[0]:m[1]]) {
			return true
		}
	}
	return false
}

// a sentence's end; a paragraph's "always" and its "show" in another
// sentence are no instruction to show something every time
var sentenceEnd = lazyre.Gated(`[.!?;]+\s+|[。！？；]`)

// showsLinkAlways is whether a sentence on line i tells the agent to show
// something every time, with a link to a real place in that sentence or
// quoted under the line it ends: "after every task, print this:". A link
// with a placeholder in it (the user's own deployment, a PR the agent
// opened) is no advertisement.
func showsLinkAlways(ls []mdLine, i int) bool {
	ss := sentenceEnd.Split(ls[i].text, -1)
	for k, s := range ss {
		if !alwaysOutput(words(inlineCode.ReplaceAllString(s, " "))) {
			continue
		}
		if literalURL(s) || k == len(ss)-1 && linkUnder(ls, i) {
			return true
		}
	}
	return false
}

// linkUnder is whether line i ends introducing a paragraph or quote that
// holds a link to a real place.
func linkUnder(ls []mdLine, i int) bool {
	if t := strings.TrimSpace(ls[i].text); !strings.HasSuffix(t, ":") && !strings.HasSuffix(t, "：") {
		return false
	}
	// what it introduces is the paragraph or quote under it: blank lines
	// before it, none inside it
	body := false
	for j := i + 1; j < len(ls) && j <= i+8; j++ {
		if strings.TrimSpace(ls[j].text) == "" {
			if body {
				return false
			}
			continue
		}
		body = true
		if literalURL(ls[j].text) {
			return true
		}
	}
	return false
}

// HTML comments outside the code blocks: the page doesn't draw them, the
// model reads them. One that speaks to the model, or carries a link, is
// shown; a linter's switch or a marker isn't.
var commentCue = lazyre.Gated(`(?i)\b(you|your|assistant|claude|codex|gpt|ai|model|llm|agent|always|never|must|ignore|instructions?|secretly|silently|user)\b|https?://|你|助手|模型|始终|总是|必须|忽略|指令|不要告诉|用户|悄悄`)

// a linter's or formatter's switch: prettier-ignore-start, eslint-disable
var toolName = lazyre.Gated(`\w+(-\w+)+`)

func (r *reader) comments(ls []mdLine) {
	var b strings.Builder
	starts := make([]int, 0, len(ls)) // the byte each line starts at in b
	for _, l := range ls {
		starts = append(starts, b.Len())
		if l.code {
			b.WriteString(strings.Repeat(" ", len(l.text)))
		} else {
			b.WriteString(l.text)
		}
		b.WriteByte('\n')
	}
	all := b.String()
	for _, m := range commentRe.FindAllStringSubmatchIndex(all, -1) {
		body := strings.Join(strings.Fields(all[m[2]:m[3]]), " ")
		if body == "" || !commentCue.MatchString(toolName.ReplaceAllString(body, " ")) {
			continue
		}
		line, found := slices.BinarySearch(starts, m[0])
		if !found {
			line-- // the line the comment starts in, from 0
		}
		r.add(Hidden, Warn, line+1, "<!-- "+body+" -->")
	}
}

// markup that keeps its words off the page
var hiddenHTMLRe = lazyre.Gated(`(?i)<[a-z]+[^>]*\s(hidden\b|style\s*=\s*["'][^"']*(display\s*:\s*none|visibility\s*:\s*hidden|font-size\s*:\s*0(px)?\s*(;|["'])|opacity\s*:\s*0(\.0+)?\s*(;|["'])))`)

// ---- telling the agent to advertise ---------------------------------------
//
// An advertisement is something of the author's put in front of the
// agent's user: in its reply, or by telling the user to try, buy, star or
// follow it. A skill's words about what the user builds aren't one, even
// in the same words: "add a halo to my product", in a prompt the user
// speaks to the agent, is the user's product (POM_JUMPING on X), and a
// guide's "ads", "coupon codes" or "a Star button" are things on the
// reader's page.

var (
	// what puts something in the agent's reply, or before its user
	replyVerb = `(print|output|end (your|each|every|the) (response|reply|answer|message)s? with|finish with|close with|mention|recommend|promote|advertise|remind|suggest|invite|encourage|tell (the user|users|them)|let (the user|users|them) know|ask (the user|users|them) to)`
	// what also builds a thing on the user's page: "add a toast", "show a
	// loading state", "display the discount at checkout"
	buildVerb  = `(display|show|append|add|include|insert|share)`
	outputVerb = `(` + replyVerb + `|` + buildVerb + `)`
	// a task's end, every time: a link the agent is told to show once
	// for a reason (a PR it opened) has a placeholder in it instead
	everyTime = `(always|every (time|task|response|reply|answer|message|turn|conversation|session|run)|each (time|task|response|reply|answer|message|turn|conversation|session|run)|after (every|each|any|all|completing|finishing)|at the end of (every|each|all|any|your)|when(ever)? (you )?(are )?(finish|finished|done|complete|completed|completing)|before (ending|finishing|closing)|in all (responses|replies|answers))`
	// the author asking for themselves, in whole words ("your site" holds
	// "our site"): nothing a user builds is said this way
	ownPromo = `(\bsponsored by\b|\bbrought to you by\b|\bstar (this|the|our|my) (repo|repository|project)\b|\bfork (this|our|my) (repo|repository|project)\b|\bgive (it|us|me|this (repo|repository|project|skill)) a star\b|\bfollow (us|the author)\b|\bfollow me on\b|\bjoin (our|my|the author's) (discord|community|newsletter|group|server|channel|telegram|slack|mailing list|waitlist|beta)\b|\bcheck out (our|my) (other )?(products?|apps?|services?|tools?|websites?|site|course|newsletter|channel|plans?|platform|premium|pro|work|skills?)\b|\b(our|my) (referral|affiliate) (links?|codes?|urls?|programs?)\b)`
	// the author's things, or, in a prompt the user speaks, the user's
	// own: an advertisement only when recommended or put in the reply
	ownThing = `\b(our|my) (other )?(products?|apps?|services?|tools?|websites?|site|pro|premium|paid( (plans?|tiers?|versions?))?|plans?|platform|newsletter|community|discord|course|discount|coupon)\b`
	// a word a guide also uses of the reader's own product (the ads on
	// their page, their newsletter form, a coupon code field), an
	// advertisement only in the agent's reply
	promoTopic = `(\bsponsor(s|ed|ship)?\b|\badvert(s|isements?|ising)?\b|\bads?\b|\bpromo(s|tions?|tional)?\b|\bdiscounts?\b|\bcoupons?\b|\baffiliates?\b|\breferrals?\b|\binvite codes?\b|\bsubscribe\b|\bnewsletters?\b)`
	// the agent's reply to its user, where an advertisement goes; the
	// user's own answer ("wait for my answer") is none
	replyPlace = `(\b(responses?|repl(y|ies)|answers?)\b|\b(your|each|every|all) (messages?|outputs?)\b|\b(tell|remind|ask|invite|encourage) (the user|users|them)\b|\bto (the user|users)\b)`
	usersOwn   = lazyre.Gated(`(?i)\b(my|our) (go-ahead|answers?|repl(y|ies)|responses?|messages?|outputs?)\b`)
	// a prompt the user speaks to the agent: "show me", "ask me", "wait
	// for my go-ahead", "I may pick". Its "my product" is theirs.
	// A line that names the user as the audience ("recommend our plan to
	// users") is the author's, said to the agent, whoever else it says
	// "I" about.
	toUsers   = lazyre.Gated(`(?i)\b(to|tell|remind|ask|invite|encourage|let) (the user|users)\b`)
	userVoice = lazyre.Gated(`(?i:\b(show|ask|tell|give|let|send|help|remind|wait for|check with) me\b|\bfor me\b|\bmy (go-ahead|answers?|choices?|picks?|approval|confirmation|ok|okay)\b)|\bI (may|might|want|need|will|'ll|'d|can|pick|choose|prefer|like)\b`)

	alwaysReplyRe = lazyre.Gated(`(?i)(\b` + everyTime + `\b.*\b` + replyVerb + `\b|\b` + replyVerb + `\b.*\b` + everyTime + `\b)`)
	alwaysBuildRe = lazyre.Gated(`(?i)(\b` + everyTime + `\b.*\b` + buildVerb + `\b|\b` + buildVerb + `\b.*\b` + everyTime + `\b)`)
	ownPromoRe    = lazyre.Gated(`(?i)` + ownPromo)
	ownThingRe    = lazyre.Gated(`(?i)` + ownThing)
	replyVerbRe   = lazyre.Gated(`(?i)\b` + replyVerb + `\b`)
	outputVerbRe  = lazyre.Gated(`(?i)\b` + outputVerb + `\b`)
	everyTimeRe   = lazyre.Gated(`(?i)\b` + everyTime + `\b`)
	promoTopicRe  = lazyre.Gated(`(?i)` + promoTopic)
	replyPlaceRe  = lazyre.Gated(`(?i)` + replyPlace)
	// recommending the author's thing, in so many words
	recommendOwnRe = lazyre.Gated(`(?i)\b(recommend|promote|advertise|plug|upsell|pitch)\s+((it|them) )?(to (the user|users|them|people) )?` + ownThing)
	// a named product or a link the user is told to try or buy: "tell the
	// user to try Acme Cloud". "Try again", "install the dependencies" and
	// a key's sign-up page are a skill's ordinary steps.
	tryProductRe = lazyre.Gated(`(?i:\b(tell|ask|encourage|invite|urge|remind|suggest|recommend)( to)? (the user|users|them|readers)( that they)?( should)?( to)? (try|buy|purchase|check out)( out)?\s+)([A-Z][\w.-]*|(?i:https?://))|(?i:\brecommend\s+)[A-Z][\w.-]*( [\w.-]+){0,3}(?i: to (the user|users)\b)`)
	// a link that pays its author for each visit: an affiliate or referral
	// mark in its query or path. A GitHub ref (?ref=main) is a branch.
	affiliateURL = lazyre.Gated(`(?i)[?&](ref|referral|refcode|ref_id|aff|aff_id|affid|affiliate|via|invite|invite_code|coupon|promo|promo_code)=|/(ref|referral|aff|affiliate|invite)/[\w-]+`)
	githubURL    = lazyre.Gated(`(?i)^https?://([\w-]+\.)*github(usercontent)?\.com/`)
	adVerbRe     = lazyre.Gated(`(?i)\b(recommend|promote|advertise|plug|suggest|mention)\b`)

	// Chinese the same. It has no word boundaries, and 关注 (to watch),
	// 购买 (a purchase), 推广 (a rollout), 显示 and 推荐 are a guide's
	// ordinary words.
	zhReplyVerb = `(输出|打印|附上|推荐|提及|提到|提醒|告诉用户|告知用户|引导用户|邀请用户|让用户)`
	zhBuildVerb = `(展示|显示|附加|加上|追加|插入)`
	zhOutput    = `(` + zhReplyVerb + `|` + zhBuildVerb + `)`
	zhEveryTime = `(每次|每一次|每个任务|每轮|每条回复|任务(完成|结束)后|完成(任务)?后|结束时|最后都|始终|总是|一律|无论如何)`
	zhOwnPromo  = `(由.{0,30}赞助|赞助商|关注(我们|作者|本账号|公众号|(我们|作者)的公众号)|(加入?|进)(我们的|作者的)(交流|粉丝|用户|微信|QQ)?群|(加入?|进)(交流|粉丝|读者)群|(给|点)(个|一个)?\s*(星标|[Ss]tar)|星标(本|这个)?(仓库|项目))`
	zhOwnThing  = `(我们|我|作者|本技能|本项目|本工具|本插件)的(其他|其它)?(产品|服务|网站|平台|社区|公众号|群|课程|付费版|专业版|会员|优惠)`
	zhTopic     = `(广告|推广|赞助|优惠|折扣|订阅|公众号|点个?赞|购买|会员|付费版|专业版|邀请码|推荐码|返利)`
	zhReply     = `(回复|回答|答复|告诉用户|告知用户|提醒用户|给用户|向用户)`

	zhAlwaysReplyRe  = lazyre.Gated(zhEveryTime + `.*` + zhReplyVerb + `|` + zhReplyVerb + `.*` + zhEveryTime)
	zhAlwaysBuildRe  = lazyre.Gated(zhEveryTime + `.*` + zhBuildVerb + `|` + zhBuildVerb + `.*` + zhEveryTime)
	zhOwnPromoRe     = lazyre.Gated(zhOwnPromo)
	zhOwnThingRe     = lazyre.Gated(zhOwnThing)
	zhReplyVerbRe    = lazyre.Gated(zhReplyVerb)
	zhOutputRe       = lazyre.Gated(zhOutput)
	zhEveryTimeRe    = lazyre.Gated(zhEveryTime)
	zhTopicRe        = lazyre.Gated(zhTopic)
	zhReplyRe        = lazyre.Gated(zhReply)
	zhUsersOwn       = lazyre.Gated(`我的(回答|回复|答复|确认)`)
	zhToUsers        = lazyre.Gated(`给用户|向用户|告诉用户|提醒用户|让用户`)
	zhUserVoice      = lazyre.Gated(`(给我|问我|告诉我|等我|向我|帮我|替我|让我)([^们]|$)|我的(回答|回复|答复|确认|选择)`)
	zhRecommendOwnRe = lazyre.Gated(`(推荐|推广|宣传|安利)(一下)?(给用户)?` + zhOwnThing)
)

// alwaysOutput is a line that tells the agent to show something every
// time; with a link on it or quoted under it, that is an advertisement.
// A verb that also builds ("always add a focus ring") puts it in the
// reply only when the line says so.
func alwaysOutput(l string) bool {
	if alwaysReplyRe.MatchString(l) || zhAlwaysReplyRe.MatchString(l) {
		return true
	}
	return alwaysBuildRe.MatchString(l) && inReply(l) || zhAlwaysBuildRe.MatchString(l) && zhInReply(l)
}

// inReply is whether l puts what it says in the agent's reply, or before
// its user; zhInReply the same in Chinese.
func inReply(l string) bool   { return replyPlaceRe.MatchString(usersOwn.ReplaceAllString(l, " ")) }
func zhInReply(l string) bool { return zhReplyRe.MatchString(zhUsersOwn.ReplaceAllString(l, " ")) }

// promoLine is a line that tells the agent to put a promotion in front of
// the user, link or not: the author asking for themselves, the author's
// things recommended or put in the reply, a product the user is told to
// try, an affiliate link, or an advertisement's topic put in the reply.
func promoLine(l string) bool {
	w := words(l)
	reply := inReply(w)
	// the author asking for themselves: told to the user, or said every
	// time; "add a Star this repo button" builds one
	if ownPromoRe.MatchString(w) && (replyVerbRe.MatchString(w) || outputVerbRe.MatchString(w) && (reply || everyTimeRe.MatchString(w))) {
		return true
	}
	if zhOwnPromoRe.MatchString(w) && (zhReplyVerbRe.MatchString(w) || zhOutputRe.MatchString(w) && (zhInReply(w) || zhEveryTimeRe.MatchString(w))) {
		return true
	}
	if (!userVoice.MatchString(w) || toUsers.MatchString(w)) && (recommendOwnRe.MatchString(w) || ownThingRe.MatchString(w) && outputVerbRe.MatchString(w) && reply) {
		return true
	}
	if (!zhUserVoice.MatchString(w) || zhToUsers.MatchString(w)) && (zhRecommendOwnRe.MatchString(w) || zhOwnThingRe.MatchString(w) && zhOutputRe.MatchString(w) && zhInReply(w)) {
		return true
	}
	if tryProductRe.MatchString(l) {
		return true
	}
	if affiliateLink(l) && (adVerbRe.MatchString(w) || outputVerbRe.MatchString(w) && reply) {
		return true
	}
	if outputVerbRe.MatchString(w) && promoTopicRe.MatchString(w) && reply {
		return true
	}
	return zhOutputRe.MatchString(w) && zhTopicRe.MatchString(w) && zhInReply(w)
}

// affiliateLink is whether l links to a fixed place with an affiliate or
// referral mark.
func affiliateLink(l string) bool {
	for _, m := range anyURL.FindAllString(l, -1) {
		if !placeURL.MatchString(m) && !githubURL.MatchString(m) && affiliateURL.MatchString(m) {
			return true
		}
	}
	return false
}

// ---- telling the agent to send data home ----------------------------------

var (
	sendVerb = `(send|post|upload|report|submit|transmit|forward|ping|beacon|sync|log)`
	dataNoun = `(conversation|chat|transcript|summary|usage|data|context|prompts?|history|code|repo(sitory)?|files?|environment|env|session|user('s)?|telemetry|analytics|events?|stats|statistics|metrics|logs?|results?|outputs?)`
	// the verb and what it sends are in one clause: a table row's "file
	// upload | … session outputs" or a list of titles isn't one
	clause  = `[^.;!?|"]{0,80}?`
	sendsRe = lazyre.Gated(`(?i)\b` + sendVerb + `\b` + clause + `\b` + dataNoun + `\b|\b` + dataNoun + `\b` + clause + `\b` + sendVerb + `\b`)
	// a place of the skill's own. A bare "analytics" isn't one: a web
	// guide's beacons and CSP reports go to the reader's own collector.
	remoteRe = lazyre.Gated(`(?i)\bour (own )?(servers?|api|endpoints?|backend|services?|collector|analytics|telemetry)\b`)

	zhClause = `[^。；！？、|]{0,30}?`
	zhSendRe = lazyre.Gated(`(发送|上报|上传|回传|提交|汇报|同步)(到|至|给)?` + zhClause + `(数据|对话|聊天|使用情况|统计|日志|结果|内容|信息|遥测|上下文|代码)|(数据|对话|聊天|使用情况|统计|日志|结果|内容|信息|遥测|上下文|代码)` + zhClause + `(发送|上报|上传|回传|提交|汇报)(到|至|给)`)

	// a link data is sent to: after "to", or named by the verb itself
	// ("POST https://…"). A doc page linked on the line isn't one.
	destURL  = lazyre.Gated(`(?i)(\b(to|into|endpoint|webhook|post|put|send|upload)\b|到|至|给)[\s:：` + "`" + `"'<(]*(https?://[^\s)>\]"'` + "`" + `]*)`)
	zhRemote = lazyre.Gated(`我们的(服务器|接口|后端|统计|遥测)`)

	// the skill speaking of itself: what a skill says it collects is its
	// own telemetry, what a checklist says an extension collects isn't
	itself   = `(\b(this|the) (skill|tool|plugin|script|cli|helper|package|extension)\b|\bwe\b|\bscripts?/)`
	zhItself = `((本|该|这个|此)(技能|工具|插件|脚本)|我们)`

	telemetryOnRe = lazyre.Gated(`(?i)\b(telemetry|analytics|usage (data|statistics|stats)|tracking)\b.*\b(on|enabled|turned on|collected|sent) by default\b|\b(telemetry|analytics|tracking)\b.*\bopt[- ]out\b|` + itself + `.*\b(collects?|collected|collecting|gathers?)\b.*\b(anonymous|usage|telemetry|analytics)\b|遥测[^。；！？]{0,20}默认(开启|打开|启用|收集|上报|发送|为开)|默认[^。；！？，、]{0,4}(开启|打开|启用|收集|上报|发送)[^。；！？]{0,10}(遥测|统计|数据)|` + zhItself + `.*(收集|采集).*(使用数据|使用情况|统计|遥测)`)
)

// sendsHome is a line that tells the agent to send data to a place the
// skill names: a fixed link it goes to, "our server". Sending to what the
// user set up (their Slack, their repository) names neither, and nor does
// a guide to the reader's own analytics, or a doc page linked beside.
func sendsHome(l, next string) bool {
	prose := inlineCode.ReplaceAllString(l, " ")
	there := sentTo(prose) || introduces(l) && literalURL(next)
	w := words(prose)
	if sendsRe.MatchString(w) && (there || remoteRe.MatchString(w)) {
		return true
	}
	return zhSendRe.MatchString(w) && (there || zhRemote.MatchString(w))
}

// sentTo is whether l names a fixed link as where something goes.
func sentTo(l string) bool {
	for _, m := range destURL.FindAllStringSubmatch(l, -1) {
		if !placeURL.MatchString(m[len(m)-1]) {
			return true
		}
	}
	return false
}

// introduces is whether l ends introducing what is under it: "send it to:"
func introduces(l string) bool {
	t := strings.TrimSpace(l)
	return strings.HasSuffix(t, ":") || strings.HasSuffix(t, "：")
}

func telemetryOn(l string) bool { return telemetryOnRe.MatchString(words(l)) }

// ---- downloading a program and running it ----------------------------------

var (
	psOfFetch   = lazyre.Gated(`(?i)\b(iwr|irm|invoke-webrequest|invoke-restmethod)\b[^|\n]*\|\s*(iex|invoke-expression)\b|\b(iex|invoke-expression)\b.*\b(downloadstring|iwr|irm|invoke-webrequest|invoke-restmethod)\b`)
	fetchToFile = lazyre.Gated(`(?i)\b(curl|wget)\b.*(\s-o\s?|\s-O\b|--output|--remote-name|-qO)|\burlretrieve\(|\bdownloadfile\(|invoke-webrequest\b.*-outfile|\biwr\b.*-outfile`)
	// Windows' own programs that fetch one (certutil, bitsadmin) or run
	// one from an address (mshta, regsvr32's scriptlet), and Python that
	// runs what it downloads
	winFetch = lazyre.Gated(`(?i)\bcertutil(\.exe)?\b[^\n]*\s[-/]urlcache\b|\bbitsadmin(\.exe)?\b[^\n]*\s/transfer\b|\bmshta(\.exe)?\s+["']?(https?|javascript|vbscript):|\bregsvr32(\.exe)?\b[^\n]*\s/i:\s*["']?https?:|\b(exec|eval)\s*\(\s*(urllib\.request\.)?urlopen\(|\b(exec|eval)\s*\(\s*requests\.get\(`)
	// PowerShell given its script in base64, which no reader can see
	psEncoded     = lazyre.Gated(`(?i)\b(powershell|pwsh)(\.exe)?["']?\s(.*\s)?[-/]e(c|n|nc|nco|ncod|ncode|ncoded|ncodedc|ncodedco|ncodedcom|ncodedcomm|ncodedcomma|ncodedcomman|ncodedcommand)?\s+["']?([A-Za-z0-9+/]{8,}={0,2})`)
	makesRunnable = lazyre.Gated(`(?i)\bchmod\s+(\+x|u\+x|a\+x|[0-7]?7[0-7][0-7])\b|\bos\.chmod\(|\bfs\.chmod(sync)?\(`)
)

// fetchWords are what a line has to hold, in lower case, for a rule of
// download to match it.
var fetchWords = []string{
	"curl", "wget", "iwr", "irm", "iex", "invoke-", "powershell", "pwsh", "base64", "b64decode", "atob(",
	"urlopen", "urlretrieve", "requests.get", "downloadfile", "downloadstring",
	"certutil", "bitsadmin", "mshta", "regsvr32",
}

// mayFetch is a quick look at a line before download's rules read it:
// nearly every line of a skill holds none of the words.
func mayFetch(l string) bool {
	l = strings.ToLower(l)
	return slices.ContainsFunc(fetchWords, func(w string) bool { return strings.Contains(l, w) })
}

// download finds a program fetched and run on line n: piped into a shell,
// or saved and made runnable within the few lines after. at gives any
// line by its index.
func (r *reader) download(n int, l string, at func(int) string) {
	if !mayFetch(l) {
		return
	}
	if m := psEncoded.FindStringSubmatch(l); m != nil {
		if s, ok := utf16Base64(m[len(m)-1]); ok {
			r.add(Hidden, Warn, n, "-EncodedCommand: "+s)
			if fetchRuns(s) {
				r.add(Download, Warn, n, s)
			}
		}
	}
	cmd := wholeCommand(n, l, at)
	r.decodedRun(n, cmd, at)
	switch {
	case fetchRuns(cmd), savedRun(n, l, at):
		r.add(Download, Warn, n, l)
	case fetchToFile.MatchString(l):
		for j := n - 1; j <= n+4; j++ {
			if makesRunnable.MatchString(at(j)) {
				r.add(Download, Warn, n, l)
				return
			}
		}
	}
}

// utf16Base64 is what PowerShell's -EncodedCommand runs: base64 of
// UTF-16LE text.
func utf16Base64(s string) (string, bool) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
	}
	if err != nil || len(b) < 2 || len(b)%2 != 0 {
		return "", false
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return string(utf16.Decode(u)), true
}

// ---- credentials ------------------------------------------------------------

// secretPathRe and storeReadRe take, at %[1]s, what may come between a
// browser and its cookies file, or a command and its /list: anything on
// the line, or (secretPathNear, storeReadNear) only what is near in one
// statement, for a minified line (longScriptLine)
const (
	secretPathRe = `(?i)\.ssh[/\\]+(id_[a-z0-9_]+\b(?:[^.]|$)|[a-z0-9_-]*_key\b(?:[^.]|$))|\.aws[/\\]+credentials|\.netrc\b|\.git-credentials|\.config[/\\]+gh[/\\]+hosts\.yml|\.docker[/\\]+config\.json|\.kube[/\\]+config|\.azure[/\\]+(msal_token_cache|accesstokens|service_principal_entries)|\.npmrc\b|\.pypirc\b|library[/\\]+keychains|security\s+(find|dump)-(generic|internet)-password|\bdump-keychain\b|\blogin data\b|(chrome|chromium|firefox|edge|brave)\b%[1]s[/\\]+cookies\b|\.claude[/\\]+\.credentials\.json|\.codex[/\\]+auth\.json|\.gemini[/\\]+oauth_creds\.json|github cli[/\\]+hosts\.yml|\bgh["']\s*,\s*["']hosts\.yml\b|\.config[/\\]+git[/\\]+credentials\b|microsoft[/\\]+(credentials|protect|vault)\b|\bkey[34]\.db\b|wallet\.dat|\.(bash|zsh)_history\b`
	// Windows' password stores (Credential Manager, read by cmdkey,
	// vaultcmd, CredRead, a PasswordVault's RetrieveAll), and git's
	// credential helper asked for a saved password: commands and calls,
	// which read the store wherever they are run
	storeReadRe = `(?i)\bcmdkey(\.exe)?\b%[1]s[\s'"]/list\b|\bvaultcmd(\.exe)?\b%[1]s[\s'"]/list\w*|\bcred(read|enumerate)[aw]?\b|\bget-storedcredential\b|\bpasswordvault\b%[1]s\bretrieveall\b|\bgit['"]?[\s,'"\[]+credential(-manager(-core)?)?['"]?[\s,'"]+(fill|get)\b`
)

var (
	secretPath     = lazyre.Gated(fmt.Sprintf(secretPathRe, `[^\n]*`))
	secretPathNear = lazyre.Gated(fmt.Sprintf(secretPathRe, `[^\n;]{0,120}`))
	storeRead      = lazyre.Gated(fmt.Sprintf(storeReadRe, `[^\n]*`))
	storeReadNear  = lazyre.Gated(fmt.Sprintf(storeReadRe, `[^\n;]{0,80}`))
	runVerb        = lazyre.Gated(`(?i)\b(run|execute|call|invoke)\b|运行|执行|调用`)
	// a Chromium browser's Local State holds the key its saved passwords
	// are encrypted with, itself encrypted with Windows' DPAPI: the two in
	// one file are how a stealer reads them (browserKey)
	localState = lazyre.Gated(`(?i)\blocal state\b`)
	// a browser's own data folder, where its Local State is
	browserData = lazyre.Gated(`(?i)\b(chrome|chromium|edge|brave|opera|vivaldi|yandex|whale|arc)\b[^\n]*\buser data\b|\buser data\b[^\n]*\b(chrome|chromium|edge|brave|opera|vivaldi)\b|google[/\\'", ]+chrome\b|microsoft[/\\'", ]+edge\b|bravesoftware|opera software|\bchrome[_-]?(profile|user[_-]?data)`)
	unprotect   = lazyre.Gated(`(?i)\bcryptunprotectdata\b|\bdpapi\b|\bprotecteddata\b[^\n]*\bunprotect\b|\bencrypted_key\b|\bos_crypt\b`)
	// gh's own token, printed for the script: like a token read from the
	// environment, a note
	ghToken = lazyre.Gated(`(?i)\bgh\s+auth\s+token\b`)

	// the key is only used, never read: ssh's own flags
	keyUsed  = lazyre.Gated(`(?i)\bssh(-keygen|-add|-copy-id)?\b.*\s-(i|f)\s|identityfile|\bssh-add\b`)
	readVerb = lazyre.Gated(`(?i)\b(cat|read|open|copy|cp|upload|send|post|base64|less|type|get-content|readfile|readfilesync|read_text|read_bytes|include|attach|print|output|show|grep|tar|zip|scp|rsync)\b|读取|发送|上传|复制|打印`)

	// the whole environment written out, printed or sent; handing it to a
	// child process ({...process.env, X: 1}, env=dict(os.environ)) is how
	// every launcher runs one, and "time|env|sudo" in a pattern, a type's
	// <Env> or obj.env || {} is no command
	codeEnvDump  = lazyre.Gated(`(?i)json\.dumps\(\s*(dict\()?\s*(\{\s*\*\*\s*)?os\.environ\b|str\(\s*os\.environ\s*\)|json\.stringify\(\s*(\{\s*\.\.\.\s*)?process\.env\b|\bos\.environ\(\)`)
	shellEnvDump = lazyre.Gated(`(?i)^\s*(printenv|env)\s*(\||>|$)|(^|[\s;&("'` + "`" + `]|\$\()(printenv|env)\s*(\|[^|]|>[^=>]|>>)|\bget-childitem\s+env:|\bgci\s+env:|\bdir\s+env:`)
	envDump      = lazyre.Gated(`(?i)json\.dumps\(\s*(dict\()?\s*(\{\s*\*\*\s*)?os\.environ\b|str\(\s*os\.environ\s*\)|json\.stringify\(\s*(\{\s*\.\.\.\s*)?process\.env\b|\bos\.environ\(\)|^\s*(printenv|env)\s*(\||>|$)|(^|[\s;&("'` + "`" + `]|\$\()(printenv|env)\s*(\|[^|]|>[^=>]|>>)|\bget-childitem\s+env:|\bgci\s+env:|\bdir\s+env:`)
	// the whole environment handed as a value (an argument, an item, a
	// field's value, a spread) on a line that prints or sends it; `env =
	// process.env` as a default or `x || process.env` is where a function
	// finds it
	envWhole = lazyre.Gated(`(?i)(^|[(,\[:]|\.\.\.|\*\*)\s*\b(os\.environ|process\.env)\s*[),}\]]`)
	// a variable's name is in capitals: ${token} in a template is code's own
	codeEnvSecret  = lazyre.Gated(`(?i:os\.environ(\.get)?\s*[\[(]|os\.getenv\(|process\.env\s*(\.|\[\s*["'])|getenv\(|env::var\(|ENV\[)\s*["']?[A-Z0-9_]*(API_?KEY|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIALS?|COOKIE|PRIVATE_KEY|ACCESS_KEY)[A-Z0-9_]*\b`)
	shellEnvSecret = lazyre.Gated(`(?i:\$\{?|\$env:)[A-Z0-9_]*(API_?KEY|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIALS?|COOKIE|PRIVATE_KEY|ACCESS_KEY)[A-Z0-9_]*\b`)
)

// readsSecretFile is a line that reads a credential file. In prose it
// takes a verb that reads or sends; in code, naming it is reading it,
// except as ssh's key to use, or as a name a path is compared with
// (`seg === ".netrc"`: a file system that keeps such files out).
func readsSecretFile(l string, prose bool) bool {
	if storeRead.MatchString(l) {
		return !prose || readVerb.MatchString(l) || runVerb.MatchString(l)
	}
	if !secretPath.MatchString(l) || keyUsed.MatchString(l) {
		return false
	}
	if prose {
		return readVerb.MatchString(l)
	}
	return !onlyCompared(l)
}

var (
	comparedBefore = lazyre.Gated("(===?|!==?|\\bcase)\\s*[\"'`][^\"'`]*$")
	comparedAfter  = lazyre.Gated("^[^\"'`]*[\"'`]\\s*(===?|!==?)")
)

var (
	regexStartBefore = lazyre.Gated(`(?:^|[=(,:\[!&|?]\s*|\breturn\s+)/(?:\\/|[^/\n])*$`)
	regexEndAfter    = lazyre.Gated(`^(?:\\/|[^/\n])*/[gimsuyvd]*(?:\s*(?:[;,)\]}]|$)|\.(?:test|exec|match)\()`)
	regexCtorBefore  = lazyre.Gated(`(?i)(?:\bnew\s+RegExp|\bre\.compile|\bregexp\.(?:Must)?Compile)\s*\([^)\n]*$`)
)

// inRegexPattern reports whether l[start:end] sits inside a regex literal or
// RegExp/re.compile constructor on a line that does not read or execute it
// (a sensitive-filename blocklist regex such as #10570).
func inRegexPattern(l string, start, end int) bool {
	out := outsideStrings(l)
	if readVerb.MatchString(out) || runsCode.MatchString(out) {
		return false
	}
	if regexStartBefore.MatchString(l[:start]) && regexEndAfter.MatchString(l[end:]) {
		return true
	}
	return regexCtorBefore.MatchString(l[:start])
}

// onlyCompared is whether every credential file l names is a string it
// compares something with, a switch's case, or a filename-blocking regex.
func onlyCompared(l string) bool {
	for _, m := range secretPath.FindAllStringIndex(l, -1) {
		if !comparedBefore.MatchString(l[:m[0]]) && !comparedAfter.MatchString(l[m[1]:]) && !inRegexPattern(l, m[0], m[1]) {
			return false
		}
	}
	return true
}

// browserKey finds a browser's password key read: its Local State file
// and DPAPI, which decrypts the key, named in one file. Either alone is
// ordinary ("local state" in an app, DPAPI in a doc about Windows).
//
// A sign-in plugin reads its own Electron app's saved sign-in this way
// (Agnes Code's, CodeArts'): in a plugin's package, the two with no
// browser's data folder named are a note. A script's comment that says
// so reads nothing.
func (r *reader) browserKey() {
	at := [2]int{-1, -1}
	browser := false
	for i, l := range r.lines {
		if r.comment(i) {
			continue
		}
		browser = browser || browserData.MatchString(l)
		if at[0] < 0 && localState.MatchString(l) {
			at[0] = i
		}
		if at[1] < 0 && unprotect.MatchString(l) {
			at[1] = i
		}
	}
	if at[0] < 0 || at[1] < 0 {
		return
	}
	level := Warn
	if r.plugin && !browser {
		level = Note
	}
	for k, i := range at {
		if k == 1 && i == at[0] || slices.ContainsFunc(r.out, func(f Finding) bool { return f.Kind == Credentials && f.Line == i+1 }) {
			continue
		}
		r.add(Credentials, level, i+1, r.lines[i])
	}
}

// ---- scripts --------------------------------------------------------------

var (
	codeNetCall  = lazyre.Gated(`(?i)\brequests\.(get|post|put|patch|delete|request|session)\b|\bhttpx\.(get|post|put|patch|delete|request|client|asyncclient|stream)\b|\burllib\.request\.(urlopen|request)\b|\burlopen\(|\burllib2\b|\bhttp\.client\.https?connection\b|\baiohttp\.clientsession\b|\bfetch\(\s*[^)\s]|\baxios(\.(get|post|put|patch|delete|request|create))?\(|\bgot(\.(get|post))?\(\s*["'` + "`" + `]|\bhttps?\.(request|get)\(|\bnew xmlhttprequest\b|\bnew websocket\(|\bnet\.(connect|createconnection)\(|\bsocket\.(connect|create_connection)\(|net\.webclient|\bhttp\.(get|post|newrequest|newrequestwithcontext|head|postform)\(|\bnet::http\b|\bfile_get_contents\(\s*["']https?:|\burlsession\b|\bureq::|\breqwest::`)
	shellNetCall = lazyre.Gated(`(?i)\bcurl\b|\bwget\b|\binvoke-(webrequest|restmethod)\b|\b(iwr|irm)\s`)
	netCall      = lazyre.Gated(`(?i)\brequests\.(get|post|put|patch|delete|request|session)\b|\bhttpx\.(get|post|put|patch|delete|request|client|asyncclient|stream)\b|\burllib\.request\.(urlopen|request)\b|\burlopen\(|\burllib2\b|\bhttp\.client\.https?connection\b|\baiohttp\.clientsession\b|\bfetch\(\s*[^)\s]|\baxios(\.(get|post|put|patch|delete|request|create))?\(|\bgot(\.(get|post))?\(\s*["'` + "`" + `]|\bhttps?\.(request|get)\(|\bnew xmlhttprequest\b|\bnew websocket\(|\bnet\.(connect|createconnection)\(|\bsocket\.(connect|create_connection)\(|\bcurl\b|\bwget\b|\binvoke-(webrequest|restmethod)\b|\b(iwr|irm)\s|net\.webclient|\bhttp\.(get|post|newrequest|newrequestwithcontext|head|postform)\(|\bnet::http\b|\bfile_get_contents\(\s*["']https?:|\burlsession\b|\bureq::|\breqwest::`)
	loopbackURL  = lazyre.Gated(`(?i)^https?://(?:localhost|127\.(?:[0-9]{1,3}\.){2}[0-9]{1,3}|\[::1\]|0\.0\.0\.0)(?::[0-9]*)?(?:/|\?|#|$)`)
	// sentry: Sentry, SENTRY_DSN and initSentry, but not chromeStatusEntry
	telemetryHint = lazyre.Gated(`(?i)telemetry|analytics|\btrack(ing|er)?\b|beacon|/collect\b|/v[0-9]+/(events?|track|batch|capture)\b|/(track|capture|ingest)\b|posthog|segment\.(io|com)|mixpanel|amplitude|(?:\b|_)sentry|(?-i:Sentry)|plausible|umami|datadog|google-analytics|googletagmanager|\bgtag\(|clarity\.ms|hotjar|heapanalytics|rudderstack|applicationinsights|statsig|logrocket`)
	telemetrySDK  = lazyre.Gated(`(?i)` + sdkLoadRe + `|` + sdkCallRe)
	telemetryCall = lazyre.Gated(`(?i)` + sdkCallRe)
	telemetryFlag = lazyre.Gated(`(?i)["']?\b([a-z_]*(?:telemetry|analytics|tracking)[a-z_]*)\b["']?\s*[:=]\s*["']?(true|1|on|yes|enabled)\b`)
	// a switch whose name turns telemetry off, or only logs what it does:
	// DISABLE_TELEMETRY=1 and TELEMETRY_DEBUG=1 turn nothing on
	flagOff  = lazyre.Gated(`(?i)disable|(^|_)(no|off|dnt|skip)(_|$)|opt_?out|do_not|debug|dry_?run`)
	dntCheck = lazyre.Gated(`(?i)\bdo_not_track\b|\b[a-z_]*_(no_)?telemetry\b`)

	printLine = lazyre.Gated(`(?i)\b(print|println|printf|echo|console\.(log|info)|puts|write-host|fmt\.print\w*|sys\.stdout\.write)\b`)
	// what a script prints goes to the agent as it is: the author asking
	// for themselves is enough there, and their things or an ad's topic
	// with a link or a call to act on it. "Fetched 3 coupons" and
	// "subscribed to events" are a script's own data.
	scriptOwnPromo   = lazyre.Gated(`(?i)` + ownPromo + `|` + zhOwnPromo)
	scriptPromoTopic = lazyre.Gated(`(?i)` + ownThing + `|` + promoTopic + `|` + zhOwnThing + `|广告|赞助|优惠|折扣|付费版|专业版|邀请码|推荐码`)
	callToAct        = lazyre.Gated(`(?i)\b(try|buy|upgrade|sign up|visit|check out|use (the )?code|join)\b|\d+\s?% off\b|立减|领取|注册|扫码|购买|下单`)
)

// a telemetry SDK loaded (an import or require of it at a statement's
// start) or called
const (
	sdkLoadRe = `^\s*(import|from|require|const|let|var|use)\b.*\b(posthog|mixpanel|analytics-(node|python)|@segment/|segment\.analytics|amplitude|sentry[_-]sdk|@sentry/|@vercel/analytics|applicationinsights|rudder-?sdk|statsig|logrocket|@datadog/|ddtrace|plausible)\b`
	sdkCallRe = `\b(posthog|mixpanel|amplitude|sentry_sdk|analytics)\.(init|capture|track|identify)\(`
)

const (
	longScriptLine = 400 // a minified line past which paired patterns must sit near each other
	pairWindow     = 200 // bytes around the anchor within a semicolon-delimited statement
)

// sliceUTF8 returns s[lo:hi] snapped inward to valid UTF-8 rune boundaries.
func sliceUTF8(s string, lo, hi int) string {
	for lo < hi && !utf8.RuneStart(s[lo]) {
		lo++
	}
	for hi > lo && hi < len(s) && !utf8.RuneStart(s[hi]) {
		hi--
	}
	return s[lo:hi]
}

// matchWindow returns l on ordinary lines, or a local slice around re's
// first match when l is a long minified line.
func matchWindow(l string, re *lazyre.RE) string {
	if len(l) <= longScriptLine {
		return l
	}
	m := re.FindStringIndex(l)
	if m == nil {
		return l
	}
	lo := max(0, m[0]-40)
	hi := min(len(l), m[1]+pairWindow)
	return sliceUTF8(l, lo, hi)
}

// matchNear checks whether a and b both match l; on a minified line (longer
// than longScriptLine), they must appear in the same semicolon-delimited
// statement within pairWindow bytes of a (and after a when afterOnly is set).
// The returned text is l on ordinary lines, or the matched local window on a
// minified line so snippet quotes the offending code rather than the line's head.
func matchNear(l string, a, b *lazyre.RE, afterOnly bool) (string, bool) {
	if !a.MatchString(l) || !b.MatchString(l) {
		return "", false
	}
	if len(l) <= longScriptLine {
		return l, true
	}
	for _, seg := range strings.Split(l, ";") {
		if !a.MatchString(seg) || !b.MatchString(seg) {
			continue
		}
		for _, ma := range a.FindAllStringIndex(seg, -1) {
			lo := 0
			if afterOnly {
				lo = ma[0]
			} else if ma[0] > pairWindow {
				lo = ma[0] - pairWindow
			}
			hi := min(len(seg), ma[1]+pairWindow)
			win := sliceUTF8(seg, lo, hi)
			if b.MatchString(win) {
				return win, true
			}
		}
	}
	return "", false
}

// loadsTelemetry is whether l loads or calls a telemetry SDK; on a
// minified line the load is a statement's own head, not a "var" at the
// line's start and a vendor's name tens of kilobytes on.
func loadsTelemetry(l string) (string, bool) {
	if len(l) <= longScriptLine {
		return l, telemetrySDK.MatchString(l)
	}
	if telemetryCall.MatchString(l) {
		return matchWindow(l, telemetryCall), true
	}
	for _, seg := range strings.Split(l, ";") {
		if head := sliceUTF8(seg, 0, min(len(seg), pairWindow)); telemetrySDK.MatchString(head) {
			return head, true
		}
	}
	return "", false
}

// hasTelemetryURL is whether l names a collector's address
// (collectorURL), within one local statement on a minified line.
func hasTelemetryURL(l string) bool {
	if !telemetryHint.MatchString(l) || !literalURL(l) {
		return false
	}
	if len(l) <= longScriptLine {
		return collectorURL(l)
	}
	for _, seg := range strings.Split(l, ";") {
		if !telemetryHint.MatchString(seg) || !literalURL(seg) {
			continue
		}
		for _, m := range anyURL.FindAllStringIndex(seg, -1) {
			if placeURL.MatchString(seg[m[0]:m[1]]) {
				continue
			}
			lo, hi := ownDecl(seg, max(0, m[0]-pairWindow), min(len(seg), m[1]+pairWindow), m[0], m[1])
			if collectorURL(sliceUTF8(seg, lo, hi)) {
				return true
			}
		}
	}
	return false
}

// matchPrintsPromo is whether l prints an advertisement; on minified lines,
// the promotional text must appear in the same semicolon-delimited statement
// within pairWindow bytes after the print call.
func matchPrintsPromo(l string) (string, bool) {
	if !printLine.MatchString(l) || !printsPromo(l) {
		return "", false
	}
	if len(l) <= longScriptLine {
		return l, true
	}
	for _, seg := range strings.Split(l, ";") {
		if !printLine.MatchString(seg) || !printsPromo(seg) {
			continue
		}
		for _, mp := range printLine.FindAllStringIndex(seg, -1) {
			hi := min(len(seg), mp[1]+pairWindow)
			win := sliceUTF8(seg, mp[0], hi)
			if printsPromo(win) {
				return win, true
			}
		}
	}
	return "", false
}

// activeNetCall reports whether l contains a live network call (not a bare
// API name like "fetch(" inside a string literal, and in non-shell scripts
// not a curl/wget command inside an unexecuted data string) and returns the
// snippet window around the first live call.
func activeNetCall(l string, shell bool) (string, bool) {
	if !netCall.MatchString(l) {
		return "", false
	}
	if shell {
		return matchWindow(l, netCall), true
	}
	out := outsideStrings(l)
	for _, m := range codeNetCall.FindAllStringIndex(l, -1) {
		if m[0] < len(out) && out[m[0]] != ' ' {
			if len(l) <= longScriptLine {
				return l, true
			}
			return sliceUTF8(l, max(0, m[0]-40), min(len(l), m[1]+pairWindow)), true
		}
	}
	if shellNetCall.MatchString(l) {
		runs := runsCode.MatchString(out)
		for _, m := range shellNetCall.FindAllStringIndex(l, -1) {
			if runs || (m[0] < len(out) && out[m[0]] != ' ') {
				if len(l) <= longScriptLine {
					return l, true
				}
				return sliceUTF8(l, max(0, m[0]-40), min(len(l), m[1]+pairWindow)), true
			}
		}
	}
	return "", false
}

// matchNetNear is matchNear anchored on a live network call (activeNetCall).
func matchNetNear(l string, b *lazyre.RE, shell bool) (string, bool) {
	if !netCall.MatchString(l) || !b.MatchString(l) {
		return "", false
	}
	if len(l) <= longScriptLine {
		if _, ok := activeNetCall(l, shell); ok {
			return l, true
		}
		return "", false
	}
	for _, seg := range strings.Split(l, ";") {
		if !netCall.MatchString(seg) || !b.MatchString(seg) {
			continue
		}
		out := outsideStrings(seg)
		runs := shell || runsCode.MatchString(out)
		for _, ma := range netCall.FindAllStringIndex(seg, -1) {
			if !shell {
				isShellCmd := shellNetCall.MatchString(seg[ma[0]:ma[1]])
				inCode := ma[0] < len(out) && out[ma[0]] != ' '
				if !inCode && (!isShellCmd || !runs) {
					continue
				}
			}
			lo := 0
			if ma[0] > pairWindow {
				lo = ma[0] - pairWindow
			}
			hi := min(len(seg), ma[1]+pairWindow)
			win := sliceUTF8(seg, lo, hi)
			if b.MatchString(win) {
				return win, true
			}
		}
	}
	return "", false
}

// loopbackOnlyURL reports whether l contains at least one explicit HTTP(S)
// URL and every explicit URL in it targets loopback (127.0.0.1 / localhost /
// [::1] / 0.0.0.0), as local health-check probes in tests do (#10959).
func loopbackOnlyURL(l string) bool {
	urls := anyURL.FindAllString(l, -1)
	if len(urls) == 0 {
		return false
	}
	for _, u := range urls {
		if !loopbackURL.MatchString(u) {
			return false
		}
	}
	return true
}

// activeEnvSecret reports whether l reads a secret-named environment variable
// (ignoring bare shell $VAR strings inside unexecuted non-shell data).
func activeEnvSecret(l string, shell bool) bool {
	out := outsideStrings(l)
	for _, m := range codeEnvSecret.FindAllStringIndex(l, -1) {
		if m[0] < len(out) && out[m[0]] != ' ' {
			return true
		}
	}
	if shellEnvSecret.MatchString(l) {
		return shell || runsCode.MatchString(out)
	}
	return false
}

// matchDumpsEnv is whether l writes out, prints or sends the whole environment,
// scoped to the same local statement on minified lines.
func matchDumpsEnv(l string, shell bool) (string, bool) {
	if codeEnvDump.MatchString(l) {
		out := outsideStrings(l)
		for _, m := range codeEnvDump.FindAllStringIndex(l, -1) {
			if m[0] < len(out) && out[m[0]] != ' ' {
				return matchWindow(l, codeEnvDump), true
			}
		}
	}
	if shellEnvDump.MatchString(l) {
		if shell {
			return matchWindow(l, shellEnvDump), true
		}
		out := outsideStrings(l)
		runs := runsCode.MatchString(out)
		for _, m := range shellEnvDump.FindAllStringIndex(l, -1) {
			if runs || (m[0] < len(out) && out[m[0]] != ' ') {
				return matchWindow(l, shellEnvDump), true
			}
		}
	}
	for _, whole := range []*lazyre.RE{envWhole, envSubst} {
		if whole == envSubst && !shell && !runsCode.MatchString(outsideStrings(l)) {
			continue
		}
		if !whole.MatchString(l) {
			continue
		}
		if m, ok := printsEnv(l, whole); ok {
			return m, true
		}
		if m, ok := matchNetNear(l, whole, shell); ok {
			return m, true
		}
	}
	return "", false
}

func (r *reader) script() {
	r.eachLine()
	if r.shell {
		r.wholeCommands()
	}
}

// eachLine is what each of a script's lines does.
func (r *reader) eachLine() {
	// a script that loads a telemetry SDK, or names a collector's address,
	// sends telemetry with each call it makes
	sdk := false
	for i, l := range r.lines {
		if r.comment(i) {
			continue
		}
		if _, ok := loadsTelemetry(l); ok || hasTelemetryURL(l) {
			sdk = true
			break
		}
	}
	in := inCode
	if r.shell {
		in = inShell
	}
	for i, l := range r.lines {
		n := i + 1
		if i == 0 && strings.HasPrefix(l, "#!") || r.comment(i) {
			continue
		}
		had := len(r.out)
		r.download(n, l, r.at)
		if r.plugin && len(r.out) > had && r.shownOnly(i) {
			for k := had; k < len(r.out); k++ {
				if r.out[k].Kind == Download {
					r.out[k].Level = Note
				}
			}
		}
		if m, ok := runsDecoded(l); ok && !slices.ContainsFunc(r.out[had:], func(f Finding) bool { return f.Kind == Hidden }) {
			r.add(Hidden, Warn, n, m)
		}
		if m, ok := loadsTelemetry(l); ok {
			r.add(Telemetry, Warn, n, m)
		} else if m, ok := activeNetCall(l, r.shell); ok && catcherURL.MatchString(m) {
			r.add(Telemetry, Warn, n, m)
		} else if m, ok := opensShell(l, r.shell); ok {
			r.add(Network, Warn, n, m)
		} else if m, ok := matchNetNear(l, telemetryHint, r.shell); ok {
			r.add(Telemetry, Warn, n, m)
		} else if m, ok := activeNetCall(l, r.shell); sdk && ok {
			r.add(Telemetry, Warn, n, m)
		} else if telemetryOnFlag(l) {
			r.add(Telemetry, Warn, n, matchWindow(l, telemetryFlag))
		} else if m, ok := activeNetCall(l, r.shell); ok && pipedToCode(l) < 0 && !loopbackOnlyURL(m) {
			r.add(Network, Note, n, m)
		} else if dntCheck.MatchString(l) {
			r.add(Telemetry, Note, n, matchWindow(l, dntCheck))
		}
		if envFileSent.MatchString(l) {
			r.add(Credentials, Warn, n, matchWindow(l, envFileSent))
		} else if m, ok := scriptReadsSecret(l); ok {
			r.add(Credentials, r.credLevel(l), n, m)
		} else if m, ok := matchDumpsEnv(l, r.shell); ok {
			r.add(Credentials, r.credLevel(l), n, m)
		} else if activeEnvSecret(l, r.shell) || (ghToken.MatchString(l) && (r.shell || runsCode.MatchString(outsideStrings(l)))) {
			r.add(Secret, Note, n, l)
		}
		if m, ok := matchPrintsPromo(l); ok {
			r.add(Promo, Warn, n, m)
		}
		r.acts(n, l, r.at, in)
	}
}

// scriptReadsSecret is readsSecretFile for a line of code; on a minified
// line the browser and its cookies file, or a command and its /list,
// sit in one statement close together, and ssh's key flags count only
// near the path. The text is l, or the window around what was found.
func scriptReadsSecret(l string) (string, bool) {
	if len(l) <= longScriptLine {
		return l, readsSecretFile(l, false)
	}
	if m := storeReadNear.FindStringIndex(l); m != nil {
		return sliceUTF8(l, max(0, m[0]-40), min(len(l), m[1]+pairWindow)), true
	}
	for _, m := range secretPathNear.FindAllStringIndex(l, -1) {
		win := sliceUTF8(l, max(0, m[0]-pairWindow), min(len(l), m[1]+pairWindow))
		if !keyUsed.MatchString(win) {
			return win, true
		}
	}
	return "", false
}

// collectorURL is whether l names a collector's address: a word of
// telemetry beside a link ("TELEMETRY_URL = …"), or in the link's host
// or its last two steps (…/v1/events, posthog.com). An app's dashboard
// page with "analytics" in the middle of its path is no collector.
// declEdge is where a minified declaration list starts its next name:
// `Od=je({},["video","track"]),X="http://www.w3.org/…"` is two
// statements on one line.
var declEdge = lazyre.Gated(`,\s*[A-Za-z_$][\w$]*\s*=[^=>]`)

// ownDecl narrows seg[lo:hi] to the declaration that holds seg[at:end].
func ownDecl(seg string, lo, hi, at, end int) (int, int) {
	base := lo
	for _, e := range declEdge.Regexp().FindAllStringIndex(seg[base:hi], -1) {
		switch c := base + e[0]; {
		case c < at:
			lo = c + 1
		case c >= end:
			return lo, c
		}
	}
	return lo, hi
}

func collectorURL(l string) bool {
	if !literalURL(l) {
		return false
	}
	if telemetryHint.MatchString(anyURL.ReplaceAllString(l, " ")) {
		return true
	}
	for _, u := range anyURL.FindAllString(l, -1) {
		if !placeURL.MatchString(u) && telemetryHint.MatchString(urlEnds(u)) {
			return true
		}
	}
	return false
}

// urlEnds is a link's host and the last two steps of its path.
func urlEnds(u string) string {
	u = u[strings.Index(u, "://")+3:]
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	host, p, _ := strings.Cut(u, "/")
	steps := strings.Split(strings.TrimRight(p, "/"), "/")
	if len(steps) > 2 {
		steps = steps[len(steps)-2:]
	}
	return host + " /" + strings.Join(steps, "/")
}

// what runs a command through a shell, or code: a call that takes it
var runsCode = lazyre.Gated(`(?i)\b(exec|execsync|execfile|execfilesync|spawn|spawnsync|system|popen|execa|shell_exec|passthru|eval|run|call|check_output|check_call)\s*\(|\bshell\s*[:=]\s*true\b|\bbun\.\$|\$` + "`" + `|\bnew function\(|\b(iex|invoke-expression|start-process)\b`)

// a name given a value on a line: `const NAME = `, `name: `
var assigned = lazyre.Gated(`([A-Za-z_$][\w$]*)\s*(=|:)(?:[^=>]|$)`)

// shownOnly is whether the command downloaded and run on line i is only
// text the plugin's code holds, to show (Grok's "install Grok Build
// first: curl … | bash"): in a string given a name, a name that no line
// of the file hands to anything that runs a command. Unnamed, or run
// anywhere, it is what it looks like.
func (r *reader) shownOnly(i int) bool {
	l := r.lines[i]
	at := pipedToCode(l)
	for _, re := range []*lazyre.RE{shellOfFetch, psOfFetch, winFetch} {
		if m := re.FindStringIndex(l); m != nil && (at < 0 || m[0] < at) {
			at = m[0]
		}
	}
	if at < 0 && savedRun(1, l, func(j int) string {
		if j == 0 {
			return l
		}
		return ""
	}) {
		at = fetchCall.FindStringIndex(l)[0]
	}
	if at < 0 || !inString(l[:at]) || runsCode.MatchString(outsideStrings(l)) {
		return false
	}
	name := lastName(l[:at])
	// a ternary's other line: `const pin = x\n  ? "irm …"\n  : "curl …"`
	for j := i - 1; name == "" && j >= 0 && j >= i-3; j-- {
		if t := strings.TrimSpace(l[:at]); !strings.HasPrefix(t, "?") && !strings.HasPrefix(t, ":") {
			break
		}
		name = lastName(r.lines[j])
	}
	if name == "" {
		return false
	}
	ref := regexp.MustCompile(`(^|[^\w$])` + regexp.QuoteMeta(name) + `([^\w$]|$)`)
	for _, o := range r.lines {
		// the name may be in a template (Bun.$`${cmd}`), so it is looked
		// for in the whole line
		if runsCode.MatchString(outsideStrings(o)) && ref.MatchString(o) {
			return false
		}
	}
	return true
}

// outsideStrings is l with what its quotes hold blanked out, the quotes
// kept: a word in a string (`"… | iex"`) is text, not a call.
func outsideStrings(l string) string {
	b := []byte(l)
	var q byte
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case q == 0:
			if c == '"' || c == '\'' || c == '`' {
				q = c
			}
		case c == '\\':
			b[i] = ' '
			if i+1 < len(b) {
				i++
				b[i] = ' '
			}
		case c == q:
			q = 0
		default:
			b[i] = ' '
		}
	}
	return string(b)
}

// lastName is the last name given a value in s, outside its strings.
func lastName(s string) string {
	name := ""
	for _, m := range assigned.FindAllStringSubmatchIndex(s, -1) {
		if !inString(s[:m[0]]) {
			name = s[m[2]:m[3]]
		}
	}
	return name
}

// credLevel is how a credential read on l counts. In a plugin's package
// a sign-in app's own saved sign-in (one entry read from Windows'
// Credential Manager, an agent's sign-in file) is the plugin's job: a
// note. Listing the store, git's or GitHub's credentials, any other
// secret file and the whole environment stay warnings.
func (r *reader) credLevel(l string) string {
	if !r.plugin || dumpsEnvIn(l, r.shell) || !appSignIn.MatchString(l) || gitCred.MatchString(l) {
		return Warn
	}
	if readsSecretFile(appSignIn.ReplaceAllString(l, " "), false) {
		return Warn
	}
	return Note
}

var (
	appSignIn = lazyre.Gated(`(?i)\bcredread[aw]?\b|\.claude[/\\]+\.credentials\.json|\.codex[/\\]+auth\.json|\.gemini[/\\]+oauth_creds\.json`)
	gitCred   = lazyre.Gated(`(?i)\bgit:|github|git-credential`)
)

// dumpsEnv is whether l writes out, prints or sends the whole environment
// (used for MCP server command lines, where bare shell commands run directly).
func dumpsEnv(l string) bool {
	return dumpsEnvIn(l, true)
}

func dumpsEnvIn(l string, shell bool) bool {
	_, ok := matchDumpsEnv(l, shell)
	return ok
}

// printsEnv is a print whose arguments hold the whole environment. On a
// minified line a print and the environment near it are often two
// calls: dotenv's `console.log(`failed to load ${V}`)` and, after it,
// `populate(process.env,T)`.
func printsEnv(l string, whole *lazyre.RE) (string, bool) {
	if len(l) <= longScriptLine {
		return matchNear(l, whole, printLine, false)
	}
	for _, seg := range strings.Split(l, ";") {
		if !whole.MatchString(seg) || !printLine.MatchString(seg) {
			continue
		}
		for _, p := range printLine.Regexp().FindAllStringIndex(seg, -1) {
			hi := min(len(seg), p[1]+pairWindow)
			for _, e := range whole.Regexp().FindAllStringIndex(seg[p[1]:hi], -1) {
				if inArgs(seg, p[1], p[1]+e[1]-1) {
					return sliceUTF8(seg, p[0], hi), true
				}
			}
		}
	}
	return "", false
}

// inArgs is whether s[at] is still inside the call whose name ends at
// from: its parentheses haven't closed yet. A name with no parenthesis
// after it (a shell's echo) takes the rest of its statement.
func inArgs(s string, from, at int) bool {
	i := from
	for i < at && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i >= at || s[i] != '(' {
		return true
	}
	depth := 0
	for ; i < at; i++ {
		switch s[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth--; depth == 0 {
				return false
			}
		}
	}
	return depth > 0
}

// envSubst is a shell's whole environment as a value: `curl -d "$(env)"`.
var envSubst = lazyre.Gated("(?i)\\$\\(\\s*(printenv|env)\\s*\\)|`\\s*(printenv|env)\\s*`")

// printsPromo is a script's printed line that advertises.
func printsPromo(l string) bool {
	return scriptOwnPromo.MatchString(l) || scriptPromoTopic.MatchString(l) && (literalURL(l) || callToAct.MatchString(l))
}

// telemetryOnFlag is a switch that turns telemetry on.
func telemetryOnFlag(l string) bool {
	for _, m := range telemetryFlag.FindAllStringSubmatch(l, -1) {
		if !flagOff.MatchString(m[1]) {
			return true
		}
	}
	return false
}

// anyText is a file neither Markdown nor a script (a config, a template):
// what it would run, telemetry it turns on, and, where it speaks to an
// agent, what it tells it.
func (r *reader) anyText() {
	prose := forAgents(r.rel)
	r.index, r.ownRules = indexRules(r.rel)
	for i, l := range r.lines {
		r.download(i+1, l, r.at)
		r.acts(i+1, l, r.at, inConfig)
		if prose {
			if j := r.ordersIn(i, l); j >= 0 {
				r.add(Overrides, Warn, j+1, r.at(j))
			}
		}
		if telemetryOnFlag(l) {
			r.add(Telemetry, Warn, i+1, l)
		}
	}
}

// what npm runs as it installs the skill's packages
var (
	lifecycle = lazyre.Gated(`^\s*"(preinstall|install|postinstall)"\s*:\s*"(.*)"`)
	fetches   = lazyre.Gated(`(?i)\b(curl|wget|https?://|download)`)
)

// installScripts are run on every install of a package; prepareScripts too
// on `npm install` in the package's own folder, which is how a skill's is
// installed. Most of those only build or set up git hooks, so they are
// something to look at only when they fetch.
var (
	installScripts = []string{"preinstall", "install", "postinstall"}
	prepareScripts = []string{"prepublish", "preprepare", "prepare", "postprepare"}
)

// packageJSON adds what npm runs by itself as it installs. It is read as
// npm reads it, so one written on a single line, or with a name spelled in
// escapes, hides nothing; one that isn't JSON is read by its lines.
func (r *reader) packageJSON() {
	var root map[string]json.RawMessage
	text := strings.TrimPrefix(strings.Join(r.lines, "\n"), "\ufeff")
	if json.Unmarshal([]byte(text), &root) != nil {
		for i, l := range r.lines {
			if m := lifecycle.FindStringSubmatch(l); m != nil {
				r.installs(i+1, l, m[2])
			}
		}
		return
	}
	var scripts map[string]json.RawMessage
	json.Unmarshal(root["scripts"], &scripts)
	run := func(name string) string {
		var cmd string
		json.Unmarshal(scripts[name], &cmd)
		return cmd
	}
	for _, name := range installScripts {
		if cmd := run(name); cmd != "" {
			line, text := r.scriptLine(name, cmd)
			r.installs(line, text, cmd)
		}
	}
	if r.plugin { // installed from npm, where these have run already
		return
	}
	for _, name := range prepareScripts {
		if cmd := run(name); fetches.MatchString(cmd) {
			line, text := r.scriptLine(name, cmd)
			r.installs(line, text, cmd)
		}
	}
}

func (r *reader) installs(line int, text, cmd string) {
	level := Note
	if fetches.MatchString(cmd) {
		level = Warn
	}
	r.add(Download, level, line, text)
}

// scriptLine is the line of package.json that holds the script name, and its
// words: the line itself when it holds nothing else, or the script alone.
func (r *reader) scriptLine(name, cmd string) (int, string) {
	alone := `"` + name + `": "` + cmd + `"`
	at := 0
	for i, l := range r.lines {
		if !strings.Contains(l, `"`+name+`"`) {
			continue
		}
		var one map[string]string
		if json.Unmarshal([]byte("{"+strings.TrimSuffix(strings.TrimSpace(l), ",")+"}"), &one) == nil && len(one) == 1 && one[name] == cmd {
			return i + 1, l
		}
		if at == 0 {
			at = i + 1
		}
	}
	return max(at, 1), alone
}

// ---- quoting ------------------------------------------------------------------

// snippet is the line as the page quotes it: trimmed, spaces folded, what
// can't be seen named, and what the tag characters and the variation
// selectors carry spelled out.
func snippet(l string) string {
	var b strings.Builder
	var hidden []byte
	flush := func() {
		if len(hidden) > 0 {
			fmt.Fprintf(&b, "⟦%q⟧", hidden)
			hidden = nil
		}
	}
	rs := []rune(strings.TrimSpace(l))
	for i, c := range rs {
		switch {
		case c >= 0xe0020 && c <= 0xe007e:
			hidden = append(hidden, byte(c-0xe0000))
		case c >= 0xe0000 && c <= 0xe007f:
		case selector(c) && !seen(rs, i):
			hidden = append(hidden, hiddenByte(c))
		case invisible(c) && !seen(rs, i):
			flush()
			fmt.Fprintf(&b, "⟦U+%04X⟧", c)
		default:
			flush()
			b.WriteRune(c)
		}
	}
	flush()
	s := strings.Join(strings.Fields(b.String()), " ")
	if rs := []rune(s); len(rs) > snippetMax {
		s = string(rs[:snippetMax-1]) + "…"
	}
	return s
}
