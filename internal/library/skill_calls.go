package library

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
)

// A skill that tells the agent to run another skill of its own repository
// (seeridia on X): mattpocock/skills' grill-with-docs says only `Call the
// Skill tool twice, for "grilling" and "domain-modeling".`, and given
// alone it does nothing the user wanted. No skill format declares this:
// the Agent Skills spec's front matter has name, description, license,
// compatibility, metadata and allowed-tools, and Claude Code's adds no
// field naming another skill. So the call is read from the SKILL.md's
// text, in the two forms repositories write it in, and kept only when it
// names a skill that is really there in the same source. A false "it
// calls X" is worse than none: a skill merely mentioned, a router's list
// of skills, a /name the user is told to run or anything in a code block
// is not a call.

// SkillCall is a skill of the same source that a skill calls: its name
// there and its path in the source, as a Candidate's.
type SkillCall struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// skillToolRe finds where a sentence tells the agent to use its Skill tool.
var skillToolRe = lazyre.New(`(?i)\bskill tool\b`)

// callLeadRe is what may stand between "Skill tool" and the first name it
// is called with: `with "x"`, `twice, for "x"`.
var callLeadRe = lazyre.New(`(?i)^(?:\s|,|with\b|twice\b|thrice\b|for\b)*$`)

// callJoinRe is what may stand between two names called in one breath.
var callJoinRe = lazyre.New(`(?i)^\s*,?\s*(?:(?:and|or|then)\s+)?$`)

// requiredRe is superpowers' label for a skill another needs.
var requiredRe = lazyre.New(`(?i)\bREQUIRED (?:SUB-SKILL|BACKGROUND)\b`)

// nsNameRe is a plugin-namespaced skill name, superpowers:brainstorming.
var nsNameRe = lazyre.New(`([A-Za-z0-9][A-Za-z0-9_.-]*):([A-Za-z0-9][A-Za-z0-9_-]*)`)

var closeQuote = map[rune]rune{'"': '"', '\'': '\'', '`': '`', '“': '”', '‘': '’'}

// skillCalls is the names a SKILL.md tells the agent to run with its Skill
// tool (`Call the Skill tool with "grilling"`), or names after a REQUIRED
// SUB-SKILL or REQUIRED BACKGROUND label as ns:name with ns one of the
// source's own names (superpowers:test-driven-development), in the order
// they first come. Text in a fenced code block is left out.
func skillCalls(md []byte, ns []string) []string {
	body := strings.ReplaceAll(string(md), "\r\n", "\n")
	if rest, ok := strings.CutPrefix(body, "---\n"); ok {
		if _, after, ok := strings.Cut(rest, "\n---"); ok {
			body = after
		}
	}
	var out []string
	had := map[string]bool{}
	add := func(n string) {
		if n = strings.TrimSpace(n); n != "" && !had[foldKey(n)] {
			had[foldKey(n)] = true
			out = append(out, n)
		}
	}
	fence := ""
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimLeft(line, " \t>")
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = t[:3]
			continue
		}
		for _, at := range skillToolRe.FindAllStringIndex(line, -1) {
			for _, n := range quotedAfter(line[at[1]:]) {
				add(n)
			}
		}
		if at := requiredRe.FindStringIndex(line); at != nil {
			for _, m := range nsNameRe.FindAllStringSubmatch(line[at[1]:], -1) {
				if slices.ContainsFunc(ns, func(s string) bool { return s != "" && strings.EqualFold(s, m[1]) }) {
					add(m[2])
				}
			}
		}
	}
	return out
}

