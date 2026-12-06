package library

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/desktopdir"
)

// desktopAccount makes a skills-plugin for one of Claude Desktop's
// accounts, under its folder (Claude or Claude-3p), its manifest holding
// what is given.
func desktopAccount(t *testing.T, dir, org, acct, manifest string) string {
	t.Helper()
	root := filepath.Join(dir, "local-agent-mode-sessions", "skills-plugin", org, acct)
	write(t, filepath.Join(root, ".claude-plugin", "plugin.json"), `{"name": "anthropic-skills"}`)
	write(t, filepath.Join(root, desktopManifest), manifest)
	return root
}

type desktopEntry struct {
	SkillID, Name, Description, CreatorType string
	SyncManaged, Enabled                    bool
	UpdatedAt                               any
}

func desktopEntries(t *testing.T, root string) map[string]desktopEntry {
	t.Helper()
	var doc struct {
		LastUpdated any
		Skills      []desktopEntry
	}
	if err := json.Unmarshal([]byte(read(t, filepath.Join(root, desktopManifest))), &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]desktopEntry{}
	for _, e := range doc.Skills {
		out[e.SkillID] = e
	}
	return out
}

func TestDesktopSkillScanErrorPreservesCopy(t *testing.T) {
	h := sandbox(t)
	p, _ := desktopFiles(t, h)
	write(t, p, `{}`)
	root := desktopAccount(t, filepath.Dir(p), "org", "acct", `{"skills":[]}`)
	src := filepath.Join(h, "src/skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"claude-desktop"}))
	cp := filepath.Join(root, "skills/pdf")
	write(t, filepath.Join(cp, "scripts/run.sh"), "echo mine\n")
	manifest := read(t, filepath.Join(root, desktopManifest))
	blocked := filepath.Join(cp, "scripts")
	blockSkillSubtree(t, h, blocked)
	r, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 1 || r.Problems[0].Agent != "claude-desktop" || !strings.Contains(r.Problems[0].Error, blocked) {
		t.Fatalf("unreadable Desktop copy wasn't reported: %+v", r.Problems)
	}
	if got := read(t, filepath.Join(root, desktopManifest)); got != manifest {
		t.Fatalf("unreadable Desktop copy's manifest changed: %s", got)
	}
	if err := os.Chmod(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(cp, "scripts/run.sh")); got != "echo mine\n" {
		t.Fatalf("unreadable Desktop copy's edit was replaced: %q", got)
	}
}

// #638: the library gives Claude Desktop's Cowork skills: a copy in every
// account's skills-plugin (no link: Cowork won't read a linked skill's
// other files) and an entry in its manifest, which Desktop lists from.
// Desktop's own skills and entries, and the user's picks of enabled, stay;
// a copy changed in Desktop isn't overwritten, and is set aside, not
// deleted, when the library stops giving it.
func TestClaudeDesktopSkills(t *testing.T) {
	h := sandbox(t)
	p, p3 := desktopFiles(t, h)
	write(t, p, `{}`)
	own := `{
  "lastUpdated": "2026-10-01T00:00:00.000Z",
  "skills": [
    {"skillId": "test", "name": "test", "description": "Test", "creatorType": "user", "syncManaged": false, "updatedAt": "2026-10-01T00:00:00.000Z", "enabled": true},
    {"skillId": "frontend-design", "name": "frontend-design", "description": "Anthropic's", "creatorType": "anthropic", "syncManaged": true, "updatedAt": "2026-10-01T00:00:00.000Z", "enabled": false}
  ]
}
`
	a := desktopAccount(t, filepath.Dir(p3), "org1", "acct1", own)
	write(t, filepath.Join(a, "skills", "test", "SKILL.md"), "---\nname: test\ndescription: Test\n---\n")
	b := desktopAccount(t, filepath.Dir(p), "org2", "acct2", `{"lastUpdated": 1759300000000, "skills": []}`)
	// an org folder with no account's plugin in it isn't one
	os.MkdirAll(filepath.Join(filepath.Dir(p), "local-agent-mode-sessions", "skills-plugin", "org3", "empty"), 0o755)

	tg := targetByID("claude-desktop")
	if tg == nil || len(tg.Desktop) != 2 || !slices.Contains(tg.Desktop, a) || !slices.Contains(tg.Desktop, b) {
		t.Fatalf("claude-desktop target: %+v", tg)
	}
	if id, err := Takes("claude-desktop", "skills"); err != nil || id != "claude-desktop" {
		t.Fatalf("Takes: %q %v", id, err)
	}
	// Desktop's own skills aren't ones to bring into the library
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range v.FoundSkills {
		if slices.Contains(f.Agents, "claude-desktop") {
			t.Errorf("Desktop's own skill found: %+v", f)
		}
	}

	src := filepath.Join(h, "src", "skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	write(t, filepath.Join(src, "pdf", "ref", "notes.txt"), "beside it")
	skill(t, filepath.Join(src, "frontend-design"), "frontend-design", "Mine")
	skill(t, filepath.Join(src, "test"), "test", "The library's test")
	r, err := InstallSkills(src, []string{"pdf", "frontend-design", "test"}, []string{"claude-desktop"})
	if err != nil {
		t.Fatal(err)
	}
	// Desktop's own frontend-design (built in) and test (made in Desktop)
	// stay theirs
	var clash []string
	for _, pr := range r.Problems {
		if pr.Agent == "claude-desktop" {
			clash = append(clash, pr.What)
		}
	}
	slices.Sort(clash)
	if !slices.Equal(clash, []string{"skill:frontend-design", "skill:test"}) {
		t.Errorf("problems: %+v", r.Problems)
	}
	if _, err := SkillAgents("frontend-design", nil); err != nil {
		t.Fatal(err)
	}
	ok(t)(SkillAgents("test", nil))
	for _, root := range []string{a, b} {
		d := filepath.Join(root, "skills", "pdf")
		fi, err := os.Lstat(d)
		if err != nil || !fi.IsDir() {
			t.Fatalf("%s: not a folder: %v", d, err)
		}
		if read(t, filepath.Join(d, "ref", "notes.txt")) != "beside it" {
			t.Error("the skill's other files weren't copied")
		}
		e, ok := desktopEntries(t, root)["pdf"]
		if !ok || e.Name != "pdf" || e.Description != "Read PDFs" || e.CreatorType != "user" || e.SyncManaged || !e.Enabled {
			t.Errorf("%s: entry %+v", root, e)
		}
	}
	if s := read(t, filepath.Join(a, "skills", "test", "SKILL.md")); !strings.Contains(s, "description: Test") {
		t.Errorf("Desktop's own test was overwritten:\n%s", s)
	}
	es := desktopEntries(t, a)
	if len(es) != 3 || es["frontend-design"].CreatorType != "anthropic" || es["frontend-design"].Enabled || es["test"].Description != "Test" {
		t.Errorf("Desktop's own entries changed: %+v", es)
	}
	// #863: a skill's updatedAt is an ISO time even where lastUpdated is
	// milliseconds, which stays so
	if u, ok := desktopEntries(t, b)["pdf"].UpdatedAt.(string); !ok || !strings.HasSuffix(u, "Z") {
		t.Errorf("updatedAt isn't an ISO time: %+v", desktopEntries(t, b)["pdf"])
	}
	if !strings.Contains(read(t, filepath.Join(b, desktopManifest)), `"lastUpdated": 17`) {
		t.Errorf("lastUpdated's milliseconds changed kind:\n%s", read(t, filepath.Join(b, desktopManifest)))
	}
	// the other keys of a manifest, and its layout, stay
	if s := read(t, filepath.Join(a, desktopManifest)); !strings.HasPrefix(s, "{\n  \"lastUpdated\"") {
		t.Errorf("manifest:\n%s", s)
	}

	// switched off in Desktop: it stays off when the skill changes, and
	// the copy is made again
	m := filepath.Join(b, desktopManifest)
	write(t, m, strings.Replace(read(t, m), `"enabled":true`, `"enabled":false,"pinned":true`, 1))
	lib := realDir(SkillPath("pdf"))
	write(t, filepath.Join(lib, "SKILL.md"), "---\nname: pdf\ndescription: Read PDFs well\n---\n")
	ok(t)(SkillAgents("pdf", []string{"claude-desktop"}))
	for _, root := range []string{a, b} {
		if s := read(t, filepath.Join(root, "skills", "pdf", "SKILL.md")); !strings.Contains(s, "Read PDFs well") {
			t.Errorf("%s: the copy wasn't made again:\n%s", root, s)
		}
		if e := desktopEntries(t, root)["pdf"]; e.Description != "Read PDFs well" {
			t.Errorf("%s: entry %+v", root, e)
		}
	}
	if desktopEntries(t, b)["pdf"].Enabled || !strings.Contains(read(t, m), `"pinned":true`) {
		t.Errorf("Desktop's own fields of the entry changed:\n%s", read(t, m))
	}

	// changed in Desktop: the library's next change doesn't go over it
	write(t, filepath.Join(a, "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: my own\n---\n")
	write(t, filepath.Join(lib, "SKILL.md"), "---\nname: pdf\ndescription: Read PDFs better\n---\n")
	r, err = SkillAgents("pdf", []string{"claude-desktop"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(r.Problems, func(pr Problem) bool {
		return pr.What == "skill:pdf" && strings.Contains(pr.Error, "changed in Claude Desktop")
	}) {
		t.Errorf("problems: %+v", r.Problems)
	}
	if s := read(t, filepath.Join(a, "skills", "pdf", "SKILL.md")); !strings.Contains(s, "my own") {
		t.Errorf("the changed copy was overwritten:\n%s", s)
	}
	if s := read(t, filepath.Join(b, "skills", "pdf", "SKILL.md")); !strings.Contains(s, "better") {
		t.Errorf("the other account's copy wasn't made again:\n%s", s)
	}

	// taken away: magpie's copies and entries go, the changed one into the
	// backups; Desktop's own stay
	ok(t)(SkillAgents("pdf", nil))
	for _, root := range []string{a, b} {
		if _, err := os.Lstat(filepath.Join(root, "skills", "pdf")); !os.IsNotExist(err) {
			t.Errorf("%s: the copy is still there", root)
		}
		if _, ok := desktopEntries(t, root)["pdf"]; ok {
			t.Errorf("%s: the entry is still there", root)
		}
	}
	kept, _ := filepath.Glob(filepath.Join(BackupDir(), "*", "*", "skills", "pdf", "SKILL.md"))
	if len(kept) != 1 || !strings.Contains(read(t, kept[0]), "my own") {
		t.Errorf("the changed copy wasn't kept: %v", kept)
	}
	if es := desktopEntries(t, a); len(es) != 2 || es["test"].Name != "test" {
		t.Errorf("Desktop's own entries: %+v", es)
	}
	if _, err := os.Stat(filepath.Join(a, "skills", "test", "SKILL.md")); err != nil {
		t.Error(err)
	}

	// given again after its folder was deleted by hand, the entry left:
	// magpie's own entry gets its folder back
	ok(t)(SkillAgents("pdf", []string{"claude-desktop"}))
	os.RemoveAll(filepath.Join(b, "skills", "pdf"))
	ok(t)(Sync())
	if _, err := os.Stat(filepath.Join(b, "skills", "pdf", "SKILL.md")); err != nil {
		t.Error(err)
	}

	// #863: an updatedAt magpie wrote as milliseconds before is written as
	// an ISO time at the next sync, the same moment, the entry's other keys
	// and Desktop's own entries as they were
	write(t, m, strings.Replace(read(t, m), `"skills": [`, `"skills": [{"skillId":"ponytail","name":"ponytail","syncManaged":true,"updatedAt":1759536000000,"enabled":true},`, 1))
	ok(t)(Sync())
	es = desktopEntries(t, b)
	if es["ponytail"].UpdatedAt != "2025-10-04T00:00:00.000Z" || !es["ponytail"].SyncManaged || !es["ponytail"].Enabled {
		t.Errorf("the old entry: %+v\n%s", es["ponytail"], read(t, m))
	}
	for id, e := range es {
		if _, num := e.UpdatedAt.(float64); num {
			t.Errorf("%s: updatedAt is still a number", id)
		}
	}
	if !strings.Contains(read(t, m), `{"skillId":"ponytail","name":"ponytail","syncManaged":true,"updatedAt":"2025-10-04T00:00:00.000Z","enabled":true}`) {
		t.Errorf("the entry's keys moved:\n%s", read(t, m))
	}
}

// Kilig on Discord: an MSIX Claude Desktop (Windows 10 LTSC) has its
// claude_desktop_config.json and Cowork's skills in the package's
// LocalCache\Roaming\Claude, and doesn't see a file written into
// %APPDATA%\Claude: the library's MCP servers and skills go there.
func TestClaudeDesktopMSIXLibrary(t *testing.T) {
	h := sandbox(t)
	old := desktopdir.OS
	desktopdir.OS = "windows"
	t.Cleanup(func() { desktopdir.OS = old })
	local, roaming := filepath.Join(h, "AppData", "Local"), filepath.Join(h, "AppData", "Roaming")
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("APPDATA", roaming)
	os.MkdirAll(roaming, 0o755)
	data := filepath.Join(local, "Packages", "Claude_pzs8sxrjxfjjc", "LocalCache", "Roaming", "Claude")
	write(t, filepath.Join(data, "Local State"), `{}`)
	root := desktopAccount(t, data, "org", "acct", `{"lastUpdated": "2026-10-01T00:00:00.000Z", "skills": []}`)

	tg := targetByID("claude-desktop")
	if tg == nil || tg.MCP == nil {
		t.Fatalf("no Claude Desktop target: %+v", tg)
	}
	if want := filepath.Join(data, "claude_desktop_config.json"); tg.MCP.Path != want {
		t.Errorf("MCP file %s, want %s", tg.MCP.Path, want)
	}
	if !slices.Equal(tg.Desktop, []string{root}) {
		t.Errorf("skills-plugin roots %v, want %s", tg.Desktop, root)
	}
}

// bg5eau on X: Claude Desktop 2.31226.1, packaged, reads its 3p mode's
// file in the real %LOCALAPPDATA%\Claude-3p, an older one in the package's:
// a server the library gives Desktop goes into each that is there.
func TestClaudeDesktopMSIXBoth3p(t *testing.T) {
	h := sandbox(t)
	old := desktopdir.OS
	desktopdir.OS = "windows"
	t.Cleanup(func() { desktopdir.OS = old })
	local, roaming := filepath.Join(h, "AppData", "Local"), filepath.Join(h, "AppData", "Roaming")
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("APPDATA", roaming)
	os.MkdirAll(roaming, 0o755)
	pkg := filepath.Join(local, "Packages", "Claude_pzs8sxrjxfjjc", "LocalCache")
	write(t, filepath.Join(pkg, "Roaming", "Claude", "Local State"), `{}`)
	pkg3p := filepath.Join(pkg, "Local", "Claude-3p", "claude_desktop_config.json")
	real3p := filepath.Join(local, "Claude-3p", "claude_desktop_config.json")
	write(t, pkg3p, `{"deploymentMode": "3p"}`)
	write(t, real3p, `{"deploymentMode": "3p"}`)

	tg := targetByID("claude-desktop")
	if tg == nil || tg.MCP == nil || !slices.Equal(tg.MCP.Also, []string{pkg3p, real3p}) {
		t.Fatalf("claude-desktop target: %+v", tg.MCP)
	}
	ok(t)(SaveServer("", Server{Name: "fs", Transport: "stdio", Command: "npx", Agents: []string{"claude-desktop"}}))
	for _, f := range []string{pkg3p, real3p} {
		if fs := desktopServers(t, f)["fs"]; fs["command"] != "npx" {
			t.Errorf("%s: fs is %v", f, fs)
		}
	}
}

// SivanCola (#1896): Claude Desktop's own docx, pdf… (Anthropic's, built
// in) in the library's way are its own skills, which the page settles by
// keeping Desktop's, all of them in one go; not writes that failed, and
// not ones set aside for the library's.
func TestClaudeDesktopOwnSkillsKept(t *testing.T) {
	h := sandbox(t)
	p, _ := desktopFiles(t, h)
	write(t, p, `{}`)
	builtIn := []string{"docx", "pdf", "xlsx"}
	var entries []string
	for _, n := range builtIn {
		entries = append(entries, fmt.Sprintf(`{"skillId": %q, "name": %q, "description": "Anthropic's", "creatorType": "anthropic", "syncManaged": true, "updatedAt": "2026-10-01T00:00:00.000Z", "enabled": true}`, n, n))
	}
	a := desktopAccount(t, filepath.Dir(p), "org1", "acct1", `{"lastUpdated": "2026-10-01T00:00:00.000Z", "skills": [`+strings.Join(entries, ",")+`]}`)
	for _, n := range builtIn {
		write(t, filepath.Join(a, "skills", n, "SKILL.md"), "---\nname: "+n+"\ndescription: Anthropic's\n---\n")
	}
	src := filepath.Join(h, "src", "skills")
	for _, n := range builtIn {
		skill(t, filepath.Join(src, n), n, "the library's "+n)
	}
	r, err := InstallSkills(src, builtIn, []string{"claude", "claude-desktop"})
	if err != nil {
		t.Fatal(err)
	}
	var own []string
	for _, pr := range r.Problems {
		if pr.Agent == "claude-desktop" {
			if !pr.Own {
				t.Errorf("Desktop's own %s isn't its own: %+v", pr.What, pr)
			}
			own = append(own, pr.What)
		}
	}
	if len(own) != len(builtIn) {
		t.Fatalf("problems: %+v", r.Problems)
	}
	if _, err := UseLibrarySkills(builtIn, "claude-desktop"); err == nil {
		t.Error("Desktop's built-in skills were set aside for the library's")
	}
	if _, err := os.Stat(filepath.Join(a, "skills", "docx", "SKILL.md")); err != nil {
		t.Errorf("Desktop's own docx is gone: %v", err)
	}
	r, err = KeepAgentSkills(builtIn, "claude-desktop")
	if err != nil {
		t.Fatal(err)
	}
	for _, pr := range r.Problems {
		t.Errorf("still a problem: %+v", pr)
	}
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.Skills {
		if slices.Contains(builtIn, s.Name) && (slices.Contains(s.Agents, "claude-desktop") || !slices.Contains(s.Agents, "claude")) {
			t.Errorf("%s: %v", s.Name, s.Agents)
		}
	}
	// and the next sync doesn't bring them back
	r, err = Sync()
	if err != nil {
		t.Fatal(err)
	}
	for _, pr := range r.Problems {
		t.Errorf("after a sync: %+v", pr)
	}
	if s := read(t, filepath.Join(a, "skills", "pdf", "SKILL.md")); !strings.Contains(s, "Anthropic's") {
		t.Errorf("Desktop's own pdf changed:\n%s", s)
	}
}

// yxzlwz on X: signed in to claude.ai (the Claude folder, not Claude-3p),
// Claude Desktop lists only the account's skills, never a local one
// (usesLocalSkillStorage false in 2.7032), so the page says so in place of
// "reload to see them". With an account in Claude-3p too, where Desktop
// lists the library's skills on a gateway, it isn't said.
func TestDesktopAccountSkillsUnlisted(t *testing.T) {
	h := sandbox(t)
	p, p3 := desktopFiles(t, h)
	write(t, p, `{}`)
	view := func() AgentView {
		t.Helper()
		v, err := Read(nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range v.Agents {
			if a.ID == "claude-desktop" {
				return a
			}
		}
		t.Fatalf("no claude-desktop row: %+v", v.Agents)
		return AgentView{}
	}
	if a := view(); a.AccountSkills {
		t.Errorf("no skills-plugin yet, still said to list only the account's: %+v", a)
	}
	desktopAccount(t, filepath.Dir(p), "org", "acct", `{"skills":[]}`)
	if a := view(); a.Skills == "" || !a.AccountSkills {
		t.Errorf("claude.ai account's skills-plugin alone: %+v", a)
	}
	desktopAccount(t, filepath.Dir(p3), "org", "acct", `{"skills":[]}`)
	if a := view(); a.AccountSkills {
		t.Errorf("with Claude-3p's skills-plugin too: %+v", a)
	}
}

func TestDesktopListsLocal(t *testing.T) {
	for root, want := range map[string]bool{
		filepath.Join("a", "Claude-3p", "local-agent-mode-sessions", "skills-plugin", "o", "a"):        true,
		filepath.Join("a", "Claude-Magpie-3p", "local-agent-mode-sessions", "skills-plugin", "o", "a"): true,
		filepath.Join("a", "Claude", "local-agent-mode-sessions", "skills-plugin", "o", "a"):           false,
		filepath.Join("a", "Claude", "local-agent-mode-sessions", "skills-plugin", "o", "a") + "/":     false,
	} {
		if got := desktopListsLocal(root); got != want {
			t.Errorf("desktopListsLocal(%s) = %v, want %v", root, got, want)
		}
	}
}
