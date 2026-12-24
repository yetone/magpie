package gateway

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/browserext"
	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/lazyre"
	"golang.org/x/text/unicode/norm"
)

// A caller's message is passed to Claude Code as text only: the request it
// makes holds what the caller sent and nothing added to it. A run is held to
// that in one of two ways:
//
//   - in -p, by a rule in its settings (textOnlyRule), which leaves the
//     words as the caller wrote them, but for the name of an agent and a
//     text that begins with a slash;
//   - in the interactive mode, whose images are pasted as files the rule
//     would refuse, and with a Claude Code older than textRuleFrom or of
//     unknown version, by its words (callerWords).

// textOnlyRule is the rule: a run of the bridge has none of Claude Code's
// file tools, so nothing it does needs what it denies.
const textOnlyRule = "Read(//**)"

// textRuleFrom is the oldest Claude Code textOnlyRule was measured on.
const textRuleFrom = "2.1.312"

// wordsOnlyFlag starts a run without the commands of Claude Code's own that
// it can be started without: none is the caller's to give, nor magpie's in a
// run of the bridge. It stands beside what is done to the words, not in
// its place. Its requests are the same with it, in both modes, from
// textRuleFrom on; an older one may not know it.
const wordsOnlyFlag = "--disable-slash-commands"

// claudeCodeVersion is claudecode.VersionOf, a var so that tests' stand-ins
// aren't run to ask theirs.
var claudeCodeVersion = claudecode.VersionOf

// hasTextRule is whether the Claude Code c keeps to textOnlyRule.
func (c claudeCLI) hasTextRule() bool {
	if c.wsl != nil {
		return false // its version isn't read from here
	}
	v := claudeCodeVersion(c.path)
	return v != "" && !browserext.Older(v, textRuleFrom)
}

// textOnlyArgs are a -p run's args with textOnlyRule in its --settings.
func textOnlyArgs(args []string) []string {
	out := append([]string(nil), args...)
	for i := 0; i+1 < len(out); i++ {
		if out[i] != "--settings" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(out[i+1]), &m) != nil {
			return out
		}
		m["permissions"] = map[string]any{"deny": []string{textOnlyRule}}
		if b, err := json.Marshal(m); err == nil {
			out[i+1] = string(b)
		}
		return out
	}
	return out
}

// callerWords writes a caller's message so that an agent takes it as text:
// an @ that begins a word is followed by a space when the word is a path,
// whether or not anything is there, when it is a name the folder the agent
// runs in has, and when it names an agent of Claude Code's (asks). Every
// other @ (a package's scope, a decorator, an address) is as the caller
// wrote it. Where it can't be told, the space is there. In -p a text that
// begins with a slash has a space before it, whatever follows; the
// interactive mode's are marked where they are typed (claudetui). Who the
// caller is, and from where, makes no difference.
type callerWords struct {
	dir   string // the folder the agent runs in
	wsl   bool   // it runs in WSL, with Windows' paths and its own
	known bool   // it is a Claude Code whose reading of a word is known
	ruled bool   // it has textOnlyRule: only what that doesn't cover is written so
	blind bool   // the folder can't be looked in: it may have every name
	print bool   // it is -p, where a text that begins with a slash has a space before it

	// of one message
	places map[string]wordPlace
	lists  map[string]wordList
	left   int // how much more is read and looked up, of callerWordsRead
}

// What one message's words may take, in bytes read, with a look at the disk
// counted as wordLook of them. Past it every word gets the space, unread.
const (
	callerWordsRead = 64 << 20
	wordLook        = 4 << 10
)

// newCallerWords is the callerWords of an agent that runs in dir; known is
// whether it is a Claude Code of textRuleFrom or later.
func newCallerWords(dir string, wsl, known bool) *callerWords {
	fi, err := os.Stat(dir)
	return &callerWords{dir: dir, wsl: wsl, known: known, blind: err != nil || !fi.IsDir()}
}

