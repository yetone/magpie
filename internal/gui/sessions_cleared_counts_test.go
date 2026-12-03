package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// handy on Discord: sessions deleted on the Sessions page kept their count
// on the agent's tab; clicking the tab showed 0, and another tab showed the
// old count again. Every tab counts what its list, once shown, lists: an
// uninstalled agent's sessions Delete took off the list (Forget) leave the
// count of its tab while another agent is shown, and a deleted session is
// not listed again as one seen through the gateway.

// clearedManage is the part of /api/sessions/manage these tests read.
type clearedManage struct {
	Agents []struct {
		Agent string `json:"agent"`
		Count int    `json:"count"`
	} `json:"agents"`
	Agent    string `json:"agent"`
	Sessions []struct {
		ID      string `json:"id"`
		Gateway bool   `json:"gateway"`
	} `json:"sessions"`
	Trash []struct {
		Key string `json:"key"`
		ID  string `json:"id"`
	} `json:"trash"`
}

// count is agent's tab's count, -1 for no tab.
func (m clearedManage) count(agent string) int {
	for _, a := range m.Agents {
		if a.Agent == agent {
			return a.Count
		}
	}
	return -1
}

func clearedCall(t *testing.T, mux *http.ServeMux, method, path, body string, out any) {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
}

func clearedView(t *testing.T, mux *http.ServeMux, agent string) clearedManage {
	t.Helper()
	var m clearedManage
	clearedCall(t, mux, "GET", "/api/sessions/manage?agent="+agent, "", &m)
	return m
}

