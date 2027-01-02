package library

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/memory"
)

// A set of instructions is a main rule and, beside it, sub-rules (噜噜噜~
// on Discord): files of their own the main rule links to with relative
// Markdown links, which the agent reads only when it needs one. The set
// is kept as a pack of files with relative paths alone: the main rule as
// if it were AGENTS.md at the pack's top, each sub-rule at its own path
// below (InstrSet.Subs), every link relative to the file it is in. So it
// is the same on every computer a sync carries it to, and the same for
// every agent.
//
// Written into an agent, the main rule goes into magpie's part of the
// agent's own file (its entry: CLAUDE.md, AGENTS.md, GEMINI.md…), and the
// sub-rules into a folder of the set's beside it, magpie-rules/<set>/
// (.magpie-rules in the home folder itself). The links are written again
// for where the files went: one to a sub-rule from the main rule becomes
// magpie-rules/<set>/testing.md, and one back to the main rule from a
// sub-rule names the agent's own file, ../../CLAUDE.md for Claude Code and
// ../../AGENTS.md for Codex. Nothing of a sub-rule is put into the main
// rule. An agent magpie can't write files beside (its instructions a key
// of a JSON file, or a Cursor rule with front matter) gets the sub-rules
// after the main rule instead, as before there were any.

// subRulesDir is the folder beside an agent's instructions file the
// sub-rules are written into, one folder a set; hidden in the home
// folder itself (~/AGENTS.md), where a folder of magpie's would sit among
// the user's own.
const subRulesDir = "magpie-rules"

// maxSubName is how long a sub-rule's path in its set can be, in bytes.
const maxSubName = 120

// subDir is the folder a set's sub-rules are kept in.
func subDir(id string) string {
	if id == "" {
		id = defaultSet
	}
	return filepath.Join(Dir(), "instruction-sets", id)
}

// subPath is where a set's sub-rule is kept.
func subPath(id, name string) string { return filepath.Join(subDir(id), filepath.FromSlash(name)) }

// mainNames are the names a link to the main rule can have at the pack's
// top: every agent's file is the main rule, so a sub-rule's link to any
// of them is to the main rule, and is written as the agent's own.
var mainNames = []string{"agents.md", "claude.md", "gemini.md"}

func isMainName(p string) bool { return slices.Contains(mainNames, strings.ToLower(p)) }

// checkSubName is name as a sub-rule's path in its set, or why it can't
// be one: a path of up to three parts with / between, each of letters,
// digits, . _ and -, a space made a -, .md added when it has none; not
// hidden, not .. or a Windows device, and not the main rule's name.
func checkSubName(name string) (string, error) {
	name = strings.ReplaceAll(strings.TrimSpace(name), `\`, "/")
	var parts []string
	for _, p := range strings.Split(name, "/") {
		if p = strings.Join(strings.Fields(p), "-"); p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return "", errors.New("a sub-rule needs a name")
	}
	last := parts[len(parts)-1]
	if !strings.EqualFold(pathpkg.Ext(last), ".md") {
		parts[len(parts)-1] = last + ".md"
	}
	n := strings.Join(parts, "/")
	switch {
	case len(parts) > 3:
		return "", fmt.Errorf("sub-rule %q: at most two folders deep", n)
	case len(n) > maxSubName || !utf8.ValidString(n):
		return "", fmt.Errorf("sub-rule %q: the name is too long", n)
	case len(parts) == 1 && isMainName(n):
		return "", fmt.Errorf("sub-rule %q: that is the main rule's name", n)
	}
	for _, p := range parts {
		if strings.HasPrefix(p, ".") || winDevice(p) {
			return "", fmt.Errorf("sub-rule %q: %q can't be a file's name", n, p)
		}
		for _, r := range p {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._-", r) {
				return "", fmt.Errorf("sub-rule %q: letters, digits, . _ and - only", n)
			}
		}
	}
	return n, nil
}

// subIndex is where name is in subs, a name differing in case alone
// being the same one (a Mac's or a Windows' file system has one file for
// both); -1 for none.
func subIndex(subs []string, name string) int {
	return slices.IndexFunc(subs, func(s string) bool { return strings.EqualFold(s, name) })
}

// ---- links -----------------------------------------------------------------

// mdLink is a link's target in a Markdown text: text[start:end] is it,
// the <> around one left out.
type mdLink struct {
	start, end int
	target     string
}

var (
	inlineLinkRe = lazyre.New(`\]\(\s*(<[^<>\n]*>|[^\s()<>]*(?:\([^\s()]*\)[^\s()<>]*)*)`)
	refLinkRe    = lazyre.New(`(?m)^ {0,3}\[[^\]\n]+\]:[ \t]*(<[^<>\n]*>|\S+)`)
	linkSchemeRe = lazyre.New(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
	linkFenceRe  = lazyre.New("^ {0,3}(`{3,}|~{3,})")
)

