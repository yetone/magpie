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

// The desktop picker supplies a missing or removed project. Only the
// server can choose the destination, even if a request includes a path.
func TestKiroCrewCarryAPI(t *testing.T) {
	home := sandboxHome(t)
	dir := filepath.Join(home, ".kiro", "crew", "sessions")
	for _, p := range []string{dir, filepath.Join(home, ".codex")} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for id, project := range map[string]string{"missing": "", "gone": filepath.Join(home, "gone"), "remote": home} {
		executor := ""
		if id == "remote" {
			executor = `"executor":"remote",`
		}
		chat := `{"_type":"metadata",` + executor + `"project":` + jsonString(project) + "}\n" + `{"role":"user","content":"你好","meta":{"human":true}}` + "\n"
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(chat), 0600); err != nil {
			t.Fatal(err)
		}
	}
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	if err := sessions.SetReads(nil, map[string]bool{"kirocrew": true}); err != nil {
		t.Fatal(err)
	}
	pick := &pickFolder{}
	mux := http.NewServeMux()
	sessionRoutes(mux, pick)
	sessionManageRoutes(mux, pick)
	post := func(id string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		body := `{"agent":"kirocrew","id":"` + id + `","to":"codex","cwd":` + jsonString(home) + "}"
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/sessions/carry", strings.NewReader(body)))
		return w
	}
	list := httptest.NewRecorder()
	mux.ServeHTTP(list, httptest.NewRequest("GET", "/api/sessions/manage?agent=kirocrew", nil))
	var data struct{ Sessions []sessions.Managed }
	if err := json.Unmarshal(list.Body.Bytes(), &data); err != nil || len(data.Sessions) != 3 {
		t.Fatalf("manage: %v %s", err, list.Body)
	}
	for _, row := range data.Sessions {
		if len(row.Carry) == 0 || row.Carry[0].Agent != "codex" || !row.Carry[0].Convert || row.Resume != "" || row.Deletable {
			t.Fatalf("row: %+v", row)
		}
	}
	w := post("missing")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"canceled":true`) {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	if w := post("remote"); w.Code != 200 || !strings.Contains(w.Body.String(), `"canceled":true`) {
		t.Fatalf("remote project silently reused a local path: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "sessions")); !os.IsNotExist(err) {
		t.Fatalf("unexpected write before selection: %v", err)
	}
	convert := func(id, folder string) string {
		t.Helper()
		pick.dir = folder
		w := post(id)
		var r sessions.CarryResult
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || w.Code != 200 || r.ID == "" || !strings.Contains(r.Command, folder) || !strings.Contains(r.Command, "codex resume "+r.ID) {
			t.Fatalf("carry: %d %s", w.Code, w.Body)
		}
		return r.ID
	}
	a, b := t.TempDir(), t.TempDir()
	if convert("missing", a) == convert("missing", b) {
		t.Fatal("reused the copy in another project")
	}
	convert("gone", a)
	convert("remote", b)
	if err := sessions.SetReads(nil, map[string]bool{"kirocrew": false}); err != nil {
		t.Fatal(err)
	}
	if w := post("gone"); w.Code == 200 {
		t.Fatalf("carry after revocation: %s", w.Body)
	}
}
