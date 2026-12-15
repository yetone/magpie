package library

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
)

// onLinkOS makes the sync judge links as it does on that system.
func onLinkOS(t *testing.T, sys string) {
	t.Helper()
	old := linkOS
	linkOS = sys
	t.Cleanup(func() { linkOS = old })
}

// agyLinkedAsBefore gives Antigravity links as magpie did before #9867,
// to start from what an update finds; the func it returns ends that.
func agyLinkedAsBefore(t *testing.T) func() {
	t.Helper()
	old := linkBlind
	linkBlind = nil
	t.Cleanup(func() { linkBlind = old })
	return func() { linkBlind = old }
}

// agyAt holds agy's version and the app's, as agyVersion reads them.
func agyAt(t *testing.T, versions map[string]string) {
	t.Helper()
	was := agyVersion
	agyVersion = func(a *agent.Agent) string { return versions[a.ID] }
	t.Cleanup(func() { agyVersion = was })
}

// #9867 (kanshenmekanbiu on X; Linon419's table on magpie 0.1.6343): agy
// 1.5.29 on macOS refuses a read_file of a skill's SKILL.md through
// magpie's symlink in ~/.gemini/config/skills, and reads the same file at
// its real path, or a real folder there. So Antigravity is given marked
// copies on every system, as on Windows: the links an update finds become
// copies, an edit the user made in one goes to the library and to every
// agent rather than being copied over, a change in the library is copied
// again, and Claude Code keeps its links.
func TestAgyGetsCopiesOnEverySystem(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("magpie's link on Windows may be a junction, which agy has been given copies for already (TestJunctionBlindAgentsGetCopies)")
	}
	for _, sys := range []string{"darwin", "linux"} {
		t.Run(sys, func(t *testing.T) {
			h, cfg := antigravity(t)
			onLinkOS(t, sys)
			agyAt(t, map[string]string{"agy": "1.5.30"})
			src := filepath.Join(h, "src/skills")
			skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
			skill(t, filepath.Join(src, "xlsx"), "xlsx", "Edit spreadsheets")
			linkedBefore := agyLinkedAsBefore(t)
			ok(t)(InstallSkills(src, []string{"pdf", "xlsx"}, []string{"agy", "claude"}))
			ag, cl := filepath.Join(cfg, "skills"), filepath.Join(h, ".claude/skills")
			if !isLink(t, filepath.Join(ag, "pdf")) {
				t.Fatal("no link of the old kind to start from")
			}
			linkedBefore()

			if tg := targetByID("agy"); tg == nil || !tg.Copy {
				t.Fatalf("agy on %s: %+v", sys, tg)
			}
			if tg := targetByID("claude"); tg == nil || tg.Copy {
				t.Fatalf("claude on %s: %+v", sys, tg)
			}
			// the update's first sync
			ok(t)(Sync())
			for _, n := range []string{"pdf", "xlsx"} {
				if p := filepath.Join(ag, n); isLink(t, p) || !ours(p, n) {
					t.Fatalf("agy's %s isn't magpie's copy after the update", n)
				}
				if !isLink(t, filepath.Join(cl, n)) {
					t.Fatalf("Claude Code's %s isn't a link", n)
				}
			}
			v := routerView(t)
			if a := agentView(t, v, "agy"); !a.MustCopy || a.How != HowCopy || a.CopyWhy != copyLinks {
				t.Errorf("agy: must copy %v, how %q, why %q", a.MustCopy, a.How, a.CopyWhy)
			}
			if a := agentView(t, v, "claude"); a.How != HowLink || a.CopyWhy != "" {
				t.Errorf("claude: how %q, why %q", a.How, a.CopyWhy)
			}

			// the user edits agy's copy, then syncs (twice: the next start)
			time.Sleep(20 * time.Millisecond)
			write(t, filepath.Join(ag, "pdf/SKILL.md"), "---\nname: pdf\ndescription: Edited in agy\n---\n")
			for range 2 {
				ok(t)(Sync())
				for _, p := range []string{filepath.Join(ag, "pdf"), filepath.Join(cl, "pdf"), filepath.Join(src, "pdf")} {
					if s := read(t, filepath.Join(p, "SKILL.md")); !strings.Contains(s, "Edited in agy") {
						t.Fatalf("%s after a sync:\n%s", p, s)
					}
				}
				if p := filepath.Join(ag, "pdf"); isLink(t, p) || !ours(p, "pdf") {
					t.Fatal("agy's edited pdf isn't magpie's copy any more")
				}
			}

			// the library's changes: behind till a sync, then copied again
			time.Sleep(20 * time.Millisecond)
			write(t, filepath.Join(src, "xlsx/SKILL.md"), "---\nname: xlsx\ndescription: Changed\n---\n")
			v = routerView(t)
			for _, s := range v.Skills {
				if s.Name == "xlsx" && !slices.Contains(s.Behind, "agy") {
					t.Errorf("xlsx behind: %v", s.Behind)
				}
			}
			ok(t)(Sync())
			if s := read(t, filepath.Join(ag, "xlsx/SKILL.md")); !strings.Contains(s, "Changed") {
				t.Errorf("agy's xlsx wasn't copied again:\n%s", s)
			}
		})
	}
}

