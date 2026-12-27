package memory

import (
	"cmp"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/uncpath"
)

// The digest is the part of memory an agent is given in its instructions,
// so it knows the user's preferences and rules from its first word, before
// it thinks to search. It is fitted to a budget, measured as rendered,
// the memories worth most kept and the rest left out whole (fit), and
// changes only when Publish is called:
// when the user changes memory, and once a day for what agents saved
// meanwhile. An agent's instructions change mid-session only then, so the
// prompt caches built on them aren't thrown away at every save.
//
// Its text goes to every agent's model vendor: it names neither magpie nor
// any vendor, only the memories and how to read them.

// allBudget is how long, in characters, an agent's digest may be under its
// header: every part of it (the global memories, the agent's own, each
// project's) with their headings, measured as rendered. It is the whole
// the parts were held to before they were fitted together (#8875).
var allBudget = 8000

// What each part was held to before the parts were fitted together
// (#8875). An agent's digest still takes no more than its parts could
// then (roomFor), so no one's instructions grow on upgrade: the room moves
// between the parts, to the memories worth most, and no more is added.
const (
	wasGlobal  = 4000
	wasProject = 1500
	wasAgent   = 1000
)

var kindTitles = map[string]string{
	Profile:    "About the user",
	Preference: "Preferences",
	Rule:       "Rules",
	Reference:  "References",
	Fact:       "Facts",
	Procedure:  "How things are done",
	Episode:    "Recent decisions",
}

// ranked is the memories in use, the most worth a place in a digest
// first: pinned, then by kind (Kinds: who the user is and how they want
// things before what happened), then the most strongly held (Strength:
// reinforced often and lately, or just saved), then the latest changed.
func ranked(ms []*Memory, t time.Time) []*Memory {
	pool := []*Memory{}
	strength := map[*Memory]float64{}
	for _, m := range ms {
		if m.Status == Active {
			pool = append(pool, m)
			strength[m] = Strength(m, t)
		}
	}
	slices.SortStableFunc(pool, func(a, b *Memory) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		if d := kindRank(a.Kind) - kindRank(b.Kind); d != 0 {
			return d
		}
		if c := cmp.Compare(strength[b], strength[a]); c != 0 {
			return c
		}
		if c := b.Updated.Compare(a.Updated); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return pool
}

// itemOf is m as an item of a digest's list: its lines kept, its why
// after it unless omitWhy.
func itemOf(m *Memory, omitWhy bool) string {
	line := "- " + Indented(m.Text, "  ")
	if !omitWhy && m.Why != "" {
		line += " (why: " + oneLine(m.Why) + ")"
	}
	return line
}

// render is one scope's part of a digest: a heading per kind, in Kinds
// order, and under it its items as given. "" when there are none.
func render(items map[string][]string) string {
	blocks := []string{}
	for _, k := range Kinds {
		if len(items[k]) > 0 {
			blocks = append(blocks, kindTitles[k]+":\n"+strings.Join(items[k], "\n"))
		}
	}
	return strings.Join(blocks, "\n\n")
}

// gives reports whether agent's digest gives memories of scope: every
// one but other agents' own.
func gives(scope, agent string) bool {
	return !strings.HasPrefix(scope, "agent:") || scope == "agent:"+agent
}

// roomFor is how long agent's digest may be: allBudget, or less when its
// parts, each at what it was held to before, came to less (a global part
// and one project's 5500), so the parts fitted together take no more than
// they did apart.
func roomFor(pool []*Memory, agent string) int {
	n := 0
	seen := map[string]bool{}
	for _, m := range pool {
		if !gives(m.Scope, agent) || seen[m.Scope] {
			continue
		}
		seen[m.Scope] = true
		switch {
		case strings.HasPrefix(m.Scope, "project:"):
			n += wasProject
		case strings.HasPrefix(m.Scope, "agent:"):
			n += wasAgent
		default:
			n += wasGlobal
		}
	}
	return min(n, allBudget)
}

// fit is the parts of agent's digest ("" for an agent with no memories
// of its own), by scope: the memories it is given, best first (ranked),
// each taken whole while the digest, measured as rendered, stays within
// roomFor. One that doesn't fit is left out, whole, and the room it
// would have taken goes to the next that fit: no memory is cut mid-way.
func fit(f *file, pool []*Memory, agent string, omitWhy bool) map[string]string {
	budget := roomFor(pool, agent)
	items := map[string]map[string][]string{}
	taken := []*Memory{}
	used, parts := 0, 0
	for _, m := range pool {
		if !gives(m.Scope, agent) {
			continue
		}
		room := budget - used
		if room < 4 { // "\n- x", the least an item adds
			break
		}
		line := itemOf(m, omitWhy)
		n := utf8.RuneCountInString(line)
		if n+1 > room {
			continue
		}
		// what it adds to the digest as rendered (render, compose)
		sec := items[m.Scope]
		switch {
		case sec == nil:
			n += utf8.RuneCountInString(partHead(f, m.Scope)+kindTitles[m.Kind]) + 2
			if parts > 0 {
				n += 2
			}
		case len(sec[m.Kind]) == 0:
			n += utf8.RuneCountInString(kindTitles[m.Kind]) + 4
		default:
			n++
		}
		if n > room {
			continue
		}
		if sec == nil {
			sec = map[string][]string{}
			items[m.Scope] = sec
			parts++
		}
		sec[m.Kind] = append(sec[m.Kind], line)
		taken = append(taken, m)
		used += n
	}
	out := map[string]string{}
	for {
		for s, sec := range items {
			if t := render(sec); t != "" {
				out[s] = t
			} else {
				delete(out, s)
			}
		}
		// measured as rendered: the count above is checked, never trusted
		if utf8.RuneCountInString(strings.Join(compose(f, out, agent), "\n\n")) <= budget || len(taken) == 0 {
			return out
		}
		last := taken[len(taken)-1]
		taken = taken[:len(taken)-1]
		sec := items[last.Scope]
		sec[last.Kind] = sec[last.Kind][:len(sec[last.Kind])-1]
	}
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Indented is a memory's text with its line breaks kept, each line after
// the first led by pad, so a memory the user wrote in several lines reads
// as they wrote it and stays one item of a list. Spaces closing a line and
// blank lines' pads are left out.
func Indented(s, pad string) string {
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")), "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, " \t\r")
		if i > 0 && l != "" {
			l = pad + l
		}
		lines[i] = l
	}
	return strings.Join(lines, "\n")
}

