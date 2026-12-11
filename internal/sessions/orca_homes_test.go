package sessions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// putOrcaFile writes the fixture from, with the native id own made id
// and each of swaps' pairs replaced, at path, a day old, and gives back
// path. Orca runs the user's own Codex and Claude Code, so what they
// write in Orca's homes is the CLI's own transcript: the fixtures are
// real Codex and Claude Code bytes, with what Orca's launch changes in
// them (Codex's originator is Orca's app-server clientInfo name,
// "orca_desktop"; Claude Code's entrypoint is "orca", its
// CLAUDE_CODE_ENTRYPOINT) and the bot's folder as the cwd.
func putOrcaFile(t *testing.T, from, own, id, path string, swaps ...string) string {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.ReplaceAll(string(data), own, id)
	body = strings.NewReplacer(swaps...).Replace(body)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-24 * time.Hour)
	os.Chtimes(path, old, old)
	return path
}

// lyj1115 on X: Orca's bot chats (and its other chats) on an account
// signed in in Orca never went through the gateway and were in no
// Sessions list. Orca runs Codex in a home of its own for such an
// account, <userData>/codex-accounts/<account>/home, and mirrors the
// selected one into <userData>/codex-runtime-home/home; Claude Code in
// <userData>/claude-profiles/<account>/home. Their sessions are listed
// now, as Codex's and Claude Code's, named by Orca, read only, and the
// user's own rollout Orca hard-links into its mirror is still one
// session, the user's.
func TestOrcaHomesSessions(t *testing.T) {
	_, codexHome := manageSetup(t)
	freshOrcaTitles(t)
	data := orcaUserData()
	if data == "" {
		t.Fatal("no userData folder for Orca")
	}
	const (
		botCodex   = "019b1a2c-0000-7000-8000-0000000bc0d1"
		mirrorOnly = "019b1a2c-0000-7000-8000-0000000bc0d2"
		botClaude  = "aaaaaaaa-1111-4222-8333-0000000bc0d3"
		botCwd     = "/Users/u/.orca/bots/release-notes"
	)
	codexFixture := filepath.Join("testdata", "codex", "sessions", codexDay, codexOwn)
	orcaCodex := []string{`"originator":"codex_cli_rs"`, `"originator":"orca_desktop"`, `"source":"cli"`, `"source":"vscode"`, "/work/it's", botCwd}
	accountRollout := putOrcaFile(t, codexFixture, mgCX, botCodex,
		filepath.Join(data, "codex-accounts", "acct-7f3a", "home", "sessions", codexDay, strings.Replace(codexOwn, mgCX, botCodex, 1)), orcaCodex...)
	mirror := filepath.Join(data, "codex-runtime-home", "home", "sessions", codexDay)
	mirrorRollout := putOrcaFile(t, codexFixture, mgCX, mirrorOnly,
		filepath.Join(mirror, strings.Replace(codexOwn, mgCX, mirrorOnly, 1)), orcaCodex...)
	// the user's own rollout, hard-linked into the mirror as Orca's
	// session bridge does (linkCodexSessionFile)
	ownRollout := filepath.Join(codexHome, "sessions", codexDay, codexOwn)
	linked := filepath.Join(mirror, codexOwn)
	if err := os.Link(ownRollout, linked); err != nil {
		t.Fatal(err)
	}
	// an account home whose history Orca shares: its folders are links to
	// the user's own, read there already
	shared := filepath.Join(data, "codex-accounts", "acct-shared", "home")
	os.MkdirAll(shared, 0o755)
	sharedLink := os.Symlink(filepath.Join(codexHome, "sessions"), filepath.Join(shared, "sessions")) == nil
	ccFixture := filepath.Join("testdata", "claude", "projects", "-work-app", mgCC+".jsonl")
	profileTranscript := putOrcaFile(t, ccFixture, mgCC, botClaude,
		filepath.Join(data, "claude-profiles", "acct-c1", "home", "projects", "-Users-u--orca-bots-triage", botClaude+".jsonl"),
		// its own replies: the user's message ids would make it a resumed
		// copy of the user's session, whose calls are counted there
		`"cwd":"/work/app"`, `"cwd":"/Users/u/.orca/bots/triage"`, `"msg_`, `"msg_orca_`, `"req_`, `"req_orca_`)
	// Orca's names for its chats
	newOrcaStore(t, OrcaTitleDBPath(), []orcaChat{
		orcaChatOf(t, "b1000000-0000-0000-0000-000000000001", "codex", botCodex, "Slack 机器人：发布说明", "", 200),
		orcaChatOf(t, "b1000000-0000-0000-0000-000000000002", "claude", botClaude, "Linear 机器人：分诊", "", 200),
	})
	Reset()

	ss := List(0)
	for _, c := range []struct{ agent, id, title, cwd string }{
		{"codex", botCodex, "Slack 机器人：发布说明", botCwd},
		{"codex", mirrorOnly, "Add a README", botCwd},
		{"claude", botClaude, "Linear 机器人：分诊", "/Users/u/.orca/bots/triage"},
	} {
		s := find(t, ss, c.agent, c.id)
		if s.App != "" || !s.ReadOnly || s.Resume != "" {
			t.Errorf("Orca's %s session %s not Codex's or Claude Code's own, read only: %+v", c.agent, c.id, s)
		}
		if s.Title != c.title || s.Cwd != c.cwd || len(s.Models) == 0 || s.Last.IsZero() {
			t.Errorf("Orca's %s session %s: title %q cwd %q models %v last %v, want %q in %q", c.agent, c.id, s.Title, s.Cwd, s.Models, s.Last, c.title, c.cwd)
		}
	}
	own := 0
	for _, s := range ss {
		if s.Agent == "codex" && s.ID == mgCX {
			own++
			if s.ReadOnly || s.Path != ownRollout {
				t.Errorf("the user's own session taken for Orca's copy: %+v", s)
			}
		}
	}
	if own != 1 {
		t.Errorf("the user's own Codex session listed %d times, want 1", own)
	}
	if !sharedLink {
		t.Log("no symlink here: the shared account home is not tried")
	}

	// the Sessions page's tab and list count them once
	counts := map[string]int{}
	for _, a := range Agents() {
		counts[a.Agent] = a.Count
	}
	if counts["codex"] != 3 || counts["claude"] != 3 {
		t.Errorf("Agents() = %v, want Codex 3 (the user's and Orca's two), Claude Code 3", counts)
	}
	m, ok := findManaged(ListAgent("codex"), botCodex)
	if !ok || m.Deletable {
		t.Errorf("Orca's Codex session in the Codex list: %+v, %v (want listed, not deletable)", m, ok)
	}

	// their calls are Codex's and Claude Code's, as the gateway counts
	// Orca's Codex turns as Codex's (codexForHost)
	byFile := map[string][]Call{}
	for _, c := range Calls(time.Time{}) {
		byFile[c.File] = append(byFile[c.File], c)
	}
	for _, p := range []string{accountRollout, mirrorRollout, profileTranscript} {
		if len(byFile[p]) == 0 {
			t.Errorf("no calls from %s", p)
		}
		for _, c := range byFile[p] {
			if c.Agent != "codex" && c.Agent != "claude" {
				t.Errorf("Orca's call counted as %s's: %+v", c.Agent, c)
			}
		}
	}
	if len(byFile[linked]) != 0 {
		t.Errorf("the user's rollout counted again through Orca's hard link: %d calls", len(byFile[linked]))
	}
	if len(byFile[ownRollout]) == 0 {
		t.Error("the user's own rollout lost its calls to Orca's hard link")
	}

	// one session found alone, as its row's sheet asks for it
	if s, ok := FindOne("claude", botClaude); !ok || !s.ReadOnly || s.Title != "Linear 机器人：分诊" {
		t.Errorf("FindOne(claude, Orca's) = %+v, %v", s, ok)
	}
	if got, err := TranscriptOf(find(t, ss, "codex", botCodex)); err != nil || len(got.Parts) == 0 {
		t.Errorf("Orca's Codex session's transcript: %d parts, %v", len(got.Parts), err)
	}

	// the folders are named where magpie says what it reads
	dirs := Dirs()
	for _, d := range []string{
		filepath.Join(data, "codex-accounts", "acct-7f3a", "home"),
		filepath.Join(data, "codex-runtime-home", "home"),
		filepath.Join(data, "claude-profiles", "acct-c1", "home"),
	} {
		if !slices.Contains(dirs, d) {
			t.Errorf("Dirs() has no %s: %v", d, dirs)
		}
	}
	if sharedLink && slices.Contains(dirs, shared) {
		t.Errorf("Dirs() names the shared account home %s, a link to the user's own", shared)
	}
}