// codeMasked is text with its code, fenced blocks and inline spans, blanked
// out byte for byte: a link written as code is an example, not a link.
func codeMasked(text string) string {
	b := []byte(text)
	fence := ""
	for at := 0; at < len(b); {
		end := strings.IndexByte(text[at:], '\n')
		if end < 0 {
			end = len(b)
		} else {
			end += at
		}
		line := text[at:end]
		blank := func(from, to int) {
			for i := from; i < to; i++ {
				if b[i] != '\n' {
					b[i] = ' '
				}
			}
		}
		if fence != "" {
			blank(at, end)
			if m := linkFenceRe.FindStringSubmatch(line); m != nil && m[1][0] == fence[0] && len(m[1]) >= len(fence) && strings.TrimSpace(line[len(m[0]):]) == "" {
				fence = ""
			}
		} else if m := linkFenceRe.FindStringSubmatch(line); m != nil {
			fence = m[1]
			blank(at, end)
		} else {
			// inline code: a run of backticks to the next run as long
			for i := 0; i < len(line); {
				if line[i] != '`' {
					i++
					continue
				}
				n := 0
				for i+n < len(line) && line[i+n] == '`' {
					n++
				}
				close := -1
				for j := i + n; j < len(line); {
					if line[j] != '`' {
						j++
						continue
					}
					k := 0
					for j+k < len(line) && line[j+k] == '`' {
						k++
					}
					if k == n {
						close = j
						break
					}
					j += k
				}
				if close < 0 {
					i += n
					continue
				}
				blank(at+i, at+close+n)
				i = close + n
			}
		}
		at = end + 1
	}
	return string(b)
}

// scanLinks are the links' targets in text, inline ones and reference
// definitions, in order; none in code.
func scanLinks(text string) []mdLink {
	masked := codeMasked(text)
	var out []mdLink
	for _, re := range []*lazyre.RE{inlineLinkRe, refLinkRe} {
		for _, m := range re.FindAllStringSubmatchIndex(masked, -1) {
			s, e := m[2], m[3]
			if e > s && text[s] == '<' {
				s, e = s+1, e-1
			}
			if e > s {
				out = append(out, mdLink{s, e, text[s:e]})
			}
		}
	}
	slices.SortFunc(out, func(a, b mdLink) int { return a.start - b.start })
	return out
}

