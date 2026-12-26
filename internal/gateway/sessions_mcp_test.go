package gateway

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// sessionsCall is one tools/call of the sessions server from this
// computer, and the tool's text and whether it is an error.
func sessionsCall(t *testing.T, h http.Handler, tool, args string) (string, bool) {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}`
	m := readMCP(t, mcpPostTo(h, SessionsMCPPath, "127.0.0.1:50000", body))
	if m.Error != nil || len(m.Result.Content) != 1 {
		t.Fatalf("%s: %+v", tool, m)
	}
	return m.Result.Content[0].Text, m.Result.IsError
}

// What was said in this computer's sessions is for its own agents alone:
// another computer, even with a key, and a web page are turned away.
func TestSessionsMCPOnlyForAgentsHere(t *testing.T) {
	fresh(t)
	h := lanGuard(New().Handler())
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	m := readMCP(t, mcpPostTo(h, SessionsMCPPath, "127.0.0.1:50000", list))
	if len(m.Result.Tools) != 2 || m.Result.Tools[0].Name != sessionsSearchTool || m.Result.Tools[1].Name != sessionsReadTool {
		t.Fatalf("tools: %+v", m.Result.Tools)
	}
	for _, c := range []struct {
		name, addr string
		hdr        []string
	}{
		{"a page", "127.0.0.1:50000", []string{"Origin", "http://127.0.0.1:3425"}},
		{"a browser", "127.0.0.1:50000", []string{"User-Agent", "Mozilla/5.0", "Sec-Fetch-Mode", "cors"}},
		{"another computer", "192.0.2.7:4000", nil},
	} {
		w := mcpPostTo(h, SessionsMCPPath, c.addr, list, c.hdr...)
		if w.Code == 200 {
			t.Errorf("%s was answered: %s", c.name, w.Body)
		}
	}
}

// search_sessions gives each session found as read_session takes it, the
// words round the match, and passes the agent and limit on.
func TestSessionsMCPSearch(t *testing.T) {
	fresh(t)
	codex := filepath.Join(os.Getenv("HOME"), ".codex")
	t.Setenv("CODEX_HOME", codex)
	if err := os.MkdirAll(filepath.Join(codex, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	h := lanGuard(New().Handler())
	var asked [4]any
	was := searchSaid
	searchSaid = func(_ context.Context, needle, agent string, since time.Time, limit int) (sessions.SaidFound, error) {
		asked = [4]any{needle, agent, since.IsZero(), limit}
		return sessions.SaidFound{
			Hits: []sessions.SaidHit{{
				Session: sessions.Session{Agent: "codex", ID: "0190aaaa", Title: "Auth fix", Cwd: "/work/app", Last: time.Now()},
				Hit:     sessions.Hit{Role: "user", Before: "the ", Match: "Rainbow table", After: " skips the salt"},
			}},
			Indexed: 3, Total: 5, Cut: true,
		}, nil
	}
	t.Cleanup(func() { searchSaid = was })
	text, isErr := sessionsCall(t, h, sessionsSearchTool, `{"query":"  Rainbow   TABLE ","agent":"codex","limit":"4"}`)
	if isErr {
		t.Fatal(text)
	}
	if asked != [4]any{"rainbow table", "codex", true, 4} {
		t.Fatalf("searched %v", asked)
	}
	for _, want := range []string{"1 session says \"rainbow table\":", "1. codex:0190aaaa · Auth fix", "/work/app · ", "user: the [Rainbow table] skips the salt", "higher limit", "3 of 5 sessions", sessionsReadTool} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	// an agent by its name, in any case, and days; one not known is no
	// search at all, where it was nothing found (cryingLiu on X)
	start := time.Now()
	var since time.Time
	searchSaid = func(_ context.Context, needle, agent string, at time.Time, limit int) (sessions.SaidFound, error) {
		asked, since = [4]any{needle, agent, at.IsZero(), limit}, at
		return sessions.SaidFound{}, nil
	}
	if _, isErr := sessionsCall(t, h, sessionsSearchTool, `{"query":"x","agent":"Codex","days":"7"}`); isErr || asked[1] != "codex" || since.Before(start.AddDate(0, 0, -7)) || since.After(time.Now().AddDate(0, 0, -7)) {
		t.Fatalf("Codex for 7 days: %v %v", asked, since)
	}
	asked = [4]any{}
	if text, isErr := sessionsCall(t, h, sessionsSearchTool, `{"query":"x","agent":"Codx"}`); !isErr || asked[0] != nil || !strings.Contains(text, `unknown agent "Codx"`) || !strings.Contains(text, "codex") {
		t.Fatalf("an agent not known: %v %s", asked, text)
	}
	// at 50, the most a search gives, it never says to ask for more
	hits := make([]sessions.SaidHit, 50)
	for i := range hits {
		hits[i] = sessions.SaidHit{Session: sessions.Session{Agent: "codex", ID: fmt.Sprint(i), Last: time.Now()}, Hit: sessions.Hit{Role: "user", Match: "x"}}
	}
	searchSaid = func(_ context.Context, _, _ string, _ time.Time, limit int) (sessions.SaidFound, error) {
		return sessions.SaidFound{Hits: hits[:limit], Cut: true}, nil
	}
	if text, _ := sessionsCall(t, h, sessionsSearchTool, `{"query":"x","limit":500}`); strings.Contains(text, "higher limit") || !strings.Contains(text, "50 is the most one search gives") {
		t.Fatalf("at 50:\n%s", text[strings.LastIndex(text, "\n"):])
	}
	// the first listing of a long history still running: nothing is
	// said to be missing yet
	searchSaid = func(context.Context, string, string, time.Time, int) (sessions.SaidFound, error) {
		return sessions.SaidFound{Hits: []sessions.SaidHit{}, Listing: true}, nil
	}
	if text, _ := sessionsCall(t, h, sessionsSearchTool, `{"query":"rainbow"}`); !strings.Contains(text, "No session searched so far says") || !strings.Contains(text, "still being found") {
		t.Fatalf("while listing:\n%s", text)
	}
	if text, isErr := sessionsCall(t, h, sessionsSearchTool, `{"query":"  "}`); !isErr {
		t.Fatalf("an empty query: %s", text)
	}
}

// read_session with find starts a few messages before the words, says
// what it left out, and goes on with from; an agent Settings doesn't let
// magpie read is not read.
func TestSessionsMCPReadAtTheWords(t *testing.T) {
	fresh(t)
	home := os.Getenv("HOME")
	claude := filepath.Join(home, ".claude")
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	at := time.Now().Add(-time.Hour).UTC()
	stamp := func(i int) string { return at.Add(time.Duration(i) * time.Second).Format(time.RFC3339Nano) }
	var lines []string
	for i := range 40 {
		lines = append(lines, fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":"question %d"},"cwd":"/work/app","sessionId":"s1","uuid":"u%d"}`, stamp(2*i), i, i),
			fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":"answer %d %s"}]},"cwd":"/work/app","sessionId":"s1","uuid":"a%d"}`, stamp(2*i+1), i, strings.Repeat("words ", 10), i))
	}
	lines[50] = fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":"where is the Zanzibar key"},"cwd":"/work/app","sessionId":"s1","uuid":"u25"}`, stamp(50))
	path := filepath.Join(claude, "projects", "-work-app", "s1.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())

	text, isErr := sessionsCall(t, h, sessionsReadTool, `{"session":"claude:s1","find":"zanzibar KEY","max_chars":1000}`)
	if isErr {
		t.Fatal(text)
	}
	if !strings.Contains(text, "(messages before 47 left out)") || !strings.Contains(text, "[47] assistant:\nanswer 23") || !strings.Contains(text, "[50] user:\nwhere is the Zanzibar key") || strings.Contains(text, "answer 22 ") {
		t.Fatalf("read at the words:\n%s", text)
	}
	if !strings.Contains(text, "(more: "+sessionsReadTool+" with from=") {
		t.Fatalf("no way on in\n%s", text)
	}
	for _, tc := range []struct{ from, want string }{
		{`0`, "[0] user:\nquestion 0"},
		{`"0"`, "[0] user:\nquestion 0"},
		{`null`, "[47] assistant:\nanswer 23"},
	} {
		text, isErr := sessionsCall(t, h, sessionsReadTool, `{"session":"claude:s1","find":"zanzibar KEY","from":`+tc.from+`,"max_chars":1000}`)
		if isErr || !strings.Contains(text, tc.want) {
			t.Errorf("read_session from %s: missing %q in %.200q", tc.from, tc.want, text)
		}
	}
	whole, _ := sessionsCall(t, h, sessionsReadTool, `{"session":"claude:s1","from":"78"}`)
	if !strings.Contains(whole, "[79] assistant:\nanswer 39") || strings.Contains(whole, "[77]") {
		t.Fatalf("from 78:\n%s", whole)
	}
	if text, isErr := sessionsCall(t, h, sessionsReadTool, `{"session":"s1"}`); !isErr {
		t.Fatalf("no agent: %s", text)
	}

	off := func() bool { return true }
	sessions.OwnOff.Store(&off)
	t.Cleanup(func() { sessions.OwnOff.Store(nil) })
	if text, isErr := sessionsCall(t, h, sessionsReadTool, `{"session":"claude:s1"}`); !isErr || strings.Contains(text, "answer") {
		t.Fatalf("read with no agent's files read: %s", text)
	}
}

