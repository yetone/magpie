package library

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
)

// gitToken is a token typed as an address's user name: letters and
// digits no id, port or hash in a test spells.
const gitToken = "ghp_0123456789abcdefSECRET"

// #8178: a token typed as the user name of an http(s) address has no
// password for gitSource to refuse it by. It is left out of the source,
// however it is typed; a password is still refused, and an SSH address
// keeps its user.
func TestGitSourceLeavesTheTypedTokenOut(t *testing.T) {
	for in, repo := range map[string]string{
		"https://" + gitToken + "@gitlab.example.com/team/skills.git":                    "https://gitlab.example.com/team/skills.git",
		"http://" + gitToken + "@10.0.0.5/team/skills":                                   "http://10.0.0.5/team/skills",
		"HTTPS://" + gitToken + "@gitlab.example.com/team/skills":                        "HTTPS://gitlab.example.com/team/skills",
		"https://" + gitToken + "@gitlab.example.com/team/skills/-/tree/main/skills/pdf": "https://gitlab.example.com/team/skills",
		gitToken + "@gitlab.example.com/team/skills":                                     "https://gitlab.example.com/team/skills",
		"https://me@bitbucket.org/team/skills.git":                                       "https://bitbucket.org/team/skills.git",
		"ssh://git@gitlab.example.com:2222/team/skills.git":                              "ssh://git@gitlab.example.com:2222/team/skills.git",
		"git@gitlab.example.com:team/skills.git":                                         "git@gitlab.example.com:team/skills.git",
	} {
		src, ok, err := gitSource(in)
		if !ok || err != nil {
			t.Errorf("%s: ok %v, %v", in, ok, err)
			continue
		}
		if src.Repo != repo {
			t.Errorf("%s: repository %q, want %q", in, src.Repo, repo)
		}
		if strings.Contains(src.String(), gitToken) {
			t.Errorf("%s: shown as %s", in, src.String())
		}
	}
	if _, ok, err := gitSource("https://me:" + gitToken + "@gitlab.example.com/team/skills.git"); !ok || err == nil || strings.Contains(err.Error(), gitToken) {
		t.Errorf("a password isn't refused, or the refusal names it: %v", err)
	}
}

// #8178: a skill and a plugin installed from an address with a token as
// its user name are fetched, checked and updated from the address without
// it, and the token is in nothing the library writes or carries. The
// token's address reaches a repository that isn't there, so a fetch that
// kept it fails rather than asking a real host.
func TestGitInstallLeavesTheTypedTokenOut(t *testing.T) {
	sandbox(t)
	skills, commitSkills := gitRepo(t, map[string]string{
		"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: PDFs\n---\nv1\n",
	})
	plugin, _ := gitRepo(t, map[string]string{
		".claude-plugin/plugin.json": `{"name":"acme","description":"Acme","version":"1.0.0"}`,
		"skills/tidy/SKILL.md":       "---\nname: tidy\ndescription: Tidies\n---\n",
	})
	const host = "https://git.example.com/team/"
	typed := func(repo string) string { return "https://" + gitToken + "@git.example.com/team/" + repo }
	write(t, os.Getenv("GIT_CONFIG_GLOBAL"), "[url \""+skills+"\"]\n\tinsteadOf = "+host+"skills.git\n"+
		"[url \""+plugin+"\"]\n\tinsteadOf = "+host+"acme.git\n"+
		"[url \"file:///nowhere-8178/\"]\n\tinsteadOf = https://"+gitToken+"@git.example.com/\n")

	if _, err := ProbeSkills(typed("skills.git")); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallSkills(typed("skills.git"), []string{"skills/pdf"}, []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProbePlugins(typed("acme.git")); err != nil {
		t.Fatal(err)
	}
	if res, err := InstallPlugins(typed("acme.git"), nil, []string{}); err != nil || len(res.Installed) != 1 {
		t.Fatalf("plugin: %+v %v", res, err)
	}
	l := mustLoad(t)
	if s := l.skill("pdf"); s == nil || s.Source == nil || s.Source.Repo != host+"skills.git" {
		t.Fatalf("skill installed as %+v", s)
	}
	if p := l.plugin("acme"); p == nil || p.Source != host+"acme.git" {
		t.Fatalf("plugin installed as %+v", p)
	}
	leftOut := func(when string) {
		t.Helper()
		if raw := read(t, path()); strings.Contains(raw, gitToken) {
			t.Errorf("%s: library.json keeps the token:\n%s", when, raw)
		}
		if b := mustJSON(t, must(Collect())); strings.Contains(b, gitToken) {
			t.Errorf("%s: a sync carries the token:\n%s", when, b)
		}
	}
	leftOut("installed")

	// a check and an update go to the address without it
	commitSkills(map[string]string{"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: PDFs\n---\nv2\n"})
	checks, err := CheckSkills()
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(checks, func(c SkillCheck) bool { return c.Name == "pdf" }); i < 0 || checks[i].Status != "update" {
		t.Fatalf("check: %+v", checks)
	}
	if _, err := UpdateSkill("pdf", false); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdatePlugin("acme"); err != nil {
		t.Fatal(err)
	}
	leftOut("updated")
}

// #8178: a host that wants a sign-in, given a token as the user name,
// never sees the token, and the error says it wasn't used without naming
// it.
func TestGitSignInLeavesTheTypedTokenOut(t *testing.T) {
	sandbox(t)
	gitRepo(t, map[string]string{"a/SKILL.md": "---\nname: a\n---\n"})
	var mu sync.Mutex
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sent = append(sent, r.Header.Get("Authorization")+" "+r.URL.String())
		mu.Unlock()
		w.Header().Set("WWW-Authenticate", `Basic realm="GitLab"`)
		w.WriteHeader(401)
	}))
	t.Cleanup(srv.Close)
	in := strings.Replace(srv.URL, "://", "://"+gitToken+"@", 1) + "/team/private-skills.git"
	_, err := ProbeSkills(in)
	if err == nil || !strings.Contains(err.Error(), "git couldn't sign in") || !strings.Contains(err.Error(), "isn't used or kept") {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), gitToken) {
		t.Errorf("the error names the token: %v", err)
	}
	if _, err := ProbePlugins(in); err == nil || strings.Contains(err.Error(), gitToken) {
		t.Errorf("a plugin's probe: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) == 0 {
		t.Fatal("git never asked the host")
	}
	for _, s := range sent {
		if strings.Contains(s, gitToken) {
			t.Errorf("the host was sent the token: %s", s)
		}
	}
}

