package library

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/agent"
)

// routerView is the page's view, failing the test on an error.
func routerView(t *testing.T) *View {
	t.Helper()
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func agentView(t *testing.T, v *View, id string) AgentView {
	t.Helper()
	for _, a := range v.Agents {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no agent %s", id)
	return AgentView{}
}

// With the skill router on, Claude Code's skills folder has one skill,
// magpie-skills, in place of a link of each skill ticked for it: its
// SKILL.md lists each with its description and a path, through the
// agent's own folder, that leads to the skill's SKILL.md. A skill kept
// direct, or one only for the user to type, keeps its link; off, every
// link is back and the router's entry and folder are gone.
func TestSkillRouter(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs. Use for any .pdf file")
	skill(t, filepath.Join(src, "xlsx"), "xlsx", "Edit spreadsheets")
	write(t, filepath.Join(src, "deploy/SKILL.md"), "---\nname: deploy\ndescription: Ship it\ndisable-model-invocation: true\n---\n")
	ok(t)(InstallSkills(src, []string{"pdf", "xlsx", "deploy"}, []string{"claude"}))
	dir := filepath.Join(h, ".claude", "skills")
	entry := filepath.Join(dir, RouterSkill)
	for _, n := range []string{"pdf", "xlsx", "deploy"} {
		if !ours(filepath.Join(dir, n), n) {
			t.Fatalf("router off: claude has no link of %s", n)
		}
	}
	if _, err := os.Lstat(entry); err == nil {
		t.Fatal("router off, yet magpie-skills is there")
	}

	settingsAt := filepath.Join(h, ".claude", "settings.json")
	mineRule := "Read(//etc/hosts)"
	write(t, settingsAt, `{"model":"opus","permissions":{"allow":["`+mineRule+`"]}}`)
	ok(t)(SetSkillRouter(true))
	// Claude Code reads a listed skill without asking: a rule for the
	// entry, and one for the folder each link leads to (here the folders
	// the skills were installed from)
	allow := func() []string {
		var doc struct {
			Model       string
			Permissions *struct{ Allow []string }
		}
		if err := json.Unmarshal([]byte(read(t, settingsAt)), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Model != "opus" {
			t.Fatalf("the user's model went: %s", read(t, settingsAt))
		}
		if doc.Permissions == nil {
			return nil
		}
		return doc.Permissions.Allow
	}
	wantRules := []string{
		mineRule,
		"Read(/" + claudePath(filepath.Join(realDir(dir), RouterSkill)) + "/**)",
		"Read(/" + claudePath(realDir(filepath.Join(src, "pdf"))) + "/**)",
		"Read(/" + claudePath(realDir(filepath.Join(src, "xlsx"))) + "/**)",
	}
	if got := allow(); !slices.Equal(got, wantRules) {
		t.Fatalf("permissions.allow: %q, want %q", got, wantRules)
	}
	for _, n := range []string{"pdf", "xlsx"} {
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil {
			t.Fatalf("router on: claude still has its own %s", n)
		}
	}
	if !ours(filepath.Join(dir, "deploy"), "deploy") {
		t.Fatal("a skill only for the user to type lost its link")
	}
	if !routerOurs(entry) {
		t.Fatal("no magpie-skills entry of magpie's")
	}
	md := read(t, filepath.Join(entry, "SKILL.md"))
	m := parseMeta([]byte(md))
	if m.Name != RouterSkill || m.Description == "" || descLen(m.Description) > routerDescMax {
		t.Fatalf("front matter: %+v", m)
	}
	if strings.Contains(md, "## deploy") || !strings.Contains(md, "## pdf") || !strings.Contains(md, "## xlsx") {
		t.Fatalf("listed:\n%s", md)
	}
	// the path given leads to the skill, through the agent's own folder
	at := filepath.Join(realDir(dir), RouterSkill, ".skills", "pdf", "SKILL.md")
	if !strings.Contains(md, "`"+at+"`") {
		t.Fatalf("no path %s in:\n%s", at, md)
	}
	if got := read(t, at); !strings.Contains(got, "Read PDFs") {
		t.Fatalf("the path doesn't lead to pdf's SKILL.md: %q", got)
	}
	if !strings.Contains(md, "Read PDFs. Use for any .pdf file") {
		t.Fatalf("pdf's description isn't given whole in the body:\n%s", md)
	}
	if a := loaded(t).Applied["claude"]; a == nil || !a.Router || slices.Contains(a.Skills, "pdf") {
		t.Fatalf("applied: %+v", a)
	}
	v := routerView(t)
	if !v.SkillRouter || agentView(t, v, "claude").SkillRouter != "on" {
		t.Fatalf("view: %v %q", v.SkillRouter, agentView(t, v, "claude").SkillRouter)
	}
	// magpie's own entry isn't a skill of the agent's to bring in
	if slices.ContainsFunc(v.FoundSkills, func(f FoundSkill) bool { return f.Name == RouterSkill }) {
		t.Fatal("magpie-skills is offered as a skill found in an agent")
	}
	// a sync that changes nothing writes nothing
	if r := ok(t)(Sync()); slices.Contains(r.Changed, "claude") {
		t.Fatalf("a second sync changed claude: %+v", r.Changed)
	}

	// xlsx kept direct: its link again, and out of the list; carried
	ok(t)(SkillRouterHow("xlsx", true))
	if !ours(filepath.Join(dir, "xlsx"), "xlsx") {
		t.Fatal("direct, xlsx has no link")
	}
	if md := read(t, filepath.Join(entry, "SKILL.md")); strings.Contains(md, "## xlsx") {
		t.Fatalf("direct, xlsx is still listed:\n%s", md)
	}
	if _, err := os.Lstat(filepath.Join(entry, ".skills", "xlsx")); err == nil {
		t.Fatal("direct, xlsx's link in the router stays")
	}
	b := carry(t)
	for _, s := range b.Skills {
		if s.Name == "xlsx" && s.Router != SkillDirect {
			t.Fatalf("a sync doesn't carry xlsx's direct: %+v", s.Router)
		}
	}

	// off: every link back, the entry and its folder gone
	ok(t)(SetSkillRouter(false))
	for _, n := range []string{"pdf", "xlsx", "deploy"} {
		if !ours(filepath.Join(dir, n), n) {
			t.Fatalf("router off again: claude has no link of %s", n)
		}
	}
	if _, err := os.Lstat(entry); err == nil {
		t.Fatal("router off, magpie-skills stays")
	}
	if _, err := os.Stat(routerDir(dir)); err == nil {
		t.Fatal("router off, its folder stays")
	}
	if a := loaded(t).Applied["claude"]; a == nil || a.Router || len(a.RouterRules) != 0 {
		t.Fatalf("applied after off: %+v", a)
	}
	if got := allow(); !slices.Equal(got, []string{mineRule}) {
		t.Fatalf("router off, permissions.allow: %q", got)
	}
}

// A skill the router lists is still in Codex's $ picker (yuushabu_buyinn
// on X: "skill routing means I can't use / to pick a skill"; Claude
// Code's are commands, TestSkillRouterKeepsSlashCommands): its folder
// gets a stub by the skill's name, which Codex offers to type and keeps
// out of the model's prompt (allow_implicit_invocation off; Pi and Droid
// read disable-model-invocation), and which sends it to the skill's own
// SKILL.md. Gemini CLI, which has neither, gets no stub, nor does Claude
// Code's skills folder, which Crush and others read; a skill kept direct,
// or the router off, has its link where the stub was.
func TestSkillRouterSlash(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs. Use for any .pdf file")
	write(t, filepath.Join(src, "xlsx/SKILL.md"), "---\nname: xlsx\ndescription: Edit spreadsheets\nargument-hint: <file>\n---\n")
	write(t, filepath.Join(src, "lint/SKILL.md"), "---\nname: lint\ndescription: Model only\nuser-invocable: false\n---\n")
	ok(t)(InstallSkills(src, []string{"pdf", "xlsx", "lint"}, []string{"claude", "codex", "gemini"}))
	ok(t)(SetSkillRouter(true))
	folders := map[string]string{
		"claude": filepath.Join(h, ".claude", "skills"),
		"codex":  filepath.Join(h, ".codex", "skills"),
		"gemini": filepath.Join(h, ".gemini", "skills"),
	}
	for _, id := range []string{"codex"} {
		dir := folders[id]
		for _, n := range []string{"pdf", "xlsx"} {
			p := filepath.Join(dir, n)
			if !stubOf(p) {
				t.Fatalf("%s: no stub of %s to type it by", id, n)
			}
			md := read(t, filepath.Join(p, "SKILL.md"))
			m := parseMeta([]byte(md))
			if m.Name != n || !m.Manual || m.Description == "" {
				t.Fatalf("%s: %s's stub front matter: %+v\n%s", id, n, m, md)
			}
			at := filepath.Join(realDir(dir), RouterSkill, ".skills", n, "SKILL.md")
			if !strings.Contains(md, "`"+at+"`") {
				t.Fatalf("%s: %s's stub doesn't send the agent to %s:\n%s", id, n, at, md)
			}
			if got := read(t, at); !strings.Contains(got, "name: "+n) {
				t.Fatalf("%s: the stub's path doesn't lead to %s: %q", id, n, got)
			}
			if y := read(t, filepath.Join(p, "agents", "openai.yaml")); !strings.Contains(y, "allow_implicit_invocation: false") {
				t.Fatalf("%s: %s's stub is in Codex's prompt: %q", id, n, y)
			}
		}
		if m := parseMeta([]byte(read(t, filepath.Join(dir, "pdf", "SKILL.md")))); m.Description != "Read PDFs. Use for any .pdf file" {
			t.Fatalf("%s: pdf's stub description: %q", id, m.Description)
		}
		if m := parseMeta([]byte(read(t, filepath.Join(dir, "xlsx", "SKILL.md")))); m.Hint != "<file>" {
			t.Fatalf("%s: xlsx's argument-hint: %q", id, m.Hint)
		}
		// one only the model calls has nothing to type
		if _, err := os.Lstat(filepath.Join(dir, "lint")); err == nil {
			t.Fatalf("%s: a skill only the model calls has a stub", id)
		}
		if md := read(t, filepath.Join(dir, RouterSkill, "SKILL.md")); !strings.Contains(md, "## pdf") || !strings.Contains(md, "## lint") {
			t.Fatalf("%s: the router no longer lists them:\n%s", id, md)
		}
	}
	for _, id := range []string{"gemini", "claude"} {
		if !routerOurs(filepath.Join(folders[id], RouterSkill)) {
			t.Fatalf("%s isn't given the router", id)
		}
		for _, n := range []string{"pdf", "xlsx"} {
			if _, err := os.Lstat(filepath.Join(folders[id], n)); err == nil {
				t.Fatalf("%s's skills folder, read by an agent that would carry a stub's description in its prompt, has %s", id, n)
			}
		}
	}
	v := routerView(t)
	for _, f := range v.FoundSkills {
		if f.Name == "pdf" || f.Name == "xlsx" {
			t.Fatalf("a stub is offered as a skill found in an agent: %+v", f)
		}
	}
	if p := ok(t)(Sync()); len(p.Changed) != 0 || len(p.Problems) != 0 {
		t.Fatalf("a second sync: changed %v, problems %+v", p.Changed, p.Problems)
	}

	// kept direct: its link where the stub was
	ok(t)(SkillRouterHow("xlsx", true))
	for _, id := range []string{"claude", "codex", "gemini"} {
		if p := filepath.Join(folders[id], "xlsx"); !ours(p, "xlsx") {
			t.Fatalf("%s: direct, xlsx has no link", id)
		}
	}
	if _, err := os.Stat(filepath.Join(stubsDir(folders["claude"]), "xlsx")); err == nil {
		t.Fatal("direct, xlsx's stub stays")
	}

	// off: the links back, no stub left
	ok(t)(SetSkillRouter(false))
	for _, id := range []string{"claude", "codex", "gemini"} {
		for _, n := range []string{"pdf", "xlsx", "lint"} {
			if p := filepath.Join(folders[id], n); !ours(p, n) {
				t.Fatalf("%s: router off, no link of %s", id, n)
			}
		}
		if _, err := os.Stat(stubsDir(folders[id])); err == nil {
			t.Fatalf("%s: router off, the stubs' folder stays", id)
		}
	}
}

// Alma reads Codex's folder too and neither flag, so with Alma here
// Codex's folder gets no stub: it would put each skill's description in
// Alma's prompt, which the router is there to keep out.
func TestSkillRouterSlashNotWhereAlmaReads(t *testing.T) {
	h := sandbox(t)
	// Alma is there once it has its data folder (%APPDATA% on Windows,
	// which sandbox clears)
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	cfg, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	almaDir := filepath.Join(cfg, "alma")
	os.MkdirAll(almaDir, 0o755)
	if tg := targetByID("alma"); tg == nil || !slices.Contains(tg.SkillsAlso, "codex") {
		t.Fatalf("alma: %+v", tg)
	}
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"codex"}))
	ok(t)(SetSkillRouter(true))
	dir := filepath.Join(h, ".codex", "skills")
	if !routerOurs(filepath.Join(dir, RouterSkill)) {
		t.Fatal("codex isn't given the router")
	}
	if _, err := os.Lstat(filepath.Join(dir, "pdf")); err == nil {
		t.Fatal("with Alma reading Codex's folder, codex has a stub of pdf")
	}
	// Alma gone: the stub
	os.RemoveAll(almaDir)
	ok(t)(Sync())
	if !stubOf(filepath.Join(dir, "pdf")) {
		t.Fatal("no Alma: codex has no stub of pdf")
	}
}

