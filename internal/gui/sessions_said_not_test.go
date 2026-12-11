package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// cryingLiu on X (v0.1.6218, Linux): 30 newer Codex sessions and one
// older Claude Code session all say 数据库连接. Searched on the Codex
// page, Other agents showed nothing, while the Claude Code page found its
// session: /api/sessions/said cut every agent's hits at the page's limit
// (30), and the page left Codex's out only then. ?not= leaves an agent's
// sessions out before the limit counts.
func TestSaidRouteLeavesOutNotBeforeTheLimit(t *testing.T) {
	home := sandboxHome(t)
	claude := filepath.Join(home, ".claude")
	codex := filepath.Join(home, ".codex")
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", codex)
	now := time.Now().Add(-time.Hour).UTC()
	write := func(p, body string, at time.Time) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, at, at)
	}
	for i := 1; i <= 30; i++ {
		id := fmt.Sprintf("01a1e000-0000-7000-8000-%012d", i)
		at := now.Add(-time.Duration(i) * time.Minute)
		ts := at.Format(time.RFC3339Nano)
		write(filepath.Join(codex, "sessions", at.Format("2006/01/02"), "rollout-"+at.Format("2006-01-02T15-04-05")+"-"+id+".jsonl"),
			fmt.Sprintf(`{"timestamp":%q,"type":"session_meta","payload":{"id":%q,"session_id":%q,"source":"cli","cwd":"/work/app"}}`, ts, id, id)+"\n"+
				fmt.Sprintf(`{"timestamp":%q,"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"数据库连接超时了，看一下 %d"}]}}`, ts, i)+"\n", at)
	}
	const older = "11111111-1111-2222-3333-444444444444"
	at := now.Add(-24 * time.Hour)
	ts := at.Format("2006-01-02T15:04:05.000Z")
	write(filepath.Join(claude, "projects", "-work-db", older+".jsonl"),
		`{"parentUuid":null,"isSidechain":false,"type":"user","message":{"role":"user","content":"数据库连接池怎么配"},"uuid":"u1","timestamp":"`+ts+`","cwd":"/work/db","sessionId":"`+older+`"}`+"\n"+
			`{"parentUuid":"u1","isSidechain":false,"message":{"model":"claude-sonnet-5","id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"done"}],"usage":{"input_tokens":10,"output_tokens":2}},"requestId":"req_1","type":"assistant","uuid":"a1","timestamp":"`+ts+`","cwd":"/work/db","sessionId":"`+older+`"}`+"\n", at)
	sessions.Reset()
	t.Cleanup(sessions.Reset)

	mux := http.NewServeMux()
	sessionManageRoutes(mux, folderOnly{})
	said := func(query string) (agents []string, cut bool) {
		t.Helper()
		// asked again while the index is still being made, as the page does
		deadline := time.Now().Add(time.Minute)
		for {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/sessions/said?q="+url.QueryEscape("数据库连接")+query, nil))
			if w.Code != 200 {
				t.Fatalf("%s: %d %s", query, w.Code, w.Body)
			}
			var out saidJSON
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if (out.Listing || out.Indexed < out.Total || out.Total == 0) && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			if out.Total != 31 {
				t.Fatalf("%s: %d sessions indexed of %d", query, out.Indexed, out.Total)
			}
			for _, h := range out.Hits {
				agents = append(agents, h.Agent)
			}
			return agents, out.Cut
		}
	}

	// every agent's: the 30 newer Codex sessions take the limit
	if got, cut := said("&limit=30"); len(got) != 30 || got[29] != "codex" || !cut {
		t.Fatalf("every agent's: %v (cut %v)", got, cut)
	}
	// the Codex page's Other agents: the Claude Code session
	if got, cut := said("&not=codex&limit=30"); !reflect.DeepEqual(got, []string{"claude"}) || cut {
		t.Fatalf("all but Codex's: %v (cut %v)", got, cut)
	}
	// the Claude Code page's: Codex's, to the limit
	if got, cut := said("&not=claude&limit=20"); len(got) != 20 || got[0] != "codex" || !cut {
		t.Fatalf("all but Claude Code's: %v (cut %v)", got, cut)
	}
}
