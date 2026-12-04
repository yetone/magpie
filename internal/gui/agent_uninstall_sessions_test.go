package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// haha1897 on X: an agent's CLI uninstalled from magpie takes its sessions
// along when the user asks. Every session the Sessions page lists of the
// agent goes to magpie's trash, those seen only through the gateway too;
// another agent's stay, and Restore brings one back.
func TestTrashAgentSessions(t *testing.T) {
	h := sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	const a, b, gw = "3c9e1f2a-5b6d-4e7f-8a9b-0c1d2e3f4a5b", "9d8c7b6a-5f4e-4d3c-8b2a-1f0e9d8c7b6a", "gw-only-1"
	clearedClaude(t, h, a)
	clearedClaude(t, h, b)
	then := time.Now().Add(-time.Hour)
	usage.Append(usage.Record{Time: then, Agent: "claude", Session: gw, Provider: "deepseek", Model: "deepseek-flash", Input: 40, Output: 9, Status: 200})
	usage.Append(usage.Record{Time: then, Agent: "codex", Session: "codex-gw-1", Provider: "deepseek", Model: "deepseek-flash", Input: 40, Output: 9, Status: 200})
	mux := http.NewServeMux()
	sessionManageRoutes(mux, folderOnly{})

	if m := clearedView(t, mux, "claude"); len(m.Sessions) != 3 {
		t.Fatalf("before: %+v", m)
	}
	got := TrashAgentSessions("claude")
	slices.Sort(got.Deleted)
	if want := []string{a, b, gw}; !slices.Equal(got.Deleted, want) || len(got.Refused) != 0 {
		t.Fatalf("trashed %+v, want %v", got, want)
	}
	m := clearedView(t, mux, "claude")
	if m.count("claude") > 0 || m.count("codex") != 1 {
		t.Fatalf("after: %+v", m.Agents)
	}
	if m.Agent == "claude" && len(m.Sessions) != 0 {
		t.Fatalf("Claude Code still lists %+v", m.Sessions)
	}
	var key string
	for _, tr := range m.Trash {
		if tr.ID == a {
			key = tr.Key
		}
	}
	if key == "" {
		t.Fatalf("%s not in the trash: %+v", a, m.Trash)
	}
	clearedCall(t, mux, "POST", "/api/sessions/restore", `{"key":"`+key+`"}`, nil)
	if m := clearedView(t, mux, "claude"); m.Agent != "claude" || len(m.Sessions) != 1 || m.Sessions[0].ID != a {
		t.Fatalf("after Restore: %+v", m)
	}
}

// fakeGeminiNpm is Gemini CLI installed by a fake npm in a temporary
// prefix, its link on PATH: npm records what it was asked and prints
// out; with ok it removes the link, else it fails. Nothing real is run.
func fakeGeminiNpm(t *testing.T, ok bool, out string) (prefix, ran string) {
	t.Helper()
	tmp, _ := filepath.EvalSymlinks(t.TempDir())
	prefix, ran = filepath.Join(tmp, "node"), filepath.Join(tmp, "ran")
	bin := filepath.Join(prefix, "bin", "gemini")
	js := filepath.Join(prefix, "lib/node_modules/@google/gemini-cli/bundle/gemini.js")
	end := "rm -f '" + bin + "'\n"
	if !ok {
		end = "exit 1\n"
	}
	for p, body := range map[string]string{
		js:                                  "#!/bin/sh\necho 0.60.0\n",
		filepath.Join(prefix, "bin", "npm"): "#!/bin/sh\necho \"$@\" > '" + ran + "'\nprintf '%s\\n' '" + out + "'\n" + end,
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../lib/node_modules/@google/gemini-cli/bundle/gemini.js", bin); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(prefix, "bin")+string(os.PathListSeparator)+"/bin"+string(os.PathListSeparator)+"/usr/bin")
	agent.Rescan()
	t.Cleanup(agent.Rescan)
	return prefix, ran
}

// POST /api/agents/uninstall/{id}: refused to a page served to another
// computer; from the app it runs the manager's uninstall, moves the
// agent's sessions to the trash only when asked, and a failed run answers
// with what the command printed.
func TestAgentUninstallRoute(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script as npm")
	}
	sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	post := func(h http.Handler, body string) (*httptest.ResponseRecorder, map[string]any) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/agents/uninstall/gemini", strings.NewReader(body)))
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	_, ran := fakeGeminiNpm(t, true, "removed 1 package")
	if rec, _ := post(webPageHandler(t, webHost{}, nil), `{"sessions":true}`); rec.Code != http.StatusForbidden {
		t.Fatalf("from a browser: %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("npm ran for a browser")
	}

	prefix, ran := fakeGeminiNpm(t, true, "removed 1 package")
	rec, out := post(Handler(nil, nil), `{"sessions":false}`)
	if rec.Code != 200 || out["command"] != "npm uninstall -g --prefix "+prefix+" @google/gemini-cli" || out["output"] != "removed 1 package" {
		t.Fatalf("uninstall: %d %s", rec.Code, rec.Body)
	}
	if _, asked := out["trashed"]; asked {
		t.Errorf("sessions trashed unasked: %s", rec.Body)
	}
	if b, _ := os.ReadFile(ran); strings.TrimSpace(string(b)) != "uninstall -g --prefix "+prefix+" @google/gemini-cli" {
		t.Errorf("npm was asked %q", b)
	}

	fakeGeminiNpm(t, true, "removed 1 package")
	if rec, out := post(Handler(nil, nil), `{"sessions":true}`); rec.Code != 200 || out["trashed"] == nil {
		t.Fatalf("with its sessions: %d %s", rec.Code, rec.Body)
	}

	fakeGeminiNpm(t, false, "npm ERR! code EACCES")
	rec, out = post(Handler(nil, nil), `{"sessions":true}`)
	if rec.Code != http.StatusBadRequest || out["code"] != "uninstall_failed" || out["output"] != "npm ERR! code EACCES" || out["trashed"] != nil {
		t.Fatalf("failed: %d %s", rec.Code, rec.Body)
	}
}
