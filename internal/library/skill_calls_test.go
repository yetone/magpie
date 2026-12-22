package library

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// repoFiles is a testdata copy of a real repository's skills, by path in
// it, as fakeSkillRepo serves them.
func repoFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	root := filepath.Join("testdata", "skillcalls", dir)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(root, p)
		files[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// The two forms skills of a repository call each other in, from the real
// SKILL.md files (seeridia on X: mattpocock/skills' grill-me and
// grill-with-docs call grilling, and grill-with-docs domain-modeling),
// and the mentions that are no call: a router's list of /names, a
// handoff's "the skills the next agent should call the Skill tool for",
// a plan template's REQUIRED SUB-SKILL in a code block, another plugin's
// namespace.
func TestSkillCallsReadFromRealSkills(t *testing.T) {
	mp, sp := repoFiles(t, "mattpocock"), repoFiles(t, "superpowers")
	for _, c := range []struct {
		files map[string]string
		path  string
		ns    []string
		want  []string
	}{
		{mp, "skills/engineering/grill-with-docs/SKILL.md", nil, []string{"grilling", "domain-modeling"}},
		{mp, "skills/productivity/grill-me/SKILL.md", nil, []string{"grilling"}},
		{mp, "skills/engineering/retro/SKILL.md", nil, []string{"writing-for-agents"}},
		{mp, "skills/engineering/tdd/SKILL.md", nil, []string{"codebase-design"}},
		{mp, "skills/engineering/ask-matt/SKILL.md", nil, nil},
		{mp, "skills/productivity/handoff/SKILL.md", nil, nil},
		{mp, "skills/engineering/setup-matt-pocock-skills/SKILL.md", nil, nil},
		{mp, "skills/productivity/grilling/SKILL.md", nil, nil},
		{sp, "skills/writing-skills/SKILL.md", []string{"superpowers"}, []string{"test-driven-development"}},
		{sp, "skills/writing-plans/SKILL.md", []string{"superpowers"}, []string{"subagent-driven-development", "executing-plans"}},
		{sp, "skills/executing-plans/SKILL.md", []string{"superpowers"}, []string{"test-driven-development", "verification-before-completion"}},
		{sp, "skills/using-superpowers/SKILL.md", []string{"superpowers"}, nil},
		{sp, "skills/writing-skills/SKILL.md", []string{"another-plugin"}, nil},
	} {
		got := skillCalls([]byte(c.files[c.path]), c.ns)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s (%v): %q, want %q", c.path, c.ns, got, c.want)
		}
	}
}

func callNames(cs []CallView) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Name+"|"+c.Have+"|"+strings.Join(c.Lacks, ","))
	}
	return out
}

// Picked from the whole repository, grill-with-docs names grilling and
// domain-modeling for the picker to pick too, and a skill that calls
// nothing, or calls a name the repository hasn't, names none.
func TestProbeNamesTheSkillsACandidateCalls(t *testing.T) {
	sandbox(t)
	files := repoFiles(t, "mattpocock")
	delete(files, "skills/engineering/codebase-design/SKILL.md") // tdd calls it
	fakeSkillRepo(t, files)
	p, err := ProbeSkills("mattpocock/skills")
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string][]string{}
	for _, c := range p.Candidates {
		calls[c.Name] = c.Calls
	}
	if got := calls["grill-with-docs"]; !slices.Equal(got, []string{"skills/productivity/grilling", "skills/engineering/domain-modeling"}) {
		t.Errorf("grill-with-docs calls %q", got)
	}
	if got := calls["grill-me"]; !slices.Equal(got, []string{"skills/productivity/grilling"}) {
		t.Errorf("grill-me calls %q", got)
	}
	for _, n := range []string{"tdd", "ask-matt", "handoff", "grilling", "domain-modeling"} {
		if len(calls[n]) > 0 {
			t.Errorf("%s calls %q", n, calls[n])
		}
	}
}

