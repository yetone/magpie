package library

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/uncpath"
)

// A project in a git repository keeps what magpie places in it out of git
// through the repository's own info/exclude, which git reads beside the
// .gitignore and which is never committed (gitignore(5)): nothing of
// magpie's goes into the project's history, its .gitignore included. The
// file is shared by the repository's worktrees, each reading it against
// its own top folder, so one block of lines keeps a project's entries out
// of git in every worktree.

// gitWhere is where the project's repository is: Top, the worktree's top
// folder the project is in; Common, the repository's .git folder that
// every worktree shares (info/exclude, worktrees/). Alone is a project
// whose .git names a repository that doesn't name the project back: which
// folders are the repository's isn't said for it.
//
// A project is often a folder someone else made. A clone carries no .git, but
// an unpacked archive does, and an agent working in the folder can write it.
// What it says of folders outside the project is believed only where those
// folders say the same: magpie puts the project's skills, servers, hooks and
// instructions in each of its worktrees, and must not put them in the user's
// home because a .git says it is one.
type gitWhere struct {
	Top, Common string
	Alone       bool
}

// gitOf is the repository dir is in, by the nearest .git above it: a
// folder (the main worktree's), or a file naming the worktree's own
// folder under the main .git (git worktree add), whose commondir names
// the shared one. ok is false outside a repository, and in one whose .git
// leads to a stranger's computer, which isn't looked at (uncpath.LedAway).
func gitOf(dir string) (gitWhere, bool) {
	for d := dir; ; {
		g := filepath.Join(d, ".git")
		if fi, err := os.Stat(g); err == nil {
			if fi.IsDir() {
				// a link to another repository's .git, whose worktrees
				// aren't this folder's
				l, err := os.Lstat(g)
				alone := err != nil || !l.IsDir() && !leadsInside(g, d)
				return gitWhere{Top: d, Common: g, Alone: alone}, true
			}
			if own, ok := gitdirOf(g); ok {
				if uncpath.LedAway(own, d) != "" {
					return gitWhere{}, false
				}
				common := filepath.Clean(own)
				b, err := provider.GitFile(filepath.Join(own, "commondir"))
				if err == nil {
					c := strings.TrimSpace(string(b))
					if uncpath.LedAway(c, own) != "" {
						return gitWhere{}, false
					}
					if !filepath.IsAbs(c) {
						c = filepath.Join(own, c)
					}
					common = filepath.Clean(c)
					named := sameDir(filepath.Dir(filepath.Clean(own)), filepath.Join(common, "worktrees")) && sameDir(worktreeOf(own), d)
					return gitWhere{Top: d, Common: common, Alone: !named}, true
				}
				// the whole repository, kept elsewhere: inside the folder
				// it is the project's as a .git folder is, and a
				// submodule's names its checkout
				named := leadsInside(own, d) || sameDir(coreWorktree(own), d)
				return gitWhere{Top: d, Common: common, Alone: !named}, true
			}
		}
		up := filepath.Dir(d)
		if up == d {
			return gitWhere{}, false
		}
		d = up
	}
}

// gitdirOf is the folder a .git file names ("gitdir: <path>"), as it is
// written when it is a whole path: the caller asks before opening it.
func gitdirOf(file string) (string, bool) {
	b, err := provider.GitFile(file)
	if err != nil {
		return "", false
	}
	line, _, _ := strings.Cut(string(b), "\n")
	g, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir:")
	if !ok {
		return "", false
	}
	g = strings.TrimSpace(g)
	if !filepath.IsAbs(g) {
		g = filepath.Join(filepath.Dir(file), g)
	}
	return g, true
}

// worktreeOf is the top folder of the worktree that own, its folder under
// <common>/worktrees, is for: the one its gitdir names, when the .git there
// names own back. "" for any other, one gone from disk included.
func worktreeOf(own string) string {
	b, err := provider.GitFile(filepath.Join(own, "gitdir"))
	if err != nil {
		return ""
	}
	p := strings.TrimSpace(string(b))
	if p == "" || uncpath.LedAway(p, own) != "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(own, p)
	}
	p = filepath.Clean(p)
	top := filepath.Dir(p)
	if back, ok := gitdirOf(p); !ok || uncpath.LedAway(back, top) != "" || !sameDir(back, own) {
		return ""
	}
	return top
}

// coreWorktree is the folder own, a repository kept outside its checkout,
// says it is the repository of: core.worktree in its config, as git writes
// it for a submodule. "" when it says none.
func coreWorktree(own string) string {
	b, err := provider.GitFile(filepath.Join(own, "config"))
	if err != nil {
		return ""
	}
	core, at := false, ""
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			core = strings.EqualFold(line, "[core]")
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && core && strings.EqualFold(strings.TrimSpace(k), "worktree") {
			at = strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	if at == "" || uncpath.LedAway(at, own) != "" {
		return ""
	}
	if !filepath.IsAbs(at) {
		at = filepath.Join(own, at)
	}
	return at
}

// sameDir is whether a and b are one folder on disk, whatever each is
// called.
func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && x.IsDir() && os.SameFile(x, y)
}

// leadsInside is whether p, links followed, is in dir.
func leadsInside(p, dir string) bool {
	real, err := evalSymlinks(p)
	if err != nil {
		return false
	}
	root, err := evalSymlinks(dir)
	return err == nil && within(real, root)
}

// mainTop is the main worktree's top folder: the folder the shared .git is
// in. "" for a bare repository's worktrees, which have no main one, and for
// a project the repository doesn't name.
func (g gitWhere) mainTop() string {
	if g.Alone || filepath.Base(g.Common) != ".git" {
		return ""
	}
	return filepath.Dir(g.Common)
}