// read_session takes the id T3 Code gives a thread, as `magpie sessions
// show` does (target_current_ on X).
func TestSessionsMCPReadsAT3CodeThread(t *testing.T) {
	fresh(t)
	home := os.Getenv("HOME")
	claude := filepath.Join(home, ".claude")
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("T3CODE_HOME", "")
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	path := filepath.Join(claude, "projects", "-work-app", "s1.jsonl")
	t3 := filepath.Join(home, ".t3", "userdata")
	for _, dir := range []string{filepath.Dir(path), t3} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	line := fmt.Sprintf(`{"type":"user","timestamp":%q,"message":{"role":"user","content":"where is the Zanzibar key"},"cwd":"/work/app","sessionId":"s1","uuid":"u1"}`, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano))
	if err := os.WriteFile(path, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(t3, "statev2.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE orchestration_v2_projection_threads (thread_id TEXT, active_provider_thread_id TEXT);
		CREATE TABLE orchestration_v2_projection_provider_threads (provider_thread_id TEXT, thread_id TEXT, owner_node_id TEXT, provider TEXT, updated_at TEXT, payload_json TEXT, driver TEXT);
		INSERT INTO orchestration_v2_projection_provider_threads VALUES ('a', 'thread-1', NULL, 'claudeAgent', '1', '{"nativeThreadRef":{"nativeId":"s1"}}', 'claudeAgent')`); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	if text, isErr := sessionsCall(t, h, sessionsReadTool, `{"session":"thread-1"}`); isErr || !strings.Contains(text, "where is the Zanzibar key") {
		t.Errorf("a T3 Code thread's id: %v %s", isErr, text)
	}
	if text, isErr := sessionsCall(t, h, sessionsReadTool, `{"session":"thread-2"}`); !isErr || !strings.Contains(text, "agent:id") {
		t.Errorf("an id nothing has: %v %s", isErr, text)
	}
}
