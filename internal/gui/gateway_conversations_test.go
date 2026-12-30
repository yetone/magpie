package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

func TestGatewayConversationAPI(t *testing.T) {
	sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	mux := http.NewServeMux()
	sessionRoutes(mux, folderOnly{})
	sessionManageRoutes(mux, folderOnly{})
	request := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
	type manageList struct {
		Sessions []struct {
			sessions.Session
			Gateway bool `json:"gateway"`
		} `json:"sessions"`
		Recording bool `json:"recording"`
		Recorded  bool `json:"recorded"`
	}
	manage := func() (manageList, string) {
		w := request("GET", "/api/sessions/manage?agent=opencode", "")
		var list manageList
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		return list, w.Body.String()
	}
	// The Sessions page offers to delete kept text only when some is kept.
	if list, body := manage(); list.Recorded {
		t.Fatalf("nothing kept yet, but recorded: %s", body)
	}
	if w := request("POST", "/api/sessions/recording", `{"on":true}`); w.Code != 200 || !settings.Load().GatewayConversations {
		t.Fatalf("consent: %d %s", w.Code, w.Body)
	}
	usage.Append(usage.Record{Time: time.Now(), Agent: "opencode", Session: "remote-only", Provider: "fake", Model: "m", Status: 200})
	if err := sessions.SaveGatewayTurn(sessions.GatewayTurn{Agent: "opencode", Session: "remote-only", Time: time.Now(), Input: []sessions.Part{{Role: "user", Kind: "text", Text: "remote question"}}}); err != nil {
		t.Fatal(err)
	}
	list, body := manage()
	if !list.Recording || !list.Recorded || len(list.Sessions) != 1 || !list.Sessions[0].Gateway || !list.Sessions[0].Transcript || !list.Sessions[0].ReadOnly || list.Sessions[0].Resume != "" {
		t.Fatalf("listing: %s", body)
	}
	w := request("GET", "/api/sessions/transcript?agent=opencode&id=remote-only", "")
	var tr sessions.Transcript
	if err := json.Unmarshal(w.Body.Bytes(), &tr); err != nil {
		t.Fatal(err)
	}
	if tr.Source != "gateway" || len(tr.Parts) != 1 || tr.Parts[0].Text != "remote question" {
		t.Fatalf("transcript: %s", w.Body)
	}
	if w := request("GET", "/api/sessions/transcript?agent=codex&id=remote-only", ""); strings.Contains(w.Body.String(), "remote question") {
		t.Fatal("cross-agent disclosure")
	}
	if w := request("POST", "/api/sessions/recording", `{"clear":true}`); w.Code != 200 {
		t.Fatalf("clear: %s", w.Body)
	}
	w = request("GET", "/api/sessions/transcript?agent=opencode&id=remote-only", "")
	if strings.Contains(w.Body.String(), "remote question") || settings.Load().GatewayConversations {
		t.Fatal("clear retained content or consent")
	}
	if list, body := manage(); list.Recorded || list.Recording {
		t.Fatalf("cleared, but still recorded: %s", body)
	}
	if _, ok := usage.GatewaySessionByID("opencode", "remote-only", nil); !ok {
		t.Fatal("clear removed usage")
	}
	guard := webGuard("test-session", "secret", "", nil, mux)
	w = httptest.NewRecorder()
	guard.ServeHTTP(w, httptest.NewRequest("GET", "/api/sessions/transcript?agent=opencode&id=remote-only", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unguarded transcript: %d", w.Code)
	}
}

// The recording card says how long and how much is kept as the user set
// it (wangdepan on X): the listing carries both, 0 for the defaults.
func TestGatewayKeepListed(t *testing.T) {
	sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	mux := http.NewServeMux()
	sessionManageRoutes(mux, folderOnly{})
	kept := func() (days, mb int) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/sessions/manage", nil))
		var got struct {
			Days *int `json:"keepDays"`
			MB   *int `json:"keepMB"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Days == nil || got.MB == nil {
			t.Fatalf("no keepDays and keepMB: %v %s", err, w.Body)
		}
		return *got.Days, *got.MB
	}
	if d, m := kept(); d != 0 || m != 0 {
		t.Fatalf("defaults listed as %d days, %d MiB", d, m)
	}
	s := settings.Load()
	s.GatewayKeepDays, s.GatewayKeepMB = -1, 4096
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if d, m := kept(); d != -1 || m != 4096 {
		t.Fatalf("set to for ever and 4096 MiB, listed as %d days, %d MiB", d, m)
	}
}

func TestGatewaySessionHistoryAndCalendar(t *testing.T) {
	sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.Local)
	for _, offset := range []int{-3, -2, -1} {
		usage.Append(usage.Record{Time: today.AddDate(0, 0, offset), Agent: "opencode", Session: "multi-day", Provider: "fake", Model: "m", Input: 10, Output: 2, Status: 200})
	}
	all := combinedSessionStats(0)
	if all.From != today.AddDate(0, 0, -3).Format(time.DateOnly) || len(all.AllSessions()) != 1 || all.AllSessions()[0].Input != 30 {
		t.Fatalf("all-time gateway history missing: %+v", all)
	}
	view := all.Overview("", "", "", 8)
	if len(view.Days) != 4 || view.Days[0] != 1 || view.Days[1] != 1 || view.Days[2] != 1 || view.Days[3] != 0 {
		t.Fatalf("gateway calendar lost active dates: %v", view.Days)
	}
	if len(view.Output) != 4 || view.Output[0] != 2 || view.Output[1] != 2 || view.Output[2] != 2 {
		t.Fatalf("gateway daily output missing: %v", view.Output)
	}
	window := combinedSessionStats(2)
	if ws := window.AllSessions(); len(ws) != 1 || ws[0].Input != 10 {
		t.Fatalf("two-day window includes older requests: %+v", window)
	}
}

func TestGatewaySessionsNativeWinsBeforeLimits(t *testing.T) {
	h := sandboxHome(t)
	claude := filepath.Join(h, ".claude")
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	proj := filepath.Join(claude, "projects", "-work")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for id, offset := range map[string]int{"old-native": -4, "new-native": -1} {
		at := now.AddDate(0, 0, offset).Format(time.RFC3339)
		line := fmt.Sprintf(`{"type":"user","message":{"role":"user","content":"hello"},"uuid":"u","timestamp":%q,"cwd":"/work","sessionId":%q}`+"\n"+
			`{"type":"assistant","message":{"model":"claude-sonnet-5","id":"msg_1","role":"assistant","content":[{"type":"text","text":"done"}],"usage":{"input_tokens":10,"output_tokens":2}},"uuid":"a","timestamp":%q,"cwd":"/work","sessionId":%q}`+"\n", at, id, at, id)
		if err := os.WriteFile(filepath.Join(proj, id+".jsonl"), []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	usage.Append(usage.Record{Time: now, Agent: "claude", Session: "old-native", Provider: "fake", Model: "m", Input: 50, Status: 200})
	mux := http.NewServeMux()
	sessionRoutes(mux, folderOnly{})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/sessions?limit=1", nil))
	var out sessionsJSON
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Sessions) != 1 || out.Sessions[0].ID != "new-native" || out.Sessions[0].ReadOnly {
		t.Fatalf("limit exposed a duplicate gateway projection: %s", w.Body)
	}
	st := combinedSessionStats(2)
	if all := st.AllSessions(); len(all) != 1 || all[0].ID != "new-native" || all[0].Input != 10 {
		t.Fatalf("date window exposed a duplicate gateway projection: %+v", all)
	}
}

// The Sessions page offers a terminal wherever magpie can open one, Windows
// and Linux too, as /api/sessions does (zhuabaobao123, #11950); never on a
// page in a browser.
func TestSessionsPageTerminal(t *testing.T) {
	sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	for _, c := range []struct {
		name string
		w    Windows
		want bool
	}{{"the app", folderOnly{}, terminalHere()}, {"a browser", webHost{}, false}} {
		mux := http.NewServeMux()
		sessionManageRoutes(mux, c.w)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/sessions/manage", nil))
		var got struct {
			Terminal *bool `json:"terminal"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Terminal == nil {
			t.Fatalf("%s: no terminal: %v %.200s", c.name, err, w.Body)
		}
		if *got.Terminal != c.want {
			t.Errorf("%s: terminal %t, want %t", c.name, *got.Terminal, c.want)
		}
	}
}