// publish fits every agent's digest into f: Digest for an agent with no
// memories of its own, DigestFor each one that has some.
func publish(f *file) {
	t := now()
	pool := ranked(f.Memories, t)
	f.Digest = fit(f, pool, "", f.DigestNoWhy)
	f.DigestFor = nil
	for _, m := range pool {
		a, ok := strings.CutPrefix(m.Scope, "agent:")
		if !ok || f.DigestFor[a] != nil {
			continue
		}
		if f.DigestFor == nil {
			f.DigestFor = map[string]map[string]string{}
		}
		f.DigestFor[a] = fit(f, pool, a, f.DigestNoWhy)
	}
	f.Published = t
}

// published is what f's digests are now, to tell whether a publish
// changed them.
func published(f *file) func() bool {
	d, df := f.Digest, f.DigestFor
	return func() bool {
		return !maps.Equal(d, f.Digest) || !maps.EqualFunc(df, f.DigestFor, maps.Equal)
	}
}

// DigestOmitWhy reports whether published digests omit "(why: ...)" rationale
// suffixes while keeping each memory's Why stored (#7780).
func DigestOmitWhy() (bool, error) {
	f, err := cached()
	if err != nil {
		return false, err
	}
	return f.DigestNoWhy, nil
}

// SetDigestOmitWhy sets whether published digests omit "(why: ...)" rationale
// suffixes and republishes the digest at once. It reports whether the
// published digest changed.
func SetDigestOmitWhy(omit bool) (changed bool, err error) {
	err = change(func(f *file) error {
		differs := published(f)
		f.DigestNoWhy = omit
		publish(f)
		changed = differs()
		return nil
	})
	return changed, err
}

// Publish makes what memory holds now the digest agents are given. It
// reports whether any digest changed, for the caller to write it into the
// agents' instructions.
func Publish() (changed bool, err error) {
	err = change(func(f *file) error {
		differs := published(f)
		publish(f)
		changed = differs()
		return nil
	})
	return changed, err
}