// The skill router's entry is a folder whose paths lead to each skill
// through a link, which agy refuses to read as it refuses a skill's: with
// the router on, agy keeps a copy of each skill of its own and no router
// entry, the one an update finds taken out; Claude Code keeps the router.
func TestAgyRouterGivesCopies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("agy has had copies and no router on Windows already")
	}
	h, cfg := antigravity(t)
	onLinkOS(t, "darwin")
	agyAt(t, map[string]string{"agy": "1.5.30"})
	src := filepath.Join(h, "src/skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	skill(t, filepath.Join(src, "xlsx"), "xlsx", "Edit spreadsheets")
	linkedBefore := agyLinkedAsBefore(t)
	ok(t)(InstallSkills(src, []string{"pdf", "xlsx"}, []string{"agy", "claude"}))
	ok(t)(SetSkillRouter(true))
	ag, cl := filepath.Join(cfg, "skills"), filepath.Join(h, ".claude/skills")
	if !routerOurs(filepath.Join(ag, RouterSkill)) {
		t.Fatal("no router entry of the old kind to start from")
	}
	linkedBefore()

	ok(t)(Sync())
	if _, err := os.Lstat(filepath.Join(ag, RouterSkill)); !os.IsNotExist(err) {
		t.Errorf("agy keeps the router's entry: %v", err)
	}
	for _, n := range []string{"pdf", "xlsx"} {
		if p := filepath.Join(ag, n); isLink(t, p) || !ours(p, n) {
			t.Errorf("agy's %s isn't magpie's copy", n)
		}
		if _, err := os.Lstat(filepath.Join(cl, n)); !os.IsNotExist(err) {
			t.Errorf("Claude Code has its own %s beside the router: %v", n, err)
		}
	}
	if !routerOurs(filepath.Join(cl, RouterSkill)) {
		t.Error("Claude Code lost the router")
	}
	v := routerView(t)
	if a := agentView(t, v, "agy"); a.SkillRouter != routerCopies {
		t.Errorf("agy's router: %q", a.SkillRouter)
	}
	if a := agentView(t, v, "claude"); a.SkillRouter != "on" {
		t.Errorf("claude's router: %q", a.SkillRouter)
	}
}

// agy from 1.5.16 reads ~/.agents/skills too, and is given no entry of
// its own for what is there (#8390): what magpie keeps there is a copy
// while it does, the links an update finds made copies, an edit made in
// one taken into the library; an agy that doesn't read the folder has
// links there again, and its own copy.
func TestAgySharedFolderGetsCopies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("magpie's link on Windows may be a junction, which agy has been given copies for already")
	}
	h, cfg := antigravity(t)
	onLinkOS(t, "darwin")
	versions := map[string]string{"agy": "1.5.30"}
	agyAt(t, versions)
	src := filepath.Join(h, "src/skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	linkedBefore := agyLinkedAsBefore(t)
	ok(t)(SetSkillsWhere(SkillsInShared))
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"agy", "claude"}))
	shared, own, cl := filepath.Join(sharedSkillsDir(), "pdf"), filepath.Join(cfg, "skills/pdf"), filepath.Join(h, ".claude/skills/pdf")
	if !isLink(t, shared) {
		t.Fatal("no link of the old kind in ~/.agents/skills to start from")
	}
	linkedBefore()

	ok(t)(Sync())
	if isLink(t, shared) || !ours(shared, "pdf") {
		t.Fatal("~/.agents/skills/pdf isn't magpie's copy after the update")
	}
	if _, err := os.Lstat(own); !os.IsNotExist(err) {
		t.Errorf("agy has a second pdf beside ~/.agents/skills: %v", err)
	}
	if !isLink(t, cl) {
		t.Error("Claude Code's pdf isn't a link")
	}

	// the user edits the shared copy, then syncs
	time.Sleep(20 * time.Millisecond)
	write(t, filepath.Join(shared, "SKILL.md"), "---\nname: pdf\ndescription: Edited in ~/.agents\n---\n")
	for range 2 {
		ok(t)(Sync())
		for _, p := range []string{shared, cl, filepath.Join(src, "pdf")} {
			if s := read(t, filepath.Join(p, "SKILL.md")); !strings.Contains(s, "Edited in ~/.agents") {
				t.Fatalf("%s after a sync:\n%s", p, s)
			}
		}
		if isLink(t, shared) || !ours(shared, "pdf") {
			t.Fatal("the edited shared copy isn't magpie's copy any more")
		}
	}
	// the library's changes: the shared copy is made again
	time.Sleep(20 * time.Millisecond)
	write(t, filepath.Join(src, "pdf/SKILL.md"), "---\nname: pdf\ndescription: Changed\n---\n")
	ok(t)(Sync())
	if s := read(t, filepath.Join(shared, "SKILL.md")); !strings.Contains(s, "Changed") {
		t.Errorf("the shared copy wasn't made again:\n%s", s)
	}

	// an agy that doesn't read ~/.agents/skills: a link there again, and
	// its own copy
	versions["agy"] = "1.5.15"
	ok(t)(Sync())
	if !isLink(t, shared) {
		t.Error("~/.agents/skills/pdf is still a copy with no agy reading it")
	}
	if isLink(t, own) || !ours(own, "pdf") {
		t.Error("an agy not reading ~/.agents/skills has no copy of its own")
	}
}