// DeepSeek Harness (yuushabu_buyinn on X): a skill the router lists stays
// a /name of dsh's. Its folder, $DSH_HOME/skills, gets a stub dsh's
// skill-filesystem reads as user-only (disable-model-invocation), which
// its / picker offers and its catalog for the model leaves out; router
// off, the skill's link is back where the stub was.
func TestSkillRouterSlashDsh(t *testing.T) {
	h := sandbox(t)
	holdCLI(t, h, "dsh")
	dir := filepath.Join(h, ".dsh", "skills")
	if tg := targetByID("dsh"); tg == nil || tg.Skills != dir {
		t.Fatalf("dsh: %+v", tg)
	}
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	write(t, filepath.Join(src, "lint/SKILL.md"), "---\nname: lint\ndescription: Model only\nuser-invocable: false\n---\n")
	ok(t)(InstallSkills(src, []string{"pdf", "lint"}, []string{"dsh"}))
	ok(t)(SetSkillRouter(true))
	if !routerOurs(filepath.Join(dir, RouterSkill)) {
		t.Fatal("dsh isn't given the router")
	}
	p := filepath.Join(dir, "pdf")
	if !stubOf(p) {
		t.Fatal("dsh: no stub of pdf to type it by")
	}
	md := read(t, filepath.Join(p, "SKILL.md"))
	if m := parseMeta([]byte(md)); m.Name != "pdf" || !m.Manual || m.Description != "Read PDFs" {
		t.Fatalf("dsh: pdf's stub front matter: %+v\n%s", m, md)
	}
	// dsh's parseInvocationPolicy refuses a skill with the camelCase keys
	for _, k := range []string{"disableModelInvocation", "modelInvocable", "userInvocable"} {
		if strings.Contains(md, k+":") {
			t.Fatalf("dsh: the stub has %s, which dsh refuses:\n%s", k, md)
		}
	}
	at := filepath.Join(realDir(dir), RouterSkill, ".skills", "pdf", "SKILL.md")
	if !strings.Contains(md, "`"+at+"`") {
		t.Fatalf("dsh: the stub doesn't send the agent to %s:\n%s", at, md)
	}
	if _, err := os.Lstat(filepath.Join(dir, "lint")); err == nil {
		t.Fatal("dsh: a skill only the model calls has a stub")
	}
	if p := ok(t)(Sync()); len(p.Changed) != 0 || len(p.Problems) != 0 {
		t.Fatalf("a second sync: changed %v, problems %+v", p.Changed, p.Problems)
	}
	ok(t)(SetSkillRouter(false))
	for _, n := range []string{"pdf", "lint"} {
		if !ours(filepath.Join(dir, n), n) {
			t.Fatalf("dsh: router off, no link of %s", n)
		}
	}
	if _, err := os.Stat(stubsDir(dir)); err == nil {
		t.Fatal("dsh: router off, the stubs' folder stays")
	}
}

