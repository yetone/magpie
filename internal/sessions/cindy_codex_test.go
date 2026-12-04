package sessions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// codexDay is the folder of testdata/codex's first rollout, as Codex's
// sessions folder has it.
const codexDay = "2026/09/20"

const codexOwn = "rollout-2026-09-20T15-48-28-01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd.jsonl"

// putCindyRollout writes testdata/codex's first rollout into the Codex
// home home as thread id's, run on Cindy's gateway provider as Cindy's
// Codex runs every request (its model_provider "cindy_gateway"), and
// gives back its path. Cindy runs the Codex CLI itself, so its rollouts
// are Codex's own.
func putCindyRollout(t *testing.T, home, id string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "codex", "sessions", codexDay, codexOwn))
	if err != nil {
		t.Fatal(err)
	}
	const own = "01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"
	body := strings.ReplaceAll(string(data), own, id)
	body = strings.Replace(body, `"model_provider":"openai"`, `"model_provider":"cindy_gateway"`, 1)
	p := filepath.Join(home, "sessions", codexDay, strings.Replace(codexOwn, own, id, 1))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-24 * time.Hour)
	os.Chtimes(p, old, old)
	return p
}

// SeraphHsing on X: Cindy runs Codex in a Codex home of its own,
// <Cindy data>/codex-home (its getDesktopCodexHome), and in one for each
// ChatGPT account it signs in, <Cindy data>/codex-accounts/<sha256 of
// the owner>/<provider> (its codexAccountHome). Their rollouts were read
// nowhere, so the Requests page had none of Cindy's Codex requests. They
// are Cindy's sessions and calls, never Codex's too, and a rollout Cindy
// copied from the user's own Codex home unchanged is counted once, as
// the user's own.
func TestCindyCodexSessions(t *testing.T) {
	cindySetup(t)
	codex := os.Getenv("CODEX_HOME")
	ownRollout := filepath.Join(codex, "sessions", codexDay, codexOwn)
	ownCalls := func() int {
		n := 0
		for _, c := range Calls(time.Time{}) {
			if c.File == ownRollout {
				if c.Agent != "codex" {
					t.Errorf("the user's own Codex call as %s's: %+v", c.Agent, c)
				}
				n++
			}
		}
		return n
	}
	own := ownCalls()
	if own == 0 {
		t.Fatal("no calls in the user's own Codex home")
	}

	cindy := CindyDirs()
	const home, account = "019a5c2e-0000-7000-8000-00000000c1d1", "019a5c2e-0000-7000-8000-00000000c1d2"
	homeRollout := putCindyRollout(t, filepath.Join(cindy[1], "codex-home"), home)
	accountRollout := putCindyRollout(t, filepath.Join(cindy[0], "codex-accounts", strings.Repeat("ab", 32), "openai"), account)
	// a thread the user went on with in Cindy, copied as it was
	copied := filepath.Join(cindy[1], "codex-home", "sessions", codexDay, codexOwn)
	data, err := os.ReadFile(ownRollout)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copied, data, 0o600); err != nil {
		t.Fatal(err)
	}
	Reset()

	ss := List(0)
	for _, id := range []string{home, account} {
		s := find(t, ss, "codex", id)
		if s.App != "cindy" || !s.ReadOnly || s.Resume != "" {
			t.Errorf("Cindy's Codex session %s: %+v", id, s)
		}
	}
	if s := find(t, ss, "codex", "01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"); s.App != "" {
		t.Errorf("the user's own Codex session taken for Cindy's: %+v", s)
	}

	byFile := map[string][]Call{}
	for _, c := range Calls(time.Time{}) {
		if c.File == homeRollout || c.File == accountRollout || c.File == copied {
			byFile[c.File] = append(byFile[c.File], c)
		}
	}
	for _, p := range []string{homeRollout, accountRollout} {
		if len(byFile[p]) != own {
			t.Errorf("%d calls from %s, want %d", len(byFile[p]), p, own)
		}
		for _, c := range byFile[p] {
			if c.Agent != "cindy" {
				t.Errorf("Cindy's Codex call counted as %s's: %+v", c.Agent, c)
			}
		}
	}
	if len(byFile[copied]) != 0 {
		t.Errorf("Cindy's unchanged copy of the user's thread counted again: %+v", byFile[copied])
	}
	if n := ownCalls(); n != own {
		t.Errorf("the user's own thread has %d calls with Cindy's copy, want %d", n, own)
	}

	// what was said, as the Requests page reads it: the turn's first call
	// has the prompt
	said := 0
	for _, c := range byFile[homeRollout] {
		if !HasContent("cindy") || !CallHasContent(c) {
			t.Fatalf("no content for Cindy's Codex call %+v", c)
		}
		got, err := ContentOf(c)
		if err != nil {
			t.Fatalf("Cindy's Codex call's content: %v", err)
		}
		said += len(got.Input)
	}
	if said == 0 {
		t.Fatalf("nothing said in Cindy's Codex calls %+v", byFile[homeRollout])
	}
	c := byFile[homeRollout][0]
	if found, ok := FindCall(home, c.Time.Add(-time.Second), c.Time.Add(time.Second), c.Time); !ok || found.Agent != "cindy" {
		t.Fatalf("FindCall: %+v, %v", found, ok)
	}

	// Usage on the Sessions page counts them as Cindy's
	st := StatsFor(0)
	agents := map[string]string{}
	for _, s := range st.Sessions {
		agents[s.ID] = s.Agent
	}
	if agents[home] != "cindy" || agents[account] != "cindy" || agents["01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"] != "codex" {
		t.Errorf("the sessions' agents in the stats: %v", agents)
	}
	var cindyTokens int
	for _, d := range st.Days {
		for _, u := range d.Usage {
			if u.Agent == "cindy" && strings.HasPrefix(u.Model, "gpt-") {
				cindyTokens += u.Input
			}
		}
	}
	if cindyTokens == 0 {
		t.Errorf("no Codex tokens of Cindy's in the days: %+v", st.Days)
	}

	if !slices.Contains(Found(), "cindy") {
		t.Errorf("Found() = %v", Found())
	}
	if !slices.ContainsFunc(Dirs(), func(d string) bool { return d == filepath.Join(cindy[1], "codex-home") }) {
		t.Errorf("Cindy's Codex home not among %v", Dirs())
	}
}