// linkKind is what a link's target is: "" none, "anchor" a place in the
// same file, "external" a page or another scheme's, "absolute" a file by
// its full path (which no other computer has), or "relative".
func linkKind(t string) string {
	switch {
	case t == "":
		return ""
	case strings.HasPrefix(t, "#"):
		return "anchor"
	case len(t) >= 2 && t[1] == ':' && (t[0]|0x20) >= 'a' && (t[0]|0x20) <= 'z' && (len(t) == 2 || t[2] == '/' || t[2] == '\\'):
		return "absolute" // C:\…
	case linkSchemeRe.MatchString(t):
		if strings.HasPrefix(strings.ToLower(t), "file:") {
			return "absolute"
		}
		return "external"
	case strings.HasPrefix(t, "/"), strings.HasPrefix(t, `\`), strings.HasPrefix(t, "~"):
		return "absolute"
	}
	return "relative"
}

// splitTarget is a relative target's path, and what follows it: its
// #anchor or ?query, kept as it is.
func splitTarget(t string) (p, rest string) {
	if i := strings.IndexAny(t, "#?"); i >= 0 {
		return t[:i], t[i:]
	}
	return t, ""
}

// resolveIn is where a relative path in a file of the pack's folder dir
// leads, as a path in the pack ("../x" for one above its top).
func resolveIn(dir, p string) string {
	if u, err := url.PathUnescape(p); err == nil {
		p = u
	}
	p = strings.ReplaceAll(p, `\`, "/")
	return pathpkg.Clean(pathpkg.Join(dir, p))
}

// relTo is the relative path from the folder from to the file to, both
// paths below one top.
func relTo(from, to string) string {
	f := strings.FieldsFunc(pathpkg.Clean("/"+from), func(r rune) bool { return r == '/' })
	t := strings.FieldsFunc(pathpkg.Clean("/"+to), func(r rune) bool { return r == '/' })
	i := 0
	for i < len(f) && i < len(t)-1 && f[i] == t[i] {
		i++
	}
	parts := make([]string, 0, len(f)-i+len(t)-i)
	for range f[i:] {
		parts = append(parts, "..")
	}
	return strings.Join(append(parts, t[i:]...), "/")
}

// LinkChange is a link magpie writes otherwise than it is in the set,
// for where the files went (the preview's).
type LinkChange struct {
	File string `json:"file"` // the file it is in, by its path in the set ("" the main rule)
	From string `json:"from"`
	To   string `json:"to"`
}

// relinkMD is text, in the pack's folder dir, with every relative link to
// a file to the place f gives it: f has the path in the pack it leads to,
// and gives the link's new path, false to leave it as it is. The changes
// are what was changed.
func relinkMD(text, dir, file string, f func(vp string) (string, bool)) (string, []LinkChange) {
	links := scanLinks(text)
	var changes []LinkChange
	for i := len(links) - 1; i >= 0; i-- {
		l := links[i]
		if linkKind(l.target) != "relative" {
			continue
		}
		p, rest := splitTarget(l.target)
		if p == "" {
			continue
		}
		to, ok := f(resolveIn(dir, p))
		if !ok || to == p {
			continue
		}
		text = text[:l.start] + to + rest + text[l.end:]
		changes = append(changes, LinkChange{File: file, From: l.target, To: to + rest})
	}
	slices.Reverse(changes)
	return text, changes
}

// LinkIssue is a link in a set that leads nowhere it will be: to a file
// the set has no sub-rule for (missing), or by a full path (absolute),
// which is this computer's alone.
type LinkIssue struct {
	File   string `json:"file"` // "" the main rule, else the sub-rule's path
	Target string `json:"target"`
	Why    string `json:"why"`
}

// isMD is whether p names a Markdown file, the links checked.
func isMD(p string) bool {
	return strings.EqualFold(pathpkg.Ext(p), ".md") || strings.EqualFold(pathpkg.Ext(p), ".markdown")
}

// packIssues are the links in a set's files that lead nowhere: main is
// the main rule's text, subs each sub-rule's by its path, and beside
// (the folder of a file of the user's the set is kept in, or "") where a
// link may lead to a file of the user's own instead.
func packIssues(main string, names []string, subs map[string]string, beside string) []LinkIssue {
	var out []LinkIssue
	check := func(file, text string) {
		dir := pathpkg.Dir(file)
		if file == "" {
			dir = "."
		}
		for _, l := range scanLinks(text) {
			p, _ := splitTarget(l.target)
			switch linkKind(l.target) {
			case "absolute":
				if isMD(p) {
					out = append(out, LinkIssue{file, l.target, "absolute"})
				}
			case "relative":
				if p == "" || !isMD(p) {
					continue
				}
				vp := resolveIn(dir, p)
				if isMainName(vp) || subIndex(names, vp) >= 0 {
					continue
				}
				if beside != "" && !strings.HasPrefix(vp, "../") && file == "" {
					if _, err := os.Stat(filepath.Join(beside, filepath.FromSlash(vp))); err == nil {
						continue
					}
				}
				out = append(out, LinkIssue{file, l.target, "missing"})
			}
		}
	}
	check("", main)
	for _, n := range names {
		check(n, subs[n])
	}
	return out
}

// ---- the texts -------------------------------------------------------------

// instrDraft is what the page has of a set's texts and not saved yet: a
// preview shows what would be written with them.
type instrDraft struct {
	texts map[string]string
	subs  map[string]map[string]string
}

func cleanText(t string) string { return strings.TrimSpace(strings.ReplaceAll(t, "\r\n", "\n")) }

// mainText is the set's main rule: the page's draft of it, if any, else
// as kept.
func (l *Library) mainText(id string) string {
	if l.draft != nil {
		if t, ok := l.draft.texts[id]; ok {
			return own(cleanText(t))
		}
	}
	return setText(l.textPath(id))
}

// subText is the set's sub-rule name: the page's draft of it, if any,
// else as kept.
func (l *Library) subText(id, name string) string {
	if l.draft != nil {
		if t, ok := l.draft.subs[id][name]; ok {
			return cleanText(t)
		}
	}
	return readText(subPath(id, name))
}

// subTexts are the set's sub-rules' texts by path.
func (l *Library) subTexts(s InstrSet) map[string]string {
	out := make(map[string]string, len(s.Subs))
	for _, n := range s.Subs {
		out[n] = l.subText(s.ID, n)
	}
	return out
}

// setIssues are the links of the set that lead nowhere; none for a set
// without sub-rules, whose links were never the pack's.
func (l *Library) setIssues(s InstrSet) []LinkIssue {
	if len(s.Subs) == 0 {
		return nil
	}
	beside := ""
	if s.File != "" {
		beside = filepath.Dir(s.File)
	}
	return packIssues(l.mainText(s.ID), s.Subs, l.subTexts(s), beside)
}

// ---- written into an agent -------------------------------------------------

// instrPlan is what magpie writes for an agent: its part, the sub-rules'
// files beside its file, and how the links were written for them.
type instrPlan struct {
	part   string
	files  []ownFile
	links  []LinkChange
	inline bool // the sub-rules went into the part: no files beside it
	// what the part is made of, in order, and the files by name, for an
	// edit made there to be put where it belongs (instr_edits.go)
	pieces []instrPiece
	subs   map[string]*instrSub
}

// subSlug is the folder a set's sub-rules are written into, of its name.
func subSlug(s InstrSet) string {
	slug := func(x string) string {
		var b strings.Builder
		dash := false
		for _, r := range strings.ToLower(x) {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				b.WriteRune(r)
				dash = false
			} else if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
		out := strings.TrimRight(b.String(), "-")
		for utf8.RuneCountInString(out) > 40 {
			_, n := utf8.DecodeLastRuneInString(out)
			out = strings.TrimRight(out[:len(out)-n], "-")
		}
		return out
	}
	if x := slug(s.Name); x != "" && !winDevice(x) {
		return x
	}
	if x := slug(s.ID); x != "" && !winDevice(x) {
		return x
	}
	return "set"
}

// subSlugs are the folders of every set with sub-rules, by set: two sets
// whose names make the same one have the second's id after it.
func (l *Library) subSlugs() map[string]string {
	out := map[string]string{}
	used := map[string]bool{}
	for _, s := range l.sets() {
		if len(s.Subs) == 0 {
			continue
		}
		x := subSlug(s)
		if used[x] {
			x += "-" + subSlug(InstrSet{Name: s.ID})
		}
		used[x] = true
		out[s.ID] = x
	}
	return out
}

// filesBeside reports whether the sub-rules can be written as files
// beside the agent's instructions file: not into a key of a JSON file
// (Field), and not beside a Cursor rule, every file in whose folder is a
// rule of its own (Front).
func filesBeside(t *Target) bool { return t != nil && t.Field == "" && t.Front == "" }

// homeShort is p with the home folder as ~, "" for a path outside it.
func homeShort(p string) string {
	for _, h := range []string{home(), realBelow(home())} {
		if h == "" {
			continue
		}
		if p == h {
			return "~"
		}
		if rest, ok := strings.CutPrefix(p, h+string(filepath.Separator)); ok {
			return "~/" + filepath.ToSlash(rest)
		}
	}
	return ""
}

// plan is what magpie writes for the agent (wanted's part, and the
// sub-rules' files): the main rule of each set on for it, in the list's
// order, the agent's own additions after them (extraFor: a twin's, when
// it has none), and memory's published digest for it last.
func (l *Library) plan(agent string, all []*Target) instrPlan {
	var p instrPlan
	if !slices.Contains(l.Instructions.Agents, agent) {
		return p
	}
	var t *Target
	if i := slices.IndexFunc(all, func(t *Target) bool { return t.Agent.ID == agent && t.Instructions != "" }); i >= 0 {
		t = all[i]
	}
	p.inline = !filesBeside(t)
	var entry, dir string
	if !p.inline {
		entry = realBelow(t.Instructions)
		dir = filepath.Dir(entry)
	}
	top := subRulesDir
	if dir != "" && (dir == filepath.Clean(home()) || dir == realBelow(home())) {
		top = "." + subRulesDir
	}
	slugs := l.subSlugs()
	asIs := func(x string) string { return x }
	piece := func(set, sub, text string, back func(string) string) {
		if text != "" {
			p.pieces = append(p.pieces, instrPiece{set: set, sub: sub, text: text, back: back})
		}
	}
	p.subs = map[string]*instrSub{}
	for _, s := range l.onSets() {
		if !s.gives(agent) {
			continue
		}
		main := l.mainText(s.ID)
		if len(s.Subs) == 0 {
			piece(s.ID, "", main, asIs)
			continue
		}
		subs := l.subTexts(s)
		if p.inline {
			// no folder to write them into: after the main rule, as a set
			// was before it had any
			piece(s.ID, "", main, asIs)
			for _, n := range s.Subs {
				piece(s.ID, n, subs[n], asIs)
			}
			continue
		}
		base := top + "/" + slugs[s.ID]
		// where each file of the pack is written, by its path in the pack,
		// as a path from the agent's file's folder
		at := func(vp string) (string, bool) {
			if isMainName(vp) {
				return filepath.Base(entry), true
			}
			if i := subIndex(s.Subs, vp); i >= 0 {
				return base + "/" + s.Subs[i], true
			}
			return "", false
		}
		from := func(written string) func(string) (string, bool) {
			return func(vp string) (string, bool) {
				to, ok := at(vp)
				if !ok {
					return "", false
				}
				return relTo(written, to), true
			}
		}
		text, ch := relinkMD(main, ".", "", from("."))
		self := filepath.Base(entry)
		piece(s.ID, "", text, func(x string) string { return linksBack(x, self, "", base, self, s.Subs) })
		p.links = append(p.links, ch...)
		for _, n := range s.Subs {
			body := subs[n]
			if body == "" {
				continue
			}
			w := pathpkg.Dir(base + "/" + n)
			x := &instrSub{set: s.ID, name: n,
				render: func(text string) string { text, _ = relinkMD(text, pathpkg.Dir(n), n, from(w)); return text },
				back:   func(text string) string { return linksBack(text, base+"/"+n, n, base, self, s.Subs) },
			}
			lib := body
			body, ch = relinkMD(body, pathpkg.Dir(n), n, from(w))
			p.links = append(p.links, ch...)
			out := []byte(body + "\n")
			f := ownFile{name: s.ID + "/" + n, path: filepath.Join(dir, filepath.FromSlash(base+"/"+n)), body: func() []byte { return out },
				same: func(cur []byte) bool { return x.sameSub(cur, lib) }}
			if l.takesSub(s.ID, n) {
				f.takes = `"magpie library instructions take ` + agent + `" puts it into the library`
			}
			if why := l.subClash[f.path]; why != "" {
				f.clash = why + `; both are left as they are: `
				if f.takes != "" {
					f.clash += f.takes + `, `
				}
				f.clash += `"magpie library instructions rewrite ` + agent + `" writes the library's text over it, the file kept aside first`
			}
			p.subs[f.name] = x
			p.files = append(p.files, f)
		}
	}
	piece("", "", l.extraFor(agent, all), nil)
	piece("", "", l.memoryDigest(agent), nil)
	if len(p.pieces) > 0 && len(p.files) > 0 {
		// the agent reads its file with no word of where it is: the links
		// are of no use to it unless it knows where they start
		if h := homeShort(dir); h != "" {
			p.pieces = slices.Insert(p.pieces, 0, instrPiece{text: "Relative links below are files in " + strings.TrimSuffix(h, "/") + "/ — read one when its subject comes up."})
		}
	}
	parts := make([]string, len(p.pieces))
	for i, x := range p.pieces {
		parts[i] = x.text
	}
	p.part = markersOut(strings.Join(parts, "\n\n"))
	return p
}

