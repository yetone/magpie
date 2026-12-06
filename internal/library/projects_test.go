package library

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func isLink(t *testing.T, p string) bool {
	t.Helper()
	fi, err := os.Lstat(p)
	return err == nil && linkEntry(fi)
}

func gone(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Errorf("%s is still there", p)
	}
}

// projectLib is a sandbox with a library skill pdf (from a folder) and a
// project folder in git with a .gitignore of the user's.
func projectLib(t *testing.T) (h, proj string) {
	h = sandbox(t)
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	skill(t, filepath.Join(src, "docx"), "docx", "Word")
	ok(t)(InstallSkills(src, []string{"pdf", "docx"}, nil))
	proj = filepath.Join(t.TempDir(), "app")
	write(t, filepath.Join(proj, ".gitignore"), "node_modules/\n")
	gitInit(t, proj)
	ok(t)(AddProject(proj))
	return h, proj
}

// gitInit makes dir a repository's top folder, as git init does.
func gitInit(t *testing.T, dir string) {
	t.Helper()
	write(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
}

// excluded is magpie's block in the repository's info/exclude for proj,
// and checks the project's own .gitignore is as the user wrote it.
func excluded(t *testing.T, proj string) string {
	t.Helper()
	if g := read(t, filepath.Join(proj, ".gitignore")); g != "node_modules/\n" {
		t.Errorf(".gitignore was changed: %q", g)
	}
	b, _ := os.ReadFile(filepath.Join(proj, ".git", "info", "exclude"))
	return string(b)
}

func TestProjectSkillsLinked(t *testing.T) {
	_, proj := projectLib(t)
	ok(t)(ProjectSkill(proj, "pdf", []string{"claude", "codex", "gemini"}))
	for _, e := range []string{".claude/skills/pdf", ".agents/skills/pdf"} {
		p := filepath.Join(proj, e)
		if !isLink(t, p) || !ours(p, "pdf") {
			t.Errorf("%s isn't a link to the library's", e)
		}
		if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil {
			t.Errorf("%s: %v", e, err)
		}
	}
	want := excludeBegin(proj) + "\n/.agents/skills/pdf\n/.claude/skills/pdf\n" + ignoreEnd + "\n"
	if g := excluded(t, proj); g != want {
		t.Errorf("info/exclude:\n%s", g)
	}
	v, _ := Read(nil)
	if len(v.Projects) != 1 || !slices.Equal(v.Projects[0].Skills["pdf"], []string{"claude", "codex", "gemini"}) {
		t.Errorf("projects: %+v", v.Projects)
	}

	// one agent of two sharing .agents/skills taken away: it stays for the other
	ok(t)(ProjectSkill(proj, "pdf", []string{"claude", "codex"}))
	if !isLink(t, filepath.Join(proj, ".agents/skills/pdf")) {
		t.Error(".agents/skills/pdf went while codex still has it")
	}
	ok(t)(ProjectSkill(proj, "pdf", []string{"codex"}))
	gone(t, filepath.Join(proj, ".claude/skills/pdf"))
	gone(t, filepath.Join(proj, ".claude")) // magpie made it, and it's empty
	if g := excluded(t, proj); strings.Contains(g, ".claude") || !strings.Contains(g, "/.agents/skills/pdf") {
		t.Errorf("info/exclude:\n%s", g)
	}

	// removing the project takes away all it placed, and its lines
	ok(t)(RemoveProject(proj, false))
	gone(t, filepath.Join(proj, ".agents"))
	if g := excluded(t, proj); g != "" {
		t.Errorf("info/exclude after: %q", g)
	}
	if v, _ := Read(nil); len(v.Projects) != 0 {
		t.Errorf("projects: %+v", v.Projects)
	}
}

// A project's card picks some of the library's skills in one write
// (POM_JUMPING on X): only those go in, and the skills the project had
// keep their agents; a name the library doesn't have changes nothing.
func TestProjectSkillsPickSome(t *testing.T) {
	h, proj := projectLib(t)
	skill(t, filepath.Join(h, "src", "xlsx"), "xlsx", "Sheets")
	ok(t)(InstallSkills(filepath.Join(h, "src"), []string{"xlsx"}, nil))
	ok(t)(ProjectSkill(proj, "pdf", []string{"codex"}))

	ok(t)(ProjectSkills(proj, []string{"docx"}, []string{"claude", "codex"}))
	v, _ := Read(nil)
	if got := v.Projects[0].Skills; len(got) != 2 || !slices.Equal(got["pdf"], []string{"codex"}) || !slices.Equal(got["docx"], []string{"claude", "codex"}) {
		t.Errorf("skills: %+v", got)
	}
	for _, e := range []string{".claude/skills/docx", ".agents/skills/docx", ".agents/skills/pdf"} {
		if !isLink(t, filepath.Join(proj, e)) {
			t.Errorf("%s isn't placed", e)
		}
	}
	for _, e := range []string{".claude/skills/pdf", ".claude/skills/xlsx", ".agents/skills/xlsx"} {
		gone(t, filepath.Join(proj, e))
	}

	if _, err := ProjectSkills(proj, []string{"xlsx", "nope"}, []string{"claude"}); err == nil {
		t.Error("a skill the library hasn't was taken")
	}
	gone(t, filepath.Join(proj, ".claude/skills/xlsx"))

	ok(t)(ProjectSkills(proj, []string{"docx"}, nil))
	v, _ = Read(nil)
	if got := v.Projects[0].Skills; len(got) != 1 || !slices.Equal(got["pdf"], []string{"codex"}) {
		t.Errorf("skills after: %+v", got)
	}
	gone(t, filepath.Join(proj, ".claude/skills/docx"))
	gone(t, filepath.Join(proj, ".agents/skills/docx"))
}

// Nothing of magpie's goes into the project's git (WhyULose0 on X): the
// lines an earlier magpie wrote in its .gitignore come out, and what it
// places is listed in the repository's info/exclude, which git never
// commits, git's and the user's lines there kept.
func TestProjectKeptOutOfGitByExclude(t *testing.T) {
	_, proj := projectLib(t)
	old := "node_modules/\n\n" + ignoreBegin + "\n/.claude/skills/pdf\n" + ignoreEnd + "\n"
	write(t, filepath.Join(proj, ".gitignore"), old)
	write(t, filepath.Join(proj, ".git", "info", "exclude"), "# git ls-files --others --exclude-from=.git/info/exclude\n*.swp\n")
	ok(t)(ProjectSkill(proj, "docx", []string{"claude"}))
	if g := excluded(t, proj); g != "# git ls-files --others --exclude-from=.git/info/exclude\n*.swp\n\n"+excludeBegin(proj)+"\n/.claude/skills/docx\n"+ignoreEnd+"\n" {
		t.Errorf("info/exclude: %q", g)
	}
	ok(t)(ProjectSkill(proj, "docx", nil))
	if g := excluded(t, proj); g != "# git ls-files --others --exclude-from=.git/info/exclude\n*.swp\n" {
		t.Errorf("info/exclude after: %q", g)
	}
	gone(t, filepath.Join(proj, ".claude/skills/docx"))

	// a .gitignore magpie made and nothing else is in goes
	ok(t)(change(func(l *Library) error { l.project(proj).Gitignore = true; return nil }))
	write(t, filepath.Join(proj, ".gitignore"), ignoreBegin+"\n/.claude/skills/pdf\n"+ignoreEnd+"\n")
	ok(t)(ProjectSkill(proj, "docx", []string{"claude"}))
	gone(t, filepath.Join(proj, ".gitignore"))
}

func TestProjectSyncPreservesUserIgnoreFiles(t *testing.T) {
	_, proj := projectLib(t)
	for name, text := range map[string]string{
		".gitignore":                             "build/\r\nmanaged_components/",
		filepath.Join(".git", "info", "exclude"): "*.swp\n\n",
	} {
		file := filepath.Join(proj, name)
		write(t, file, text)
		before, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		ok(t)(Sync())
		if got := read(t, file); got != text {
			t.Errorf("sync rewrote %s: got %q, want %q", name, got, text)
		}
		after, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(before, after) {
			t.Errorf("sync replaced %s", name)
		}
	}
}

func TestProjectSyncRemovesOnlyCompleteIgnoreBlocks(t *testing.T) {
	_, proj := projectLib(t)
	ignore := filepath.Join(proj, ".gitignore")
	exclude := filepath.Join(proj, ".git", "info", "exclude")
	for _, tc := range []struct{ file, input, want string }{
		{ignore, "build/\r\n\r\n" + ignoreBegin + "\r\n/.claude/skills/pdf\r\n" + ignoreEnd + "\r\n*.tmp", "build/\r\n*.tmp"},
		{ignore, "build/\n\n" + ignoreBegin + "\n*.tmp", "build/\n\n" + ignoreBegin + "\n*.tmp"},
		{exclude, "*.swp\r\n\n\n" + excludeBegin(proj) + "\n/.claude/skills/pdf\n" + ignoreEnd, "*.swp\r\n\n"},
	} {
		write(t, tc.file, tc.input)
		ok(t)(Sync())
		if got := read(t, tc.file); got != tc.want {
			t.Errorf("%s: got %q, want %q", filepath.Base(tc.file), got, tc.want)
		}
	}
}

func TestProjectExcludeKeepsUserLineEndingsAfterSkillRemoval(t *testing.T) {
	_, proj := projectLib(t)
	file := filepath.Join(proj, ".git", "info", "exclude")
	const original = "# user entries\r\n*.bak\n*.swp"
	write(t, file, original)
	ok(t)(ProjectSkill(proj, "docx", []string{"claude"}))
	want := original + "\r\n\r\n" + excludeBegin(proj) + "\r\n/.claude/skills/docx\r\n" + ignoreEnd + "\r\n"
	if got := read(t, file); got != want {
		t.Fatalf("after adding a skill: got %q, want %q", got, want)
	}
	ok(t)(Sync())
	if got := read(t, file); got != want {
		t.Errorf("after syncing again: got %q, want %q", got, want)
	}
	ok(t)(ProjectSkill(proj, "docx", nil))
	if got, remaining := read(t, file), original+"\r\n"; got != remaining {
		t.Errorf("after removing a skill: got %q, want %q", got, remaining)
	}
}

// A folder outside git gets no ignore file at all; made a repository
// later, its entries go into the new info/exclude on the next round.
func TestProjectOutsideGit(t *testing.T) {
	_, proj := projectLib(t)
	os.RemoveAll(filepath.Join(proj, ".git"))
	ok(t)(ProjectSkill(proj, "docx", []string{"claude"}))
	if g := read(t, filepath.Join(proj, ".gitignore")); g != "node_modules/\n" {
		t.Errorf(".gitignore: %q", g)
	}
	l, _ := load()
	if l.treesChanged() {
		t.Error("a folder outside git is synced again every round")
	}
	gitInit(t, proj)
	if l, _ = load(); !l.treesChanged() {
		t.Fatal("a folder made a repository isn't synced again")
	}
	keepProjectTrees()
	if g := excluded(t, proj); !strings.Contains(g, "/.claude/skills/docx\n") {
		t.Errorf("info/exclude: %q", g)
	}
	if l, _ = load(); l.treesChanged() {
		t.Error("synced again with nothing changed")
	}
}

func TestProjectSkillsCopied(t *testing.T) {
	h, proj := projectLib(t)
	ok(t)(ProjectCopy(proj, true))
	ok(t)(ProjectSkill(proj, "pdf", []string{"claude"}))
	p := filepath.Join(proj, ".claude/skills/pdf")
	if isLink(t, p) || !ours(p, "pdf") {
		t.Fatal("not magpie's copy")
	}
	if s := read(t, filepath.Join(p, "scripts/run.sh")); s != "echo hi\n" {
		t.Errorf("run.sh: %q", s)
	}
	// the library's changes: the next change to the library copies it again
	write(t, filepath.Join(h, "src/pdf/SKILL.md"), "---\nname: pdf\ndescription: Changed\n---\n")
	ok(t)(Sync())
	if !strings.Contains(read(t, filepath.Join(p, "SKILL.md")), "Changed") {
		t.Error("the copy wasn't made again")
	}
	// back to links: the copy becomes a link
	// (not on Windows, where a copy as fresh as the library's stands for one)
	ok(t)(ProjectCopy(proj, false))
	if runtime.GOOS != "windows" && !isLink(t, p) {
		t.Error("still a copy")
	}
}

func TestProjectSkillScanErrorPreservesCopy(t *testing.T) {
	h, proj := projectLib(t)
	ok(t)(ProjectCopy(proj, true))
	ok(t)(ProjectSkill(proj, "pdf", []string{"claude"}))
	p := filepath.Join(proj, ".claude/skills/pdf")
	// Copies from before marks kept hashes must reject incomplete scans too.
	write(t, filepath.Join(p, marker), "copied from "+skillDir("pdf")+"\n")
	write(t, filepath.Join(p, "scripts/run.sh"), "echo mine\n")
	write(t, filepath.Join(h, "src/pdf/scripts/run.sh"), "echo library update\n")
	blocked := filepath.Join(p, "scripts")
	blockSkillSubtree(t, proj, blocked)
	r, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 1 || r.Problems[0].Agent != proj || !strings.Contains(r.Problems[0].Error, blocked) {
		t.Fatalf("unreadable project copy wasn't reported: %+v", r.Problems)
	}
	if err := os.Chmod(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(p, "scripts/run.sh")); got != "echo mine\n" {
		t.Fatalf("unreadable project copy's edit was replaced: %q", got)
	}
}

func TestProjectRefusesForeignFolder(t *testing.T) {
	_, proj := projectLib(t)
	skill(t, filepath.Join(proj, ".claude/skills/pdf"), "pdf", "The project's own")
	r, err := ProjectSkill(proj, "pdf", []string{"claude", "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 1 || r.Problems[0].Agent != proj || !strings.Contains(r.Problems[0].Error, "isn't magpie's") {
		t.Fatalf("problems: %+v", r.Problems)
	}
	if !strings.Contains(read(t, filepath.Join(proj, ".claude/skills/pdf/SKILL.md")), "The project's own") {
		t.Error("the project's own was overwritten")
	}
	if !isLink(t, filepath.Join(proj, ".agents/skills/pdf")) {
		t.Error("codex's went with it")
	}
	if g := excluded(t, proj); strings.Contains(g, ".claude/skills/pdf") {
		t.Errorf("the project's own is in info/exclude:\n%s", g)
	}
	// removing the project leaves the folder that isn't magpie's
	ok(t)(ProjectSkill(proj, "pdf", nil))
	ok(t)(RemoveProject(proj, false))
	if _, err := os.Stat(filepath.Join(proj, ".claude/skills/pdf/SKILL.md")); err != nil {
		t.Error("the project's own went")
	}
}

func TestProjectRefusesHomeAndUnknownAgents(t *testing.T) {
	h, proj := projectLib(t)
	if _, err := AddProject(h); err == nil {
		t.Error("home added as a project")
	}
	if _, err := AddProject(proj); err == nil {
		t.Error("added twice")
	}
	if _, err := ProjectSkill(proj, "pdf", []string{"crush"}); err == nil {
		t.Error("crush given a project skill")
	}
}

// A folder whose skills folder or MCP file is, links followed, an
// agent's own for every project is refused, and says which (notGlobal).
func TestProjectRefusesAnAgentsOwnFolders(t *testing.T) {
	sandbox(t)
	var skills, mcp *Target
	for _, tg := range everyTarget() {
		if skills == nil && tg.Skills != "" {
			skills = tg
		}
		if mcp == nil && tg.MCP != nil && tg.MCP.Path != "" {
			mcp = tg
		}
	}
	if skills == nil || mcp == nil {
		t.Fatal("no agent with a skills folder and one with an MCP file")
	}
	if err := os.MkdirAll(skills.Skills, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(filepath.Join(p, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := dirLink(skills.Skills, filepath.Join(p, ".claude/skills")); err != nil {
		t.Fatal(err)
	}
	_, err := AddProject(p)
	if err == nil || !strings.Contains(err.Error(), ".claude/skills in there is "+skills.Agent.Name+"'s own skills folder") {
		t.Fatalf("a project whose .claude/skills is %s's: %v", skills.Agent.ID, err)
	}

	write(t, mcp.MCP.Path, "{}")
	q := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(q, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(mcp.MCP.Path, filepath.Join(q, ".mcp.json")); err != nil {
		t.Skipf("a file link: %v", err)
	}
	_, err = AddProject(q)
	if err == nil || !strings.Contains(err.Error(), ".mcp.json in there is "+mcp.Agent.Name+"'s own MCP file") {
		t.Fatalf("a project whose .mcp.json is %s's: %v", mcp.Agent.ID, err)
	}
}

func TestRemoveSkillLeavesProjects(t *testing.T) {
	_, proj := projectLib(t)
	ok(t)(ProjectSkill(proj, "pdf", []string{"claude"}))
	ok(t)(RemoveSkill("pdf"))
	gone(t, filepath.Join(proj, ".claude/skills/pdf"))
	if v, _ := Read(nil); len(v.Projects[0].Skills) != 0 {
		t.Errorf("skills: %+v", v.Projects[0].Skills)
	}
}

func TestUpdateSkillRefreshesProjects(t *testing.T) {
	sandbox(t)
	version := "one"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(tarball(t, map[string]string{
			"skills/pdf/SKILL.md":  "---\nname: pdf\ndescription: PDFs " + version + "\n---\n",
			"skills/docx/SKILL.md": "---\nname: docx\ndescription: Word " + version + "\n---\n",
		}))
	}))
	defer srv.Close()
	old := tarballURL
	tarballURL = func(repo, ref string) string { return srv.URL + "/" + repo + "/" + ref }
	defer func() { tarballURL = old }()

	ok(t)(InstallSkills("owner/repo", []string{"skills/pdf", "skills/docx"}, nil))
	linked, copied := filepath.Join(t.TempDir(), "linked"), filepath.Join(t.TempDir(), "copied")
	os.MkdirAll(linked, 0o755)
	os.MkdirAll(copied, 0o755)
	ok(t)(AddProject(linked))
	ok(t)(AddProject(copied))
	ok(t)(ProjectCopy(copied, true))
	for _, p := range []string{linked, copied} {
		ok(t)(ProjectSkill(p, "pdf", []string{"claude"}))
		ok(t)(ProjectSkill(p, "docx", []string{"codex"}))
	}
	version = "two"
	ok(t)(UpdateSkill("pdf", false))
	ok(t)(UpdateSomeSkills([]string{"docx"}))
	for _, p := range []string{linked, copied} {
		for _, e := range []string{".claude/skills/pdf", ".agents/skills/docx"} {
			if s := read(t, filepath.Join(p, e, "SKILL.md")); !strings.Contains(s, " two") {
				t.Errorf("%s/%s after the update: %q", filepath.Base(p), e, s)
			}
		}
	}
	if !isLink(t, filepath.Join(linked, ".claude/skills/pdf")) || isLink(t, filepath.Join(copied, ".claude/skills/pdf")) {
		t.Error("links and copies changed places")
	}
	version = "three"
	ok(t)(UpdateSkills())
	if s := read(t, filepath.Join(copied, ".agents/skills/docx/SKILL.md")); !strings.Contains(s, "three") {
		t.Errorf("copy after update all: %q", s)
	}
}

func TestRemoveSkillWhoseFolderIsGone(t *testing.T) {
	projectLib(t)
	if err := os.RemoveAll(skillDir("pdf")); err != nil {
		t.Fatal(err)
	}
	ok(t)(RemoveSkill("pdf"))
	if v, _ := Read(nil); slices.ContainsFunc(v.Skills, func(s SkillView) bool { return s.Name == "pdf" }) {
		t.Error("pdf still listed")
	}
}

// #3510: a project whose folder was deleted outside magpie comes off the
// list when it's removed: there's nothing of magpie's on disk to take
// back, so the records of what it placed go with the entry, and the
// removal says nothing failed. keep takes a gone project off the list as
// it always did (#514).
func TestRemoveProjectWhoseFolderIsGone(t *testing.T) {
	_, proj := projectLib(t)
	ok(t)(ProjectSkill(proj, "pdf", []string{"claude", "codex"}))
	if v, _ := Read(nil); len(v.Projects) != 1 || len(v.Projects[0].Placed) == 0 {
		t.Fatalf("projects: %+v", v.Projects)
	}
	if err := os.RemoveAll(proj); err != nil {
		t.Fatal(err)
	}
	r, err := RemoveProject(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 0 {
		t.Errorf("the removal said: %+v", r.Problems)
	}
	if v, _ := Read(nil); len(v.Projects) != 0 {
		t.Errorf("projects: %+v", v.Projects)
	}
	if v, _ := Read(nil); len(v.Skills) != 2 {
		t.Errorf("skills: %+v", v.Skills)
	}

	_, proj = projectLib(t)
	ok(t)(ProjectSkill(proj, "docx", []string{"claude"}))
	if err := os.RemoveAll(proj); err != nil {
		t.Fatal(err)
	}
	ok(t)(RemoveProject(proj, true))
	if v, _ := Read(nil); len(v.Projects) != 0 {
		t.Errorf("kept projects: %+v", v.Projects)
	}
}

// A project folder that can't be looked at isn't known to be gone (#3510):
// removing it without keep leaves its records of what magpie placed, so
// they can still be taken back once the folder answers again.
func TestRemoveProjectWhoseFolderCantBeRead(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a folder's permissions don't hide it here")
	}
	_, proj := projectLib(t)
	ok(t)(ProjectSkill(proj, "pdf", []string{"claude"}))
	parent := filepath.Dir(proj)
	if err := os.Chmod(parent, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(parent, 0o755) })
	if _, err := os.Stat(proj); err == nil || os.IsNotExist(err) {
		t.Fatalf("stat of the hidden folder = %v, want a permission error", err)
	}
	if _, err := RemoveProject(proj, false); err != nil {
		t.Fatal(err)
	}
	if v, _ := Read(nil); len(v.Projects) != 1 || len(v.Projects[0].Placed) == 0 {
		t.Errorf("projects: %+v", v.Projects)
	}
}