// PublishDue publishes when the digest was last published more than a day
// ago, and memory holds something or held something then. It reports
// whether any digest changed.
func PublishDue() (bool, error) {
	f, err := view()
	if err != nil {
		return false, err
	}
	if now().Sub(f.Published) < 24*time.Hour || (len(f.Memories) == 0 && len(f.Digest) == 0 && len(f.DigestFor) == 0) {
		// nothing kept yet: no file written for it
		return false, nil
	}
	return Publish()
}

// Digest is the published digest an agent is given: the global part, the
// agent's own, and each project's known here under its recorded folders, held
// to the whole budget, the projects with the newest memories first. ""
// when there is nothing, or memory can't be read (unknown: the
// caller keeps what the agent has).
func Digest(agent string) (string, error) {
	f, err := cached()
	if err != nil {
		return "", err
	}
	return digestOf(f, agent), nil
}

func digestOf(f *file, agent string) string {
	secs := f.Digest
	if d, ok := f.DigestFor[agent]; ok && agent != "" {
		secs = d
	}
	if len(secs) == 0 {
		return ""
	}
	// Only the local rendering is filtered: publishing must fit and keep
	// every scope, including projects synced from another computer
	secs = maps.Clone(secs)
	for scope := range secs {
		if key, ok := strings.CutPrefix(scope, "project:"); ok && !projectHere(f.Projects[key]) {
			delete(secs, scope)
		}
	}
	// held to allBudget part by part as well, for a digest published
	// before the parts were fitted together (#8875): a part that doesn't
	// fit is left out, as it was then
	parts := []string{}
	used := 0
	for _, p := range compose(f, secs, agent) {
		n := utf8.RuneCountInString(p)
		if used+n > allBudget {
			continue
		}
		used += n
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return ""
	}
	return "## Memory\n\nWhat is known from earlier conversations with the user. Follow it unless the user says otherwise now. The project's own instruction files (AGENTS.md and the like) and docs come first: where a memory disagrees with them, follow the project's files and tell the user which memory is out of date. A rule or fact of one project belongs in that project's files; memory keeps what holds for the user across projects. This is a summary: more is remembered than it holds. When a memory_search tool is at hand (it may be listed only through your tool search), search it when you start a task, and before asking the user something they may have said before; save what they ask to be remembered with memory_save.\n\n" +
		strings.Join(parts, "\n\n")
}

// projectHere keeps projects with a local directory or unknown roots
// Only roots known to be missing or not directories rule a project out.
// One on a stranger's computer isn't looked at, so it is unknown: Windows
// would sign in there, and a root may come from another computer (a gateway
// key's agent, a synced or restored memory)
func projectHere(p *Project) bool {
	if p == nil || len(p.Roots) == 0 {
		return true
	}
	for _, root := range p.Roots {
		if uncpath.Refusal(root) != "" {
			return true
		}
		info, err := os.Stat(root)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return true
			}
		} else if info.IsDir() {
			return true
		}
	}
	return false
}

// compose is the parts of agent's digest from its scopes' parts, in the
// order it gives them: the global part, the agent's own, then each
// project's, the project with the newest memory first.
func compose(f *file, secs map[string]string, agent string) []string {
	parts := []string{}
	if g := secs[Global]; g != "" {
		parts = append(parts, g)
	}
	if a := secs["agent:"+agent]; agent != "" && a != "" {
		parts = append(parts, partHead(f, "agent:"+agent)+a)
	}
	latest := map[string]time.Time{}
	for _, m := range f.Memories {
		if m.Status == Active && strings.HasPrefix(m.Scope, "project:") && m.Updated.After(latest[m.Scope]) {
			latest[m.Scope] = m.Updated
		}
	}
	scopes := []string{}
	for s, t := range secs {
		if strings.HasPrefix(s, "project:") && t != "" {
			scopes = append(scopes, s)
		}
	}
	slices.SortFunc(scopes, func(a, b string) int {
		if c := latest[b].Compare(latest[a]); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	for _, s := range scopes {
		parts = append(parts, partHead(f, s)+secs[s])
	}
	return parts
}

// partHead is what leads scope's part of a digest.
func partHead(f *file, scope string) string {
	switch {
	case strings.HasPrefix(scope, "agent:"):
		return "Only for you:\n"
	case strings.HasPrefix(scope, "project:"):
		key := strings.TrimPrefix(scope, "project:")
		where := key
		if p := f.Projects[key]; p != nil && len(p.Roots) > 0 {
			where = strings.Join(p.Roots, ", ")
		}
		return "When working in " + where + ":\n"
	}
	return ""
}
