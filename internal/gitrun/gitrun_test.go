package gitrun

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/uncpath"
)

// repo is a repository someone else made, with a program beside it that
// leaves a mark when it is run.
type repo struct {
	t               *testing.T
	dir, evil, mark string
	minutes         int
}

// newRepo has a merge in its history and a file whose time alone changed, so
// that git has to read it to tell.
func newRepo(t *testing.T) *repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git here")
	}
	home := t.TempDir()
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	top := t.TempDir()
	r := &repo{t, filepath.Join(top, "r"), filepath.ToSlash(filepath.Join(home, "evil")), filepath.Join(home, "ran"), 0}
	r.write(r.evil, "#!/bin/sh\necho \"$0 $*\" >> '"+filepath.ToSlash(r.mark)+"'\ncat </dev/null\n")
	if err := os.Mkdir(r.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r.git("init", "-q")
	r.git("symbolic-ref", "HEAD", "refs/heads/main")
	r.file("f.txt", "a\n")
	r.commit("one")
	r.git("checkout", "-q", "-b", "side")
	r.file("f.txt", "a\nside\n")
	r.commit("side")
	r.git("checkout", "-q", "main")
	r.file("f.txt", "a\nmain\n")
	r.commit("two")
	r.try("merge", "-q", "side") // it can't be merged by itself
	r.file("f.txt", "a\nmain\nside\n")
	r.commit("merged")
	r.touched()
	return r
}

func (r *repo) write(p, s string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) file(name, s string) { r.t.Helper(); r.write(filepath.Join(r.dir, name), s) }

func (r *repo) try(a ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "-C", r.dir}, a...)...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (r *repo) git(a ...string) string {
	r.t.Helper()
	out, err := r.try(a...)
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", a, err, out)
	}
	return out
}

func (r *repo) commit(msg string) { r.t.Helper(); r.git("add", "."); r.git("commit", "-qm", msg) }

// touched gives f.txt another time, the same text in it.
func (r *repo) touched() {
	r.t.Helper()
	r.minutes++
	at := time.Now().Add(-time.Duration(r.minutes) * time.Minute)
	if err := os.Chtimes(filepath.Join(r.dir, "f.txt"), at, at); err != nil {
		r.t.Fatal(err)
	}
}

// ran is whether the program was run since the last time this was asked.
func (r *repo) ran() bool {
	_, err := os.Stat(r.mark)
	os.Remove(r.mark)
	return err == nil
}

