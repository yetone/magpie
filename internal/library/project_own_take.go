package library

// Take over on a skill of the project's own (jasonidae on X: v0.1.6941's
// Take over kept a skill with the agents that had it, which tells an
// agent's folder from every project, "不是单个project和全局project做了区
// 别"). A skill the project keeps in its own skills folder is magpie's
// from then on and still this project's alone: its folder moves into the
// library and the project gets it back as magpie places its skills, for
// the agents here that read that folder in a project. No agent is given it
// user-wide; Use everywhere (ProjectSkillEverywhere) stays the user's own
// promotion.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/uncpath"
)

// ProjectSkillTakeOver takes the project's own skill at rel (a path under
// the project, .claude/skills/<name>) into the library for this project
// alone. Its folder is moved into the library, which is its source from
// then on, and the project is given it (Project.Skills) for the agents
// here that read the folder it was in, in a project, so the next sync
// places magpie's link (or copy) where the folder was: recorded in Placed,
// kept out of git by info/exclude and followed by the project's worktrees,
// as the project's other skills are. The library's skill is ticked for no
// agent, and is kept for projects alone (forProjectsOnly). Removing it
// from the library moves its folder to the backups, as any skill's.
//
// A skill the library has by that name already is taken over only when
// its files are the very same: the project's folder is then set aside in
// magpie's backups and the library's placed in its stead. One with other
// files is refused, since one of the two would have to be lost. A folder
// git tracks is refused: a link in its place would take it out of the
// repository for everyone who clones it.
func ProjectSkillTakeOver(dir, rel string) (*Result, error) {
	return change(func(l *Library) error { return l.takeOverProjectSkill(dir, rel) })
}

func (l *Library) takeOverProjectSkill(dir, rel string) error {
	p := l.project(dir)
	if p == nil {
		return fmt.Errorf("no project %s", dir)
	}
	folder, name := pathpkg.Dir(rel), pathpkg.Base(rel)
	if !slices.Contains(slices.Collect(maps.Values(projectSkillsDirs)), folder) ||
		!slices.ContainsFunc(p.ownSkills(folder), func(o OwnResource) bool { return o.Path == rel }) {
		return fmt.Errorf("%s has no skill of its own at %s", p.Dir, rel)
	}
	abs := filepath.Join(p.Dir, filepath.FromSlash(rel))
	fi, err := os.Lstat(abs)
	if err != nil {
		return err
	}
	if linkEntry(fi) || !fi.IsDir() {
		return &TakeOverRefused{Said: takeOverLink, Name: name}
	}
	if checkName("skill", name) != nil {
		return fmt.Errorf("the folder's name, %s, isn't one the library can keep a skill by: rename the folder (letters, digits, - and _) and take it over again", name)
	}
	agents := projectReaders(p, folder)
	if len(agents) == 0 {
		return fmt.Errorf("no agent here reads a project's %s", folder)
	}
	same := false
	if s := l.skill(name); s != nil {
		switch {
		case within(realDir(skillDir(name)), realDir(abs)) || within(realDir(abs), realDir(skillDir(name))):
			return fmt.Errorf("the library's %s is this very folder: it is the library's already", name)
		case s.Bundle != "":
			return fmt.Errorf("the library has a skill called %s already, from the plugin %s: rename the project's folder to take it over", name, s.Bundle)
		case !sameTree(abs, skillDir(name)):
			return &TakeOverRefused{Said: takeOverOther, Name: name}
		}
		same = true
	} else if _, err := os.Lstat(skillDir(name)); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("the library's folder has a %s in it already: magpie leaves it as it is", name)
	}
	if err := gitKeeps(p.Dir, rel, name); err != nil {
		return err
	}
	var left *leftBehind
	if same {
		// the project's copy goes to the backups, and the library's, the
		// very same files, is placed where it was
		if _, err := setAside("project", abs); err != nil && !errors.As(err, &left) {
			return fmt.Errorf("setting the project's %s aside: %w", rel, err)
		}
	} else {
		if err := os.MkdirAll(skillsDir(), 0o755); err != nil {
			return err
		}
		// a move that copied it all but couldn't take the whole folder
		// away (a file held open) has brought it in all the same: what is
		// left goes to the backups, out of the way of magpie's link
		if err := move(abs, skillDir(name)); err != nil {
			if !errors.As(err, &left) {
				return err
			}
			setAside("project", abs)
		}
		l.Skills = append(l.Skills, &Skill{Name: name})
	}
	if p.Skills == nil {
		p.Skills = map[string][]string{}
	}
	for _, id := range agents {
		p.Skills[name] = set(p.Skills[name], id, true)
	}
	return nil
}

