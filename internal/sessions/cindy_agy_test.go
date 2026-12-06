package sessions

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func cindyAgyAccount(t *testing.T, cindy, owner, plugin, account string) string {
	t.Helper()
	return filepath.Join(
		cindy,
		"owners",
		owner,
		"plugin-engine-accounts",
		plugin,
		"agy",
		account,
		".gemini",
		"antigravity-cli",
	)
}

// sevenqcx reported #8547: Cindy runs Antigravity CLI as an ACP plugin with
// an isolated agy data folder for each account. They hold the same files as
// agy's own folder, and Sessions, Usage and Memory's conversation reader must
// find them without reading another Cindy plugin's folders.
func TestCindyIsolatedAgySessions(t *testing.T) {
	inZone(t, 0)
	setup(t)
	cindy := CindyDirs()
	if len(cindy) != 2 {
		t.Fatalf("Cindy's folders: %v", cindy)
	}
	global := cindyAgyAccount(t, cindy[1], "owner-global", "_root__cindy-antigravity-acp", "account-global")
	cn := cindyAgyAccount(t, cindy[0], "owner-cn", "_root__cindy-antigravity-acp", "account-cn")
	copyTree(t, "testdata/agy-sessions", global)
	copyTree(t, "testdata/agy", cn)

	// The plugin id is part of Cindy's isolation boundary. A sibling
	// plugin's agy-shaped folder is not Antigravity CLI's.
	decoy := cindyAgyAccount(t, cindy[1], "owner-global", "_root__cindy-other-acp", "not-agy")
	copyTree(t, "testdata/agy-t3", decoy)
	Reset()

	ss := List(0)
	if n := count(ss, "agy"); n != 5 {
		t.Fatalf("want 5 nonempty agy sessions in Cindy's isolated accounts, got %d: %+v", n, ss)
	}
	const decoyID = "f8dd5efd-4ce8-499e-8359-ac13b3b2dd03"
	if slices.ContainsFunc(ss, func(s Session) bool { return s.Agent == "agy" && agyConversationIDIs(s.ID, decoyID) }) {
		t.Fatal("read agy-shaped files from another Cindy plugin")
	}
	for _, id := range []string{
		agyTwoTurns,
		agyRead,
		agyNoRow,
		"2b0e6c1a-1d3e-4f6a-9a51-0f1c2d3e4f5a",
		"8ac63d53-9162-4a29-af29-bda3428931ae",
	} {
		findAgyConversation(t, ss, id)
	}

	for _, s := range []Session{
		findAgyConversation(t, ss, agyRead),
		findAgyConversation(t, ss, "8ac63d53-9162-4a29-af29-bda3428931ae"),
	} {
		if !s.ReadOnly || s.Resume != "" {
			t.Fatalf("Cindy's isolated agy account is not read only: %+v", s)
		}
		tr, err := TranscriptOf(s)
		if err != nil {
			t.Fatalf("transcript %s: %v", s.ID, err)
		}
		var said []string
		for _, p := range tr.Parts {
			if p.Role == "user" && p.Kind == "text" {
				said = append(said, p.Text)
			}
		}
		if len(said) == 0 {
			t.Fatalf("transcript %s has no user words: %+v", s.ID, tr.Parts)
		}
	}

	// Cindy dispatched them over ACP: they are Cindy's on the Sessions
	// and Requests pages, not Antigravity CLI's (SeraphHsing on X)
	for _, s := range ss {
		if s.Agent == "agy" && s.App != "cindy" {
			t.Errorf("Cindy's agy session without Cindy: %+v", s)
		}
	}
	seen := map[string]bool{}
	calls := Calls(time.Time{})
	for _, c := range calls {
		if c.Agent == "agy" {
			t.Errorf("Cindy's agy call counted as Antigravity CLI's: %+v", c)
		}
		if c.Agent == "cindy" {
			seen[c.Session] = true
		}
	}
	has := func(id string) bool {
		return slices.ContainsFunc(calls, func(c Call) bool { return c.Agent == "cindy" && agyConversationIDIs(c.Session, id) })
	}
	if !has(agyTwoTurns) || !has(agyRead) || !has("2b0e6c1a-1d3e-4f6a-9a51-0f1c2d3e4f5a") {
		t.Fatalf("Cindy's isolated agy calls were not read: %v", seen)
	}
	if slices.ContainsFunc(calls, func(c Call) bool { return agyConversationIDIs(c.Session, decoyID) }) {
		t.Fatal("read calls from another Cindy plugin")
	}
	if found := Found(); !slices.Contains(found, "agy") || !slices.Contains(found, "cindy") {
		t.Fatalf("Found() = %v, want agy and cindy for Cindy's isolated accounts", found)
	}
	// what was said in one, as the Requests page reads it
	i := slices.IndexFunc(calls, func(c Call) bool { return c.Agent == "cindy" && agyConversationIDIs(c.Session, agyRead) })
	if got, err := ContentOf(calls[i]); err != nil || len(got.Input)+len(got.Output) == 0 || !CallHasContent(calls[i]) {
		t.Fatalf("Cindy's agy call's content: %+v, %v", got, err)
	}
	dirs := Dirs()
	for _, dir := range []string{global, cn} {
		if !slices.ContainsFunc(dirs, func(d string) bool { return strings.EqualFold(filepath.Clean(d), filepath.Clean(dir)) }) {
			t.Errorf("Dirs() = %v, want %s", dirs, dir)
		}
	}
}