// The router on, a dsh, Codex or Pi given its first skill has no skills
// folder yet (xiall on X, 0.1.5626: "/neat-freak" not in dsh's picker,
// only "/magpie-skills"). Every stub's link failed there, so the folder
// held the router alone until the next sync; the stubs come with the
// first install.
func TestSkillRouterStubsInANewFolder(t *testing.T) {
	h := sandbox(t)
	holdCLI(t, h, "dsh")
	ok(t)(SetSkillRouter(true))
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "neat-freak"), "neat-freak", "Tidy docs and memory")
	for _, id := range []string{"dsh", "codex", "pi"} {
		if tg := targetByID(id); tg == nil || tg.Skills == "" {
			t.Fatalf("no %s target", id)
		} else if _, err := os.Lstat(tg.Skills); err == nil {
			t.Fatalf("the fixture already has %s", tg.Skills)
		}
	}
	r, err := InstallSkills(src, []string{"neat-freak"}, []string{"dsh", "codex", "pi"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 0 {
		t.Fatalf("the first install: problems %+v", r.Problems)
	}
	for _, id := range []string{"dsh", "codex", "pi"} {
		tg := targetByID(id)
		if tg == nil {
			t.Fatalf("no %s target", id)
		}
		if !routerOurs(filepath.Join(tg.Skills, RouterSkill)) {
			t.Fatalf("%s isn't given the router", id)
		}
		if !stubOf(filepath.Join(tg.Skills, "neat-freak")) {
			t.Fatalf("%s: the first install left no stub of neat-freak to type it by", id)
		}
	}
	if r := ok(t)(Sync()); len(r.Changed) != 0 || len(r.Problems) != 0 {
		t.Fatalf("a second sync: changed %v, problems %+v", r.Changed, r.Problems)
	}
}

// dsh whose ~/.dsh/skills is Claude Code's skills folder (xiall on X:
// "/neat-freak" not in dsh's picker, only "/magpie-skills 洁癖"). Claude
// Code reading the folder too kept every stub out of it, so dsh saw the
// router alone. Claude Code keeps a stub out of its prompt as dsh does,
// so the folder gets the stubs; Claude Code's /name stays (a skill there
// is taken over its command). An agent that reads Claude Code's folder
// and not the flag (Crush) still keeps them out.
func TestSkillRouterSlashDshInClaudeFolder(t *testing.T) {
	h := sandbox(t)
	// the fixture's readers of Claude Code's folder that read no
	// disable-model-invocation, gone. Their folders go too: off a Mac,
	// OpenCode's and DevEco Code's left alone is never taken for an
	// uninstall (cliHeld can't tell their desktop apps), so on Linux CI
	// they still read Claude Code's folder (#8993).
	for _, b := range []string{"opencode", "deveco", "crush"} {
		os.Remove(filepath.Join(h, "bin", b))
		os.Remove(filepath.Join(h, "bin", b+".exe"))
	}
	for _, d := range []string{"opencode", "deveco"} {
		if err := os.RemoveAll(filepath.Join(h, ".config", d)); err != nil {
			t.Fatal(err)
		}
	}
	claudeDir := filepath.Join(h, ".claude", "skills")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(h, ".dsh", "skills")
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(claudeDir, dir); err != nil {
		t.Skip("no symlinks here:", err)
	}
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "neat-freak"), "neat-freak", "Tidy docs and memory")
	ok(t)(InstallSkills(src, []string{"neat-freak"}, []string{"claude", "dsh"}))
	ok(t)(SetSkillRouter(true))
	if !routerOurs(filepath.Join(dir, RouterSkill)) {
		t.Fatal("dsh isn't given the router")
	}
	p := filepath.Join(dir, "neat-freak")
	if !stubOf(p) {
		t.Fatal("dsh reading Claude Code's folder: no stub of neat-freak to type it by")
	}
	md := read(t, filepath.Join(p, "SKILL.md"))
	if m := parseMeta([]byte(md)); m.Name != "neat-freak" || !m.Manual || m.Description != "Tidy docs and memory" {
		t.Fatalf("neat-freak's stub front matter: %+v\n%s", m, md)
	}
	if read(t, filepath.Join(h, ".claude", "commands", "neat-freak.md")) == "" {
		t.Fatal("Claude Code lost its command of neat-freak")
	}
	// each agent's sync asks the same, so neither undoes the other's
	if r := ok(t)(Sync()); len(r.Changed) != 0 || len(r.Problems) != 0 {
		t.Fatalf("a second sync: changed %v, problems %+v", r.Changed, r.Problems)
	}
	// Crush reads Claude Code's folder and puts every description it finds
	// in its prompt: no stubs
	holdCLI(t, h, "crush")
	ok(t)(Sync())
	if targetByID("crush") == nil {
		t.Fatal("no crush target")
	}
	if _, err := os.Lstat(p); err == nil && stubOf(p) {
		t.Fatal("with Crush reading Claude Code's folder, the stub stays")
	}
}