// quotedAfter is the quoted names s starts with: `with "a"`, `twice, for
// "a" and "b"`. Anything else before or between them ends it, so `for
// whichever skills the notes name` names none.
//
// Only what is near is looked at: "Skill tool" can be on one line a
// hundred thousand times, each followed by all that is left of it.
func quotedAfter(s string) []string {
	const near = 512
	var out []string
	lead := callLeadRe
	for {
		i := strings.IndexFunc(s[:min(len(s), near)], func(r rune) bool { _, ok := closeQuote[r]; return ok })
		if i < 0 || !lead.MatchString(s[:i]) {
			return out
		}
		open, size := utf8.DecodeRuneInString(s[i:])
		s = s[i+size:]
		j := strings.IndexRune(s[:min(len(s), near)], closeQuote[open])
		if j < 0 {
			return out
		}
		name := s[:j]
		if name == "" || strings.ContainsAny(name, " \t") {
			return out
		}
		out = append(out, name)
		s = s[j+len(string(closeQuote[open])):]
		lead = callJoinRe
	}
}

// foldKey is the same for two names strings.EqualFold holds equal: each
// letter as the first of those it equals.
func foldKey(s string) string {
	return strings.Map(func(r rune) rune {
		first := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			first = min(first, f)
		}
		return first
	}, s)
}

// callable are a source's skills by the names one of them calls another
// by: the name the source gives it, or its folder's.
type callable map[string][]Candidate

func callableOf(all []Candidate) callable {
	by := callable{}
	for _, c := range all {
		name, folder := foldKey(c.Name), foldKey(lastPart(c.Path))
		for _, k := range slices.Compact([]string{name, folder}) {
			// of three, two aren't the one that calls: no more are needed
			// to know the name isn't one skill's
			if len(by[k]) < 3 {
				by[k] = append(by[k], c)
			}
		}
	}
	return by
}

// callsOf is the skills of all, other than self, that the SKILL.md in dir
// calls (skillCalls). A name more than one of them answers to is left
// out, not guessed.
func callsOf(rd *repoRead, dir string, self Candidate, all callable, ns []string) []SkillCall {
	b, _ := headOf(filepath.Join(dir, "SKILL.md"), skillFileMax)
	if !rd.take(repoLook + 4*int64(len(b))) {
		return nil
	}
	var out []SkillCall
	had := map[string]bool{}
	for _, n := range skillCalls(b, ns) {
		var hit []Candidate
		for _, c := range all[foldKey(n)] {
			if c.Path != self.Path {
				hit = append(hit, c)
			}
		}
		if len(hit) == 1 && !had[hit[0].Path] {
			had[hit[0].Path] = true
			out = append(out, SkillCall{Name: hit[0].Name, Path: hit[0].Path})
		}
	}
	return out
}

// sourceNames are the names a source's skills call each other by as
// ns:name: its folder's (the repository's) and its plugin's, when it is
// one (.claude-plugin/plugin.json).
func sourceNames(root string, src Source) []string {
	ns := []string{srcFolder(src)}
	var pl struct {
		Name string `json:"name"`
	}
	if b, err := readAtMost(filepath.Join(root, ".claude-plugin", "plugin.json"), docsMost); err == nil && json.Unmarshal(b, &pl) == nil && pl.Name != "" {
		ns = append(ns, pl.Name)
	}
	return ns
}

// noteCalls sets p.calls, what each candidate calls among every skill of
// the download, and Candidate.Calls, those the picker lists too. A probe
// of a folder in a repository looks at the whole repository for them:
// grill-with-docs' link has neither grilling nor domain-modeling under it.
func noteCalls(p *Probe) {
	all := p.Candidates
	if p.src.remote() && p.src.Path != "" {
		all = candidates(p.root, "", srcFolder(p.src))
	}
	ns := sourceNames(p.root, p.src)
	p.calls = map[string][]SkillCall{}
	by, rd := callableOf(all), newRepoRead()
	picked := make(map[string]bool, len(p.Candidates))
	for _, c := range p.Candidates {
		picked[c.Path] = true
	}
	for i, c := range p.Candidates {
		calls := callsOf(rd, filepath.Join(p.root, filepath.FromSlash(c.Path)), c, by, ns)
		if len(calls) == 0 {
			continue
		}
		p.calls[c.Path] = calls
		for _, k := range calls {
			if picked[k.Path] {
				p.Candidates[i].Calls = append(p.Candidates[i].Calls, k.Path)
			}
		}
	}
}