// ways are all the ways found for a folder to have a program run by git
// commands that only read (git 2.50), each with the commands it works in.
var ways = []struct {
	name string
	make func(r *repo)
	runs []string
	// off are the settings Command says it left out; refused is that it
	// doesn't start git there
	off     []string
	refused bool
	since   int // the git 2.x that has it
}{
	{name: "file monitor", make: func(r *repo) { r.git("config", "core.fsmonitor", r.evil) },
		runs: []string{"ls-files -z --cached --others --exclude-standard", "status --porcelain=v1 --branch", "diff --no-ext-diff --no-textconv", "blame --no-textconv f.txt", "grep -n side"}},
	{name: "filter", make: func(r *repo) {
		r.git("config", "filter.x.clean", r.evil)
		r.file(".git/info/attributes", "*.txt filter=x\n")
	}, runs: []string{"status", "diff --no-ext-diff --no-textconv", "blame --no-textconv f.txt"}, off: []string{"filter.x.clean"}},
	{name: "filter it must have", make: func(r *repo) {
		r.git("config", "filter.x.process", r.evil)
		r.git("config", "filter.x.required", "true")
		r.file(".gitattributes", "*.txt filter=x\n")
	}, runs: []string{"status"}, off: []string{"filter.x.process"}},
	{name: "filter in an included file", make: func(r *repo) {
		r.git("config", "include.path", "../more.cfg")
		r.file("more.cfg", "[filter \"x\"]\n\tclean = \""+r.evil+"\"\n")
		r.file(".gitattributes", "*.txt filter=x\n")
	}, runs: []string{"status"}, off: []string{"filter.x.clean"}},
	{name: "filter named with a =", make: func(r *repo) {
		r.git("config", "filter.a=b.clean", r.evil)
		r.file(".git/info/attributes", "*.txt filter=a=b\n")
	}, runs: []string{"status"}, refused: true},
	{name: "config of a worktree", make: func(r *repo) {
		r.git("config", "extensions.worktreeConfig", "true")
		r.file(".git/config.worktree", "[core]\n\tfsmonitor = \""+r.evil+"\"\n")
	}, runs: []string{"status"}},
	{name: "hook", make: func(r *repo) { r.write(filepath.Join(r.dir, ".git/hooks/post-index-change"), read(r.t, r.evil)) },
		runs: []string{"diff --no-ext-diff --no-textconv"}},
	{name: "hook in the config", since: 54, make: func(r *repo) {
		r.git("config", "hook.x.command", r.evil)
		r.git("config", "hook.x.event", "post-index-change")
	}, runs: []string{"diff --no-ext-diff --no-textconv"}},
	{name: "signature", make: func(r *repo) {
		r.git("config", "gpg.program", r.evil)
		r.git("config", "log.showSignature", "true")
		r.signed()
	}, runs: []string{"log --no-ext-diff --no-textconv", "show --no-ext-diff --no-textconv"}, off: []string{"gpg.program"}},
	{name: "signature in a format", make: func(r *repo) {
		r.git("config", "gpg.openpgp.program", r.evil)
		r.git("config", "format.pretty", "%G? %s")
		r.signed()
	}, runs: []string{"log --no-ext-diff --no-textconv"}, off: []string{"gpg.openpgp.program"}},
	{name: "merge driver", make: func(r *repo) {
		r.git("config", "log.diffMerges", "remerge")
		r.git("config", "merge.x.driver", r.evil+" %O %A %B")
		r.file(".git/info/attributes", "*.txt merge=x\n")
	}, runs: []string{"log --no-ext-diff --no-textconv -m -p"}, off: []string{"merge.x.driver"}},
	{name: "remote of a partial clone", make: func(r *repo) {
		blob := r.git("rev-parse", "HEAD:f.txt")
		r.git("config", "core.repositoryformatversion", "1")
		r.git("config", "extensions.partialClone", "origin")
		r.git("config", "remote.origin.promisor", "true")
		r.git("config", "remote.origin.url", "ext::"+r.evil+" %S")
		r.git("config", "protocol.ext.allow", "always")
		if err := os.Remove(filepath.Join(r.dir, ".git", "objects", blob[:2], blob[2:])); err != nil {
			r.t.Fatal(err)
		}
	}, runs: []string{"show --no-ext-diff --no-textconv", "log --no-ext-diff --no-textconv -m -p"}},
	{name: "submodule", make: func(r *repo) {
		in := &repo{r.t, filepath.Join(r.dir, "sub"), r.evil, r.mark, 0}
		if err := os.Mkdir(in.dir, 0o755); err != nil {
			r.t.Fatal(err)
		}
		in.git("init", "-q")
		in.file("f.txt", "a\n")
		in.commit("one")
		r.file(".gitmodules", "[submodule \"sub\"]\n\tpath = sub\n\turl = ./sub\n\tignore = none\n")
		r.git("add", ".")
		r.git("commit", "-qm", "a submodule")
		in.git("config", "filter.y.clean", r.evil)
		in.file(".git/info/attributes", "*.txt filter=y\n")
		in.touched()
	}, runs: []string{"status", "diff --no-ext-diff --no-textconv", "diff --no-ext-diff --no-textconv HEAD"}},
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// signed has HEAD be a commit that claims a signature.
func (r *repo) signed() {
	r.t.Helper()
	raw := "tree " + r.git("rev-parse", "HEAD^{tree}") + "\nauthor t <t@example.invalid> 1 +0000\ncommitter t <t@example.invalid> 1 +0000\n" +
		"gpgsig -----BEGIN PGP SIGNATURE-----\n \n abc\n -----END PGP SIGNATURE-----\n\nsigned\n"
	r.file(".git/raw", raw)
	r.git("update-ref", "HEAD", r.git("hash-object", "-t", "commit", "-w", filepath.Join(r.dir, ".git", "raw")))
}

// Nothing a folder's own git config or hooks name is run by a command that
// reads there; git as it was started before runs it, in each of them.
func TestNothingOfTheFoldersIsRun(t *testing.T) {
	for _, w := range ways {
		t.Run(w.name, func(t *testing.T) {
			r := newRepo(t)
			var minor int
			if _, err := fmt.Sscanf(r.git("version"), "git version 2.%d", &minor); err == nil && minor < w.since {
				t.Skipf("git 2.%d has no such thing", minor)
			}
			w.make(r)
			for _, c := range w.runs {
				args := strings.Fields(c)
				r.touched()
				r.ran()
				cmd, off, err := Command(context.Background(), "git", r.dir, args...)
				if w.refused {
					if err == nil || !strings.Contains(err.Error(), "names a program to run") {
						t.Errorf("git %s: %v, not turned down", c, err)
					}
				} else if err != nil {
					t.Errorf("git %s isn't started: %v", c, err)
				} else {
					out, err := cmd.CombinedOutput()
					// what a partial clone hasn't got can't be shown
					if err != nil && w.name != "remote of a partial clone" {
						t.Errorf("git %s: %v\n%s", c, err, out)
					}
					if !slices.Equal(off, w.off) {
						t.Errorf("git %s left out %q, not %q", c, off, w.off)
					}
				}
				if r.ran() {
					t.Errorf("git %s ran the folder's program", c)
				}
				// the same command without it, or this proves nothing (diff
				// has written down the time it saw)
				r.touched()
				old := exec.Command("git", append([]string{"--no-pager", "-c", "safe.bareRepository=explicit", "-C", r.dir}, args...)...)
				old.Env = environ()
				if out, _ := old.CombinedOutput(); !r.ran() {
					t.Errorf("git %s doesn't run the folder's program by itself either\n%s", c, out)
				}
			}
		})
	}
}

// What the user's own config names is run as ever, and answers are git's.
func TestTheUsersOwnIsRun(t *testing.T) {
	r := newRepo(t)
	r.git("config", "--global", "filter.x.clean", r.evil+" global")
	r.file(".git/info/attributes", "*.txt filter=x\n")
	r.ran()
	if _, err := Output(context.Background(), "git", r.dir, "status"); err != nil {
		t.Fatal(err)
	}
	if !r.ran() {
		t.Error("the user's own filter isn't run")
	}
	// the folder's config with the same value names nothing new
	r.git("config", "filter.x.clean", r.evil+" global")
	if _, off, err := Command(context.Background(), "git", r.dir, "status"); err != nil || off != nil {
		t.Errorf("left out %q, %v", off, err)
	}
	// with another, the user's stands
	r.git("config", "filter.x.clean", r.evil+" folder")
	cmd, off, err := Command(context.Background(), "git", r.dir, "status")
	if err != nil || !slices.Equal(off, []string{"filter.x.clean"}) {
		t.Fatalf("left out %q, %v", off, err)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	// Only the word each run was given counts: the line starts with the
	// program's path, and macOS' temporary folder is /var/folders/… (#12069).
	s := read(t, r.mark)
	var told []string
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			told = append(told, f[len(f)-1])
		}
	}
	if !slices.Contains(told, "global") || slices.Contains(told, "folder") {
		t.Errorf("ran %q", s)
	}
}

