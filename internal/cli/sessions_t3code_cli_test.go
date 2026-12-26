package cli

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// target_current_ on X: `magpie sessions show` with the id T3 Code copies
// for a thread shows the agent's session the thread runs in.
func TestSessionsShowT3CodeThread(t *testing.T) {
	sessionsHome(t)
	dir := filepath.Join(os.Getenv("HOME"), ".t3", "userdata")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "statev2.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const thread, both = "7d0c3c1e-0000-4000-8000-000000000001", "7d0c3c1e-0000-4000-8000-000000000002"
	const codex = "01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd"
	claude := strings.TrimPrefix(fixClaude, "claude:")
	if _, err := db.Exec(`CREATE TABLE orchestration_v2_projection_threads (thread_id TEXT PRIMARY KEY, active_provider_thread_id TEXT);
		CREATE TABLE orchestration_v2_projection_provider_threads (provider_thread_id TEXT PRIMARY KEY, thread_id TEXT, owner_node_id TEXT, provider TEXT NOT NULL, updated_at TEXT NOT NULL, payload_json TEXT NOT NULL, driver TEXT);
		INSERT INTO orchestration_v2_projection_threads VALUES ('` + thread + `', 'a'), ('` + both + `', 'b');
		INSERT INTO orchestration_v2_projection_provider_threads VALUES
			('a', '` + thread + `', NULL, 'claudeAgent', '1', '{"nativeThreadRef":{"nativeId":"` + claude + `"}}', 'claudeAgent'),
			('b', '` + both + `', NULL, 'codex', '1', '{"nativeThreadRef":{"nativeId":"` + codex + `"}}', 'codex'),
			('c', '` + both + `', NULL, 'claudeAgent', '2', '{"nativeThreadRef":{"nativeId":"` + claude + `"}}', 'claudeAgent')`); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{thread, "t3code:" + thread, "T3 Code:" + thread} {
		out, err := runSearch(t, true, ref)
		if err != nil {
			t.Errorf("show %s: %v", ref, err)
			continue
		}
		wantAll(t, out, fixClaude, "user:\nFix the   login\nbug in auth.go")
	}
	if _, err := runSearch(t, true, both); err == nil || !strings.Contains(err.Error(), "codex:"+codex+", "+fixClaude) {
		t.Errorf("a thread in two sessions: %v", err)
	}
	if _, err := runSearch(t, true, "nope"); err == nil || !strings.HasPrefix(err.Error(), "no session nope") || strings.Contains(err.Error(), "T3 Code") {
		t.Errorf("an id nothing has: %v", err)
	}

	// an agent whose sessions magpie may not read stays unread
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, Agents: map[string]bool{"codex": true}}
	}); err != nil {
		t.Fatal(err)
	}
	if out, err := runSearch(t, true, thread); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("Claude Code's session was shown with its sessions off: %v\n%s", err, out)
	}

	// a T3 Code whose database has other tables: said, not "no session" alone
	if _, err := db.Exec(`DROP TABLE orchestration_v2_projection_provider_threads`); err != nil {
		t.Fatal(err)
	}
	if _, err := runSearch(t, true, "nope"); err == nil || !strings.Contains(err.Error(), "couldn't look among T3 Code's threads") || !strings.Contains(err.Error(), "no such table") {
		t.Errorf("T3 Code's threads unread: %v", err)
	}
}