// #8178: a library.json an older version wrote with a token in an
// address's user part is read without it, and written so on the next
// save; an SSH address keeps its user.
func TestOldLibraryTokensLeftOut(t *testing.T) {
	sandbox(t)
	typed := "https://" + gitToken + "@git.example.com/team/skills.git"
	const ssh = "ssh://git@git.example.com/team/other.git"
	old := &Library{
		Skills: []*Skill{
			{Name: "pdf", Source: &Source{Kind: "git", Repo: typed, Path: "skills/pdf"}, Agents: []string{}},
			{Name: "kept", From: typed, Agents: []string{}},
			{Name: "ssh", Source: &Source{Kind: "git", Repo: ssh}, Agents: []string{}},
		},
		Subagents:  []*Subagent{{Name: "rev", From: &Source{Kind: "git", Repo: typed, Path: "agents/rev.md"}, Agents: []string{}}},
		Plugins:    []*Plugin{{Name: "acme", Source: "https://" + gitToken + "@git.example.com/team/acme/-/tree/v1", Agents: []string{}}},
		SeenSkills: map[string][]string{repoKey(typed, ""): {"skills/pdf"}, repoKey("https://git.example.com/team/skills.git", ""): {"skills/b"}},
	}
	b, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path(), string(b))

	l := mustLoad(t)
	if s := l.skill("pdf").Source.Repo; s != "https://git.example.com/team/skills.git" {
		t.Errorf("skill source read as %s", s)
	}
	if s := l.skill("kept").From; s != "https://git.example.com/team/skills.git" {
		t.Errorf("skill grouped with %s", s)
	}
	if s := l.skill("ssh").Source.Repo; s != ssh {
		t.Errorf("an SSH address read as %s", s)
	}
	if p := l.plugin("acme").Source; p != "https://git.example.com/team/acme/-/tree/v1" {
		t.Errorf("plugin source read as %s", p)
	}
	if got := l.SeenSkills[repoKey("https://git.example.com/team/skills.git", "")]; len(got) != 2 || len(l.SeenSkills) != 1 {
		t.Errorf("seen skills read as %v", l.SeenSkills)
	}
	if c := mustJSON(t, must(Collect())); strings.Contains(c, gitToken) {
		t.Errorf("a sync carries the token:\n%s", c)
	}
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	if raw := read(t, path()); strings.Contains(raw, gitToken) || !strings.Contains(raw, ssh) {
		t.Errorf("library.json after a save:\n%s", raw)
	}
}