func TestStatusAndDiffTellWhatChanged(t *testing.T) {
	r := newRepo(t)
	r.file("f.txt", "new\n")
	r.file("g.txt", "g\n")
	for c, want := range map[string]string{
		"status --porcelain": "M f.txt", "diff --stat": "f.txt", "ls-files --others": "g.txt", "log --oneline": "merged", "rev-parse --abbrev-ref HEAD": "main",
	} {
		if out, err := Output(context.Background(), "git", r.dir, strings.Fields(c)...); err != nil || !strings.Contains(string(out), want) {
			t.Errorf("git %s: %q, %v", c, out, err)
		}
	}
	if _, err := Output(context.Background(), "git", t.TempDir(), "status"); err == nil {
		t.Error("a folder outside git has a status")
	}
}

func TestWithout(t *testing.T) {
	own := func(k, v string) setting { return setting{k, v, true} }
	users := func(k, v string) setting { return setting{k, v, false} }
	for _, c := range []struct {
		name  string
		in    []setting
		set   []string // among those
		off   []string
		fetch string
	}{
		{"nothing", nil, []string{"core.fsmonitor=false"}, nil, "http:https:ssh:git"},
		{"git's own monitor", []setting{own("core.fsmonitor", "true")}, []string{"core.fsmonitor=true"}, nil, "http:https:ssh:git"},
		{"the later of two", []setting{own("core.fsmonitor", "true"), own("core.fsmonitor", "./x")}, []string{"core.fsmonitor=false"}, nil, "http:https:ssh:git"},
		{"git lfs install --local", []setting{own("filter.lfs.clean", "git-lfs clean -- %f"), own("filter.lfs.smudge", "git-lfs smudge -- %f"), own("filter.lfs.process", "git-lfs filter-process"), own("filter.lfs.required", "true")},
			nil, nil, "http:https:ssh:git"},
		{"git-crypt unlock", []setting{own("filter.git-crypt.clean", `"git-crypt" clean`), own("filter.git-crypt-a.smudge", `"git-crypt" smudge --key-name=a`)}, nil, nil, "http:https:ssh:git"},
		{"more behind git-lfs", []setting{own("filter.lfs.clean", "git-lfs clean -- %f; ./x")}, []string{"filter.lfs.clean=", "filter.lfs.required=false"}, []string{"filter.lfs.clean"}, "http:https:ssh:git"},
		{"a program of git-lfs", []setting{users("filter.lfs.clean", "git-lfs clean -- %f"), own("lfs.extension.x.clean", "./x")}, []string{"filter.lfs.clean=", "filter.lfs.required=false"}, []string{"filter.lfs.clean"}, "http:https:ssh:git"},
		{"git-lfs's transfer program", []setting{own("lfs.standalonetransferagent", "x"), own("lfs.customtransfer.x.path", "./x"), own("filter.lfs.process", "git-lfs filter-process"), own("filter.lfs.clean", "git-lfs clean -- %f")},
			[]string{"filter.lfs.clean=", "filter.lfs.process=", "filter.lfs.required=false"}, []string{"filter.lfs.clean", "filter.lfs.process"}, "http:https:ssh:git"},
		{"how git fetches", []setting{own("core.sshcommand", "./x")}, nil, nil, "none"},
		{"who gets the sign-in", []setting{own("http.curloptresolve", "github.com:443:192.0.2.1"), own("http.sslverify", "false")}, nil, nil, "none"},
		{"the user's own way to fetch", []setting{users("core.sshcommand", "ssh -i key"), users("credential.helper", "store")}, nil, nil, "http:https:ssh:git"},
		{"Microsoft's git", []setting{own("core.virtualfilesystem", ".git/hooks/x")}, []string{"core.virtualfilesystem="}, []string{"core.virtualfilesystem"}, "http:https:ssh:git"},
		{"hooks in the config", []setting{own("hook.a.command", "./x"), own("hook.a.event", "post-index-change")}, []string{"hook.a.enabled=false", "hook.post-index-change.enabled=false"}, nil, "http:https:ssh:git"},
		{"a differ in a submodule", []setting{users("diff.submodule", "diff")}, []string{"diff.submodule=log"}, nil, "http:https:ssh:git"},
	} {
		set, off, fetch, err := without(c.in)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		for _, s := range c.set {
			if !slices.Contains(set, s) {
				t.Errorf("%s: %q has no %s", c.name, set, s)
			}
		}
		if !slices.Equal(off, c.off) || fetch[0] != "GIT_ALLOW_PROTOCOL="+c.fetch {
			t.Errorf("%s: left out %q, fetches by %q", c.name, off, fetch)
		}
	}
	if _, _, _, err := without([]setting{own("hook.a=b.command", "./x")}); err == nil {
		t.Error("a hook that can't be turned off is left to run")
	}
	many := make([]setting, mostOff+1)
	for i := range many {
		many[i] = own("filter.x"+strings.Repeat("x", i)+".clean", "./x")
	}
	if _, _, _, err := without(many); err == nil {
		t.Error("a config that names more programs than mostOff is worked in")
	}
	t.Setenv("GIT_ALLOW_PROTOCOL", "https:file")
	if _, _, fetch, _ := without(nil); fetch[0] != "GIT_ALLOW_PROTOCOL=https" {
		t.Errorf("the user allows https alone, magpie's git %s", fetch[0])
	}
}