// content is a message's content with its texts written so; the message
// itself is left as it is.
func (w *callerWords) content(parts []map[string]any) []map[string]any {
	if w == nil {
		return parts
	}
	texts := make([]string, len(parts))
	for i, p := range parts {
		texts[i], _ = p["text"].(string)
	}
	said := w.texts(texts)
	var out []map[string]any
	for i, p := range parts {
		if said[i] == texts[i] {
			continue
		}
		if out == nil {
			out = slices.Clone(parts)
		}
		q := make(map[string]any, len(p))
		for k, v := range p {
			q[k] = v
		}
		q["text"] = said[i]
		out[i] = q
	}
	if out == nil {
		return parts
	}
	return out
}

// text is one text written so.
func (w *callerWords) text(s string) string {
	if w == nil {
		return s
	}
	return w.texts([]string{s})[0]
}

// slashFirst is whether s begins with a slash once what shows as nothing
// before it is taken out.
func slashFirst(s string) bool {
	return strings.HasPrefix(strings.TrimLeftFunc(s, unshown), "/")
}

// queued is said as it is queued beside a tool's result. In -p Claude Code
// keeps one that begins with a slash, blanks before it or none, until the
// turn is over, and the model answers the result without it: it is marked as
// the user's words, as the interactive mode's are.
func (w *callerWords) queued(said string) string {
	if w == nil || !w.print || !slashFirst(strings.TrimLeftFunc(said, blankWord)) {
		return said
	}
	return "[user message]\n" + said
}

// texts are the texts of one message written so.
func (w *callerWords) texts(texts []string) []string {
	if w.print && slices.ContainsFunc(texts, slashFirst) {
		texts = slices.Clone(texts) // the caller's are left as they are
		for i, s := range texts {
			if slashFirst(s) {
				texts[i] = " " + s
			}
		}
	}
	if !slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(s, "@") }) {
		return texts
	}
	m := *w // what is in the folder can change by the next message
	m.places, m.lists, m.left = map[string]wordPlace{}, map[string]wordList{}, callerWordsRead
	out := slices.Clone(texts)
	for m.pass(out) { // a space put in is part of the words around it
	}
	return out
}

// pass puts in the spaces that texts, as they are now, need, and is whether
// it put in any. They are read each alone and as one: Claude Code may be
// given them joined.
func (w *callerWords) pass(texts []string) bool {
	whole := strings.Join(texts, "")
	w.left -= len(whole)
	joined := w.breaks(whole)
	start, put := 0, false
	for i, s := range texts {
		at := map[int]bool{}
		for _, n := range joined {
			if n > start && n <= start+len(s) {
				at[n-start] = true
			}
		}
		start += len(s)
		if len(texts) > 1 {
			for _, n := range w.breaks(s) {
				at[n] = true
			}
		}
		if len(at) > 0 {
			texts[i], put = spaced(s, at), true
		}
	}
	return put
}

// spaced is s with a space at each offset of at.
func spaced(s string, at map[int]bool) string {
	var b strings.Builder
	b.Grow(len(s) + len(at))
	last := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '@' && at[i+1] {
			b.WriteString(s[last : i+1])
			b.WriteByte(' ')
			last = i + 1
		}
	}
	b.WriteString(s[last:])
	return b.String()
}

// breaks are the offsets in s just after each @ to follow with a space.
func (w *callerWords) breaks(s string) []int {
	var out []int
	for i := 0; ; i++ {
		n := strings.IndexByte(s[i:], '@')
		if n < 0 {
			return out
		}
		i += n
		// after one that gets the space, the next begins a word too
		if i > 0 && (len(out) == 0 || out[len(out)-1] != i) {
			r, _ := utf8.DecodeLastRuneInString(s[:i])
			r = composedTo(r)
			// so does a stop of a language written without spaces; a
			// character that may be taken out on the way counts for
			// nothing, whatever is before it
			if !wordSpace(r) && !unshown(r) && !strings.ContainsRune("。、？！", r) {
				continue
			}
		}
		if word := s[i+1:]; w.asks(word) || !w.ruled && w.opens(word) {
			out = append(out, i+1)
		}
	}
}

