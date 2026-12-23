package sessions

import (
	"database/sql"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// orcaSchema is agent_session_records and agent_session_store_meta as
// Orca's agent-session-domain store makes them (stablyai/orca v1.4.304,
// src/main/native-chat/agent-session-journal/database/
// journal-domain-schema-001.ts): the whole record as JSON, and the native
// session it runs under as a generated column, so a row is found by the id
// the CLI sent.
const orcaSchema = `CREATE TABLE agent_session_records (
  session_id TEXT PRIMARY KEY,
  record_json TEXT NOT NULL,
  adopted_native_id TEXT GENERATED ALWAYS AS (
    CASE WHEN json_valid(record_json) THEN COALESCE(
      json_extract(record_json,'$.providerHandleChain[#-1].handle.nativeId'),
      json_extract(record_json,'$.providerHandleChain[#-1].handle.sessionId'),
      json_extract(record_json,'$.providerHandleChain[#-1].handle.threadId')) END
  ) VIRTUAL
);
CREATE INDEX agent_session_records_adopted_native ON agent_session_records(adopted_native_id);
CREATE TABLE agent_session_store_meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE journal_items (session_id TEXT NOT NULL, sequence INTEGER NOT NULL, body TEXT NOT NULL)`

// orcaChat is one chat of Orca's, as its store keeps it.
type orcaChat struct {
	id     string
	record string
}

// orcaChatOf is a chat of Orca's, as its store keeps it: the CLI session it
// runs under (the handle as Orca's claudeProviderHandle and
// codexProviderHandle make it), the name it goes by, and whether the user
// gave that name.
func orcaChatOf(t *testing.T, id, agent, native, name, source string, updated int64) orcaChat {
	t.Helper()
	transport := "claude-sdk"
	if agent == "codex" {
		transport = "codex-app-server"
	}
	return orcaChatWith(t, id, agent, map[string]any{"transport": transport, "agent": agent, "nativeId": native}, name, source, updated)
}

// orcaChatWith is a chat of Orca's whose last provider handle is handle.
func orcaChatWith(t *testing.T, id, agent string, handle map[string]any, name, source string, updated int64) orcaChat {
	t.Helper()
	rec := map[string]any{
		"schemaVersion": 2,
		"sessionId":     id,
		"provider":      agent,
		"providerHandleChain": []any{map[string]any{
			"linkId": agent + "-2-" + id,
			"handle": handle,
			"origin": "created",
		}},
		"conversationName": name,
		"createdAt":        updated - 1000,
		"updatedAt":        updated,
	}
	if source != "" {
		rec["conversationNameSource"] = source
	}
	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	return orcaChat{id: id, record: string(b)}
}

// newOrcaStore makes Orca's store at path, with the chats given, and keeps
// it open in WAL mode as a running Orca has it.
func newOrcaStore(t *testing.T, path string, chats []orcaChat) *sql.DB {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1) // one connection, so the log stays open
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{"PRAGMA journal_mode=WAL", "PRAGMA wal_autocheckpoint=0", orcaSchema} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for _, c := range chats {
		if _, err := db.Exec(`INSERT INTO agent_session_records (session_id, record_json) VALUES (?, ?)`, c.id, c.record); err != nil {
			t.Fatalf("%s: %v", c.id, err)
		}
	}
	return db
}

// freshOrcaTitles forgets the names read, and has the store looked at on
// every ask while the test runs.
func freshOrcaTitles(t *testing.T) {
	t.Helper()
	forget := func() {
		orcaTitles.Lock()
		orcaTitles.names, orcaTitles.stamp, orcaTitles.path, orcaTitles.mask, orcaTitles.asked, orcaTitles.scans = nil, "", "", 0, 0, 0
		orcaTitles.Unlock()
	}
	held := orcaTitlesHeld
	orcaTitlesHeld = 0
	t.Cleanup(func() {
		orcaTitlesHeld = held
		forget()
	})
	forget()
}

// orcaNamesAt are the names orcaTitlesAt gives for keys, both agents read.
func orcaNamesAt(path string, keys []string) map[string]string {
	out := map[string]string{}
	for k, n := range orcaTitlesAt(path, keys, orcaClaude|orcaCodex) {
		out[k] = n.name
	}
	return out
}