// ownInLibrary marks each of the project's own skills (rows) with what the
// library has by its folder's name (OwnResource.Library).
func (l *Library) ownInLibrary(p *Project, rows []OwnResource) {
	for i, r := range rows {
		name := pathpkg.Base(r.Path)
		if l.skill(name) == nil {
			continue
		}
		abs := filepath.Join(p.Dir, filepath.FromSlash(r.Path))
		if !within(realDir(skillDir(name)), realDir(abs)) && !within(realDir(abs), realDir(skillDir(name))) && sameTree(abs, skillDir(name)) {
			rows[i].Library = "same"
		} else {
			rows[i].Library = "other"
		}
	}
}

// projectReaders are the agents here that read a project's skills from
// folder (.claude/skills): the ones that read the project's own skill
// there before magpie took it over. dsh is left out of a project below its
// repository's top, where it reads skills further up (#5172).
func projectReaders(p *Project, folder string) []string {
	var out []string
	dshUp := dshProjectRoot(p.Dir) != ""
	for _, t := range Targets() {
		id := t.Agent.ID
		if t.Gone || t.Skills == "" || ProjectSkillsDir(id) != folder || dshUp && id == "dsh" {
			continue
		}
		out = set(out, id, true)
	}
	return out
}

// gitKeeps is an error when git tracks something in the folder rel of
// the project in dir, or when that can't be told: a folder outside git is
// no one's but this computer's.
func gitKeeps(dir, rel, name string) error {
	if why := uncpath.GitLedAway(dir); why != "" {
		return fmt.Errorf("couldn't tell whether the project's git keeps it (magpie %s): magpie leaves it as it is", why)
	}
	if _, ok := gitOf(dir); !ok {
		return nil
	}
	git := gitPath()
	if git == "" {
		return errors.New("the project is in git, and git isn't installed here to tell whether the repository keeps this skill: magpie leaves it as it is")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := proc.CommandContext(ctx, git, "ls-files", "-z", "--", rel)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0")
	out, err := proc.OutputOf(cmd)
	if err != nil {
		return fmt.Errorf("couldn't tell whether the project's git keeps it (%v): magpie leaves it as it is", err)
	}
	if len(out) > 0 {
		return &TakeOverRefused{Said: takeOverGit, Name: name}
	}
	return nil
}

// TakeOverRefused is a Take over magpie turns down for a reason the user
// can act on, Said an i18n.js key the page says in the reader's language
// (api.go's fail), {name} the skill.
type TakeOverRefused struct{ Said, Name string }

func (e *TakeOverRefused) Error() string { return strings.ReplaceAll(e.Said, "{name}", e.Name) }

const (
	// a link in a project's skills folder is someone's way of sharing a
	// folder magpie doesn't keep: moved, the link would be all it took
	takeOverLink = "{name} is a link: magpie takes over only a folder, and leaves a link as it is"
	// one of the two would be lost: the project's bytes, or the library's
	takeOverOther = "The library has another skill called {name}: nothing is taken over, so neither is lost. Rename the project's folder, then take it over"
	// a link in its place would take it out of the repository for everyone
	// who clones it, and a copy would write over what they pull
	takeOverGit = "{name} is in the project's git, so the repository gives it to everyone who clones it: magpie leaves it as the project's own"
)

// TakeOverSaid are the reasons a Take over is turned down for, for the
// page's words to be checked against.
var TakeOverSaid = []string{takeOverLink, takeOverOther, takeOverGit}