// syncSubFiles writes the sub-rules' files wanted beside the agent's
// file and takes out those written before and wanted no more, as
// subagents' are (syncOwnFiles); a folder of the sets' left empty goes
// with them.
func syncSubFiles(t *Target, had []SubagentFile, want []ownFile, b *backups, res *Result) []SubagentFile {
	kept := syncOwnFiles(t, "subrule", had, want, b, res)
	for _, f := range had {
		if slices.ContainsFunc(kept, func(k SubagentFile) bool { return k.Path == f.Path }) {
			continue
		}
		pruneSubDirs(filepath.Dir(f.Path))
	}
	return kept
}

// pruneSubDirs removes dir and each folder above it while empty, up to
// and with the magpie-rules folder: never past it.
func pruneSubDirs(dir string) {
	if !strings.Contains(filepath.ToSlash(dir), "/"+subRulesDir) && !strings.Contains(filepath.ToSlash(dir), "/."+subRulesDir) {
		return
	}
	for range 6 {
		if os.Remove(dir) != nil {
			return
		}
		if b := filepath.Base(dir); b == subRulesDir || b == "."+subRulesDir {
			return
		}
		dir = filepath.Dir(dir)
	}
}

// pruneKeptDirs removes the folders in a set's own folder left empty.
func pruneKeptDirs(id, name string) {
	top := subDir(id)
	dir := filepath.Dir(subPath(id, name))
	for strings.HasPrefix(dir, top) {
		if os.Remove(dir) != nil || dir == top {
			return
		}
		dir = filepath.Dir(dir)
	}
}