// tops are the top folders of every worktree of the repository that is on
// disk, the main one first, as git lists them in <common>/worktrees/*/gitdir,
// each named back by its own .git (worktreeOf). None for a project the
// repository doesn't name.
func (g gitWhere) tops() []string {
	if g.Alone {
		return nil
	}
	var out []string
	if m := g.mainTop(); m != "" {
		out = append(out, m)
	}
	at := filepath.Join(g.Common, "worktrees")
	if fi, err := os.Lstat(at); err != nil || !fi.IsDir() {
		return out // none, or a link to another repository's
	}
	es, _ := os.ReadDir(at)
	var more []string
	for _, e := range es {
		if !e.IsDir() {
			continue
		}
		top := worktreeOf(filepath.Join(at, e.Name()))
		if top != "" && !slices.Contains(out, top) && !slices.Contains(more, top) {
			more = append(more, top)
		}
	}
	sort.Strings(more)
	return append(out, more...)
}

// treeDirs are the project's folder in each other worktree of its
// repository that has it: the same folder under each worktree's top, and
// not one that a link there leads out of it.
func (p *Project) treeDirs() []string {
	g, ok := gitOf(p.Dir)
	if !ok {
		return nil
	}
	rel, err := filepath.Rel(g.Top, p.Dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, top := range g.tops() {
		if top == g.Top || realDir(top) == realDir(g.Top) {
			continue
		}
		d := filepath.Join(top, rel)
		if fi, err := os.Stat(d); err == nil && fi.IsDir() && leadsInside(d, top) {
			out = append(out, d)
		}
	}
	return out
}

// projectKey is the short name a project is known to the router by: the
// hub's address for its agents ends in it (HubProjectSep).
func projectKey(dir string) string {
	h := sha256.Sum256([]byte(filepath.Clean(dir)))
	return hex.EncodeToString(h[:6])
}

// excludeBegin is the first of the lines magpie keeps a project's entries
// between in info/exclude, one block per project (several can share a
// repository); ignoreEnd ends it.
func excludeBegin(dir string) string {
	return "# >>> magpie: library items placed in " + filepath.ToSlash(dir) + " (magpie adds and removes these lines) >>>"
}

// excludeFile is the repository's info/exclude, for p's lines. A link there
// that leads out of the repository's folder is refused, as one in the
// project is (inside): whoever made the .git would choose which of the
// user's files the lines go into. One that has p's lines already, from
// before this was asked, is the user's own arrangement and stays in use.
func (p *Project) excludeFile(g gitWhere) (string, error) {
	f := filepath.Join(g.Common, "info", "exclude")
	root, err := evalSymlinks(g.Common)
	if err != nil {
		return "", err
	}
	fi, serr := os.Stat(f)
	if serr == nil && !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s isn't a file: magpie leaves it as it is", f)
	}
	if err := (&Project{Dir: g.Common}).insideRoot(root, f); err != nil {
		if b, rerr := provider.GitFile(f); rerr != nil || !strings.Contains(string(b), excludeBegin(p.Dir)) {
			return "", err
		}
	}
	return f, nil
}

// writeExclude keeps the repository's info/exclude listing the entries
// magpie placed in the project, relative to its worktree's top, between
// the project's two lines; every other line is git's or the user's.
func (p *Project) writeExclude(g gitWhere, entries []string) error {
	f, err := p.excludeFile(g)
	if os.IsNotExist(err) || err != nil && len(entries) == 0 {
		return nil // no repository there for git to read, or nothing to say in it
	}
	if err != nil {
		return err
	}
	// every project and worktree of a repository shares the file, and
	// projects are synced side by side (project_parallel.go): its read
	// and write are one step, whichever projects call it at once
	excludeMu.Lock()
	defer excludeMu.Unlock()
	b, err := readExclude(f)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	rel, err := filepath.Rel(g.Top, p.Dir)
	if err != nil {
		return err
	}
	pre := "/"
	if rel = filepath.ToSlash(rel); rel != "." {
		pre += rel + "/"
	}
	nl := "\n"
	if strings.Contains(string(b), "\r\n") {
		nl = "\r\n"
	}
	begin := excludeBegin(p.Dir)
	out := stripBlock(string(b), begin)
	if len(entries) > 0 {
		sort.Strings(entries)
		if out != "" {
			if !strings.HasSuffix(out, "\n") {
				out += nl
			}
			out += nl
		}
		out += begin + nl
		for _, e := range slices.Compact(entries) {
			out += pre + e + nl
		}
		out += ignoreEnd + nl
	}
	if out == string(b) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	return edit.WriteAtomic(f, []byte(out))
}

// excludeMu holds a read of info/exclude and the write after it together.
var excludeMu sync.Mutex

// readExclude is os.ReadFile; a test holds it to widen the gap before the
// write.
var readExclude = os.ReadFile

// stripBlock removes complete managed blocks and their separator, keeping
// the other lines byte for byte, including their line endings.
func stripBlock(s, begin string) string {
	lines := strings.SplitAfter(s, "\n")
	var out strings.Builder
	start := 0
	for i := 0; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != begin {
			continue
		}
		end := i + 1
		for ; end < len(lines); end++ {
			line := strings.TrimSpace(lines[end])
			if line == ignoreEnd || strings.HasPrefix(line, "# >>> magpie:") {
				break
			}
		}
		if end == len(lines) || strings.TrimSpace(lines[end]) != ignoreEnd {
			continue
		}
		stop := i
		if i > start && (lines[i-1] == "\n" || lines[i-1] == "\r\n") {
			stop--
		}
		for _, line := range lines[start:stop] {
			out.WriteString(line)
		}
		start, i = end+1, end
	}
	if start == 0 {
		return s
	}
	for _, line := range lines[start:] {
		out.WriteString(line)
	}
	return out.String()
}
