package library

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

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
	add := func(n string) {
		if n = strings.TrimSpace(n); n != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, n) }) {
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
func quotedAfter(s string) []string {
	var out []string
	lead := callLeadRe
	for {
		i := strings.IndexFunc(s, func(r rune) bool { _, ok := closeQuote[r]; return ok })
		if i < 0 || !lead.MatchString(s[:i]) {
			return out
		}
		open := []rune(s[i:])[0]
		s = s[i+len(string(open)):]
		j := strings.IndexRune(s, closeQuote[open])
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

// callsOf is the skills of all, other than self, that the SKILL.md in dir
// calls (skillCalls): by the name the source gives it or its folder's. A
// name more than one of them answers to is left out, not guessed.
func callsOf(dir string, self Candidate, all []Candidate, ns []string) []SkillCall {
	b, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return nil
	}
	var out []SkillCall
	for _, n := range skillCalls(b, ns) {
		var hit []Candidate
		for _, c := range all {
			if c.Path != self.Path && (strings.EqualFold(c.Name, n) || strings.EqualFold(lastPart(c.Path), n)) {
				hit = append(hit, c)
			}
		}
		if len(hit) == 1 && !slices.ContainsFunc(out, func(s SkillCall) bool { return s.Path == hit[0].Path }) {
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
	if b, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "plugin.json")); err == nil && json.Unmarshal(b, &pl) == nil && pl.Name != "" {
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
	for i, c := range p.Candidates {
		calls := callsOf(filepath.Join(p.root, filepath.FromSlash(c.Path)), c, all, ns)
		if len(calls) == 0 {
			continue
		}
		p.calls[c.Path] = calls
		for _, k := range calls {
			if slices.ContainsFunc(p.Candidates, func(o Candidate) bool { return o.Path == k.Path }) {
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

// callViews are what s, a skill from a repository, calls and the agents
// it goes to don't get, from its SKILL.md md as it is now: an update or
// an edit that stops calling one stops naming it. Those it called when
// added (Skill.Calls) are named even when the library doesn't have them;
// another it calls now is named only as a skill of the library from the
// same repository, which is known to be there.
func (l *Library) callViews(s *Skill, md []byte) []CallView {
	if !s.Source.remote() || !skillToolRe.Match(md) && !requiredRe.Match(md) {
		return nil
	}
	names := skillCalls(md, []string{srcFolder(*s.Source)})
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
			if t == s || !sameRepo(t.Source, *s.Source) {
				continue
			}
			switch {
			case call != nil && t.Source.Path == call.Path,
				call == nil && (strings.EqualFold(t.Name, n) || strings.EqualFold(t.Called, n) || strings.EqualFold(lastPart(t.Source.Path), n)):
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
		case len(have) == 0 && call != nil && s.Source.Path != call.Path && !slices.ContainsFunc(l.Skills, func(t *Skill) bool { return strings.EqualFold(t.Name, call.Name) }):
			// one by that name from elsewhere is what the agent finds
			// by it: another beside it wouldn't be
			out = append(out, CallView{Name: call.Name, Path: call.Path})
		}
	}
	return out
}

// AddSkillCalls adds to the library the skills of its repository that the
// skill called name calls and the library doesn't have (callViews), from
// where it came, and gives them to the agents it goes to. Only what the
// user asked: one the library has already is left as it is.
func AddSkillCalls(ctx context.Context, name string) (*Result, error) {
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
	src := *s.Source
	src.Path = ""
	p, err := cachedProbe(ctx, src.String())
	if err != nil {
		return nil, err
	}
	if !dlInstalling(ctx) {
		return nil, ErrCancelled
	}
	agents := slices.Clone(s.Agents)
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
