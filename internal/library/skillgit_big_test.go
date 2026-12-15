package library

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// bigGitRepo is gitRepo's repository with files over a small maxFetch,
// beside what is wanted of it, and the bare repository's folder. The
// test's runs of magpie forget which repositories were found too big.
func bigGitRepo(t *testing.T, files map[string]string) (string, string, func(map[string]string)) {
	t.Helper()
	all := map[string]string{
		"app/big.bin": strings.Repeat("big app file ", 20<<10), // 260 KB
		"README.md":   "hi",
	}
	for p, b := range files {
		all[p] = b
	}
	addr, commit := gitRepo(t, all)
	bare := strings.TrimPrefix(addr, "file://")
	if runtime.GOOS == "windows" {
		bare = strings.TrimPrefix(bare, "/") // /C:/…
	}
	old := maxFetch
	maxFetch = 64 << 10
	forget := func() {
		tooBig.Lock()
		clear(tooBig.m)
		tooBig.Unlock()
	}
	forget()
	t.Cleanup(func() {
		maxFetch = old
		forget()
	})
	return addr, filepath.FromSlash(bare), commit
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command(realGit, append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// dropObject removes a file's object from the bare repository, so that a
// fetch that sends it fails: only one that leaves it out works.
func dropObject(t *testing.T, bare, rev string) {
	t.Helper()
	oid := gitIn(t, bare, "rev-parse", rev)
	if err := os.Remove(filepath.Join(bare, "objects", oid[:2], oid[2:])); err != nil {
		t.Fatalf("the object isn't loose: %v", err)
	}
}

func bigSkillFiles() map[string]string {
	return map[string]string{
		"skills/pdf/SKILL.md":          "---\nname: pdf\ndescription: PDFs\n---\nv1\n",
		"skills/pdf/notes.md":          "one",
		"skills/review/SKILL.md":       "---\nname: review\ndescription: Reviews\n---\n",
		"skills/we ird [1]/SKILL.md":   "---\nname: weird\ndescription: Named oddly\n---\n",
		"skills/we ird [1]/a b/c d.md": "kept",
		"skills/we ird [12]/other.md":  "not a skill",
	}
}

func skillPaths(p *Probe) []string {
	var out []string
	for _, c := range p.Candidates {
		out = append(out, c.Path)
	}
	slices.Sort(out)
	return out
}

// XYenon (Discord): a git repository over the 200 MB magpie fetches
// ("…li.git is 254 MB") installs its skills: only their folders are
// checked out, and once it is known to be too big, its other files
// aren't fetched again at all (a partial clone), for an install, a
// check or an update.
func TestGitSkillsFromATooBigRepository(t *testing.T) {
	sandbox(t)
	addr, bare, commit := bigGitRepo(t, bigSkillFiles())
	gitIn(t, bare, "config", "uploadpack.allowFilter", "true")

	p, err := ProbeSkills(addr)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if got, want := skillPaths(p), []string{"skills/pdf", "skills/review", "skills/we ird [1]"}; !slices.Equal(got, want) {
		t.Fatalf("candidates %q, want %q", got, want)
	}
	for _, gone := range []string{"app/big.bin", "README.md", "skills/we ird [12]/other.md"} {
		if _, err := os.Stat(filepath.Join(p.root, filepath.FromSlash(gone))); err == nil {
			t.Errorf("%s was checked out, though no skill has it", gone)
		}
	}
	if b, err := os.ReadFile(filepath.Join(p.root, "skills", "we ird [1]", "a b", "c d.md")); err != nil || string(b) != "kept" {
		t.Errorf("a file of a skill with an odd name: %q %v", b, err)
	}
	if !tooBig.has(Source{Kind: "git", Repo: addr}) {
		t.Fatal("the repository isn't remembered as too big")
	}
	ok(t)(InstallSkills(addr, []string{"skills/pdf"}, []string{"claude"}))
	if b, err := os.ReadFile(filepath.Join(skillDir("pdf"), "notes.md")); err != nil || string(b) != "one" {
		t.Fatalf("notes.md: %q %v", b, err)
	}

	// The host loses the big file: a fetch that asks for it fails, and
	// the check and the update fetch only the skill's files.
	commit(map[string]string{"skills/pdf/notes.md": "two"})
	dropObject(t, bare, "main:app/big.bin")
	checks, err := CheckSkills()
	if err != nil {
		t.Fatal(err)
	}
	if len(checks) != 1 || checks[0].Status != "update" || checks[0].Error != "" {
		t.Fatalf("check %+v", checks)
	}
	if _, err := UpdateSkill("pdf", false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(skillDir("pdf"), "notes.md")); string(b) != "two" {
		t.Fatalf("not updated: %q", b)
	}
	l, _ := load()
	if s := l.skill("pdf"); len(s.Commit) != 40 {
		t.Fatalf("the commit isn't kept: %+v", s)
	}
}

// A host that turns the filter away, or takes it and then won't hand out
// a file on its own (protocol v0 without allowAnySHA1InWant), still
// installs a too-big repository's skills: everything is fetched, and
// only the skills checked out.
func TestGitTooBigRepositoryWithoutPartialClone(t *testing.T) {
	for _, tc := range []struct {
		name   string
		filter bool
		global string
	}{
		{"no filter", false, ""},
		{"no lone files", true, "[protocol]\n\tversion = 0\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sandbox(t)
			addr, bare, _ := bigGitRepo(t, bigSkillFiles())
			if tc.filter {
				gitIn(t, bare, "config", "uploadpack.allowFilter", "true")
			}
			if tc.global != "" {
				write(t, os.Getenv("GIT_CONFIG_GLOBAL"), tc.global)
			}
			for range 2 { // whole, then as a repository known too big
				p, err := ProbeSkills(addr)
				if err != nil {
					t.Fatalf("probe: %v", err)
				}
				if got := skillPaths(p); len(got) != 3 {
					t.Fatalf("candidates %q", got)
				}
				if _, err := os.Stat(filepath.Join(p.root, "app", "big.bin")); err == nil {
					t.Fatal("the big file was checked out")
				}
				forgetProbes()
			}
			if !tooBig.has(Source{Kind: "git", Repo: addr}) {
				t.Fatal("the repository isn't remembered as too big")
			}
		})
	}
}

// A skill over the limit on its own is left out and named, and the
// others install, as from GitHub (#2062).
func TestGitTooBigSkillLeftOut(t *testing.T) {
	sandbox(t)
	files := bigSkillFiles()
	files["skills/huge/SKILL.md"] = "---\nname: huge\ndescription: Big\n---\n"
	files["skills/huge/data.bin"] = strings.Repeat("d", 100<<10)
	addr, _, _ := bigGitRepo(t, files)
	p, err := ProbeSkills(addr)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if got := skillPaths(p); slices.Contains(got, "skills/huge") || !slices.Contains(got, "skills/pdf") {
		t.Fatalf("candidates %q", got)
	}
	if len(p.Left) != 1 || p.Left[0].Path != "skills/huge" || p.Left[0].Size < 100<<10 {
		t.Fatalf("left out %+v", p.Left)
	}
}

// A plugin's or subagents' folder in a too-big git repository is checked
// out whole, more than its skills; the whole repository is refused,
// saying to give a folder's address.
func TestGitFolderOfATooBigRepository(t *testing.T) {
	sandbox(t)
	addr, bare, _ := bigGitRepo(t, map[string]string{
		"plugins/tool/.claude-plugin/plugin.json": `{"name": "tool"}`,
		"plugins/tool/commands/go.md":             "go",
		"plugins/tool/skills/s/SKILL.md":          "---\nname: s\ndescription: S\n---\n",
		"agents/reviewer.md":                      "---\nname: reviewer\ndescription: Reviews code\n---\nReview.\n",
	})
	gitIn(t, bare, "config", "uploadpack.allowFilter", "true")
	src := Source{Kind: "git", Repo: addr}
	for range 2 { // whole, then as a repository known too big
		dir, skillsOnly, err := fetchFolder(src, "plugins/tool")
		if err != nil || skillsOnly {
			t.Fatalf("plugin's folder: %v %v", skillsOnly, err)
		}
		for _, f := range []string{".claude-plugin/plugin.json", "commands/go.md", "skills/s/SKILL.md"} {
			if _, err := os.Stat(filepath.Join(dir, "plugins", "tool", filepath.FromSlash(f))); err != nil {
				t.Errorf("%s: %v", f, err)
			}
		}
		for _, f := range []string{"app/big.bin", "agents/reviewer.md"} {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
				t.Errorf("%s was checked out", f)
			}
		}
		os.RemoveAll(dir)
	}
	if _, _, err := fetchFolder(src, ""); err == nil || !strings.Contains(err.Error(), "folder in it") {
		t.Fatalf("the whole repository: %v", err)
	}
	p, err := ProbeSubagents(addr + "/-/tree/main/agents")
	if err != nil {
		t.Fatalf("subagents: %v", err)
	}
	if len(p.Candidates) != 1 || p.Candidates[0].Name != "reviewer" {
		t.Fatalf("subagents %+v", p.Candidates)
	}
}

func TestSparsePatternLiteral(t *testing.T) {
	for in, want := range map[string]string{
		".":                "/*",
		"skills/a":         "/skills/a",
		"s/we ird [1]":     `/s/we\ ird\ \[1]`,
		`a*b?c\d`:          `/a\*b\?c\\d`,
		"!x/#y ":           `/!x/#y\ `,
		"skills/line\nbad": "",
	} {
		if got, _ := sparsePattern(in); got != want {
			t.Errorf("sparsePattern(%q) = %q, want %q", in, got, want)
		}
	}
}