// ---- changes ---------------------------------------------------------------

// SubChange is a sub-rule added, moved (renamed, or put in a folder: To)
// or removed, in the set Set.
type SubChange struct {
	Set  string `json:"set"`
	Name string `json:"name"`
	To   string `json:"to,omitempty"`
	Text string `json:"text,omitempty"`
}

// SubLockChange locks or unlocks a sub-rule in Set.
type SubLockChange struct {
	Set    string `json:"set"`
	Name   string `json:"name"`
	Locked bool   `json:"locked"`
}

// SubOrderChange reorders the sub-rules of Set to Order (a permutation of Subs).
type SubOrderChange struct {
	Set   string   `json:"set"`
	Order []string `json:"order"`
}

// changeSubs saves the sub-rules' texts c has, then locks/unlocks, adds,
// moves, removes and reorders as it says.
func (l *Library) changeSubs(c InstructionsChange) error {
	for _, id := range sortedKeys(c.SubTexts) {
		if !l.hasSet(id) {
			return fmt.Errorf("there is no set %q", id)
		}
		s := l.setFor(id)
		for _, n := range sortedKeys(c.SubTexts[id]) {
			x := c.SubTexts[id][n]
			if x == nil {
				continue
			}
			if !slices.Contains(s.Subs, n) {
				return fmt.Errorf("the set has no sub-rule %q", n)
			}
			if slices.Contains(s.SubLocked, n) && cleanText(*x) != readText(subPath(id, n)) {
				return fmt.Errorf("sub-rule %q is locked", n)
			}
			if err := writeText(subPath(id, n), *x); err != nil {
				return err
			}
		}
	}
	if x := c.SubLock; x != nil {
		if !l.hasSet(x.Set) {
			return fmt.Errorf("there is no set %q", x.Set)
		}
		s := l.setFor(x.Set)
		if !slices.Contains(s.Subs, x.Name) {
			return fmt.Errorf("the set has no sub-rule %q", x.Name)
		}
		s.SubLocked = set(s.SubLocked, x.Name, x.Locked)
		if len(s.SubLocked) == 0 {
			s.SubLocked = nil
		}
	}
	if x := c.SubAdd; x != nil {
		if !l.hasSet(x.Set) {
			return fmt.Errorf("there is no set %q", x.Set)
		}
		n, err := checkSubName(x.Name)
		if err != nil {
			return err
		}
		s := l.setFor(x.Set)
		if subIndex(s.Subs, n) >= 0 {
			return fmt.Errorf("the set has a sub-rule %q already", n)
		}
		if err := writeText(subPath(x.Set, n), x.Text); err != nil {
			return err
		}
		s.Subs = append(s.Subs, n)
	}
	if x := c.SubMove; x != nil {
		if err := l.moveSub(x.Set, x.Name, x.To); err != nil {
			return err
		}
	}
	if x := c.SubRemove; x != nil {
		if !l.hasSet(x.Set) {
			return fmt.Errorf("there is no set %q", x.Set)
		}
		s := l.setFor(x.Set)
		i := slices.Index(s.Subs, x.Name)
		if i < 0 {
			return fmt.Errorf("the set has no sub-rule %q", x.Name)
		}
		if slices.Contains(s.SubLocked, x.Name) {
			return fmt.Errorf("sub-rule %q is locked", x.Name)
		}
		if l.kept == nil {
			l.kept = newBackups()
		}
		if err := l.kept.keep("library", subPath(x.Set, x.Name)); err != nil {
			return err
		}
		if err := writeText(subPath(x.Set, x.Name), ""); err != nil {
			return err
		}
		pruneKeptDirs(x.Set, x.Name)
		s.Subs = slices.Delete(s.Subs, i, i+1)
		if len(s.Subs) == 0 {
			s.Subs = nil
		}
		s.SubLocked = slices.DeleteFunc(s.SubLocked, func(n string) bool { return n == x.Name })
		if len(s.SubLocked) == 0 {
			s.SubLocked = nil
		}
	}
	if x := c.SubOrder; x != nil {
		if !l.hasSet(x.Set) {
			return fmt.Errorf("there is no set %q", x.Set)
		}
		s := l.setFor(x.Set)
		if len(x.Order) != len(s.Subs) {
			return fmt.Errorf("sub-rule order must list every sub-rule")
		}
		seen := make(map[string]bool, len(x.Order))
		for _, n := range x.Order {
			if !slices.Contains(s.Subs, n) || seen[n] {
				return fmt.Errorf("sub-rule order has unknown or duplicate %q", n)
			}
			seen[n] = true
		}
		s.Subs = slices.Clone(x.Order)
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// moveSub renames the set's sub-rule from to to, a folder in it too, and
// writes every link to it in the set's files again for its new place,
// and its own links for where it is now.
func (l *Library) moveSub(id, from, to string) error {
	if !l.hasSet(id) {
		return fmt.Errorf("there is no set %q", id)
	}
	s := l.setFor(id)
	i := slices.Index(s.Subs, from)
	if i < 0 {
		return fmt.Errorf("the set has no sub-rule %q", from)
	}
	if slices.Contains(s.SubLocked, from) {
		return fmt.Errorf("sub-rule %q is locked", from)
	}
	to, err := checkSubName(to)
	if err != nil {
		return err
	}
	if to == from {
		return nil
	}
	if j := subIndex(s.Subs, to); j >= 0 && j != i {
		return fmt.Errorf("the set has a sub-rule %q already", to)
	}
	toDir := pathpkg.Dir(to)
	retarget := func(dir string) func(string) (string, bool) {
		return func(vp string) (string, bool) {
			if strings.EqualFold(vp, from) {
				return relTo(dir, to), true
			}
			return "", false
		}
	}
	// the main rule and the other sub-rules: their links to it
	main := setText(l.textPath(id))
	if next, ch := relinkMD(main, ".", "", retarget(".")); len(ch) > 0 {
		if err := l.putText(l.textPath(id), next); err != nil {
			return err
		}
	}
	for _, n := range s.Subs {
		if n == from {
			continue
		}
		text := readText(subPath(id, n))
		if next, ch := relinkMD(text, pathpkg.Dir(n), n, retarget(pathpkg.Dir(n))); len(ch) > 0 {
			if err := writeText(subPath(id, n), next); err != nil {
				return err
			}
		}
	}
	// its own links, every relative one, from where it is now
	text, _ := relinkMD(readText(subPath(id, from)), pathpkg.Dir(from), from, func(vp string) (string, bool) {
		if strings.EqualFold(vp, from) {
			return relTo(toDir, to), true
		}
		if j := subIndex(s.Subs, vp); j >= 0 {
			return relTo(toDir, s.Subs[j]), true
		}
		return relTo(toDir, vp), true
	})
	if err := os.MkdirAll(filepath.Dir(subPath(id, to)), 0o755); err != nil {
		return err
	}
	if err := writeText(subPath(id, from), ""); err != nil {
		return err
	}
	if err := writeText(subPath(id, to), text); err != nil {
		return err
	}
	pruneKeptDirs(id, from)
	s.Subs[i] = to
	return nil
}

// ---- the preview -----------------------------------------------------------

// InstrPreview is what saving would write for an agent, written nowhere:
// its file's part, the sub-rules' files beside it, and the links written
// otherwise than in the set.
type InstrPreview struct {
	Agent  string        `json:"agent"`
	Path   string        `json:"path"`
	Part   string        `json:"part"`
	Status string        `json:"status"` // new, update, same, remove or none
	Inline bool          `json:"inline,omitempty"`
	Files  []PreviewFile `json:"files"`
	Links  []LinkChange  `json:"links"`
}

// PreviewFile is a sub-rule's file in a preview: new, update, same,
// remove, or theirs (one by that name the user has, left as it is).
type PreviewFile struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Text   string `json:"text"`
}

// PreviewInstructions is what saving the page's texts (texts, the main
// rules by set; subs, the sub-rules by set and path; nil for as kept)
// would write into the agent's file and beside it. Nothing is written.
func PreviewInstructions(agent string, texts map[string]*string, subs map[string]map[string]*string) (*InstrPreview, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return nil, err
	}
	d := &instrDraft{texts: map[string]string{}, subs: map[string]map[string]string{}}
	for id, t := range texts {
		if t != nil {
			d.texts[id] = *t
		}
	}
	for id, m := range subs {
		for n, t := range m {
			if t != nil {
				if d.subs[id] == nil {
					d.subs[id] = map[string]string{}
				}
				d.subs[id][n] = *t
			}
		}
	}
	l.draft = d
	all := Targets()
	i := slices.IndexFunc(all, func(t *Target) bool { return t.Agent.ID == agent && t.Instructions != "" })
	if i < 0 {
		return nil, fmt.Errorf("%s has no instructions file magpie knows", agent)
	}
	t := all[i]
	who := agent
	if o := l.instrOwner(t, all); o != "" {
		who = o
	}
	p := l.plan(who, all)
	if !l.Instructions.NoMemory {
		if _, err := memory.Digest(memoryAgent(who)); err != nil {
			return nil, fmt.Errorf("memory: %w", err)
		}
	}
	v := &InstrPreview{Agent: agent, Path: t.Instructions, Part: p.part, Inline: p.inline && len(p.files) == 0 && l.anySubs(who),
		Files: []PreviewFile{}, Links: p.links}
	if v.Links == nil {
		v.Links = []LinkChange{}
	}
	_, have, _, ok := split(strings.ReplaceAll(instrText(t), "\r\n", "\n"))
	switch {
	case l.isSetFile(t.Instructions):
		v.Status, v.Part, p.files = "none", "", nil
	case p.part == "" && !ok:
		v.Status = "none"
	case p.part == "":
		v.Status = "remove"
	case !ok:
		v.Status = "new"
	case have == p.part:
		v.Status = "same"
	default:
		v.Status = "update"
	}
	var had []SubagentFile
	if a := l.Applied[who]; a != nil {
		had = a.InstrFiles
	}
	for _, f := range p.files {
		body := f.body()
		pf := PreviewFile{Path: f.path, Text: strings.TrimSuffix(string(body), "\n")}
		cur, err := os.ReadFile(f.path)
		switch {
		case err != nil:
			pf.Status = "new"
		case string(cur) == string(body):
			pf.Status = "same"
		case slices.ContainsFunc(had, func(h SubagentFile) bool { return h.Path == f.path && h.Hash == subagentHash(cur) }):
			pf.Status = "update"
		default:
			pf.Status = "theirs"
		}
		v.Files = append(v.Files, pf)
	}
	for _, h := range had {
		if slices.ContainsFunc(p.files, func(f ownFile) bool { return f.path == h.Path }) {
			continue
		}
		if cur, err := os.ReadFile(h.Path); err == nil && subagentHash(cur) == h.Hash {
			v.Files = append(v.Files, PreviewFile{Path: h.Path, Status: "remove"})
		}
	}
	return v, nil
}

// anySubs is whether a set on for the agent has sub-rules.
func (l *Library) anySubs(agent string) bool {
	return slices.ContainsFunc(l.onSets(), func(s InstrSet) bool { return s.gives(agent) && len(s.Subs) > 0 })
}

// pruneEmpty removes the folders below dir left empty, and dir itself
// when it is.
func pruneEmpty(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.IsDir() {
			pruneEmpty(filepath.Join(dir, e.Name()))
		}
	}
	os.Remove(dir)
}