// With an agent's sessions not to be read, Orca's homes of it are not
// read either.
func TestOrcaHomesFollowConsent(t *testing.T) {
	manageSetup(t)
	data := orcaUserData()
	const id = "019b1a2c-0000-7000-8000-0000000bc0e1"
	putOrcaFile(t, filepath.Join("testdata", "codex", "sessions", codexDay, codexOwn), mgCX, id,
		filepath.Join(data, "codex-accounts", "acct-1", "home", "sessions", codexDay, strings.Replace(codexOwn, mgCX, id, 1)))
	putOrcaFile(t, filepath.Join("testdata", "claude", "projects", "-work-app", mgCC+".jsonl"), mgCC, "bbbbbbbb-1111-4222-8333-0000000bc0e2",
		filepath.Join(data, "claude-profiles", "acct-1", "home", "projects", "-p", "bbbbbbbb-1111-4222-8333-0000000bc0e2.jsonl"))
	if err := SetReads(new(bool), map[string]bool{"claude": false, "codex": false}); err != nil {
		t.Fatal(err)
	}
	Reset()
	if l := List(0); len(l) != 0 {
		t.Errorf("List read %d sessions with Codex and Claude Code not to be read: %+v", len(l), l)
	}
	if f := traceLineFiles(); len(f) != 0 {
		t.Errorf("the trace reader lists %d files", len(f))
	}
	if _, ok := FindOne("claude", "bbbbbbbb-1111-4222-8333-0000000bc0e2"); ok {
		t.Error("FindOne read Orca's Claude Code folder")
	}
}

