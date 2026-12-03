package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/sessions"
)

// The router's skill takes the name the user gives it (qingnianxiaozhe
// on X: skills-hub). Renamed with the router on, every agent's entry by
// the old name goes and one by the new name is written: its SKILL.md's
// name, the paths it gives, Codex's skill stubs, Claude Code's command
// stubs and its Read rule all follow, nothing of magpie's is left under
// the old name, and a folder of the user's is left as it is. The name
// outlives a sync, the page reads it, and "" gives magpie-skills back.
func TestSkillRouterRenamed(t *testing.T) {
	h := sandbox(t)
	// the old name said anywhere but in the sandbox's own path, which can
	// hold it (a checkout called magpie-skillscan)
	saysOld := func(s string) bool {
		for _, p := range []string{realDir(h), h} {
			s = strings.ReplaceAll(s, p, "")
		}
		return strings.Contains(s, RouterSkill)
	}
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs. Use for any .pdf file")
	skill(t, filepath.Join(src, "xlsx"), "xlsx", "Edit spreadsheets")
	ok(t)(InstallSkills(src, []string{"pdf", "xlsx"}, []string{"claude", "codex", "gemini"}))
	folders := map[string]string{
		"claude": filepath.Join(h, ".claude", "skills"),
		"codex":  filepath.Join(h, ".codex", "skills"),
		"gemini": filepath.Join(h, ".gemini", "skills"),
	}
	mine := filepath.Join(folders["codex"], "notes")
	write(t, filepath.Join(mine, "SKILL.md"), "---\nname: notes\ndescription: mine\n---\n")
	settingsAt := filepath.Join(h, ".claude", "settings.json")
	write(t, settingsAt, `{"permissions":{"allow":["Read(//etc/hosts)"]}}`)
	ok(t)(SetSkillRouter(true))
	for id, dir := range folders {
		if !routerEntry(filepath.Join(dir, RouterSkill)) {
			t.Fatalf("%s: no %s before the rename", id, RouterSkill)
		}
	}

	ok(t)(SetSkillRouterName("skills-hub"))
	for id, dir := range folders {
		if _, err := os.Lstat(filepath.Join(dir, RouterSkill)); err == nil {
			t.Fatalf("%s: renamed, %s is still there", id, RouterSkill)
		}
		entry := filepath.Join(dir, "skills-hub")
		if !routerEntry(entry) {
			t.Fatalf("%s: renamed, no skills-hub of magpie's", id)
		}
		md := read(t, filepath.Join(entry, "SKILL.md"))
		if m := parseMeta([]byte(md)); m.Name != "skills-hub" {
			t.Fatalf("%s: front matter name %q", id, m.Name)
		}
		at := filepath.Join(realDir(dir), "skills-hub", ".skills", "pdf", "SKILL.md")
		if !strings.Contains(md, "`"+at+"`") || saysOld(md) {
			t.Fatalf("%s: the paths given aren't through skills-hub:\n%s", id, md)
		}
		if !strings.Contains(read(t, at), "Read PDFs") {
			t.Fatalf("%s: the path doesn't lead to pdf's SKILL.md", id)
		}
		// nothing of magpie's left by any other name than its stubs
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			if p := filepath.Join(dir, e.Name()); routerEntry(p) && e.Name() != "skills-hub" {
				t.Fatalf("%s: an entry of magpie's is left at %s", id, p)
			}
		}
	}
	// Codex's stub, to type a skill by, leads through the new name
	stub := read(t, filepath.Join(folders["codex"], "pdf", "SKILL.md"))
	if !strings.Contains(stub, filepath.Join("skills-hub", ".skills", "pdf")) || saysOld(stub) {
		t.Fatalf("codex's pdf stub:\n%s", stub)
	}
	// Claude Code's command stub too, and its Read rule
	cmd := read(t, filepath.Join(h, ".claude", "commands", "pdf.md"))
	if !strings.Contains(cmd, filepath.Join("skills-hub", ".skills", "pdf")) || saysOld(cmd) {
		t.Fatalf("claude's /pdf stub:\n%s", cmd)
	}
	cs := read(t, settingsAt)
	if !strings.Contains(cs, claudePath(filepath.Join(realDir(folders["claude"]), "skills-hub"))) || saysOld(cs) || !strings.Contains(cs, "Read(//etc/hosts)") {
		t.Fatalf("claude's settings:\n%s", cs)
	}
	if got := read(t, filepath.Join(mine, "SKILL.md")); !strings.Contains(got, "description: mine") {
		t.Fatalf("the user's own skill was touched: %q", got)
	}

	if got := loaded(t).SkillRouterName; got != "skills-hub" {
		t.Fatalf("library.json keeps %q", got)
	}
	if got := sessions.RouterName(); got != "skills-hub" {
		t.Fatalf("the Sessions page reads the router as %q", got)
	}
	v := routerView(t)
	if v.SkillRouterName != "skills-hub" || !v.SkillRouterNamed {
		t.Fatalf("the view: %q named %v", v.SkillRouterName, v.SkillRouterNamed)
	}
	if got := agentView(t, v, "claude").SkillRouter; got != "on" {
		t.Fatalf("claude's router: %q", got)
	}
	if r := ok(t)(Sync()); len(r.Changed) != 0 {
		t.Fatalf("a second sync changed %v", r.Changed)
	}
	if got := loaded(t).SkillRouterName; got != "skills-hub" {
		t.Fatalf("a sync gave the name back to magpie's: %q", got)
	}

	// off and on again under the user's name
	ok(t)(SetSkillRouter(false))
	for id, dir := range folders {
		if _, err := os.Lstat(filepath.Join(dir, "skills-hub")); err == nil {
			t.Fatalf("%s: router off, skills-hub stays", id)
		}
		if !ours(filepath.Join(dir, "pdf"), "pdf") {
			t.Fatalf("%s: router off, no link of pdf", id)
		}
	}
	if got := loaded(t).SkillRouterName; got != "skills-hub" {
		t.Fatalf("router off forgot the name: %q", got)
	}
	ok(t)(SetSkillRouter(true))
	if !routerEntry(filepath.Join(folders["claude"], "skills-hub")) {
		t.Fatal("on again, no skills-hub")
	}

	// "" is magpie-skills again, and nothing by the user's name is left
	ok(t)(SetSkillRouterName(""))
	for id, dir := range folders {
		if _, err := os.Lstat(filepath.Join(dir, "skills-hub")); err == nil {
			t.Fatalf("%s: back to the default, skills-hub stays", id)
		}
		if !routerEntry(filepath.Join(dir, RouterSkill)) {
			t.Fatalf("%s: back to the default, no %s", id, RouterSkill)
		}
	}
	if v := routerView(t); v.SkillRouterName != RouterSkill || v.SkillRouterNamed {
		t.Fatalf("the view: %q named %v", v.SkillRouterName, v.SkillRouterNamed)
	}
}