// orcaStoreHere is where OrcaTitleDBPath puts Orca's store in the test's
// home, made with chats.
func orcaStoreHere(t *testing.T, chats []orcaChat) (string, *sql.DB) {
	t.Helper()
	path := OrcaTitleDBPath()
	if path == "" {
		t.Fatal("no path for Orca's store")
	}
	return path, newOrcaStore(t, path, chats)
}

func renameOrcaChat(t *testing.T, db *sql.DB, c orcaChat) {
	t.Helper()
	if _, err := db.Exec(`UPDATE agent_session_records SET record_json = ? WHERE session_id = ?`, c.record, c.id); err != nil {
		t.Fatal(err)
	}
}

// Orca keeps the name a chat goes by in its own store, not in the CLI's
// transcript: what the user sees in Orca is the name magpie shows, so it
// reads that store (its conversationName, found by the id the CLI sent).
func TestOrcaTitlesNameItsChats(t *testing.T) {
	freshOrcaTitles(t)
	path := filepath.Join(t.TempDir(), "orca", "agent-session-domain.db")
	db := newOrcaStore(t, path, []orcaChat{
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000001", "claude", "11111111-2222-3333-4444-555555555555", "飞书 CLI 会议日历与员工邀请", "", 200),
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000002", "codex", "01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd", "Codex 的名字", "", 200),
		// the name the user gave in Orca wins over one Orca made
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000003", "claude", "dup-0001", "自动起的名字", "", 300),
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000004", "claude", "dup-0001", "用户改的名字", "user", 100),
		// between two names Orca made, the newer row wins
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000005", "claude", "dup-0002", "旧名字", "", 100),
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000006", "claude", "dup-0002", "新名字", "", 400),
		// a blank name, and one of another agent's chat, are no name
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000007", "claude", "blank-0001", "   ", "", 200),
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000008", "opencode", "other-0001", "别的代理的名字", "", 200),
		// a row that isn't JSON has no native id, and is left out
		{id: "a1000000-0000-0000-0000-000000000009", record: `{"sessionId":"a1`},
		// a handle of an older Orca, by its sessionId
		orcaChatWith(t, "a1000000-0000-0000-0000-000000000010", "claude", map[string]any{"provider": "claude", "sessionId": "legacy-0001"}, "旧版本的名字", "", 200),
		// a chat the user forgot in Orca is not Orca's any more
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000011", "claude", "forgotten-0001", "忘掉的聊天", "", 200),
	})
	if _, err := db.Exec(`INSERT INTO agent_session_store_meta (key, value) VALUES ('journal.forgotten-chat:a1000000-0000-0000-0000-000000000011', '1')`); err != nil {
		t.Fatal(err)
	}

	keys := []string{
		"claude:11111111-2222-3333-4444-555555555555",
		"codex:01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd",
		"claude:dup-0001",
		"claude:dup-0002",
		"claude:blank-0001",
		"claude:other-0001",
		"codex:other-0001",
		"claude:unknown-0001",
		"claude:legacy-0001",
		"claude:forgotten-0001",
	}
	got := orcaTitlesAt(path, keys, orcaClaude|orcaCodex)
	want := map[string]orcaName{
		"claude:11111111-2222-3333-4444-555555555555": {name: "飞书 CLI 会议日历与员工邀请"},
		"codex:01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd":  {name: "Codex 的名字"},
		"claude:dup-0001":    {name: "用户改的名字", user: true},
		"claude:dup-0002":    {name: "新名字"},
		"claude:legacy-0001": {name: "旧版本的名字"},
	}
	if !maps.Equal(got, want) {
		t.Fatalf("names %v, want %v", got, want)
	}
}

