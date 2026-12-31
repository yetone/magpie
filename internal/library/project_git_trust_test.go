package library

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// allIn is every file, folder and link in dir, by its path in it.
func allIn(t *testing.T, dir string) []string {
	t.Helper()
	var all []string
	if err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		all = append(all, filepath.ToSlash(rel))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return all
}

// A project is often a folder someone else made, its .git with it when it
// came out of an archive. That .git naming a folder as one of the
// repository's worktrees isn't enough for magpie to put the project's
// skills and servers there: the folder has to name the repository back.
// Each case names the user's home, or another project of the user's.
func TestProjectGitNamesOnlyItsOwnFolders(t *testing.T) {
	type at struct{ home, proj, git, other, tree string }
	noGit := func(t *testing.T, a at) {
		t.Helper()
		if err := os.RemoveAll(a.git); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name  string
		plant func(t *testing.T, a at)
	}{
		{"a worktree that is the home folder", func(t *testing.T, a at) {
			write(t, filepath.Join(a.git, "worktrees", "x", "gitdir"), filepath.Join(a.home, ".git")+"\n")
			write(t, filepath.Join(a.git, "worktrees", "x", "commondir"), "../..\n")
		}},
		{"a worktree that is another project", func(t *testing.T, a at) {
			write(t, filepath.Join(a.git, "worktrees", "x", "gitdir"), filepath.Join(a.other, ".git")+"\n")
		}},
		{"a worktree of another project", func(t *testing.T, a at) {
			write(t, filepath.Join(a.git, "worktrees", "x", "gitdir"), filepath.Join(a.tree, ".git")+"\n")
		}},
		{"another project's .git", func(t *testing.T, a at) {
			noGit(t, a)
			write(t, a.git, "gitdir: "+filepath.Join(a.other, ".git")+"\n")
		}},
		{"another project's worktree folder", func(t *testing.T, a at) {
			noGit(t, a)
			write(t, a.git, "gitdir: "+filepath.Join(a.other, ".git", "worktrees", "tree")+"\n")
		}},
		{"a worktree folder of its own that names another project's .git", func(t *testing.T, a at) {
			noGit(t, a)
			own := filepath.Join(a.proj, "store", "worktrees", "x")
			write(t, a.git, "gitdir: "+own+"\n")
			write(t, filepath.Join(own, "gitdir"), a.git+"\n")
			write(t, filepath.Join(own, "commondir"), filepath.Join(a.other, ".git")+"\n")
		}},
		{"a .git that is a link to another project's", func(t *testing.T, a at) {
			noGit(t, a)
			symlink(t, filepath.Join(a.other, ".git"), a.git)
		}},
		{"worktrees that is a link to another project's", func(t *testing.T, a at) {
			symlink(t, filepath.Join(a.other, ".git", "worktrees"), filepath.Join(a.git, "worktrees"))
		}},
		{"a worktree's folder that is a link to another project's", func(t *testing.T, a at) {
			symlink(t, filepath.Join(a.other, ".git", "worktrees", "tree"), filepath.Join(a.git, "worktrees", "x"))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, proj := scopeProject(t)
			src := filepath.Join(t.TempDir(), "src")
			skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
			ok(t)(InstallSkills(src, []string{"pdf"}, nil))
			a := at{home: h, proj: proj, git: filepath.Join(proj, ".git")}
			a.other, a.tree = filepath.Join(h, "other"), filepath.Join(h, "other-tree")
			gitInit(t, a.other)
			write(t, filepath.Join(a.other, ".git", "info", "exclude"), "# mine\n")
			makeFakeWorktree(t, a.other, "tree", a.tree)
			c.plant(t, a)
			other, tree := allIn(t, a.other), allIn(t, a.tree)

			ok(t)(ProjectSkill(proj, "pdf", []string{"claude"}))
			ok(t)(ProjectServer(proj, "erp", []string{"cursor"}))
			keepProjectTrees()

			there(t, filepath.Join(proj, ".claude", "skills", "pdf"))
			gone(t, filepath.Join(h, ".claude", "skills", "pdf"))
			if b, err := os.ReadFile(filepath.Join(h, ".cursor", "mcp.json")); err == nil && strings.Contains(string(b), "erp") {
				t.Errorf("the user's own servers have the project's:\n%s", b)
			}
			if now := allIn(t, a.other); !slices.Equal(now, other) {
				t.Errorf("the other project was %q, is %q", other, now)
			}
			if now := allIn(t, a.tree); !slices.Equal(now, tree) {
				t.Errorf("the other project's worktree was %q, is %q", tree, now)
			}
			if v, _ := Read(nil); len(v.Projects[0].Trees) != 0 {
				t.Errorf("trees: %v", v.Projects[0].Trees)
			}
			if l := loadT(t); l.treesChanged() {
				t.Error("synced again with nothing changed")
			}
		})
	}
}

