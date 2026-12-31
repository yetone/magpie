package library

import (
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// orcaBot makes a bot's home as Orca does: bot.json, its instructions and
// the link its agents have to skills in it.
func orcaBot(t *testing.T, h, folder, name string) string {
	t.Helper()
	dir := filepath.Join(h, ".orca", "bots", folder)
	write(t, filepath.Join(dir, "bot.json"), `{"id":"id-`+folder+`","name":"`+name+`","folder":"`+folder+`"}`)
	write(t, filepath.Join(dir, "AGENTS.md"), "You are "+name+".\n")
	write(t, filepath.Join(dir, "CLAUDE.md"), "@AGENTS.md\n")
	return dir
}

// botTree is every file below dir with what it holds, and each link with
// where it leads.
func botTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		switch {
		case d.Type()&os.ModeSymlink != 0:
			to, err := os.Readlink(p)
			out[rel] = "-> " + to
			return err
		case d.IsDir():
			out[rel] = "dir"
		default:
			b, err := os.ReadFile(p)
			out[rel] = string(b)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A bot made in Orca is given the skills picked for it and nothing else
// (#11377, MountainHigh168; rkVkTrovg3tuaNe on X): each arrives as a real
// folder in the bot's skills, the only kind Orca lists, whatever the other
// agents are given, and in no other bot's; unticked, it goes. bot.json,
// AGENTS.md and CLAUDE.md are Orca's and stay as they are.
func TestOrcaBotGetsTheSkillsPickedForIt(t *testing.T) {
	h := sandbox(t)
	rev, news := orcaBot(t, h, "reviewer", "Reviewer"), orcaBot(t, h, "news", "News")
	was, other := botTree(t, rev), botTree(t, news)

	tg := targetByID("orca#reviewer")
	if tg == nil || tg.Agent.Name != "Orca · Reviewer" || tg.Skills != filepath.Join(rev, "skills") || !tg.Copy {
		t.Fatalf("the bot's target: %+v", tg)
	}
	if tg.Instructions != "" || tg.MCP != nil {
		t.Errorf("a bot takes skills alone: instructions %q, mcp %+v", tg.Instructions, tg.MCP)
	}
	if id, err := Takes("Orca · Reviewer", "skills"); id != "orca#reviewer" || err != nil {
		t.Errorf("Takes skills: %q, %v", id, err)
	}
	for _, kind := range []string{"instructions", "mcp"} {
		if _, err := Takes("orca#reviewer", kind); err == nil {
			t.Errorf("a bot takes %s", kind)
		}
	}

	src := filepath.Join(h, "src", "skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"claude", "orca#reviewer"}))
	p := filepath.Join(rev, "skills", "pdf")
	if isLink(t, p) || !ours(p, "pdf") || read(t, filepath.Join(p, "SKILL.md")) != read(t, filepath.Join(skillDir("pdf"), "SKILL.md")) {
		t.Errorf("pdf in the bot's skills isn't magpie's copy: link %v, ours %v", isLink(t, p), ours(p, "pdf"))
	}
	if c := filepath.Join(h, ".claude", "skills", "pdf"); !ours(c, "pdf") {
		t.Error("Claude Code has no pdf")
	}
	if got := botTree(t, news); !maps.Equal(got, other) {
		t.Errorf("the other bot's folder changed: %v", got)
	}
	for _, f := range []string{"bot.json", "AGENTS.md", "CLAUDE.md"} {
		if read(t, filepath.Join(rev, f)) != was[f] {
			t.Errorf("%s changed:\n%s", f, read(t, filepath.Join(rev, f)))
		}
	}

	// the library's skill changes: so does the bot's copy
	write(t, filepath.Join(skillDir("pdf"), "more.md"), "More.\n")
	ok(t)(Sync())
	if read(t, filepath.Join(p, "more.md")) != "More.\n" {
		t.Error("the bot's copy isn't made again when the skill changes")
	}

	ok(t)(SkillAgents("pdf", []string{"claude"}))
	gone(t, p)
	if got := botTree(t, rev); len(got) != len(was)+1 || got["skills"] != "dir" {
		t.Errorf("unticked, the bot's folder holds %v", got)
	}
}

// Nothing is put in a bot's folder until the user picks the bot by name:
// not by an update or a sync, whatever the other agents have, and a new
// skill that goes to every agent leaves the bots out, whichever way it
// comes: the market with no agent named, a memory made a skill, a skill
// borrowed from another magpie. The page is told, for the ticks it starts
// with.
func TestOrcaBotsAreGivenNothingUnasked(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src", "skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"claude", "codex", "gemini"}))
	shared := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"claude"}}))

	// a bot made after that
	rev := orcaBot(t, h, "reviewer", "Reviewer")
	was := botTree(t, rev)
	ok(t)(Sync())
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := botTree(t, rev); !maps.Equal(got, was) {
		t.Errorf("a sync put something in the bot's folder: %v", got)
	}
	bot := false
	for _, a := range v.Agents {
		if a.ID == "orca#reviewer" {
			bot = true
			if a.Name != "Orca · Reviewer" || a.Skills == "" || a.MCP != "" || a.Instructions != "" {
				t.Errorf("the bot on the page: %+v", a)
			}
		}
		if a.PickOnly != (a.ID == "orca#reviewer") {
			t.Errorf("%s: pickOnly %v", a.ID, a.PickOnly)
		}
	}
	if !bot {
		t.Fatal("the bot isn't on the page")
	}

	for _, kind := range []string{"skills", "instructions"} {
		if got := givenHere(kind); !slices.Contains(got, "claude") || slices.Contains(got, "orca#reviewer") {
			t.Errorf("borrowed %s go to %v", kind, got)
		}
	}
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	l.Instructions.Agents = nil
	if got := skillAgentsOf(l); !slices.Contains(got, "claude") || slices.Contains(got, "orca#reviewer") {
		t.Errorf("a skill made from a memory goes to %v", got)
	}
}

