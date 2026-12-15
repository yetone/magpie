package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

// The Sessions page uses Crew's own permission even if its backend has
// never been connected. Turning it off also closes a previously opened row.
func TestKiroCrewSessionAPI(t *testing.T) {
	home := sandboxHome(t)
	dir := filepath.Join(home, ".kiro", "crew", "sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const chat = `{"_type":"metadata","title":"Question"}
{"role":"user","content":"fix \u767b\u5f55"}
{"role":"assistant","content":"Done"}
`
	if err := os.WriteFile(filepath.Join(dir, "member-1.jsonl"), []byte(chat), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{}
	}); err != nil {
		t.Fatal(err)
	}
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
	call := func(method, path, body string, out any) {
		t.Helper()
		w := request(method, path, body)
		if w.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	const reads = "/api/sessions/reads"
	const transcript = "/api/sessions/transcript?agent=kirocrew&id=member-1"
	var before readsJSON
	call("GET", reads, "", &before)
	if len(before.Found) != 1 || before.Found[0].Agent != "kirocrew" || before.Found[0].On {
		t.Fatalf("before consent: %+v", before)
	}
	var granted readsJSON
	call("POST", reads, `{"all":false,"agents":{"kirocrew":true}}`, &granted)
	var list struct{ Sessions []sessions.Session }
	call("GET", "/api/sessions", "", &list)
	if len(list.Sessions) != 1 || list.Sessions[0].ID != "member-1" || !list.Sessions[0].ReadOnly || !list.Sessions[0].Transcript {
		t.Fatalf("sessions: %+v", list.Sessions)
	}
	var tr sessions.Transcript
	call("GET", transcript, "", &tr)
	if len(tr.Parts) != 2 || tr.Parts[0].Text != "fix 登录" || tr.Parts[1].Text != "Done" {
		t.Fatalf("conversation: %+v", tr)
	}
	if err := sessions.SaidReady(t.Context(), 30*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	var found saidJSON
	call("GET", "/api/sessions/said?agent=kirocrew&q="+url.QueryEscape("登录"), "", &found)
	if len(found.Hits) != 1 || found.Hits[0].Agent != "kirocrew" {
		t.Fatalf("search: %+v", found)
	}
	var revoked readsJSON
	call("POST", reads, `{"agents":{"kirocrew":false}}`, &revoked)
	if w := request("GET", transcript, ""); w.Code == 200 || strings.Contains(w.Body.String(), "Done") {
		t.Fatalf("transcript after revocation: %d %s", w.Code, w.Body)
	}
}