// A project in a repository's subfolder follows into the same subfolder of
// each worktree, but not through a link a branch has there that leads out
// of the worktree.
func TestProjectTreeFolderIsNoLinkOut(t *testing.T) {
	h, top := scopeProject(t)
	src := filepath.Join(t.TempDir(), "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, nil))
	app := filepath.Join(top, "app")
	write(t, filepath.Join(app, "main.go"), "package main\n")
	away := filepath.Join(h, "documents")
	write(t, filepath.Join(away, "letter.txt"), "dear\n")
	bad, good := filepath.Join(h, "bad"), filepath.Join(h, "good")
	makeFakeWorktree(t, top, "bad", bad)
	symlink(t, away, filepath.Join(bad, "app"))
	makeFakeWorktree(t, top, "good", good)
	write(t, filepath.Join(good, "lib", "main.go"), "package main\n")
	symlink(t, filepath.Join(good, "lib"), filepath.Join(good, "app"))

	ok(t)(AddProject(app))
	ok(t)(ProjectSkill(app, "pdf", []string{"claude"}))
	if got := allIn(t, away); !slices.Equal(got, []string{".", "letter.txt"}) {
		t.Errorf("the folder the link leads to has %q", got)
	}
	there(t, filepath.Join(good, "app", ".claude", "skills", "pdf"))
}

// The repository's info/exclude is where magpie's lines go, and a .git
// someone else made can have a link there: a file of the user's it leads to
// isn't written, the problem is said once, and the project isn't synced
// over and over for it.
func TestProjectExcludeIsNoLinkOut(t *testing.T) {
	for _, what := range []string{"exclude", "info"} {
		t.Run(what, func(t *testing.T) {
			h, proj := scopeProject(t)
			src := filepath.Join(t.TempDir(), "src")
			skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
			ok(t)(InstallSkills(src, []string{"pdf"}, nil))
			info := filepath.Join(proj, ".git", "info")
			if err := os.RemoveAll(info); err != nil {
				t.Fatal(err)
			}
			mine := filepath.Join(h, "notes", "exclude")
			write(t, mine, "export A=1\n")
			if what == "exclude" {
				symlink(t, mine, filepath.Join(info, "exclude"))
			} else {
				symlink(t, filepath.Dir(mine), info)
			}
			r, err := ProjectSkill(proj, "pdf", []string{"claude"})
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Problems) != 1 || !strings.Contains(r.Problems[0].Error, "leads out of the project") {
				t.Errorf("problems: %+v", r.Problems)
			}
			if got := read(t, mine); got != "export A=1\n" {
				t.Errorf("the user's file is %q", got)
			}
			there(t, filepath.Join(proj, ".claude", "skills", "pdf"))
			if l := loadT(t); l.treesChanged() {
				t.Error("synced again with nothing changed")
			}
			// taken away again, there is nothing to say
			ok(t)(ProjectSkill(proj, "pdf", nil))
		})
	}
}