// The market's skill, installed with no agent named, goes to every agent
// but the bots; named, it goes to the bot.
func TestMarketSkillLeavesOrcaBotsOut(t *testing.T) {
	h, _ := dlRepo(t, func(w http.ResponseWriter, r *http.Request, body []byte) { w.Write(body) })
	rev := orcaBot(t, h, "reviewer", "Reviewer")
	was := botTree(t, rev)
	ok(t)(InstallMarketSkill("owner/whole", "pdf", nil))
	if got := skillAgents(t, "pdf"); !slices.Contains(got, "claude") || slices.Contains(got, "orca#reviewer") {
		t.Errorf("pdf goes to %v", got)
	}
	if got := botTree(t, rev); !maps.Equal(got, was) {
		t.Errorf("something is in the bot's folder: %v", got)
	}
	ok(t)(SkillAgents("pdf", []string{"orca#reviewer"}))
	if !ours(filepath.Join(rev, "skills", "pdf"), "pdf") {
		t.Error("named, the bot has no pdf")
	}
}

// A bot's own skills are the user's or Orca's, made for that bot. They are
// never moved, replaced or deleted unasked: not listed to bring in from
// the agents, not swept with magpie's, and one by the name of a skill
// picked for the bot stays, whether it differs (the user is asked, even
// with the library's set to win over the other agents' own) or is the very
// same files.
func TestOrcaBotsOwnSkillsStay(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src", "skills")
	for _, n := range []string{"pdf", "notes", "maps"} {
		skill(t, filepath.Join(src, n), n, "About "+n)
	}
	ok(t)(InstallSkills(src, []string{"pdf", "notes", "maps"}, []string{}))

	rev := orcaBot(t, h, "reviewer", "Reviewer")
	own := filepath.Join(rev, "skills")
	skill(t, filepath.Join(own, "standup"), "standup", "Made in Orca")
	skill(t, filepath.Join(own, "pdf"), "pdf", "The bot's own way with PDFs")
	skill(t, filepath.Join(own, "notes"), "notes", "About notes") // the library's very files
	elsewhere := filepath.Join(h, "mine", "linked")
	skill(t, elsewhere, "linked", "The user's, linked in")
	if err := os.Symlink(elsewhere, filepath.Join(own, "linked")); err != nil {
		t.Logf("no link made (%v), so none tried", err)
	}
	was := botTree(t, rev)
	if !sameTree(filepath.Join(own, "notes"), skillDir("notes")) {
		t.Fatal("the bot's notes aren't the library's very files")
	}

	for _, way := range []string{OwnAsk, OwnKeep, OwnLibrary} {
		if _, err := SetSkillOwnWay(way); err != nil {
			t.Fatal(err)
		}
		r, err := SomeSkillsAgents([]string{"pdf", "notes", "maps"}, []string{"orca#reviewer"}, true)
		if err != nil {
			t.Fatal(err)
		}
		asked := slices.ContainsFunc(r.Problems, func(p Problem) bool { return p.Agent == "orca#reviewer" && p.What == "skill:pdf" && p.Own })
		if asked != (way != OwnKeep) || len(r.Problems) > 1 {
			t.Errorf("%s: problems %+v", way, r.Problems)
		}
		if !ours(filepath.Join(own, "maps"), "maps") {
			t.Errorf("%s: maps, which the bot had none of, isn't there", way)
		}
		r, err = SomeSkillsAgents([]string{"pdf", "notes", "maps"}, []string{"orca#reviewer"}, false)
		if err != nil || len(r.Problems) > 0 {
			t.Fatalf("%s: unticked: %v %+v", way, err, r)
		}
		if got := botTree(t, rev); !maps.Equal(got, was) {
			t.Fatalf("%s: the bot's own changed:\n%v\nwant\n%v", way, got, was)
		}
	}

	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range v.FoundSkills {
		if slices.Contains(f.Agents, "orca#reviewer") || slices.Contains(f.Copies, "orca#reviewer") {
			t.Errorf("%s, the bot's own, is listed to bring in", f.Name)
		}
	}
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if s := sameNameSkills(l); len(s) > 0 {
		t.Errorf("listed to settle with the library's: %+v", s)
	}

	// asked, the user settles it for the library's: the bot's own is kept
	// with the backups
	ok(t)(UseLibrarySkill("pdf", "orca#reviewer"))
	if !ours(filepath.Join(own, "pdf"), "pdf") || !slices.Contains(skillAgents(t, "pdf"), "orca#reviewer") {
		t.Error("the library's pdf isn't the bot's")
	}
	kept := false
	for p, s := range botTree(t, BackupDir()) {
		kept = kept || strings.HasSuffix(p, "SKILL.md") && strings.Contains(s, "The bot's own way with PDFs")
	}
	if !kept {
		t.Error("the bot's own pdf isn't kept with the backups")
	}
}

