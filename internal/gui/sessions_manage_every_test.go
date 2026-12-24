package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// eachg0 on X: the sessions of every agent in one list, newest first.
// sessions/manage?agent=* lists an agent's own beside those only the
// gateway saw, a page at a time, each row saying its agent, and each
// agent's count stays what its tab says. With one agent there is no such
// list: its own is given.
func TestSessionsManageEveryAgent(t *testing.T) {
	h := sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	now := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	claude := func(i int, at time.Time) string {
		t.Helper()
		id := fmt.Sprintf("3c9e1f2a-5b6d-4e7f-8a9b-%012d", i)
		dir := filepath.Join(h, ".claude", "projects", "-work-app")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		s := at.UTC().Format(time.RFC3339)
		p := filepath.Join(dir, id+".jsonl")
		if err := os.WriteFile(p, []byte(fmt.Sprintf(`{"type":"user","uuid":"u%[1]s","sessionId":%[1]q,"timestamp":%[2]q,"cwd":"/work/app","message":{"role":"user","content":"hi"}}
{"type":"assistant","uuid":"a%[1]s","parentUuid":"u%[1]s","sessionId":%[1]q,"timestamp":%[2]q,"cwd":"/work/app","requestId":"r%[1]s","message":{"id":"m%[1]s","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":10,"output_tokens":5}}}
`, id, s)), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return id
	}
	mux := http.NewServeMux()
	sessionManageRoutes(mux, folderOnly{})
	type page struct {
		Agents []struct {
			Agent string `json:"agent"`
			Count int    `json:"count"`
		} `json:"agents"`
		Agent    string `json:"agent"`
		Sessions []struct {
			Agent string `json:"agent"`
			ID    string `json:"id"`
		} `json:"sessions"`
		Total int  `json:"total"`
		More  bool `json:"more"`
	}
	get := func(q string) (p page, rows []string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/sessions/manage?agent=*"+q, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		for _, s := range p.Sessions {
			rows = append(rows, s.Agent+" "+s.ID)
		}
		return p, rows
	}
	if p, _ := get(""); p.Agent != "" || len(p.Agents) != 0 {
		t.Fatalf("no sessions at all: %+v", p)
	}
	var want []string
	want = append(want, "claude "+claude(0, now))
	if p, rows := get(""); p.Agent != "claude" || !slices.Equal(rows, want) {
		t.Fatalf("one agent alone: agent %q, %v", p.Agent, rows)
	}
	// OpenCode's and Zed's, seen by the gateway only, each between two of
	// Claude Code's; one of Claude Code's called through it too
	for i := 1; i <= 6; i++ {
		at := now.Add(-time.Duration(i) * time.Minute)
		if i%2 == 0 {
			want = append(want, "claude "+claude(i, at))
			continue
		}
		agent := []string{"opencode", "zed"}[i/2%2]
		id := fmt.Sprintf("ses_%d", i)
		usage.Append(usage.Record{Time: at, Agent: agent, Session: id, Provider: "fake", Model: "m", Input: 10, Output: 5, Status: 200})
		want = append(want, agent+" "+id)
	}
	usage.Append(usage.Record{Time: now, Agent: "claude", Session: "3c9e1f2a-5b6d-4e7f-8a9b-000000000002", Provider: "fake", Model: "m", Input: 10, Output: 5, Status: 200})
	p, rows := get("")
	if p.Agent != "*" || p.Total != len(want) || p.More || !slices.Equal(rows, want) {
		t.Fatalf("agent %q, %d rows, more %v:\n%v\nwant\n%v", p.Agent, p.Total, p.More, rows, want)
	}
	n := map[string]int{}
	for _, a := range p.Agents {
		n[a.Agent] = a.Count
	}
	if len(n) != 3 || n["claude"] != 4 || n["opencode"]+n["zed"] != 3 {
		t.Fatalf("the agents' counts: %+v", p.Agents)
	}
	var paged []string
	for off := 0; off < len(want); off += 3 {
		p, rows := get(fmt.Sprintf("&limit=3&offset=%d", off))
		if p.Total != len(want) || p.More != (off+3 < len(want)) {
			t.Fatalf("from %d: total %d, more %v", off, p.Total, p.More)
		}
		paged = append(paged, rows...)
	}
	if !slices.Equal(paged, want) {
		t.Fatalf("page by page:\n%v\nwant\n%v", paged, want)
	}
}