// grill-with-docs added alone, from its own folder's link: the Library
// names the two skills it calls until they are added, adds them only when
// asked, for the agents it goes to, and names one again that an agent it
// goes to isn't given. Its SKILL.md edited to call neither names none.
func TestSkillAddedAloneNamesWhatItCalls(t *testing.T) {
	sandbox(t)
	fakeSkillRepo(t, repoFiles(t, "mattpocock"))
	ok(t)(InstallSkills("https://github.com/mattpocock/skills/tree/main/skills/engineering/grill-with-docs", []string{"skills/engineering/grill-with-docs"}, []string{"claude"}))
	l, _ := load()
	if len(l.Skills) != 1 {
		t.Fatalf("added more than was picked: %+v", l.Skills)
	}
	sv := skillView(t, "grill-with-docs")
	if got := callNames(sv.Calls); !slices.Equal(got, []string{"grilling||", "domain-modeling||"}) {
		t.Fatalf("calls: %q", got)
	}

	r := ok(t)(AddSkillCalls(context.Background(), "grill-with-docs"))
	slices.Sort(r.Installed)
	if !slices.Equal(r.Installed, []string{"domain-modeling", "grilling"}) {
		t.Errorf("installed %q", r.Installed)
	}
	l, _ = load()
	for _, n := range []string{"grilling", "domain-modeling"} {
		if s := l.skill(n); s == nil || !slices.Equal(s.Agents, []string{"claude"}) {
			t.Errorf("%s: %+v", n, s)
		}
	}
	if sv := skillView(t, "grill-with-docs"); len(sv.Calls) > 0 {
		t.Errorf("still calls %q", callNames(sv.Calls))
	}
	if _, err := AddSkillCalls(context.Background(), "grill-with-docs"); err == nil {
		t.Error("added again what the library has")
	}

	ok(t)(SkillAgents("grilling", []string{}))
	if got := callNames(skillView(t, "grill-with-docs").Calls); !slices.Equal(got, []string{"grilling|grilling|claude"}) {
		t.Errorf("grilling given to no agent: %q", got)
	}
	// grill-me, from the same repository and added before calls were
	// kept, finds grilling in the library all the same
	ok(t)(InstallSkills("mattpocock/skills", []string{"skills/productivity/grill-me"}, []string{"codex"}))
	if _, err := change(func(l *Library) error { l.skill("grill-me").Calls = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	if got := callNames(skillView(t, "grill-me").Calls); !slices.Equal(got, []string{"grilling|grilling|codex"}) {
		t.Errorf("grill-me: %q", got)
	}

	write(t, filepath.Join(skillDir("grill-with-docs"), "SKILL.md"), "---\nname: grill-with-docs\ndescription: Interview.\n---\n\nInterview the user.\n")
	if sv := skillView(t, "grill-with-docs"); len(sv.Calls) > 0 {
		t.Errorf("edited to call none, still calls %q", callNames(sv.Calls))
	}
}

// superpowers' skills name each other by its plugin's name; the Library
// takes that from the repository's .claude-plugin/plugin.json.
func TestProbeReadsAPluginsNamespacedCalls(t *testing.T) {
	sandbox(t)
	fakeSkillRepo(t, repoFiles(t, "superpowers"))
	p, err := ProbeSkills("someone/sp-fork")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(p.Candidates, func(c Candidate) bool { return c.Name == "writing-skills" })
	if i < 0 || !slices.Equal(p.Candidates[i].Calls, []string{"skills/test-driven-development"}) {
		t.Errorf("writing-skills: %+v", p.Candidates)
	}
}

// A sync carries what a skill calls: the other computer's page names
// grilling and domain-modeling for grill-with-docs as this one's does.
func TestCarryKeepsWhatASkillCalls(t *testing.T) {
	sandbox(t)
	fakeSkillRepo(t, repoFiles(t, "mattpocock"))
	ok(t)(InstallSkills("https://github.com/mattpocock/skills/tree/main/skills/engineering/grill-with-docs", []string{"skills/engineering/grill-with-docs"}, []string{"claude"}))
	b, err := Collect()
	if err != nil {
		t.Fatal(err)
	}
	var in Bundle
	json.Unmarshal([]byte(mustJSON(t, b)), &in)
	sandbox(t)
	ok(t)(Put(&in))
	if got := callNames(skillView(t, "grill-with-docs").Calls); !slices.Equal(got, []string{"grilling||", "domain-modeling||"}) {
		t.Errorf("after the sync: %q", got)
	}
}

// A clone of mattpocock/skills added from its folder on this computer
// (seeridia on X: "本地" too, not only installing from GitHub):
// grill-with-docs linked alone names grilling and domain-modeling, Add
// links them from that folder for the agents it goes to, and one linked
// that an agent isn't given is named again. One added before calls were
// kept takes them when added again; one gone from the folder since isn't
// offered.
func TestFolderSkillNamesWhatItCalls(t *testing.T) {
	h := sandbox(t)
	root := filepath.Join(h, "code", "skills")
	for p, b := range repoFiles(t, "mattpocock") {
		write(t, filepath.Join(root, filepath.FromSlash(p)), b)
	}
	ok(t)(InstallSkills(root, []string{"skills/engineering/grill-with-docs"}, []string{"claude"}))
	l, _ := load()
	if len(l.Skills) != 1 || l.Skills[0].Source.Kind != "folder" {
		t.Fatalf("added: %+v", l.Skills)
	}
	if got := callNames(skillView(t, "grill-with-docs").Calls); !slices.Equal(got, []string{"grilling||", "domain-modeling||"}) {
		t.Fatalf("calls: %q", got)
	}

	r := ok(t)(AddSkillCalls(context.Background(), "grill-with-docs"))
	slices.Sort(r.Installed)
	if !slices.Equal(r.Installed, []string{"domain-modeling", "grilling"}) {
		t.Errorf("installed %q", r.Installed)
	}
	l, _ = load()
	for n, p := range map[string]string{"grilling": "skills/productivity/grilling", "domain-modeling": "skills/engineering/domain-modeling"} {
		s := l.skill(n)
		if s == nil || s.Source.Kind != "folder" || realDir(s.Source.Dir) != realDir(filepath.Join(root, filepath.FromSlash(p))) || !slices.Equal(s.Agents, []string{"claude"}) {
			t.Errorf("%s: %+v", n, s)
		}
	}
	if sv := skillView(t, "grill-with-docs"); len(sv.Calls) > 0 {
		t.Errorf("still calls %q", callNames(sv.Calls))
	}

	ok(t)(SkillAgents("grilling", []string{}))
	if got := callNames(skillView(t, "grill-with-docs").Calls); !slices.Equal(got, []string{"grilling|grilling|claude"}) {
		t.Errorf("grilling given to no agent: %q", got)
	}

	// grill-me, linked before calls were kept: grilling, linked from the
	// same folder, is named all the same; with grilling out of the
	// library, added again, it keeps what it calls
	ok(t)(InstallSkills(root, []string{"skills/productivity/grill-me"}, []string{"codex"}))
	if _, err := change(func(l *Library) error { l.skill("grill-me").Calls = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	if got := callNames(skillView(t, "grill-me").Calls); !slices.Equal(got, []string{"grilling|grilling|codex"}) {
		t.Errorf("grill-me: %q", got)
	}
	ok(t)(RemoveSkills([]string{"grilling", "domain-modeling"}))
	if got := callNames(skillView(t, "grill-me").Calls); len(got) > 0 {
		t.Errorf("grill-me, nothing kept and grilling not in the library: %q", got)
	}
	ok(t)(InstallSkills(root, []string{"skills/productivity/grill-me"}, []string{"codex"}))
	if got := callNames(skillView(t, "grill-me").Calls); !slices.Equal(got, []string{"grilling||"}) {
		t.Errorf("grill-me added again: %q", got)
	}

	// grilling taken out of the folder: nothing to add from there
	if err := os.RemoveAll(filepath.Join(root, "skills", "productivity", "grilling")); err != nil {
		t.Fatal(err)
	}
	if got := callNames(skillView(t, "grill-with-docs").Calls); !slices.Equal(got, []string{"domain-modeling||"}) {
		t.Errorf("grilling gone from the folder: %q", got)
	}
}