// An exclude that is a link the user made (one file for every repository)
// and that has magpie's lines from before stays in use.
func TestProjectExcludeLinkInUseStays(t *testing.T) {
	h, proj := scopeProject(t)
	src := filepath.Join(t.TempDir(), "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, nil))
	ok(t)(ProjectSkill(proj, "pdf", []string{"claude"}))
	f, mine := filepath.Join(proj, ".git", "info", "exclude"), filepath.Join(h, "excludes")
	if err := os.Rename(f, mine); err != nil {
		t.Fatal(err)
	}
	symlink(t, mine, f)
	ok(t)(ProjectSkill(proj, "pdf", nil))
	if got := read(t, mine); strings.Contains(got, "pdf") {
		t.Errorf("magpie's lines are still in it:\n%s", got)
	}
}

// Worktrees as git makes them are still followed: named by relative paths
// (git 2.48's worktree.useRelativePaths), and those of a repository kept in
// the project's folder beside its .git file.
func TestProjectWorktreesGitMakes(t *testing.T) {
	use := func(t *testing.T, proj string) {
		t.Helper()
		src := filepath.Join(t.TempDir(), "src")
		skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
		ok(t)(InstallSkills(src, []string{"pdf"}, nil))
		ok(t)(ProjectSkill(proj, "pdf", []string{"claude"}))
	}
	t.Run("relative", func(t *testing.T) {
		_, proj := scopeProject(t)
		wt := filepath.Join(filepath.Dir(proj), "shop-wt")
		own := filepath.Join(proj, ".git", "worktrees", "shop-wt")
		write(t, filepath.Join(wt, ".git"), "gitdir: ../shop/.git/worktrees/shop-wt\n")
		write(t, filepath.Join(own, "gitdir"), "../../../../shop-wt/.git\n")
		write(t, filepath.Join(own, "commondir"), "../..\n")
		use(t, proj)
		there(t, filepath.Join(wt, ".claude", "skills", "pdf"))

		// and the other way round: the worktree is the project
		ok(t)(RemoveProject(proj, false))
		gone(t, filepath.Join(wt, ".claude", "skills", "pdf"))
		ok(t)(AddProject(wt))
		ok(t)(ProjectSkill(wt, "pdf", []string{"claude"}))
		there(t, filepath.Join(proj, ".claude", "skills", "pdf"))
	})
	t.Run("a repository in the folder", func(t *testing.T) {
		_, proj := scopeProject(t)
		if err := os.Rename(filepath.Join(proj, ".git"), filepath.Join(proj, ".bare")); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(proj, ".git"), "gitdir: ./.bare\n")
		wt, own := filepath.Join(proj, "main"), filepath.Join(proj, ".bare", "worktrees", "main")
		write(t, filepath.Join(wt, ".git"), "gitdir: "+own+"\n")
		write(t, filepath.Join(own, "gitdir"), filepath.Join(wt, ".git")+"\n")
		write(t, filepath.Join(own, "commondir"), "../..\n")
		use(t, proj)
		there(t, filepath.Join(wt, ".claude", "skills", "pdf"))
	})
	t.Run("a submodule", func(t *testing.T) {
		_, top := scopeProject(t)
		sub, store := filepath.Join(top, "sub"), filepath.Join(top, ".git", "modules", "sub")
		write(t, filepath.Join(store, "HEAD"), "ref: refs/heads/main\n")
		write(t, filepath.Join(store, "config"), "[core]\n\trepositoryformatversion = 0\n\tworktree = ../../../sub\n[remote \"origin\"]\n\turl = https://example.com/x\n")
		write(t, filepath.Join(sub, ".git"), "gitdir: ../.git/modules/sub\n")
		wt, own := filepath.Join(filepath.Dir(top), "sub-wt"), filepath.Join(store, "worktrees", "sub-wt")
		write(t, filepath.Join(wt, ".git"), "gitdir: "+own+"\n")
		write(t, filepath.Join(own, "gitdir"), filepath.Join(wt, ".git")+"\n")
		write(t, filepath.Join(own, "commondir"), "../..\n")
		ok(t)(AddProject(sub))
		use(t, sub)
		there(t, filepath.Join(wt, ".claude", "skills", "pdf"))
	})
	t.Run("git itself", func(t *testing.T) {
		_, proj := scopeProject(t)
		if err := os.RemoveAll(filepath.Join(proj, ".git")); err != nil {
			t.Fatal(err)
		}
		git := realRepo(t, proj)
		git("-c", "user.name=a", "-c", "user.email=a@example.com", "commit", "-q", "--allow-empty", "-m", "first")
		wt := filepath.Join(filepath.Dir(proj), "real-wt")
		git("worktree", "add", "-q", wt)
		use(t, proj)
		there(t, filepath.Join(wt, ".claude", "skills", "pdf"))
	})
}