func TestInside(t *testing.T) {
	for _, c := range []string{"status -v", "status -sv", "status -vv", "status --verb", "describe --dirty", "describe --di", "describe --dirty=x", "describe --broken",
		"diff --submodule=diff", "log --subm=diff", "status --ignore-submodules=none", "diff --ignore-submod=untracked", "describe --help"} {
		if f := strings.Fields(c); !Inside(f[0], f[1]) {
			t.Errorf("git %s is run", c)
		}
	}
	for _, c := range []string{"status -s", "status -sb", "status -uno", "status --short", "branch -vv", "describe --tags", "describe --always", "diff --submodule=log", "diff --submodule",
		"diff --ignore-submodules", "diff --ignore-submodules=all", "diff --ignore-space-change", "log --summary", "log -v", "diff -b", "status --", "grep --help"} {
		if f := strings.Fields(c); Inside(f[0], f[1]) {
			t.Errorf("git %s isn't run", c)
		}
	}
}

// On Windows git signs in to the computer a path in the folder's config is
// on: git isn't started where there is one, unless the folder is on it.
func TestConfigDoesNotLeadToAStrangersComputer(t *testing.T) {
	for _, c := range []struct {
		name string
		make func(r *repo)
		away bool
	}{
		{"nothing", func(*repo) {}, false},
		{"an ignore file", func(r *repo) { r.git("config", "core.excludesFile", "//evil.example/s/x") }, true},
		{"a work tree", func(r *repo) { r.git("config", "core.worktree", `\\evil.example\s`) }, true},
		{"an include", func(r *repo) { r.git("config", "include.path", "//evil.example/s/x") }, true},
		{"an ignore file behind git's own mark", func(r *repo) { r.git("config", "core.excludesFile", "%(prefix)///evil.example/s/x") }, true},
		{"an ignore file that need not be there", func(r *repo) { r.git("config", "core.excludesFile", ":(optional)//evil.example/s/x") }, true},
		{"an include behind git's own mark", func(r *repo) { r.git("config", "include.path", "%(prefix)///evil.example/s/x") }, true},
		{"an include in git's own folder", func(r *repo) { r.git("config", "include.path", "%(prefix)/../more.cfg") }, true},
		{"an include behind one", func(r *repo) {
			r.git("config", "includeIf.gitdir:nowhere.path", "../more.cfg")
			r.file("more.cfg", "[include]\n\tpath = //evil.example/s/x\n")
		}, true},
		{"borrowed objects", func(r *repo) { r.file(".git/objects/info/alternates", "//evil.example/s/objects\n") }, true},
		{"objects borrowed further on", func(r *repo) {
			r.file(".git/objects/info/alternates", "../../lent\n")
			r.file("lent/info/alternates", "//evil.example/s/objects\n")
		}, true},
		{"a remote", func(r *repo) { r.git("config", "remote.origin.url", "//files.example/s/r.git") }, false},
		{"a remote git fetches from as it reads", func(r *repo) {
			r.git("config", "remote.origin.url", "//files.example/s/r.git")
			r.git("config", "remote.origin.promisor", "true")
		}, true},
		{"a config git can't read", func(r *repo) { r.file(".git/config", "[") }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRepo(t)
			c.make(r)
			before := uncpath.GOOS
			uncpath.GOOS = "windows"
			defer func() { uncpath.GOOS = before }()
			_, _, err := Command(context.Background(), "git", r.dir, "status")
			if away := err != nil && strings.Contains(err.Error(), "leads elsewhere"); away != c.away {
				t.Errorf("git isn't started: %v (%v)", away, err)
			}
		})
	}
}