// A name the user gave in Orca comes before every other; one Orca made
// comes after a name the user gave the session in the CLI, and before the
// title the CLI made.
func TestOrcaNameOver(t *testing.T) {
	for _, c := range []struct {
		n            orcaName
		custom, want string
	}{
		{orcaName{name: "Orca 用户起的", user: true}, "CLI 里用户起的", "Orca 用户起的"},
		{orcaName{name: "Orca 自动起的"}, "CLI 里用户起的", "CLI 里用户起的"},
		{orcaName{name: "Orca 自动起的"}, "", "Orca 自动起的"},
		{orcaName{}, "CLI 里用户起的", "CLI 里用户起的"},
		{orcaName{}, "", ""},
	} {
		if got := c.n.over(c.custom); got != c.want {
			t.Errorf("%+v over %q = %q, want %q", c.n, c.custom, got, c.want)
		}
	}
}

// The store is read as a running Orca has it: in its log, and without a
// byte written in its folder. It is read again only when it changed, and
// the names' generation moves only when a name did: Orca writes its
// transcripts into the same store on every turn.
func TestOrcaTitlesReadARunningStore(t *testing.T) {
	freshOrcaTitles(t)
	path := filepath.Join(t.TempDir(), "orca", "agent-session-domain.db")
	const key = "claude:11111111-2222-3333-4444-555555555555"
	chat := func(name string, updated int64) orcaChat {
		return orcaChatOf(t, "a1000000-0000-0000-0000-000000000001", "claude", "11111111-2222-3333-4444-555555555555", name, "", updated)
	}
	db := newOrcaStore(t, path, []orcaChat{chat("日志里的名字", 200)})
	if fi, err := os.Stat(path + "-wal"); err != nil || fi.Size() == 0 {
		t.Fatalf("the chat should be in the log, as a running Orca has it: %v", err)
	}
	before := orcaFolder(t, filepath.Dir(path))

	if got := orcaNamesAt(path, []string{key})[key]; got != "日志里的名字" {
		t.Fatalf("the name in the log: %q", got)
	}
	if after := orcaFolder(t, filepath.Dir(path)); after != before {
		t.Errorf("Orca's folder changed:\n%s\n→\n%s", before, after)
	}
	orcaTitles.Lock()
	scans, gen := orcaTitles.scans, orcaTitles.gen
	orcaTitles.Unlock()
	for range 3 {
		orcaNamesAt(path, []string{key})
	}
	if orcaTitles.scans != scans {
		t.Errorf("the unchanged store was read %d times, want %d", orcaTitles.scans, scans)
	}
	// a turn written to the journal is read, but names nothing new
	if _, err := db.Exec(`INSERT INTO journal_items (session_id, sequence, body) VALUES ('a1000000-0000-0000-0000-000000000001', 1, 'hello')`); err != nil {
		t.Fatal(err)
	}
	orcaNamesAt(path, []string{key})
	if orcaTitles.scans != scans+1 || orcaTitles.gen != gen {
		t.Errorf("after a turn: read %d times (want %d), generation %d (want %d)", orcaTitles.scans, scans+1, orcaTitles.gen, gen)
	}
	// a chat named again in Orca is read with its new name
	renameOrcaChat(t, db, chat("改过的名字", 300))
	if got := orcaNamesAt(path, []string{key})[key]; got != "改过的名字" {
		t.Errorf("after the rename: %q", got)
	}
	if orcaTitles.gen == gen {
		t.Error("a rename left the names' generation where it was")
	}
}

// A store that isn't there is no name, one without Orca's records yet
// names none, and one that can't be read leaves the names last read
// standing: unknown, not untitled.
func TestOrcaTitlesWithoutAStore(t *testing.T) {
	freshOrcaTitles(t)
	dir := t.TempDir()
	const key = "claude:11111111-2222-3333-4444-555555555555"
	path := filepath.Join(dir, "orca", "agent-session-domain.db")
	if got := orcaNamesAt(path, []string{key}); len(got) != 0 {
		t.Fatalf("no store, no names: %v", got)
	}
	// a store Orca made before its records table
	empty := filepath.Join(dir, "empty", "agent-session-domain.db")
	if err := os.MkdirAll(filepath.Dir(empty), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(empty))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE agent_session_store_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if got := orcaNamesAt(empty, []string{key}); len(got) != 0 {
		t.Fatalf("a store with no records, no names: %v", got)
	}
	orcaTitles.Lock()
	scans, stamp := orcaTitles.scans, orcaTitles.stamp
	orcaTitles.Unlock()
	orcaNamesAt(empty, []string{key})
	if orcaTitles.scans != scans || stamp == "" {
		t.Errorf("a store with no records was read again unchanged (%d, want %d; stamp %q)", orcaTitles.scans, scans, stamp)
	}
	// a file that isn't a database at all
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not a database"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := orcaNamesAt(path, []string{key}); len(got) != 0 {
		t.Fatalf("an unreadable store, no names: %v", got)
	}
}