// wordSpace is whether r parts two words, for Go or for JavaScript.
func wordSpace(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' }

func unshown(r rune) bool { return claudetui.Unshown(r) }

// composedTo is the last character r is read as once a message's are
// composed.
func composedTo(r rune) rune {
	if r < utf8.RuneSelf {
		return r
	}
	last, _ := utf8.DecodeLastRuneInString(norm.NFC.String(string(r)))
	return last
}

// blankWord is whether r is one of either.
func blankWord(r rune) bool { return wordSpace(r) || unshown(r) }

// inWord is whether a name may end in r: what follows its last one is
// taken for the sentence's.
func inWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

func pathSlash(r rune) bool { return r == '/' || r == '\\' }

// claudeAgents are the agents a Claude Code of the bridge's has: its own
// (2.1.312 to 2.1.356), as it is given no other.
var claudeAgents = []string{"Explore", "Plan", "claude", "claude-code-guide", "comment-thread-analyst", "fork", "general-purpose", "statusline-setup", "web-fetch", "worker"}

// asksMax is the longest name looked at: a longer one is taken for an
// agent's.
const asksMax = 128

// asks is whether the word text begins with names an agent, which Claude
// Code takes for the user asking it to start that agent, and says so to the
// model: "agent-" and a name, or in quotes a name and " (agent)". A
// package's scope that begins so (@agent-infra/x) names none.
func (w *callerWords) asks(text string) bool {
	word, quoted := strings.CutPrefix(strings.TrimLeftFunc(text, unshown), `"`)
	if quoted {
		n := strings.IndexByte(word, '"')
		return n >= 0 && strings.HasSuffix(strings.Map(func(r rune) rune {
			if unshown(r) {
				return -1
			}
			return r
		}, word[:n]), " (agent)")
	}
	const of = "agent-"
	var shown strings.Builder
	var end rune // what the name ends at
	for _, r := range word {
		if unshown(r) {
			continue
		}
		if c := composedTo(r); c < utf8.RuneSelf {
			r = c
		}
		if r >= 0x80 || !inWord(r) && !strings.ContainsRune(":.@-", r) {
			end = r
			break
		}
		if n := shown.Len(); n > asksMax {
			return true
		} else if n < len(of) && r != rune(of[n]) {
			return false
		}
		shown.WriteRune(r)
	}
	name, ok := strings.CutPrefix(shown.String(), of)
	return ok && name != "" && (end != '/' || !w.known || slices.Contains(claudeAgents, name))
}

// opens is whether the word text begins with is a path, or a name the
// folder has. One in quotes ends at the next quote, whatever is before that
// (Claude Code 2.1.312 to 2.1.356), any other at a space.
func (w *callerWords) opens(text string) bool {
	if w.left <= 0 { // not read any further than this
		r, _ := utf8.DecodeRuneInString(text)
		return text != "" && !wordSpace(r)
	}
	word := strings.TrimLeftFunc(text, unshown)
	word, quoted := strings.CutPrefix(word, `"`)
	n := -1
	if quoted {
		if n = strings.IndexByte(word, '"'); n < 0 || !w.known {
			return true
		}
	} else {
		n = strings.IndexFunc(word, func(r rune) bool { return wordSpace(r) && !unshown(r) })
	}
	if n >= 0 {
		word = word[:n]
	}
	full := word
	word = strings.TrimFunc(word, blankWord)
	if quoted && (word == "" || word[0] == '#') && strings.ContainsFunc(full[:len(full)-len(strings.TrimLeftFunc(full, blankWord))], wordSpace) {
		return true // blank: the folder itself
	}
	if word == "" {
		return false
	}
	w.left -= len(word)
	if w.left <= 0 || w.path(word, quoted) {
		return true
	}
	if !quoted && !strings.ContainsFunc(word, inWord) {
		return false
	}
	return w.blind || w.has(word, quoted)
}

// path is whether word leads somewhere by itself: from a root, from home or
// from the folder itself, or out of a folder.
func (w *callerWords) path(word string, quoted bool) bool {
	windows := w.wsl || runtime.GOOS == "windows"
	// as it is read, its characters composed
	shown := norm.NFC.String(strings.Map(func(r rune) rune {
		if unshown(r) {
			return -1
		}
		return r
	}, word))
	switch {
	case shown[0] == '/', shown[0] == '~', strings.HasPrefix(shown, `\\`), windows && shown[0] == '\\':
		return true
	case windows && strings.Contains(shown, ".."):
		return true
	case len(shown) > 1 && shown[1] == ':' && (windows || len(shown) > 2 && pathSlash(rune(shown[2]))):
		return true // a drive
	case len(shown) > 5 && strings.EqualFold(shown[:5], "file:"):
		return true
	}
	if rest, dot := strings.CutPrefix(word, "."); dot {
		r, _ := utf8.DecodeRuneInString(rest)
		if rest == "" && quoted || rest != "" && r != '.' && !inWord(r) {
			return true
		}
	}
	for part := range strings.FieldsFuncSeq(word, pathSlash) {
		if part = strings.TrimLeftFunc(part, blankWord); part == "" || part[0] != '.' {
			continue
		}
		part, up := strings.CutPrefix(strings.TrimLeftFunc(part[1:], unshown), ".")
		if r, _ := utf8.DecodeRuneInString(part); up && (part == "" || r != '.' && !inWord(r)) {
			return true
		}
	}
	return false
}

// wordLine is the lines a name is followed by: ":12", ":12:5", "(12)".
var wordLine = lazyre.New(`[:(]\d[^\p{L}]*$`)

// wordReadings is how many names a word may be read as and still be looked
// up: a word with more is taken for one the folder has.
const wordReadings = 64

// has is whether the folder has what word may be read as: all of it, what
// is before the lines it asks for, or what is left when its end is taken
// for the sentence's.
func (w *callerWords) has(word string, quoted bool) bool {
	names := []string{word}
	add := func(s string) {
		w.left -= len(s)
		if s = strings.TrimFunc(s, blankWord); s != "" && !slices.Contains(names, s) {
			names = append(names, s)
		}
	}
	add(word[:max(0, strings.IndexByte(word, '#'))])
	add(word[:max(0, strings.LastIndexByte(word, '#'))])
	if !quoted {
		for i, r := range word {
			if len(names) > wordReadings || w.left <= 0 {
				return true
			}
			if wordSpace(r) && unshown(r) {
				add(word[:i])
			}
		}
		for _, s := range slices.Clone(names) {
			// where Claude Code ends one
			add(s[:1+strings.LastIndexFunc(s, func(r rune) bool { return r < 0x80 && inWord(r) })])
			add(strings.TrimRightFunc(s, func(r rune) bool { return !inWord(r) }))
			tail := s[max(0, len(s)-64):]
			if m := wordLine.FindStringIndex(tail); m != nil {
				add(s[:len(s)-len(tail)+m[0]])
			}
		}
	}
	return slices.ContainsFunc(names, func(name string) bool { return w.finds(name, quoted) })
}

// finds is whether the folder has name. It isn't looked for behind a link,
// which may lead out of the folder: that counts as there.
func (w *callerWords) finds(name string, quoted bool) bool {
	if w.left -= len(name); w.left <= 0 {
		return true
	}
	slash := func(r rune) bool { return r == '/' || r == '\\' && (w.wsl || runtime.GOOS == "windows") }
	parts := slices.DeleteFunc(strings.FieldsFunc(name, slash), func(s string) bool { return s == "." })
	if len(parts) == 0 || slices.ContainsFunc(parts, func(s string) bool {
		s = strings.TrimFunc(s, blankWord)
		return s == "" || s == "."
	}) {
		return true // the folder itself, or one named again
	}
	dirs, last := []string{w.dir}, len(parts)-1
	for i, part := range parts {
		var next []string
		for _, dir := range dirs {
			p := w.place(dir, part)
			if p.unsure || p.there && i == last || i == last && !quoted && w.cutShort(dir, part) {
				return true
			}
			next = append(next, p.dirs...)
		}
		if dirs = next; len(dirs) == 0 {
			return false
		}
	}
	return false
}

// wordPlace is what a folder has under a name.
type wordPlace struct {
	there  bool     // something
	unsure bool     // something whose own names aren't looked for, or it can't be told
	dirs   []string // the folders among it
}

// place is what dir has under name, or under one the same but for its case,
// its spaces and the way its letters are put together, where a reader or
// the disk may take the two for one.
func (w *callerWords) place(dir, name string) wordPlace {
	key := dir + "\x00" + name
	p, ok := w.places[key]
	if ok {
		return p
	}
	p = w.look(dir, name)
	if strings.ContainsFunc(name, func(r rune) bool { return r > 0x7f || blankWord(r) }) {
		if l := w.list(dir); l.unread {
			p.unsure = true
		} else if s := plainWord(name); s != "" {
			for _, other := range l.names[s] {
				if other != name {
					o := w.look(dir, other)
					p.there, p.unsure, p.dirs = p.there || o.there, p.unsure || o.unsure, append(p.dirs, o.dirs...)
				}
			}
		}
	}
	w.places[key] = p
	return p
}

// look is what dir has under just this name.
func (w *callerWords) look(dir, name string) wordPlace {
	if w.left -= wordLook; w.left <= 0 {
		return wordPlace{unsure: true}
	}
	p := filepath.Join(dir, name)
	fi, err := os.Lstat(p)
	switch {
	case err == nil && fi.IsDir():
		return wordPlace{there: true, dirs: []string{p}}
	case err == nil:
		return wordPlace{there: true, unsure: true}
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENAMETOOLONG),
		// what can't be a name on Windows: one with a quote in it, a long one
		runtime.GOOS == "windows" && (errors.Is(err, syscall.Errno(123)) || errors.Is(err, syscall.Errno(206))):
		return wordPlace{}
	}
	return wordPlace{unsure: true}
}