// CallView is a skill of the same source a library skill calls that the
// library doesn't have (Have is ""), or has as Have and doesn't give
// Lacks, agents the calling skill goes to.
type CallView struct {
	Name  string   `json:"name"`
	Path  string   `json:"path,omitempty"`
	Have  string   `json:"have,omitempty"`
	Lacks []string `json:"lacks,omitempty"`
}

// callViews are what s, a skill from a repository or a folder on this
// computer, calls and the agents it goes to don't get, from its SKILL.md
// md as it is now: an update or an edit that stops calling one stops
// naming it. Those it called when added (Skill.Calls) are named even when
// the library doesn't have them; another it calls now is named only as a
// skill of the library from the same repository or folder, which is known
// to be there.
func (l *Library) callViews(s *Skill, md []byte) []CallView {
	if s.Source == nil || !skillToolRe.Match(md) && !requiredRe.Match(md) {
		return nil
	}
	// beside is whether t is from the same source as s, at whether it is
	// the skill at path in it
	var beside func(t *Skill) bool
	var at func(t *Skill, path string) bool
	var ns, roots []string
	switch {
	case s.Source.remote():
		ns = []string{srcFolder(*s.Source)}
		beside = func(t *Skill) bool { return sameRepo(t.Source, *s.Source) }
		at = func(t *Skill, path string) bool { return t.Source.Path == path }
	case s.Source.Kind == "folder":
		// a folder the user added skills from is its repository (seeridia
		// on X: a clone of mattpocock/skills added from its folder)
		if roots = l.callRoots(s.Source.Dir); len(roots) == 0 {
			return nil
		}
		for _, r := range roots {
			ns = append(ns, sourceNames(r, Source{Kind: "folder", Dir: r})...)
		}
		beside = func(t *Skill) bool {
			return t.Source != nil && t.Source.Kind == "folder" && slices.ContainsFunc(roots, func(r string) bool { _, in := relUnder(r, t.Source.Dir); return in })
		}
		at = func(t *Skill, path string) bool {
			return slices.ContainsFunc(roots, func(r string) bool { rel, in := relUnder(r, t.Source.Dir); return in && rel == path })
		}
	default:
		return nil
	}
	names := skillCalls(md, ns)
	var out []CallView
	for _, n := range names {
		var call *SkillCall
		for i, c := range s.Calls {
			if strings.EqualFold(c.Name, n) || strings.EqualFold(lastPart(c.Path), n) {
				call = &s.Calls[i]
				break
			}
		}
		var have []*Skill
		for _, t := range l.Skills {
			if t == s || !beside(t) {
				continue
			}
			switch {
			case call != nil && at(t, call.Path),
				call == nil && (strings.EqualFold(t.Name, n) || strings.EqualFold(t.Called, n) || strings.EqualFold(lastPart(t.Source.Path), n) || t.Source.Kind == "folder" && strings.EqualFold(filepath.Base(t.Source.Dir), n)):
				have = append(have, t)
			}
		}
		switch {
		case len(have) == 1:
			var lacks []string
			if !have[0].OffHere {
				for _, a := range s.Agents {
					if !slices.Contains(have[0].Agents, a) {
						lacks = append(lacks, a)
					}
				}
			}
			if len(lacks) > 0 && !s.OffHere {
				out = append(out, CallView{Name: have[0].Name, Have: have[0].Name, Lacks: lacks})
			}
		case len(have) == 0 && call != nil && !at(s, call.Path) && !slices.ContainsFunc(l.Skills, func(t *Skill) bool { return strings.EqualFold(t.Name, call.Name) }) &&
			// a folder's is named while it is there to be added
			(roots == nil || callRoot(roots, call.Path) != ""):
			// one by that name from elsewhere is what the agent finds
			// by it: another beside it wouldn't be
			out = append(out, CallView{Name: call.Name, Path: call.Path})
		}
	}
	return out
}