// Orca's own name for a chat is the one its store keeps: the unrenderable
// runs in it one space, a blank name none, and a long one cut at 200 UTF-16
// code units (its normalizeAgentSessionConversationName).
func TestOrcaTitleName(t *testing.T) {
	long := strings.Repeat("字", 300)
	emoji := strings.Repeat("😀", 120)
	for _, c := range []struct {
		in, want string
	}{
		{"名字", "名字"},
		{"  名字  ", "名字"},
		{"名字\n\t中间的空白", "名字 中间的空白"},
		{"名字\x00中间", "名字 中间"},
		{"名字\u200B中间", "名字 中间"},
		{"名字\u200C中间", "名字\u200C中间"},
		{"   ", ""},
		{"\u200C\u200D", ""},
		{long, strings.Repeat("字", 200)},
		{emoji, strings.Repeat("😀", 100)},
	} {
		if got := orcaTitleName(c.in); got != c.want {
			t.Errorf("orcaTitleName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// A session of Orca's goes by the name Orca gives it, not by the title the
// CLI made, in the list, the stats and Titles; a name the user gave it in
// the CLI comes before one Orca made, and one the user gave in Orca before
// both. A rename in Orca reaches the kept listing and ranges at the next
// poll, with no file of the session changed.
func TestOrcaTitleNamesTheSessions(t *testing.T) {
	claude, _ := setup(t)
	freshOrcaTitles(t)
	const cc, cx = "11111111-2222-3333-4444-555555555555", "01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"
	claudeChat := func(name, source string, updated int64) orcaChat {
		return orcaChatOf(t, "a1000000-0000-0000-0000-000000000001", "claude", cc, name, source, updated)
	}
	_, db := orcaStoreHere(t, []orcaChat{
		claudeChat("飞书 CLI 会议日历与员工邀请", "", 200),
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000002", "codex", cx, "图谱构建：Workflow 还是 Agent？", "", 200),
	})
	titled := func(where string, want map[string]string) {
		t.Helper()
		ss := List(0)
		if len(ss) != 2 {
			t.Fatalf("%s: want 2 sessions, got %d: %+v", where, len(ss), ss)
		}
		for _, s := range ss {
			if s.Title != want[s.ID] {
				t.Errorf("%s: list: %s titled %q, want %q", where, s.Agent, s.Title, want[s.ID])
			}
		}
		st, _ := StatsAndNativeAll([]int{0})
		for _, s := range st[0].Sessions {
			if w, ok := want[s.ID]; ok && s.Title != w {
				t.Errorf("%s: stats: %s titled %q, want %q", where, s.Agent, s.Title, w)
			}
		}
		titles := Titles([]string{"claude:" + cc, "codex:" + cx})
		for id, w := range want {
			if got := titles[map[string]string{cc: "claude:", cx: "codex:"}[id]+id]; got != w {
				t.Errorf("%s: Titles: %s titled %q, want %q", where, id, got, w)
			}
		}
	}
	titled("Orca's names", map[string]string{cc: "飞书 CLI 会议日历与员工邀请", cx: "图谱构建：Workflow 还是 Agent？"})
	made := listingsMade()

	renameOrcaChat(t, db, claudeChat("在 Orca 里改的", "user", 300))
	titled("renamed in Orca", map[string]string{cc: "在 Orca 里改的", cx: "图谱构建：Workflow 还是 Agent？"})
	if listingsMade() == made {
		t.Error("the kept listing was given out after a rename in Orca")
	}

	// a name the user gave in the CLI, beside one Orca made
	renameOrcaChat(t, db, claudeChat("Orca 自动起的", "", 400))
	f, err := os.OpenFile(filepath.Join(claude, "projects", "-work-app", cc+".jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"custom-title","customTitle":"CLI 里起的名字","sessionId":"` + cc + `"}` + "\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	titled("named in the CLI", map[string]string{cc: "CLI 里起的名字", cx: "图谱构建：Workflow 还是 Agent？"})
	// and one the user gave in Orca after it
	renameOrcaChat(t, db, claudeChat("Orca 里用户起的", "user", 500))
	titled("named in both", map[string]string{cc: "Orca 里用户起的", cx: "图谱构建：Workflow 还是 Agent？"})
}

// A chat of Orca's keeps its name even when the CLI's transcript is gone:
// the Routing page asks for titles by the id it saw, and the name the user
// sees in Orca is the one magpie shows.
func TestOrcaTitleWithoutTheCLIFile(t *testing.T) {
	setup(t)
	freshOrcaTitles(t)
	orcaStoreHere(t, []orcaChat{
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000001", "claude", "99999999-2222-3333-4444-555555555555", "没有会话文件的聊天", "", 200),
	})
	got := Titles([]string{"claude:99999999-2222-3333-4444-555555555555"})
	if got["claude:99999999-2222-3333-4444-555555555555"] != "没有会话文件的聊天" {
		t.Errorf("Titles without the CLI file: %v", got)
	}
}

// The store holds both Claude Code's and Codex's chats. One the user
// didn't allow is not read, even when the other is, and one turned off
// after it was read is not named any more, nor held: not even while the
// store can't be read, when the other agent's last names stand.
func TestOrcaTitlesRespectTheAgentRead(t *testing.T) {
	setup(t)
	freshOrcaTitles(t)
	path, db := orcaStoreHere(t, []orcaChat{
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000001", "claude", "11111111-2222-3333-4444-555555555555", "Claude 的名字", "", 200),
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000002", "codex", "01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd", "Codex 的名字", "", 200),
	})
	keys := []string{"claude:11111111-2222-3333-4444-555555555555", "codex:01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"}
	allow := func(agents map[string]bool) {
		t.Helper()
		if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
			return &settings.SessionReads{Asked: true, Agents: agents}
		}); err != nil {
			t.Fatal(err)
		}
	}
	read := func() uint8 {
		orcaTitles.Lock()
		defer orcaTitles.Unlock()
		return orcaTitles.mask
	}

	allow(map[string]bool{"claude": true, "codex": true})
	if got := orcaTitlesFor(keys); len(got) != 2 || read() != orcaClaude|orcaCodex {
		t.Fatalf("both allowed: %v, read %d", got, read())
	}
	db.Close()
	for _, f := range []string{path + "-wal", path + "-shm"} {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, []byte("not a database"), 0o644); err != nil {
		t.Fatal(err)
	}
	allow(map[string]bool{"claude": true, "codex": false})
	got := orcaTitlesFor(keys)
	if got[keys[0]].name != "Claude 的名字" {
		t.Errorf("the allowed agent's last names: %v", got)
	}
	if _, ok := got[keys[1]]; ok {
		t.Errorf("the agent turned off: %v", got)
	}
	if n := orcaTitle("codex", "01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"); n.name != "" {
		t.Errorf("orcaTitle named the agent turned off: %q", n.name)
	}
	pass := orcaTitleOf()
	if n := pass("codex", "01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"); n.name != "" {
		t.Errorf("a pass named the agent turned off: %q", n.name)
	}
	if n := pass("claude", "11111111-2222-3333-4444-555555555555"); n.name != "Claude 的名字" {
		t.Errorf("a pass named the allowed agent's chat %q", n.name)
	}
	if CodexNames([]string{"01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"})["01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"] != "" {
		t.Error("CodexNames named a thread of the agent turned off")
	}
	if m := read(); m != orcaClaude {
		t.Errorf("read agents %d, want only Claude (%d)", m, orcaClaude)
	}
	orcaTitles.Lock()
	_, kept := orcaTitles.names["codex"]
	orcaTitles.Unlock()
	if kept {
		t.Error("the names of the agent turned off are still held")
	}
	allow(map[string]bool{"claude": false, "codex": false})
	if got := orcaTitlesFor(keys); len(got) != 0 {
		t.Errorf("none allowed: %v", got)
	}
}

// A store's names are its own: another path never inherits them, an
// unreadable store leaves the last good names standing, and a store gone
// takes its names with it.
func TestOrcaTitlesPathIsolationAndLastGood(t *testing.T) {
	dir := t.TempDir()
	pathA := filepath.Join(dir, "A", "agent-session-domain.db")
	pathB := filepath.Join(dir, "B", "agent-session-domain.db")
	dbA := newOrcaStore(t, pathA, []orcaChat{
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000001", "claude", "11111111-2222-3333-4444-555555555555", "A 的名字", "", 200),
	})
	newOrcaStore(t, pathB, []orcaChat{
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000002", "claude", "11111111-2222-3333-4444-555555555555", "B 的名字", "", 200),
	})
	freshOrcaTitles(t)

	keys := []string{"claude:11111111-2222-3333-4444-555555555555"}
	if got := orcaNamesAt(pathA, keys)["claude:11111111-2222-3333-4444-555555555555"]; got != "A 的名字" {
		t.Fatalf("store A: %q", got)
	}
	// the same store unreadable keeps its last good name
	dbA.Close()
	if err := os.WriteFile(pathA, []byte("not a database"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := orcaNamesAt(pathA, keys)["claude:11111111-2222-3333-4444-555555555555"]; got != "A 的名字" {
		t.Errorf("an unreadable store lost its last good name: %q", got)
	}
	if err := os.Remove(pathA); err != nil {
		t.Fatal(err)
	}
	if got := orcaNamesAt(pathA, keys); len(got) != 0 {
		t.Errorf("a store gone kept its name: %v", got)
	}
	if got := orcaNamesAt(pathB, keys)["claude:11111111-2222-3333-4444-555555555555"]; got != "B 的名字" {
		t.Fatalf("store B inherited A's name: %q", got)
	}
	// a third store that can't be read doesn't inherit B's either
	pathC := filepath.Join(dir, "C", "agent-session-domain.db")
	if err := os.MkdirAll(filepath.Dir(pathC), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathC, []byte("not a database"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := orcaNamesAt(pathC, keys); len(got) != 0 {
		t.Fatalf("an unreadable store inherited a name: %v", got)
	}
}

// A gateway-only chat of Orca's goes by the name Orca gives it, before the
// first prompt magpie recorded, in the Sessions list and the stats.
func TestOrcaTitlesNameGatewaySessions(t *testing.T) {
	setup(t)
	freshOrcaTitles(t)
	orcaStoreHere(t, []orcaChat{
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000001", "claude", "99999999-2222-3333-4444-555555555555", "没有会话文件的 Claude 聊天", "", 200),
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000002", "codex", "88888888-2222-3333-4444-555555555555", "没有会话文件的 Codex 聊天", "", 200),
	})

	external := []ExternalSession{
		{Agent: "claude", ID: "99999999-2222-3333-4444-555555555555", Title: "Claude 的第一句话", Last: time.Unix(3, 0)},
		{Agent: "codex", ID: "88888888-2222-3333-4444-555555555555", Title: "Codex 的第一句话", Last: time.Unix(2, 0)},
		{Agent: "pi", ID: "77777777-2222-3333-4444-555555555555", Title: "Pi 的第一句话", Last: time.Unix(1, 0)},
	}
	want := map[string]string{
		"claude:99999999-2222-3333-4444-555555555555": "没有会话文件的 Claude 聊天",
		"codex:88888888-2222-3333-4444-555555555555":  "没有会话文件的 Codex 聊天",
		"pi:77777777-2222-3333-4444-555555555555":     "Pi 的第一句话",
	}
	check := func(where string, ss []Session) {
		for _, s := range ss {
			if s.Title != want[s.Agent+":"+s.ID] {
				t.Errorf("%s: %s titled %q, want %q", where, s.Agent, s.Title, want[s.Agent+":"+s.ID])
			}
		}
	}
	check("MergeExternal", MergeExternal(nil, external))
	for _, s := range MergeExternalStats(Stats{}, nil, external).AllSessions() {
		if s.Title != want[s.Agent+":"+s.ID] {
			t.Errorf("MergeExternalStats: %s titled %q, want %q", s.Agent, s.Title, want[s.Agent+":"+s.ID])
		}
	}
}

// Codex's thread names: one the user gave in Orca comes first, then
// Codex's own (session_index.jsonl), then one Orca made. Routing and the
// Context page read them through CodexNames, which reads no session file.
func TestCodexNamesWithOrca(t *testing.T) {
	_, codex := setup(t)
	freshOrcaTitles(t)
	const indexed, bare = "01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd", "02a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"
	chat := func(name, source string) orcaChat {
		return orcaChatOf(t, "a1000000-0000-0000-0000-000000000001", "codex", indexed, name, source, 200)
	}
	_, db := orcaStoreHere(t, []orcaChat{
		chat("Orca 给 Codex 起的", ""),
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000002", "codex", bare, "没进 Codex 索引的", "", 200),
	})
	if err := os.WriteFile(filepath.Join(codex, "session_index.jsonl"), []byte(`{"id":"`+indexed+`","thread_name":"Codex 自己的名字","updated_at":"2026-09-23T00:27:30Z"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ids := []string{indexed, bare, "03a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"}
	want := map[string]string{indexed: "Codex 自己的名字", bare: "没进 Codex 索引的"}
	if got := CodexNames(ids); !maps.Equal(got, want) {
		t.Errorf("CodexNames = %v, want %v", got, want)
	}
	renameOrcaChat(t, db, chat("在 Orca 里改的", "user"))
	want[indexed] = "在 Orca 里改的"
	if got := CodexNames(ids); !maps.Equal(got, want) {
		t.Errorf("after a rename in Orca, CodexNames = %v, want %v", got, want)
	}
}

// Orca's store is in its Electron userData folder, appData's "orca" in
// lower case (its package.json's name, with no productName), on every
// system: each system's value is checked, and the path on this one.
func TestOrcaTitleDBPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("APPDATA", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	for goos, want := range map[string]string{
		"darwin":  filepath.Join(home, "Library", "Application Support"),
		"windows": filepath.Join(home, "AppData", "Roaming"),
		"linux":   filepath.Join(home, ".config"),
	} {
		if got := orcaAppData(goos, home); got != want {
			t.Errorf("%s: appData %q, want %q", goos, got, want)
		}
	}
	t.Setenv("APPDATA", filepath.Join(home, "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	if got := orcaAppData("windows", home); got != filepath.Join(home, "Roaming") {
		t.Errorf("windows with APPDATA: %q", got)
	}
	if got := orcaAppData("linux", home); got != filepath.Join(home, "xdg") {
		t.Errorf("linux with XDG_CONFIG_HOME: %q", got)
	}
	if got := orcaAppData("darwin", home); got != filepath.Join(home, "Library", "Application Support") {
		t.Errorf("darwin with XDG_CONFIG_HOME: %q", got)
	}

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	var appData string
	switch runtime.GOOS {
	case "windows":
		appData = filepath.Join(home, "Roaming")
	case "darwin":
		appData = filepath.Join(home, "Library", "Application Support")
	default:
		appData = filepath.Join(home, "xdg")
	}
	if got, want := OrcaTitleDBPath(), filepath.Join(appData, "orca", "agent-session-domain.db"); got != want {
		t.Errorf("OrcaTitleDBPath() = %q, want %q", got, want)
	}
}

// orcaFolder is each file of dir with its size, as a running Orca's folder
// is left by a reader.
func orcaFolder(t *testing.T, dir string) string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var s string
	for _, e := range es {
		fi, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		if e.Name() == "agent-session-domain.db-shm" {
			continue // SQLite's own index of the log, whose size moves as it reads
		}
		s += e.Name() + " " + itoa(int(fi.Size())) + "\n"
	}
	return s
}