// wordList is a folder's names.
type wordList struct {
	names  map[string][]string // by their plainWord
	starts map[string]bool     // the plainWord of what is before a space in one
	unread bool
}

func (w *callerWords) list(dir string) wordList {
	l, ok := w.lists[dir]
	if ok {
		return l
	}
	w.left -= wordLook
	all, err := os.ReadDir(dir)
	l = wordList{names: map[string][]string{}, starts: map[string]bool{}, unread: err != nil}
	for _, e := range all {
		name := e.Name()
		w.left -= len(name)
		s := plainWord(name)
		l.names[s] = append(l.names[s], name)
		for i, r := range name {
			if s := plainWord(name[:i]); wordSpace(r) && s != "" {
				l.starts[s] = true
			}
		}
	}
	w.lists[dir] = l
	return l
}

// cutShort is whether dir has a name with a space in it that begins with
// name, as a word that isn't quoted ends at the space.
func (w *callerWords) cutShort(dir, name string) bool {
	l := w.list(dir)
	return l.unread || l.starts[plainWord(strings.TrimRight(name, `\`))]
}

// plainWord is a name without what two that are taken for one may differ in:
// a letter's marks are parted from it, and gone with all that is unshown.
func plainWord(s string) string {
	return strings.Map(func(r rune) rune {
		if blankWord(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKD.String(s))
}