// Unticked from every skill the router listed, the agent's entry goes.
func TestSkillRouterLastSkillUnticked(t *testing.T) {
	h := sandbox(t)
	skill(t, filepath.Join(h, "src/pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(filepath.Join(h, "src"), []string{"pdf"}, []string{"claude"}))
	ok(t)(SetSkillRouter(true))
	entry := filepath.Join(h, ".claude", "skills", RouterSkill)
	if !routerOurs(entry) {
		t.Fatal("no entry")
	}
	ok(t)(SkillAgents("pdf", []string{}))
	if _, err := os.Lstat(entry); err == nil {
		t.Fatal("no skill left to list, the entry stays")
	}
	if a := loaded(t).Applied["claude"]; a != nil && a.Router {
		t.Fatalf("applied: %+v", a)
	}
	// the router is on and lists nothing there: the page must not say "on"
	// for an agent whose prompt is as it was (ConatusMoon2222 on X)
	if got := agentView(t, routerView(t), "claude").SkillRouter; got != routerNone {
		t.Fatalf("nothing listed, the view says %q", got)
	}
	ok(t)(SkillAgents("pdf", []string{"claude"}))
	if got := agentView(t, routerView(t), "claude").SkillRouter; got != "on" {
		t.Fatalf("a skill listed, the view says %q", got)
	}
}

// A magpie-skills of the user's own in the agent's folder is left as it
// is, and the agent keeps each skill's link, which the page says.
func TestSkillRouterLeavesTheUsersOwn(t *testing.T) {
	h := sandbox(t)
	skill(t, filepath.Join(h, "src/pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(filepath.Join(h, "src"), []string{"pdf"}, []string{"claude"}))
	own := filepath.Join(h, ".claude", "skills", RouterSkill)
	write(t, filepath.Join(own, "SKILL.md"), "---\nname: magpie-skills\ndescription: mine\n---\n")
	ok(t)(SetSkillRouter(true))
	if got := read(t, filepath.Join(own, "SKILL.md")); !strings.Contains(got, "description: mine") {
		t.Fatalf("the user's own magpie-skills was written over: %q", got)
	}
	if !ours(filepath.Join(h, ".claude", "skills", "pdf"), "pdf") {
		t.Fatal("with a magpie-skills of its own, claude lost pdf's link")
	}
	if why := agentView(t, routerView(t), "claude").SkillRouter; why != routerOwn {
		t.Fatalf("why: %q", why)
	}
	ok(t)(SetSkillRouter(false))
	if _, err := os.Stat(filepath.Join(own, "SKILL.md")); err != nil {
		t.Fatal("router off took the user's own magpie-skills")
	}
}

// The description stays within what Codex takes, however many skills and
// however long theirs, and is cut on a whole character.
func TestRouterDescFits(t *testing.T) {
	var names, descs []string
	for i := range 300 {
		names = append(names, fmt.Sprintf("skill-%03d-with-a-long-name", i))
		descs = append(descs, strings.Repeat("说明文字", 60))
	}
	d, unnamed := routerDesc(names, func(i int) string { return descs[i] })
	if descLen(d) > routerDescMax || !utf8.ValidString(d) || unnamed == 0 {
		t.Fatalf("%d long, valid %v, %d unnamed", descLen(d), utf8.ValidString(d), unnamed)
	}
	few, unnamed := routerDesc([]string{"pdf"}, func(int) string { return "Read PDFs. Use for any .pdf file" })
	if !strings.Contains(few, "pdf (Read PDFs)") || unnamed != 0 {
		t.Fatalf("one skill: %q, %d unnamed", few, unnamed)
	}
}

func routerDescSnippet(t *testing.T, description, name string) string {
	t.Helper()
	_, rest, ok := strings.Cut(description, name+" (")
	if !ok {
		t.Fatalf("%s has no description in %q", name, description)
	}
	snippet, _, ok := strings.Cut(rest, ")")
	if !ok {
		t.Fatalf("%s has an unclosed description in %q", name, description)
	}
	return snippet
}

// The 40-rune tier left 148 characters unused for this issue's 14-skill
// example, cutting every useful phrase after "first". Keep more of each
// description while retaining the whole list under Codex's limit.
func TestRouterDescUsesSpacePastFortyRunes(t *testing.T) {
	names := make([]string, 14)
	for i := range names {
		names[i] = fmt.Sprintf("demo-%02d", i+1)
	}
	const summary = "Reads test results and reports the first failing check before printing the full diagnostic details"
	description, unnamed := routerDesc(names, func(int) string { return summary })
	if unnamed != 0 || descLen(description) > routerDescMax {
		t.Fatalf("description is %d units with %d unnamed: %q", descLen(description), unnamed, description)
	}
	for _, name := range names {
		snippet := routerDescSnippet(t, description, name)
		if got := len([]rune(snippet)); got <= 41 {
			t.Errorf("%s has %d runes of summary, want more than the old 40-rune tier: %q", name, got, snippet)
		}
		if !strings.Contains(snippet, " failing") {
			t.Errorf("%s did not keep the complete word after the old 40-rune tier: %q", name, snippet)
		}
		if !strings.HasSuffix(snippet, "…") || snippet == summary {
			t.Errorf("%s summary should be bounded and visibly truncated: %q", name, snippet)
		}
	}
}

// Many short summaries should remain whole while a few long ones use the
// available shared budget instead of forcing every entry down to 20 runes.
func TestRouterDescPreservesShortSummariesAmongLongOnes(t *testing.T) {
	const shortCount = 35
	const longCount = 8
	const shortSummary = "Run checks"
	longSummary := strings.Repeat("Review diagnostic evidence before choosing the next action ", 4)
	names := make([]string, shortCount+longCount)
	for i := 0; i < shortCount; i++ {
		names[i] = fmt.Sprintf("s%02d", i)
	}
	for i := shortCount; i < len(names); i++ {
		names[i] = fmt.Sprintf("l%02d", i-shortCount)
	}
	description, unnamed := routerDesc(names, func(i int) string {
		if i < shortCount {
			return shortSummary
		}
		return longSummary
	})
	if unnamed != 0 || descLen(description) > routerDescMax {
		t.Fatalf("description is %d units with %d unnamed: %q", descLen(description), unnamed, description)
	}
	for i, name := range names {
		snippet := routerDescSnippet(t, description, name)
		if i < shortCount {
			if snippet != shortSummary {
				t.Errorf("%s short summary = %q, want %q", name, snippet, shortSummary)
			}
			continue
		}
		if got := len([]rune(snippet)); got <= 21 {
			t.Errorf("%s has %d runes of summary, want more than the old 20-rune tier: %q", name, got, snippet)
		}
		if !strings.HasSuffix(snippet, "…") {
			t.Errorf("%s long summary should be visibly truncated: %q", name, snippet)
		}
	}
}

func TestRouterDescKeepsEightyRuneLimit(t *testing.T) {
	name := "single"
	full := strings.Repeat("x", 100)
	description, unnamed := routerDesc([]string{name}, func(int) string { return full })
	snippet := routerDescSnippet(t, description, name)
	if unnamed != 0 || len([]rune(snippet)) != 81 || !strings.HasSuffix(snippet, "…") {
		t.Fatalf("snippet = %d runes, %d unnamed: %q", len([]rune(snippet)), unnamed, snippet)
	}
}

func TestRouterDescUnicodeFitsCharacterBudgetPastByteLimit(t *testing.T) {
	names := make([]string, 14)
	for i := range names {
		names[i] = fmt.Sprintf("demo-%02d", i+1)
	}
	const summary = "检查"
	description, unnamed := routerDesc(names, func(int) string { return strings.Repeat(summary, 40) })
	if unnamed != 0 || descLen(description) > routerDescMax || len(description) <= routerDescMax {
		t.Fatalf("description has %d UTF-8 bytes, %d UTF-16 units and %d unnamed: %q", len(description), descLen(description), unnamed, description)
	}
}

// routerSkills93 are 93 skills' names, as a library of that size has them
// (niuniu_8964 on X), sorted as writeRouter lists them, one in Chinese.
func routerSkills93() []string {
	names := []string{
		"agent-browser", "api-design-review", "arxiv-digest", "aws-cost-audit", "bash-strict-mode",
		"bigquery-sql", "brand-voice", "changelog-writer", "chart-from-csv", "ci-flake-hunter",
		"cloudflare-workers", "code-review-checklist", "commit-message", "competitive-brief", "contract-redline",
		"cron-job-doctor", "css-layout-debug", "d3-charts", "data-cleaning", "db-migration-plan",
		"dependency-upgrade", "design-tokens", "docker-compose-fix", "docx", "email-triage",
		"eslint-config", "expense-report", "feature-flag-cleanup", "figma-to-code", "financial-model",
		"git-bisect", "github-actions", "go-concurrency", "grant-proposal", "graphql-schema",
		"helm-chart", "i18n-strings", "incident-postmortem", "interview-loop", "ios-release",
		"jira-grooming", "k8s-debug", "kotlin-coroutines", "landing-page-copy", "latex-paper",
		"lighthouse-perf", "log-query", "meeting-notes", "memory-leak-hunt", "mermaid-diagrams",
		"migration-rollback", "mobile-a11y", "monorepo-tooling", "nextjs-app-router", "notion-export",
		"oncall-handoff", "openapi-client", "pdf", "playwright-tests", "pptx",
		"pr-description", "privacy-review", "product-spec", "prompt-eval", "python-packaging",
		"rails-upgrade", "react-hooks-audit", "readme-polish", "regex-builder", "release-notes",
		"rust-borrowck-help", "sales-call-prep", "security-threat-model", "seo-audit", "sql-optimizer",
		"sqlite-forensics", "stripe-billing", "swiftui-previews", "tailwind-refactor", "terraform-plan",
		"test-coverage-gaps", "tripwire-reuse-first", "typescript-strict", "ui-copy-review", "user-interview-synth",
		"vector-search", "video-subtitles", "web-scraping", "webhook-debug", "xlsx",
		"youtube-summary", "zod-schemas", "周报生成",
	}
	slices.Sort(names)
	return names
}

// With more skills than the description has room to name, it names as
// many as fit, each whole and in their order, and says how many more the
// SKILL.md lists (niuniu_8964 on X: with 93 skills it was cut in the middle
// of a name, and 37 of them were named nowhere an agent sees first).
func TestRouterDescWholeNames(t *testing.T) {
	names := routerSkills93()
	if len(names) != 93 {
		t.Fatalf("%d names", len(names))
	}
	desc := func(i int) string {
		return "Use when the user asks for " + names[i] + " work: it walks through the steps, the checks to run and the mistakes to avoid. Includes scripts and templates."
	}
	d, unnamed := routerDesc(names, desc)
	if descLen(d) > routerDescMax || !utf8.ValidString(d) {
		t.Fatalf("%d long, valid %v: %q", descLen(d), utf8.ValidString(d), d)
	}
	if strings.Contains(d, "…") {
		t.Fatalf("cut: %q", d)
	}
	if unnamed <= 0 || unnamed >= len(names) {
		t.Fatalf("%d unnamed: %q", unnamed, d)
	}
	tail := fmt.Sprintf(", and %d more, each listed in this skill's SKILL.md.", unnamed)
	_, list, found := strings.Cut(strings.TrimSuffix(d, tail), "SKILL.md: ")
	if !found || !strings.HasSuffix(d, tail) {
		t.Fatalf("no count of the rest: %q", d)
	}
	named := len(names) - unnamed
	if got := strings.Split(list, ", "); !slices.Equal(got, names[:named]) {
		t.Fatalf("named %q, want %q", got, names[:named])
	}
	// no room was left for one more
	if descLen(d)+len(", ")+descLen(names[named]) <= routerDescMax {
		t.Fatalf("room for %s too: %d long", names[named], descLen(d))
	}
	// the text is in the agent's prompt: no app or vendor named
	for _, w := range []string{"magpie", "Magpie", "Codex", "Claude", "OpenAI", "Anthropic"} {
		if strings.Contains(d, w) {
			t.Fatalf("names %s: %q", w, d)
		}
	}
}

// The limit is a count of characters, as Codex counts it, not of bytes: a
// description in Chinese that fits in 1024 characters goes whole, though
// it is past 1024 bytes.
func TestRouterDescCountsCharacters(t *testing.T) {
	var names []string
	for i := range 15 {
		names = append(names, fmt.Sprintf("skill-%02d", i))
	}
	const zh = "把本周的会议纪要提交记录和待办事项整理成一份周报发给团队并抄送项目负责人和产品经理以及设计师"
	d, unnamed := routerDesc(names, func(int) string { return zh })
	if unnamed != 0 || len(d) <= routerDescMax || descLen(d) > routerDescMax {
		t.Fatalf("%d unnamed, %d bytes, %d long: %q", unnamed, len(d), descLen(d), d)
	}
	for _, n := range names {
		if !strings.Contains(d, n+" ("+zh+")") {
			t.Fatalf("%s's description cut: %q", n, d)
		}
	}
	// a character past U+FFFF counts two, as a UTF-16 count does
	if got := descLen("a周😀"); got != 4 {
		t.Fatalf("descLen: %d", got)
	}
}

// The page reads how many skills the router's description leaves unnamed
// for each agent given the router, from what the last sync wrote.
func TestSkillRouterUnnamedInView(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src")
	// a library's skill goes by a name fit for a file (nameFor): the
	// Chinese one by its folder's
	var names []string
	for _, n := range routerSkills93() {
		dir := n
		if n == "周报生成" {
			dir = "weekly-report"
		}
		skill(t, filepath.Join(src, dir), n, "Use for "+n+" work, with its checks and scripts")
		names = append(names, dir)
	}
	slices.Sort(names)
	ok(t)(InstallSkills(src, names, []string{"claude"}))
	if got := agentView(t, routerView(t), "claude").RouterUnnamed; got != 0 {
		t.Fatalf("router off: %d unnamed", got)
	}
	ok(t)(SetSkillRouter(true))
	md := read(t, filepath.Join(h, ".claude", "skills", RouterSkill, "SKILL.md"))
	desc := parseMeta([]byte(md)).Description
	// every skill is still in the body
	for _, n := range names {
		if !strings.Contains(md, "## "+n+"\n") {
			t.Fatalf("%s not listed", n)
		}
	}
	_, want := routerDesc(names, func(int) string { return "" })
	got := agentView(t, routerView(t), "claude").RouterUnnamed
	if want == 0 || got != want || !strings.Contains(desc, fmt.Sprintf("and %d more", want)) {
		t.Fatalf("%d unnamed in the view, want %d; description %q", got, want, desc)
	}
	// with few enough kept out of the router, every name fits again
	for _, n := range names[:60] {
		ok(t)(SkillRouterHow(n, true))
	}
	if got := agentView(t, routerView(t), "claude").RouterUnnamed; got != 0 {
		t.Fatalf("33 listed: %d unnamed", got)
	}
	ok(t)(SetSkillRouter(false))
	if got := agentView(t, routerView(t), "claude").RouterUnnamed; got != 0 {
		t.Fatalf("router off again: %d unnamed", got)
	}
}

// A skill in the library's own folder needs no rule of its own: one for
// that folder covers every such skill.
func TestRouterRulesLibraryFolder(t *testing.T) {
	h := sandbox(t)
	for _, n := range []string{"a", "b"} {
		skill(t, skillDir(n), n, "Does "+n)
	}
	tg := &Target{Agent: &agent.Agent{ID: "claude"}, Skills: filepath.Join(h, ".claude", "skills"), Settings: filepath.Join(h, ".claude", "settings.json")}
	got := routerRules(tg, RouterSkill, map[string]bool{"a": true, "b": true})
	want := []string{
		"Read(/" + claudePath(filepath.Join(realDir(tg.Skills), RouterSkill)) + "/**)",
		"Read(/" + claudePath(realDir(skillsDir())) + "/**)",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
	tg.Agent.ID = "codex"
	if got := routerRules(tg, RouterSkill, map[string]bool{"a": true}); got != nil {
		t.Fatalf("codex: %q", got)
	}
	if got := claudePath(`C:\Users\a\.claude`); got != "/c/Users/a/.claude" && filepath.Separator == '\\' {
		t.Fatalf("windows path: %q", got)
	}
}

// Claude Code 2.1.336 has built-in skills a command can't shadow (ship,
// as ship-local too, steward, computer-use) and drops a command file of
// such a name with a warning at every start (#8902). The router keeps
// those skills listed, and writes no stub Claude Code won't load.
func TestSkillRouterSkipsClaudeBuiltinCommands(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src")
	names := []string{"pdf", "ship", "steward", "ship-local", "computer-use"}
	for _, n := range names {
		skill(t, filepath.Join(src, n), n, "Use the "+n+" skill")
	}
	ok(t)(InstallSkills(src, names, []string{"claude"}))
	ok(t)(SetSkillRouter(true))
	cmds := filepath.Join(h, ".claude", "commands")
	for _, n := range names[1:] {
		if _, err := os.Stat(filepath.Join(cmds, n+".md")); !os.IsNotExist(err) {
			t.Errorf("Claude Code's built-in /%s has a router command stub", n)
		}
	}
	if _, err := os.Stat(filepath.Join(cmds, "pdf.md")); err != nil {
		t.Errorf("an ordinary routed skill has no command stub: %v", err)
	}
	md := read(t, filepath.Join(h, ".claude", "skills", RouterSkill, "SKILL.md"))
	for _, n := range names {
		if !strings.Contains(md, "## "+n) {
			t.Errorf("the router no longer lists %s:\n%s", n, md)
		}
	}

	// A stub written before this guard is taken out on the next sync,
	// rather than kept on magpie's record and written back.
	old := filepath.Join(cmds, "ship.md")
	body := []byte("old magpie stub\n")
	write(t, old, string(body))
	l := loaded(t)
	l.Applied["claude"].RouterCommands = append(l.Applied["claude"].RouterCommands,
		SubagentFile{Name: "ship", Path: old, Hash: subagentHash(body)})
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	ok(t)(Sync())
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the old built-in-name stub stayed after sync: %v", err)
	}
	for _, f := range loaded(t).Applied["claude"].RouterCommands {
		if f.Path == old {
			t.Error("the old built-in-name stub is still on magpie's record")
		}
	}
}

// With the router on, a skill it lists is still a /name of Claude Code's
// (RoyShen on X): a slash command in its commands folder that reads the
// skill's SKILL.md, said disable-model-invocation so it stays out of the
// model's prompt. A skill kept direct, or one of the user's own commands
// by that name, gets none; a library command by that name takes its
// place; router off, they go.
func TestSkillRouterKeepsSlashCommands(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs. Use for any .pdf file")
	skill(t, filepath.Join(src, "xlsx"), "xlsx", "Edit spreadsheets")
	skill(t, filepath.Join(src, "docx"), "docx", "Write documents")
	write(t, filepath.Join(src, "deploy/SKILL.md"), "---\nname: deploy\ndescription: Ship it\ndisable-model-invocation: true\n---\n")
	ok(t)(InstallSkills(src, []string{"pdf", "xlsx", "docx", "deploy"}, []string{"claude", "codex"}))
	cmds := filepath.Join(h, ".claude", "commands")
	mine := filepath.Join(cmds, "docx.md")
	write(t, mine, "my own docx command\n")
	r := ok(t)(SetSkillRouter(true))
	for _, p := range r.Problems {
		if strings.Contains(p.What, "command") {
			t.Fatalf("a problem for a stub: %+v", p)
		}
	}
	stub := filepath.Join(cmds, "pdf.md")
	got := read(t, stub)
	at := filepath.Join(realDir(filepath.Join(h, ".claude", "skills")), RouterSkill, ".skills", "pdf", "SKILL.md")
	for _, w := range []string{"disable-model-invocation: true\n", `description: "Read PDFs. Use for any .pdf file"`, "`" + at + "`", "$ARGUMENTS"} {
		if !strings.Contains(got, w) {
			t.Fatalf("pdf's stub has no %q:\n%s", w, got)
		}
	}
	if !strings.Contains(read(t, at), "Read PDFs") {
		t.Fatal("the stub's path doesn't lead to pdf's SKILL.md")
	}
	if _, err := os.Stat(filepath.Join(cmds, "xlsx.md")); err != nil {
		t.Fatal("xlsx has no stub")
	}
	if _, err := os.Stat(filepath.Join(cmds, "deploy.md")); err == nil {
		t.Fatal("deploy keeps its own link, yet has a stub")
	}
	if read(t, mine) != "my own docx command\n" {
		t.Fatal("the user's own docx command was written over")
	}
	// Codex has no such folder of magpie's: nothing written for it
	if es, _ := os.ReadDir(filepath.Join(h, ".codex", "prompts")); len(es) != 0 {
		t.Fatalf("codex was given stubs: %v", es)
	}
	if r := ok(t)(Sync()); slices.Contains(r.Changed, "claude") {
		t.Fatalf("a second sync changed claude: %+v", r.Changed)
	}
	// the stubs aren't offered as the user's commands to bring in
	p, err := ProbeCommands()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range p.Candidates {
		if c.Name == "pdf" || c.Name == "xlsx" {
			t.Fatalf("a stub is offered to import: %+v", c)
		}
	}

	// kept direct: its link is the /name, and the stub goes
	ok(t)(SkillRouterHow("xlsx", true))
	if _, err := os.Stat(filepath.Join(cmds, "xlsx.md")); err == nil {
		t.Fatal("direct, xlsx's stub stays")
	}

	// a library command called pdf takes the stub's place
	r = ok(t)(SaveCommand("", Command{Name: "pdf", Description: "mine", Prompt: "Do the pdf thing", Agents: []string{"claude"}}))
	for _, p := range r.Problems {
		if strings.Contains(p.What, "pdf") {
			t.Fatalf("a problem: %+v", p)
		}
	}
	if got := read(t, stub); !strings.Contains(got, "Do the pdf thing") {
		t.Fatalf("pdf.md isn't the library's command:\n%s", got)
	}
	a := loaded(t).Applied["claude"]
	if slices.ContainsFunc(a.RouterCommands, func(f SubagentFile) bool { return f.Path == stub }) {
		t.Fatalf("the command is still on record as a stub: %+v", a.RouterCommands)
	}
	ok(t)(RemoveCommands([]string{"pdf"}))
	if got := read(t, stub); !strings.Contains(got, "disable-model-invocation") {
		t.Fatalf("the command gone, pdf has no stub again:\n%s", got)
	}

	// off: every stub goes, the user's own stays
	ok(t)(SetSkillRouter(false))
	if _, err := os.Stat(stub); err == nil {
		t.Fatal("router off, pdf's stub stays")
	}
	if read(t, mine) != "my own docx command\n" {
		t.Fatal("router off took the user's own command")
	}
	if a := loaded(t).Applied["claude"]; a != nil && len(a.RouterCommands) != 0 {
		t.Fatalf("applied after off: %+v", a.RouterCommands)
	}
}