// A bot deleted in Orca goes from the Library with no trace: its folder
// isn't made again for the skills it had ticked.
func TestOrcaBotDeletedGoes(t *testing.T) {
	h := sandbox(t)
	rev := orcaBot(t, h, "reviewer", "Reviewer")
	src := filepath.Join(h, "src", "skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"orca#reviewer"}))
	if err := os.RemoveAll(rev); err != nil {
		t.Fatal(err)
	}
	if targetByID("orca#reviewer") != nil {
		t.Error("still a target")
	}
	ok(t)(Sync())
	if v, err := Read(nil); err != nil || slices.ContainsFunc(v.Agents, func(a AgentView) bool { return strings.HasPrefix(a.ID, "orca#") }) {
		t.Errorf("still on the page (%v)", err)
	}
	gone(t, rev)

	// one with bot.json gone alone is no bot either, and what is in its
	// folder stays
	news := orcaBot(t, h, "news", "News")
	ok(t)(SkillAgents("pdf", []string{"orca#news"}))
	if err := os.Remove(filepath.Join(news, "bot.json")); err != nil {
		t.Fatal(err)
	}
	was := botTree(t, news)
	ok(t)(Sync())
	if got := botTree(t, news); !maps.Equal(got, was) {
		t.Errorf("a folder that is no bot changed: %v", got)
	}
}