// A name that some agent can't take for a skill or its folder, or that a
// skill has already (the library's or one in an agent's own folder), is
// refused and the name stays as it was. magpie's own entry by that name,
// the router's before, is no skill of anyone's.
func TestSkillRouterNameRefused(t *testing.T) {
	h := sandbox(t)
	skill(t, filepath.Join(h, "src/pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(filepath.Join(h, "src"), []string{"pdf"}, []string{"claude", "codex"}))
	write(t, filepath.Join(h, ".codex", "skills", "hub", "SKILL.md"), "---\nname: hub\ndescription: mine\n---\n")
	ok(t)(SetSkillRouter(true))
	for _, n := range []string{
		"Skills-Hub", "skills_hub", "skills hub", "-hub", "hub-", "skills--hub", "skills/hub", "..", "技能",
		strings.Repeat("a", 65), "my-claude", "anthropic-hub", "con", "nul", "com1", "lpt9",
		"pdf", // the library's
		"hub", // codex's own
	} {
		if _, err := SetSkillRouterName(n); err == nil {
			t.Errorf("%q was taken", n)
		}
		if got := loaded(t).SkillRouterName; got != "" {
			t.Fatalf("after %q the name is %q", n, got)
		}
	}
	if !routerEntry(filepath.Join(h, ".claude", "skills", RouterSkill)) {
		t.Fatal("a refused name took the router's entry")
	}
	ok(t)(SetSkillRouterName(strings.Repeat("a", 64)))
	ok(t)(SetSkillRouterName("a1-b2"))
	ok(t)(SetSkillRouterName(" skills-hub "))
	if got := loaded(t).SkillRouterName; got != "skills-hub" {
		t.Fatalf("name %q", got)
	}
	// renamed while magpie's entry by a name is still on disk: that entry
	// is magpie's, not a skill in the way
	ok(t)(SetSkillRouterName(RouterSkill))
	if !routerEntry(filepath.Join(h, ".claude", "skills", RouterSkill)) {
		t.Fatal("named magpie-skills by hand, no entry")
	}
}

// Under the user's name, the page's reasons follow it: a library skill
// installed later by that name, or one of the user's own in an agent's
// folder, keeps the agent's links, and either is left as it is.
func TestSkillRouterRenamedTakenOrOwn(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"claude", "codex"}))
	ok(t)(SetSkillRouter(true))
	ok(t)(SetSkillRouterName("hub"))

	// one of the user's own by that name, made in codex's folder after
	own := filepath.Join(h, ".codex", "skills", "hub")
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(own, "SKILL.md"), "---\nname: hub\ndescription: mine\n---\n")
	ok(t)(Sync())
	if got := read(t, filepath.Join(own, "SKILL.md")); !strings.Contains(got, "description: mine") {
		t.Fatalf("the user's own hub was written over: %q", got)
	}
	if why := agentView(t, routerView(t), "codex").SkillRouter; why != routerOwn {
		t.Fatalf("codex: why %q", why)
	}
	if !ours(filepath.Join(h, ".codex", "skills", "pdf"), "pdf") {
		t.Fatal("codex, with a hub of its own, lost pdf's link")
	}

	// a library skill by that name
	skill(t, filepath.Join(src, "hub"), "hub", "A skill of the user's")
	ok(t)(InstallSkills(src, []string{"hub"}, []string{}))
	if why := agentView(t, routerView(t), "claude").SkillRouter; why != routerTaken {
		t.Fatalf("claude: why %q", why)
	}
	if _, err := os.Lstat(filepath.Join(h, ".claude", "skills", "hub")); err == nil {
		t.Fatal("the router's hub stays beside a library skill by that name")
	}
	if !ours(filepath.Join(h, ".claude", "skills", "pdf"), "pdf") {
		t.Fatal("claude, with the name taken, lost pdf's link")
	}
	if slices.ContainsFunc(routerView(t).FoundSkills, func(f FoundSkill) bool { return f.Name == "hub" && slices.Contains(f.Agents, "claude") }) {
		t.Fatal("magpie's entry is offered as a skill found in claude")
	}
}
