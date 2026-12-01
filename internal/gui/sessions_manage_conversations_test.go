package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// The agent shown on the Sessions page counts conversations, as the
// others in its picker do: a Codex subagent thread is part of the
// conversation that spawned it, at any depth (shangyuan0818 on X: a
// conversation with 86 subagents counted 87). Every thread is still listed.
func TestManageCountsCodexConversations(t *testing.T) {
	h := sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	now := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	write := func(at time.Time, id, source string) {
		t.Helper()
		dir := filepath.Join(h, ".codex", "sessions", at.Format("2006"), at.Format("01"), at.Format("02"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		ts := at.Format("2006-01-02T15:04:05.000Z")
		lines := fmt.Sprintf(`{"timestamp":%q,"type":"session_meta","payload":{"id":%q,"timestamp":%q,"cwd":"/work/app","originator":"codex_cli_rs","cli_version":"0.117.0","source":%s,"model_provider":"openai"}}`, ts, id, ts, source) + "\n" +
			fmt.Sprintf(`{"timestamp":%q,"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"work on %s"}]}}`, ts, id) + "\n"
		if err := os.WriteFile(filepath.Join(dir, "rollout-"+at.Format("2006-01-02T15-04-05")+"-"+id+".jsonl"), []byte(lines), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	spawn := func(parent string, depth int) string {
		return fmt.Sprintf(`{"subagent":{"thread_spawn":{"parent_thread_id":%q,"depth":%d}}}`, parent, depth)
	}
	const (
		lead  = "019d186b-a100-7aaa-8bbb-cccdddeeef11"
		kidA  = "019d186b-a100-7aaa-8bbb-cccdddeeef12"
		kidB  = "019d186b-a100-7aaa-8bbb-cccdddeeef13"
		grand = "019d186b-a100-7aaa-8bbb-cccdddeeef14"
		other = "019d186b-a100-7aaa-8bbb-cccdddeeef15"
	)
	write(now.Add(-5*time.Minute), lead, `"cli"`)
	write(now.Add(-4*time.Minute), kidA, spawn(lead, 1))
	write(now.Add(-3*time.Minute), kidB, spawn(lead, 1))
	write(now.Add(-2*time.Minute), grand, spawn(kidB, 2))
	write(now.Add(-time.Minute), other, `"cli"`)

	mux := http.NewServeMux()
	sessionManageRoutes(mux, folderOnly{})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/sessions/manage?agent=codex", nil))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var m struct {
		Agents []struct {
			Agent string `json:"agent"`
			Count int    `json:"count"`
		} `json:"agents"`
		Agent    string `json:"agent"`
		Sessions []struct {
			ID string `json:"id"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m.Agent != "codex" || len(m.Sessions) != 5 {
		t.Fatalf("listed %q: %+v", m.Agent, m.Sessions)
	}
	if len(m.Agents) != 1 || m.Agents[0].Count != 2 {
		t.Fatalf("two conversations listed in five threads, counted %+v", m.Agents)
	}
}