// Orca's mirror home holds a hard link of every rollout the user has: it
// is told from Orca's own by the listing alone (name, size and time), so
// a poll reads none of them to find out. One that differs, or that only
// shares a name, is Orca's, left to distinctCodexFiles.
func TestOrcaCopiesFromTheListing(t *testing.T) {
	own := filepath.Join("codex", "sessions", codexDay, codexOwn)
	other := filepath.Join("codex", "sessions", codexDay, "rollout-2026-09-20T16-00-00-019b1a2c-0000-7000-8000-000000000001.jsonl")
	lists := [][]file{{{path: own, size: 100, mod: 5}, {path: other, size: 7, mod: 9}}}
	mirror := filepath.Join("orca", "codex-runtime-home", "home", "sessions", codexDay)
	fs := []file{
		{path: filepath.Join(mirror, codexOwn), size: 100, mod: 5},                               // the hard link
		{path: filepath.Join(mirror, filepath.Base(other)), size: 8, mod: 9},                     // grown since: Orca's to tell
		{path: filepath.Join(mirror, "rollout-2026-09-20T17-00-00-orca.jsonl"), size: 1, mod: 1}, // Orca's alone
	}
	got := orcaCopies(fs, lists)
	if len(got) != 2 || got[0].path != fs[1].path || got[1].path != fs[2].path {
		t.Errorf("orcaCopies = %+v, want the two that are not the user's", got)
	}
	if got := orcaCopies(fs, nil); len(got) != 3 {
		t.Errorf("with nothing of the user's listed, orcaCopies dropped %d", 3-len(got))
	}
}
