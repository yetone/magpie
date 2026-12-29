package library

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// few lowers a limit for the test.
func few[T any](t *testing.T, limit *T, to T) {
	t.Helper()
	was := *limit
	*limit = to
	t.Cleanup(func() { *limit = was })
}

// mkTree writes a folder to the bare repository: its lines are git
// ls-tree's.
func mkTree(t *testing.T, bare string, lines ...string) string {
	t.Helper()
	cmd := exec.Command(realGit, "-C", bare, "mktree")
	cmd.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git mktree: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// repeated is a folder of ten small files under levels folders of ten
// each: ten times ten to the levels files, of levels+2 objects.
func repeated(t *testing.T, bare string, levels int) string {
	t.Helper()
	cmd := exec.Command(realGit, "-C", bare, "hash-object", "-w", "--stdin")
	cmd.Stdin = strings.NewReader("x")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git hash-object: %v", err)
	}
	ten := func(line string) string {
		var lines []string
		for i := range 10 {
			lines = append(lines, fmt.Sprintf("%s\tf%d", line, i))
		}
		return mkTree(t, bare, lines...)
	}
	tree := ten("100644 blob " + strings.TrimSpace(string(out)))
	for range levels {
		tree = ten("040000 tree " + tree)
	}
	return tree
}

// bombRepo is a repository of a skill, pdf, beside a folder of ten
// thousand files that git holds as a few objects, and the skill "many"
// that has them when inSkill.
func bombRepo(t *testing.T, inSkill bool) string {
	t.Helper()
	addr, bare, _ := bigGitRepo(t, map[string]string{
		"skills/pdf/SKILL.md":  "---\nname: pdf\ndescription: PDFs\n---\n",
		"skills/many/SKILL.md": "---\nname: many\ndescription: Many files\n---\n",
	})
	maxFetch = 200 << 20 // only their number is over
	many := "040000 tree " + repeated(t, bare, 3)
	md := "100644 blob " + gitIn(t, bare, "rev-parse", "main:skills/many/SKILL.md") + "\tSKILL.md"
	lines := []string{"040000 tree " + gitIn(t, bare, "rev-parse", "main:skills/pdf") + "\tpdf"}
	if inSkill {
		lines = append(lines, "040000 tree "+mkTree(t, bare, md, many+"\tref")+"\tmany")
	} else {
		lines = append(lines, many+"\tother")
	}
	root := mkTree(t, bare, "040000 tree "+mkTree(t, bare, lines...)+"\tskills")
	c := gitIn(t, bare, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit-tree", root, "-m", "many")
	gitIn(t, bare, "update-ref", "refs/heads/main", c)
	return addr
}

// noDownloadsLeft is that a fetch that failed left no files behind.
func noDownloadsLeft(t *testing.T) {
	t.Helper()
	if es, _ := os.ReadDir(downloadsDir()); len(es) > 0 {
		t.Errorf("%d downloads left behind", len(es))
	}
}

// Git names a folder by what is in it, so a repository of a few KB can
// hold the same one a million times: 132 KB listed 57 million files and
// folders, 4.5 GB, in 8 seconds, all of it held in memory, and would have
// been written out until git's time was up. A repository of too many
// files is one that is too big: only its skills are written.
func TestGitRepositoryOfRepeatedFolders(t *testing.T) {
	sandbox(t)
	few(t, &maxFiles, 2000)
	addr := bombRepo(t, false)
	p, err := ProbeSkills(addr)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if got := skillPaths(p); len(got) != 1 || got[0] != "skills/pdf" {
		t.Errorf("candidates %q, want skills/pdf", got)
	}
	n := 0
	walkFiles(p.root, func(string, int64) { n++ })
	if n != 1 {
		t.Errorf("%d files were written for a skill of one", n)
	}
	if !tooBig.has(Source{Kind: "git", Repo: addr}) {
		t.Error("the repository isn't remembered as too big")
	}
	// a plugin's folder is kept whole: the whole repository isn't one
	src := Source{Kind: "git", Repo: addr}
	if _, _, err := fetchFolder(src, ""); err == nil || !strings.Contains(err.Error(), "or 2000 files") {
		t.Errorf("the whole repository: %v", err)
	}
	tooBig.Lock()
	clear(tooBig.m)
	tooBig.Unlock()
	if _, _, err := fetchFolder(src, ""); err == nil || !strings.Contains(err.Error(), "files, over the 2000 ") {
		t.Errorf("the whole repository, asked for first: %v", err)
	}
}

// A repository whose list alone is too long isn't read to its end.
func TestGitRepositoryWithTooLongAList(t *testing.T) {
	sandbox(t)
	few(t, &gitListMost, 5000)
	addr := bombRepo(t, false)
	if _, err := ProbeSkills(addr); err == nil || !strings.Contains(err.Error(), "too many files") {
		t.Errorf("probe: %v", err)
	}
	noDownloadsLeft(t)
	gitListMost = 1_000_000
	few(t, &gitListHeld, 64<<10)
	if _, err := ProbeSkills(addr); err == nil || !strings.Contains(err.Error(), "too many files") {
		t.Errorf("probe of a list of many bytes: %v", err)
	}
	noDownloadsLeft(t)
}

// A skill of too many files isn't written either.
func TestGitSkillOfTooManyFiles(t *testing.T) {
	sandbox(t)
	few(t, &maxFiles, 2000)
	addr := bombRepo(t, true)
	if _, err := ProbeSkills(addr); err == nil || !strings.Contains(err.Error(), "10002 files, over the 2000") {
		t.Errorf("probe: %v", err)
	}
	noDownloadsLeft(t)
	src := Source{Kind: "git", Repo: addr, Path: "skills/many"}
	if _, _, err := fetchFolder(src, "skills/many"); err == nil || !strings.Contains(err.Error(), "files, over the 2000") {
		t.Errorf("its folder: %v", err)
	}
	noDownloadsLeft(t)
}

// gitWatched makes git say, after each checkout, which files it wrote.
func gitWatched(t *testing.T) (wrote func() string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for git")
	}
	dir := t.TempDir()
	log, script := filepath.Join(dir, "wrote"), filepath.Join(dir, "git")
	write(t, log, "")
	write(t, script, "#!/bin/sh\nPATH=/usr/bin:/bin:$PATH\n\""+realGit+"\" \"$@\"\nr=$?\ncase \" $* \" in *\" checkout \"*) find . -name .git -prune -o -type f -print >> \""+log+"\";; esac\nexit $r\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	gitPath = func() string { return script } // put back by gitRepo's cleanup
	return func() string {
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

// Every file's size is known before a checkout of a repository that was
// fetched whole: a skill that is too big (its 100 GB may be 100 MB as git
// sends them) is left out before it is written, not removed after.
func TestGitSkillTooBigIsNeverWritten(t *testing.T) {
	sandbox(t)
	files := bigSkillFiles()
	files["skills/huge/SKILL.md"] = "---\nname: huge\ndescription: Too big\n---\n"
	files["skills/huge/data.bin"] = strings.Repeat("zero", 64<<10)
	files["skills/huge/small/SKILL.md"] = "---\nname: small\ndescription: In the big one\n---\n"
	addr, _, _ := bigGitRepo(t, files)
	wrote := gitWatched(t)
	p, err := ProbeSkills(addr)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if len(p.Left) != 1 || p.Left[0].Path != "skills/huge" || p.Left[0].Size < 256<<10 {
		t.Errorf("left out %+v, want skills/huge", p.Left)
	}
	if got := strings.Join(skillPaths(p), " "); !strings.Contains(got, "skills/huge/small") || !strings.Contains(got, "skills/pdf") {
		t.Errorf("candidates %q", got)
	}
	if got := wrote(); strings.Contains(got, "data.bin") || !strings.Contains(got, "skills/huge/small/SKILL.md") {
		t.Errorf("git wrote\n%s", got)
	}

	// a folder kept whole, as a plugin's is
	src := Source{Kind: "git", Repo: addr, Path: "skills/huge"}
	tooBig.Lock()
	clear(tooBig.m)
	tooBig.Unlock()
	if _, _, err := fetchFolder(src, "skills/huge"); err == nil || !strings.Contains(err.Error(), "skills/huge in ") {
		t.Errorf("the folder: %v", err)
	}
	if strings.Contains(wrote(), "data.bin") {
		t.Error("the folder's big file was written")
	}
}

// A repository known to be too big is fetched without its files, whose
// sizes git then can't tell: the checkout is measured while it runs, and
// ends once it is far over the limit. Here a filter makes each file big,
// slowly, as one that git fetches for the checkout comes.
func TestGitCheckoutEndsFarOverTheLimit(t *testing.T) {
	sandbox(t)
	few(t, &checkoutLook, 20*time.Millisecond)
	files := bigSkillFiles()
	files["skills/pdf/.gitattributes"] = "*.slow filter=slow\n"
	const n = 40
	for i := range n {
		files[fmt.Sprintf("skills/pdf/%02d.slow", i)] = fmt.Sprint(i)
	}
	addr, _, _ := bigGitRepo(t, files)
	log := filepath.ToSlash(filepath.Join(t.TempDir(), "smudged"))
	cfg := os.Getenv("GIT_CONFIG_GLOBAL")
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	write(t, cfg, string(b)+"[filter \"slow\"]\n\tsmudge = \"PATH=/usr/bin:/bin:$PATH; echo x >> '"+log+"'; head -c 400000 /dev/zero; sleep 0.25\"\n")
	began := time.Now()
	_, err = ProbeSkills(addr)
	if err == nil || !strings.Contains(err.Error(), "come to over") {
		t.Errorf("probe: %v", err)
	}
	out, _ := os.ReadFile(log)
	if got := strings.Count(string(out), "x"); got < 2 || got == n {
		t.Errorf("git wrote %d of %d files, in %s", got, n, time.Since(began))
	}
	noDownloadsLeft(t)
}

// What a host's git answers is held, and so is what it says: only so much
// of it.
func TestGitAnswerIsBounded(t *testing.T) {
	sandbox(t)
	addr, bare, _ := bigGitRepo(t, bigSkillFiles())
	for i := range 40 {
		gitIn(t, bare, "tag", fmt.Sprintf("v0.0.%d", i))
	}
	if _, err := remoteTags(Source{Kind: "git", Repo: addr}); err != nil {
		t.Fatalf("tags: %v", err)
	}
	few(t, &gitSaysMost, 1000)
	if _, err := remoteTags(Source{Kind: "git", Repo: addr}); err == nil || !strings.Contains(err.Error(), "answered git with over") {
		t.Errorf("tags of a host that says too much: %v", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	script := filepath.Join(t.TempDir(), "git")
	write(t, script, "#!/bin/sh\ni=0\nwhile [ $i -lt 2000 ]; do echo 'remote: buy my hat, it is a very good hat' >&2; i=$((i+1)); done\necho \"fatal: couldn't find remote ref nowhere\" >&2\nexit 128\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	gitPath = func() string { return script }
	src := Source{Kind: "git", Repo: addr, Ref: "nowhere"}
	if _, err := gitRemoteHead(src); err == nil || !strings.Contains(err.Error(), "has no branch or tag nowhere") {
		t.Errorf("a host that talks: %v", err)
	}
}

// A tarball of too many files is too big, however small they are.
func TestTarballOfTooManyFiles(t *testing.T) {
	few(t, &maxFiles, 100)
	ball := func(n int) *bytes.Buffer {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		w := tar.NewWriter(z)
		for i := range n {
			if err := w.WriteHeader(&tar.Header{Name: fmt.Sprintf("r/d%d/", i), Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
				t.Fatal(err)
			}
		}
		w.Close()
		z.Close()
		return &b
	}
	if err := untar(ball(100), t.TempDir()); err != nil {
		t.Errorf("100 folders: %v", err)
	}
	if err := untar(ball(101), t.TempDir()); !errors.Is(err, errTooBig) {
		t.Errorf("101 folders: %v, want errTooBig", err)
	}
}