// clearedClaude writes a Claude Code session of two hours ago, in id.
func clearedClaude(t *testing.T, home, id string) {
	t.Helper()
	dir := filepath.Join(home, ".claude", "projects", "-work-app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	then := time.Now().Add(-2 * time.Hour)
	ts := then.UTC().Format(time.RFC3339Nano)
	lines := `{"type":"user","sessionId":"` + id + `","cwd":"/work/app","uuid":"u-` + id + `","timestamp":"` + ts + `","message":{"role":"user","content":"fix the build"}}` + "\n" +
		`{"type":"assistant","sessionId":"` + id + `","cwd":"/work/app","uuid":"a-` + id + `","parentUuid":"u-` + id + `","timestamp":"` + ts + `","message":{"role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"done"}],"usage":{"input_tokens":10,"output_tokens":3}}}` + "\n"
	p := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(p, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, then, then); err != nil {
		t.Fatal(err)
	}
}

// An uninstalled OpenCode's two sessions are deleted (Forget) while its
// tab is shown; with Claude Code's shown, OpenCode's tab says 1, then has
// no tab once both are gone, and Restore brings the count back.
func TestForgottenSessionsLeaveTheirTabsCount(t *testing.T) {
	h := sandboxHome(t)
	t.Setenv("XDG_DATA_HOME", "")
	if err := os.CopyFS(filepath.Join(h, ".local", "share", "opencode"), os.DirFS("../sessions/testdata/opencode")); err != nil {
		t.Fatal(err)
	}
	clearedClaude(t, h, "3c9e1f2a-5b6d-4e7f-8a9b-0c1d2e3f4a5b")
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	t.Cleanup(sessions.ForceCLIGone("opencode"))
	mux := http.NewServeMux()
	sessionManageRoutes(mux, folderOnly{})

	m := clearedView(t, mux, "opencode")
	if m.Agent != "opencode" || len(m.Sessions) != 2 || m.count("opencode") != 2 || clearedView(t, mux, "claude").count("opencode") != 2 {
		t.Fatalf("before: %+v", m)
	}
	first, second := m.Sessions[0].ID, m.Sessions[1].ID
	clearedCall(t, mux, "POST", "/api/sessions/delete", `{"agent":"opencode","ids":["`+first+`"]}`, nil)
	if m = clearedView(t, mux, "opencode"); len(m.Sessions) != 1 || m.count("opencode") != 1 {
		t.Fatalf("OpenCode shown after one delete: %+v", m)
	}
	if n := clearedView(t, mux, "claude").count("opencode"); n != 1 {
		t.Fatalf("OpenCode's tab with Claude Code shown says %d after one of its two was deleted, its list 1", n)
	}
	clearedCall(t, mux, "POST", "/api/sessions/delete", `{"agent":"opencode","ids":["`+second+`"]}`, nil)
	m = clearedView(t, mux, "claude")
	if n := m.count("opencode"); n != -1 {
		t.Fatalf("OpenCode's tab says %d with all its sessions deleted: %+v", n, m.Agents)
	}
	if m.count("claude") != 1 {
		t.Fatalf("Claude Code's tab: %+v", m.Agents)
	}
	// asked for, an agent with nothing left gives way to one with sessions
	if m = clearedView(t, mux, "opencode"); m.Agent != "claude" {
		t.Fatalf("OpenCode asked for with nothing left: %+v", m)
	}
	for _, tr := range m.Trash {
		if tr.ID == first {
			clearedCall(t, mux, "POST", "/api/sessions/restore", `{"key":"`+tr.Key+`"}`, nil)
		}
	}
	if n := clearedView(t, mux, "claude").count("opencode"); n != 1 {
		t.Fatalf("OpenCode's tab after one restore: %d", n)
	}
}

// A Claude Code session that went through the gateway is deleted: its
// files go to the trash, and the gateway's record of it is not listed in
// its place as a session seen only through the gateway, on the Sessions
// page or on Usage's list. Restore lists it as before; a request after
// the delete lists it again, as for a deleted gateway session.
func TestDeletedSessionIsNoGatewayRow(t *testing.T) {
	h := sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	const id, alone = "3c9e1f2a-5b6d-4e7f-8a9b-0c1d2e3f4a5b", "9d8c7b6a-5f4e-4d3c-8b2a-1f0e9d8c7b6a"
	clearedClaude(t, h, id)
	clearedClaude(t, h, alone)
	usage.Append(usage.Record{Time: time.Now().Add(-2 * time.Hour), Agent: "claude", Session: id, Provider: "deepseek", Model: "deepseek-flash", Input: 40, Output: 9, Status: 200})
	mux := http.NewServeMux()
	sessionManageRoutes(mux, folderOnly{})
	sessionRoutes(mux, folderOnly{})
	usageList := func() (ids []string) {
		t.Helper()
		var out struct {
			Sessions []struct {
				ID string `json:"id"`
			} `json:"sessions"`
		}
		clearedCall(t, mux, "GET", "/api/sessions", "", &out)
		for _, s := range out.Sessions {
			ids = append(ids, s.ID)
		}
		return ids
	}

	var del struct {
		Deleted []string `json:"deleted"`
	}
	// one the gateway never saw leaves nothing in the hidden list
	clearedCall(t, mux, "POST", "/api/sessions/delete", `{"agent":"claude","ids":["`+alone+`"]}`, &del)
	if len(del.Deleted) != 1 || sessions.HiddenStamp() != "" {
		t.Fatalf("a session the gateway never saw: deleted %v, hidden list %q", del.Deleted, sessions.HiddenStamp())
	}
	m := clearedView(t, mux, "claude")
	if len(m.Sessions) != 1 || m.Sessions[0].Gateway || m.count("claude") != 1 {
		t.Fatalf("before: %+v", m)
	}
	clearedCall(t, mux, "POST", "/api/sessions/delete", `{"agent":"claude","ids":["`+id+`"]}`, &del)
	if len(del.Deleted) != 1 {
		t.Fatalf("delete: %+v", del)
	}
	m = clearedView(t, mux, "claude")
	if len(m.Sessions) != 0 || m.count("claude") > 0 {
		t.Fatalf("the deleted session is listed again (as seen through the gateway): %+v", m)
	}
	if ids := usageList(); len(ids) != 0 {
		t.Fatalf("Usage's list after the delete: %v", ids)
	}
	restored := false
	for _, tr := range m.Trash {
		if tr.ID == id {
			clearedCall(t, mux, "POST", "/api/sessions/restore", `{"key":"`+tr.Key+`"}`, nil)
			restored = true
		}
	}
	if !restored {
		t.Fatalf("trash: %+v", m.Trash)
	}
	m = clearedView(t, mux, "claude")
	if len(m.Sessions) != 1 || m.Sessions[0].Gateway || m.count("claude") != 1 {
		t.Fatalf("after restore: %+v", m)
	}
	// nor is its gateway record hidden still, for when its files go
	// another way than the trash
	if sessions.GatewayHidden()("claude", id, time.Now().Add(-time.Hour)) {
		t.Fatal("the restored session's gateway record is still hidden")
	}

	// deleted again, then used through the gateway after
	clearedCall(t, mux, "POST", "/api/sessions/delete", `{"agent":"claude","ids":["`+id+`"]}`, &del)
	if m = clearedView(t, mux, "claude"); len(m.Sessions) != 0 {
		t.Fatalf("deleted again: %+v", m)
	}
	usage.Append(usage.Record{Time: time.Now().Add(time.Second), Agent: "claude", Session: id, Provider: "deepseek", Model: "deepseek-flash", Input: 4, Output: 1, Status: 200})
	if m = clearedView(t, mux, "claude"); len(m.Sessions) != 1 || !m.Sessions[0].Gateway {
		t.Fatalf("a request after the delete doesn't list it again: %+v", m)
	}
}