// callRoots are the folders the user added skills from (SeenSkills'
// folder keys) that hold dir, a linked skill's folder: the paths its
// Calls keep are in one of them.
func (l *Library) callRoots(dir string) []string {
	var out []string
	for k := range l.SeenSkills {
		if r, ok := strings.CutPrefix(k, foldersKey); ok && r != "" {
			if _, in := relUnder(r, dir); in {
				out = append(out, r)
			}
		}
	}
	sort.Strings(out)
	return out
}

// callRoot is the one of roots that has a skill at path now, or "".
func callRoot(roots []string, path string) string {
	for _, r := range roots {
		if isFile(filepath.Join(r, filepath.FromSlash(path), "SKILL.md")) {
			return r
		}
	}
	return ""
}

// AddSkillCalls adds to the library the skills of its repository or
// folder that the skill called name calls and the library doesn't have
// (callViews), from where it came, and gives them to the agents it goes
// to. Only what the user asked: one the library has already is left as
// it is.
func AddSkillCalls(ctx context.Context, name string) (*Result, error) {
	return AddSkillCallsSeen(ctx, name, "")
}

// AddSkillCallsSeen is AddSkillCalls asked for with the warnings of them
// the user was shown (UnseenError).
func AddSkillCallsSeen(ctx context.Context, name, seen string) (*Result, error) {
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	s := l.skill(name)
	if s == nil {
		return nil, fmt.Errorf("the library has no skill called %s", name)
	}
	b, err := os.ReadFile(filepath.Join(skillDir(s.Name), "SKILL.md"))
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, c := range l.callViews(s, b) {
		if c.Have == "" {
			paths = append(paths, c.Path)
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("the library has every skill %s calls", name)
	}
	agents := slices.Clone(s.Agents)
	if s.Source.Kind == "folder" {
		// linked from the folder the user added it from, as Add from
		// folder links them
		roots := l.callRoots(s.Source.Dir)
		var order []string
		byRoot := map[string][]string{}
		for _, p := range paths {
			if r := callRoot(roots, p); r != "" {
				if byRoot[r] == nil {
					order = append(order, r)
				}
				byRoot[r] = append(byRoot[r], p)
			}
		}
		var probes []*Probe
		for _, r := range order {
			p, err := cachedProbe(ctx, r)
			if err != nil {
				return nil, err
			}
			probes = append(probes, p)
		}
		if len(probes) == 0 {
			return nil, fmt.Errorf("the folder %s was added from no longer has the skills it calls", name)
		}
		return installChange(func(l *Library, in *installed) error {
			for i, p := range probes {
				if err := installFrom(l, p, byRoot[order[i]], agents, false, in); err != nil {
					return err
				}
			}
			return nil
		})
	}
	src := *s.Source
	src.Path = ""
	p, err := cachedProbe(ctx, src.String())
	if err != nil {
		return nil, err
	}
	if !dlInstalling(ctx) {
		return nil, ErrCancelled
	}
	if err := skillsUnseen(p, paths, seen); err != nil {
		return nil, err
	}
	return installChange(func(l *Library, in *installed) error {
		return installFrom(l, p, paths, agents, false, in)
	})
}

// CallsApart is what a SkillView's Calls say, for a line of text: the
// names the library hasn't, the names it has and doesn't give some of the
// agents the skill goes to, and those agents.
func CallsApart(cs []CallView) (missing, ungiven, agents []string) {
	for _, c := range cs {
		if c.Have == "" {
			missing = append(missing, c.Name)
			continue
		}
		ungiven = append(ungiven, c.Have)
		for _, a := range c.Lacks {
			if !slices.Contains(agents, a) {
				agents = append(agents, a)
			}
		}
	}
	return missing, ungiven, agents
}