// Cindy's Pi runs each subagent it dispatches as a Pi of its own, its
// session in <pi-agent-home>/runtime/pi-subagent-runs/<parent session>/
// <run>/sessions (Cindy's piSubagentRunRoot). Their requests were read
// nowhere (SeraphHsing on X); they are Cindy's calls, each once.
func TestCindySubagentRuns(t *testing.T) {
	global, _ := cindySetup(t)
	const run = "7c0e9a52-3d1f-4b6e-9a2c-5e8f1d0b4a77"
	const id = run + "-1"
	lines := []string{
		`{"type":"session","version":3,"id":"` + id + `","timestamp":"2026-11-03T09:30:52.410Z","cwd":"/work/app"}`,
		`{"type":"model_change","id":"a1b2c3d4","parentId":null,"timestamp":"2026-11-03T09:30:52.611Z","provider":"relay","modelId":"glm-5"}`,
		`{"type":"message","id":"c3d4e5f6","parentId":"a1b2c3d4","timestamp":"2026-11-03T09:30:57.802Z","message":{"role":"user","content":[{"type":"text","text":"look at the parser"}],"timestamp":1793611857800}}`,
		`{"type":"message","id":"d4e5f6a7","parentId":"c3d4e5f6","timestamp":"2026-11-03T09:31:03.122Z","message":{"role":"assistant","content":[{"type":"text","text":"done"}],"api":"openai-completions","provider":"relay","model":"glm-5","usage":{"input":135,"output":37,"cacheRead":0,"cacheWrite":0,"reasoning":0,"totalTokens":172,"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":0}},"stopReason":"stop","timestamp":1793611857830,"responseId":"chatcmpl-7a1b","durationMs":5292}}`,
	}
	p := filepath.Join(cindyRunsDir(global), raftParent, run, "sessions", "2026-11-03T09-30-52-410Z_"+id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(p, old, old)
	Reset()

	if s := find(t, List(0), "cindy", id); s.Cwd != "/work/app" || s.Title != "look at the parser" {
		t.Fatalf("the subagent's session: %+v", s)
	}
	n := 0
	for _, c := range Calls(time.Time{}) {
		if c.Session != id {
			continue
		}
		if c.Agent != "cindy" || c.Tokens != (Tokens{Input: 135, Output: 37}) {
			t.Errorf("the subagent's call: %+v", c)
		}
		// Cindy's Pi keeps no content the Requests page reads, though its
		// agy and Codex calls do
		if CallHasContent(c) {
			t.Errorf("content offered for Cindy's Pi call %+v", c)
		}
		n++
	}
	if n != 1 {
		t.Fatalf("the subagent's call counted %d times, want 1", n)
	}
	if !slices.Contains(Dirs(), cindyRunsDir(global)) {
		t.Errorf("Cindy's subagent runs not among %v", Dirs())
	}
}

// Cindy's agy accounts and Codex homes hold Cindy's sessions, so they are
// read only while Cindy's are: allowing agy and Codex alone reads the
// user's own and none of Cindy's.
func TestCindyOffReadsNoneOfItsAgyOrCodex(t *testing.T) {
	inZone(t, 0)
	setup(t)
	// before CindyDirs: on Linux the config folder is XDG_CONFIG_HOME's,
	// so set after, Cindy's files went in a folder no longer Cindy's
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	cindy := CindyDirs()
	if len(cindy) != 2 {
		t.Fatalf("Cindy's folders: %v", cindy)
	}
	copyTree(t, "testdata/agy-sessions", AgyDir())
	copyTree(t, "testdata/agy-sessions", cindyAgyAccount(t, cindy[1], "owner", "_root__cindy-antigravity-acp", "account"))
	const id = "019a5c2e-0000-7000-8000-00000000c1d3"
	putCindyRollout(t, filepath.Join(cindy[1], "codex-home"), id)
	readsAllInTests = false
	forgetSettled()
	t.Cleanup(func() { readsAllInTests = true; forgetSettled(); Reset() })

	look := func(on bool) {
		t.Helper()
		if err := SetReads(new(bool), map[string]bool{"agy": true, "codex": true, "cindy": on}); err != nil {
			t.Fatal(err)
		}
		Reset()
		var own, theirs int
		for _, s := range List(0) {
			switch {
			case s.App == "cindy":
				theirs++
			case s.Agent == "agy":
				own++
			}
		}
		var calls int
		for _, c := range Calls(time.Time{}) {
			if c.Agent == "cindy" {
				calls++
			}
		}
		if own == 0 {
			t.Errorf("Cindy %v: none of the user's own agy sessions", on)
		}
		if on != (theirs > 0) || on != (calls > 0) {
			t.Errorf("Cindy %v: %d of Cindy's agy and Codex sessions, %d calls", on, theirs, calls)
		}
	}
	look(false)
	look(true)
}