func writeCindyAgyConversation(t *testing.T, dir, id, words string) string {
	t.Helper()
	path := filepath.Join(dir, "brain", id, ".system_generated", "logs", "transcript_full.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := fmt.Sprintf(
		"{\"step_index\":0,\"source\":\"USER_EXPLICIT\",\"type\":\"USER_INPUT\",\"created_at\":\"2026-10-25T09:46:59Z\",\"content\":\"<USER_REQUEST>\\n%s\\n</USER_REQUEST>\"}\n"+
			"{\"step_index\":1,\"source\":\"MODEL\",\"type\":\"PLANNER_RESPONSE\",\"created_at\":\"2026-10-25T09:47:00Z\",\"input_tokens\":17,\"output_tokens\":3,\"content\":\"reply to %s\"}\n",
		words,
		words,
	)
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func sessionAtPath(ss []Session, path string) (Session, bool) {
	for _, s := range ss {
		if s.Agent == "agy" && filepath.Clean(s.Path) == filepath.Clean(path) {
			return s, true
		}
	}
	return Session{}, false
}

func agyConversationIDIs(got, id string) bool {
	return got == id || strings.HasSuffix(got, "-"+id)
}

func findAgyConversation(t *testing.T, ss []Session, id string) Session {
	t.Helper()
	var found []Session
	for _, s := range ss {
		if s.Agent == "agy" && agyConversationIDIs(s.ID, id) {
			found = append(found, s)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one agy session ending in %s, got %+v", id, found)
	}
	return found[0]
}

// Cindy gives every isolated agy account its own conversation ids, parent
// links and call ids. A child whose parent is in another account stays by
// itself, the same agy UUID in two accounts is two sessions, and Memory
// reads each call from the transcript the call names.
func TestCindyIsolatedAgyAccountsKeepParentsAndIDsApart(t *testing.T) {
	const child = "0d5f6d5e-8fc1-4ac6-a2f2-114d92fbc1ab"
	const grandchild = "5b6c7d8e-9fa0-4b1c-8d2e-3f4051627384"

	inZone(t, 0)
	setup(t)
	cindy := CindyDirs()
	if len(cindy) != 2 {
		t.Fatalf("Cindy's folders: %v", cindy)
	}
	first := cindyAgyAccount(t, cindy[0], "owner-first", "_root__cindy-antigravity-acp", "account-first")
	second := cindyAgyAccount(t, cindy[1], "owner-second", "_root__cindy-antigravity-acp", "account-second")
	defaultDir := AgyDir()
	for _, dir := range []string{defaultDir, first, second} {
		copyTree(t, "testdata/agy-sessions", dir)
	}

	// The first Cindy account has a child of agyRead, but not agyRead
	// itself: that parent exists only in the second account and agy's own.
	firstDB, err := sql.Open("sqlite", filepath.Join(first, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := firstDB.Exec(`DELETE FROM conversation_summaries WHERE conversation_id = ?`, agyRead); err != nil {
		t.Fatal(err)
	}
	if _, err := firstDB.Exec(`INSERT INTO conversation_summaries (conversation_id, title, last_modified_time, workspace_uris, last_user_input_time, agent_name, parent_conversation_id, nesting_depth) VALUES (?, 'First account child', '2026-10-25 09:49:50+00:00', '["file:///work/first"]', '2026-10-25 09:49:47+00:00', 'explorer', ?, 1)`, child, agyRead); err != nil {
		t.Fatal(err)
	}
	if _, err := firstDB.Exec(`INSERT INTO conversation_summaries (conversation_id, title, last_modified_time, workspace_uris, last_user_input_time, agent_name, parent_conversation_id, nesting_depth) VALUES (?, 'First account grandchild', '2026-10-25 09:49:50+00:00', '["file:///work/first"]', '2026-10-25 09:49:47+00:00', 'explorer', ?, 2)`, grandchild, child); err != nil {
		t.Fatal(err)
	}
	firstDB.Close()
	if err := os.RemoveAll(filepath.Join(first, "brain", agyRead)); err != nil {
		t.Fatal(err)
	}

	childPath := writeCindyAgyConversation(t, first, child, "child in the first account")
	grandchildPath := writeCindyAgyConversation(t, first, grandchild, "grandchild in the first account")
	// agyNoRow is written without a summary row in agy's normal history.
	// Give the same UUID a different conversation in every store.
	noRowDefault := writeCindyAgyConversation(t, defaultDir, agyNoRow, "default account")
	noRowFirst := writeCindyAgyConversation(t, first, agyNoRow, "first account")
	noRowSecond := writeCindyAgyConversation(t, second, agyNoRow, "second account")
	Reset()

	ss := List(0)
	defaultNoRow, ok := sessionAtPath(ss, noRowDefault)
	if !ok || defaultNoRow.ID != agyNoRow {
		t.Fatalf("default account's agyNoRow: %+v, found %v", defaultNoRow, ok)
	}
	firstNoRow, ok := sessionAtPath(ss, noRowFirst)
	if !ok {
		t.Fatalf("first account's agyNoRow is missing: %+v", ss)
	}
	secondNoRow, ok := sessionAtPath(ss, noRowSecond)
	if !ok {
		t.Fatalf("second account's agyNoRow is missing: %+v", ss)
	}
	if firstNoRow.ID == secondNoRow.ID || firstNoRow.ID == defaultNoRow.ID || secondNoRow.ID == defaultNoRow.ID {
		t.Fatalf("the same conversation id in different stores shares a session: %q %q %q", defaultNoRow.ID, firstNoRow.ID, secondNoRow.ID)
	}
	if !strings.HasSuffix(firstNoRow.ID, agyNoRow) || !strings.HasSuffix(secondNoRow.ID, agyNoRow) {
		t.Fatalf("Cindy's ids lost the conversation: %q %q", firstNoRow.ID, secondNoRow.ID)
	}

	childSession, ok := sessionAtPath(ss, childPath)
	if !ok {
		t.Fatalf("a child whose parent is in another account was folded away: %+v", ss)
	}
	if !agyConversationIDIs(childSession.ID, child) || len(childSession.Subagents) != 1 ||
		!agyConversationIDIs(childSession.Subagents[0].ID, grandchild) || childSession.Subagents[0].Parent != "" {
		t.Fatalf("cross-account child: %+v; sessions: %+v", childSession, ss)
	}

	want := map[string]string{
		noRowDefault:   "default account",
		noRowFirst:     "first account",
		noRowSecond:    "second account",
		childPath:      "child in the first account",
		grandchildPath: "grandchild in the first account",
	}
	byFile := map[string]Call{}
	msgs := map[string]bool{}
	for _, c := range Calls(time.Time{}) {
		if c.Agent != "agy" && c.Agent != "cindy" {
			continue
		}
		if mine := strings.HasPrefix(c.File, defaultDir+string(filepath.Separator)); mine != (c.Agent == "agy") {
			t.Errorf("%s's call from %s", c.Agent, c.File)
		}
		if _, ok := want[c.File]; ok {
			if _, seen := byFile[c.File]; seen {
				t.Fatalf("two calls name %s", c.File)
			}
			byFile[c.File] = c
		}
		if c.File == noRowDefault || c.File == noRowFirst || c.File == noRowSecond {
			if msgs[c.Msg] {
				t.Fatalf("two accounts share call id %q", c.Msg)
			}
			msgs[c.Msg] = true
		}
	}
	for path, words := range want {
		c, ok := byFile[path]
		if !ok {
			t.Errorf("no call from %s", path)
			continue
		}
		got, err := ContentOf(c)
		if err != nil {
			t.Errorf("Memory for %s: %v", path, err)
			continue
		}
		if len(got.Input) == 0 || got.Input[0].Text != words {
			t.Errorf("Memory for %s read %+v, want %q", path, got.Input, words)
		}
	}
}