// Goose's own folder is ~/.agents/skills: while agy reads it too, the
// skill magpie gives Goose there is a copy, and Goose's row says why;
// with no agy reading it, a link as before.
func TestAgyReadingSharedGivesItsHoldersCopies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("magpie's link on Windows may be a junction, which agy has been given copies for already")
	}
	h, _ := antigravity(t)
	onLinkOS(t, "darwin")
	versions := map[string]string{"agy": "1.5.15"}
	agyAt(t, versions)
	src := filepath.Join(h, "src/skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"goose"}))
	shared := filepath.Join(sharedSkillsDir(), "pdf")
	if !isLink(t, shared) {
		t.Fatal("Goose's pdf isn't a link with no agy reading ~/.agents/skills")
	}
	if a := agentView(t, routerView(t), "goose"); a.How != HowLink || a.CopyWhy != "" {
		t.Errorf("goose before: how %q, why %q", a.How, a.CopyWhy)
	}

	versions["agy"] = "1.5.16"
	ok(t)(Sync())
	if isLink(t, shared) || !ours(shared, "pdf") {
		t.Fatal("Goose's pdf isn't magpie's copy with agy reading ~/.agents/skills")
	}
	a := agentView(t, routerView(t), "goose")
	if a.How != HowCopy || a.CopyWhy != copyShared || !slices.Contains(a.CopyWith, targetByID("agy").Agent.Name) {
		t.Errorf("goose: how %q, why %q, with %v", a.How, a.CopyWhy, a.CopyWith)
	}
}

// An agy in WSL gets copies too, not links to magpie's copy in the
// distro: an edit made through the link an update finds there goes to
// the library first.
func TestWSLAgyGetsCopies(t *testing.T) {
	sandbox(t)
	root := t.TempDir()
	dh := filepath.Join(root, "home", "me")
	write(t, filepath.Join(dh, ".gemini/antigravity-cli/settings.json"), "{}\n")
	write(t, filepath.Join(dh, ".claude/settings.json"), "{}\n")
	t.Cleanup(agent.FakeWSL(map[string]string{
		"Ubuntu-24.04": "home:/home/me\nbin:agy /home/me/.local/bin/agy\ndir:.gemini/antigravity-cli\ndir:.claude\n",
	}, map[string]string{"Ubuntu-24.04": root}))
	const wslAgy = "agy@wsl:Ubuntu-24.04"
	tg := targetByID(wslAgy)
	if tg == nil {
		t.Fatalf("WSL agy isn't a target: %v", ids(Targets()))
	}
	if !tg.Copy {
		t.Fatalf("WSL agy: %+v", tg)
	}
	if c := targetByID(wslClaude); c == nil || c.Copy {
		t.Fatalf("WSL claude: %+v", c)
	}
	if why, _ := (&Library{}).copyWhy(tg, nil); why != copyLinks {
		t.Errorf("WSL agy's copies say %q", why)
	}
	if runtime.GOOS == "windows" {
		return // the distro's links are made by its ln, faked off Windows only
	}

	src := filepath.Join(home(), "src", "skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	linkedBefore := agyLinkedAsBefore(t)
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{wslAgy, wslClaude}))
	ag := filepath.Join(dh, ".gemini/config/skills/pdf")
	if !isLink(t, ag) {
		t.Fatal("no link of the old kind to start from")
	}
	time.Sleep(20 * time.Millisecond)
	write(t, filepath.Join(ag, "SKILL.md"), "---\nname: pdf\ndescription: Edited through agy's link\n---\n")
	linkedBefore()

	for range 2 {
		ok(t)(Sync())
		if isLink(t, ag) || !ours(ag, "pdf") {
			t.Fatal("WSL agy's pdf isn't magpie's copy after the update")
		}
		for _, p := range []string{ag, filepath.Join(src, "pdf"), filepath.Join(dh, ".claude/skills/pdf")} {
			if s := read(t, filepath.Join(p, "SKILL.md")); !strings.Contains(s, "Edited through agy's link") {
				t.Fatalf("%s after a sync:\n%s", p, s)
			}
		}
	}
	if !isLink(t, filepath.Join(dh, ".claude/skills/pdf")) {
		t.Error("WSL Claude Code's pdf isn't a link")
	}
}
