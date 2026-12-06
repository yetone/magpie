package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeOpenCodeConsole is OpenCode's Console as OpenCode 2.4.4's device
// sign-in and refresh ask it (plugin/provider/opencode.ts): device/code,
// device/token answering pending, then slow_down, then a token; the
// account and its orgs; the token refreshed; and the config, which names
// x-opencode-org-id for the account's token and org.
type fakeOpenCodeConsole struct {
	mu       sync.Mutex
	t        *testing.T
	url      string
	pending  int     // device/token answers authorization_pending this many times
	orgID    *string // the org the token names
	refresh  func(body map[string]any) (int, string)
	refreshN int
	asked    []string
	sent     []http.Header
}

func newFakeOpenCodeConsole(t *testing.T) *fakeOpenCodeConsole {
	t.Helper()
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	f := &fakeOpenCodeConsole{t: t}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	f.url = srv.URL + "/console"
	t.Cleanup(OpenCodeConsoleForTests(f.url))
	floor, slow := devicePollFloor, openCodeSlowDown
	devicePollFloor, openCodeSlowDown = time.Millisecond, time.Millisecond
	t.Cleanup(func() { devicePollFloor, openCodeSlowDown = floor, slow })
	openCodeRefreshFailed = time.Time{}
	t.Cleanup(func() { CancelOpenCodeSignIn(); openCodeRefreshFailed = time.Time{} })
	return f
}

func (f *fakeOpenCodeConsole) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.t
	f.asked = append(f.asked, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/console"))
	f.sent = append(f.sent, r.Header.Clone())
	if !strings.HasPrefix(r.Header.Get("User-Agent"), "opencode/latest/") || r.Header.Get("Accept") != "application/json" {
		t.Errorf("%s %s as %q accepting %q", r.Method, r.URL.Path, r.Header.Get("User-Agent"), r.Header.Get("Accept"))
	}
	if r.Method == http.MethodPost && r.Header.Get("Content-Type") != "application/json" {
		t.Errorf("%s posted as %q", r.URL.Path, r.Header.Get("Content-Type"))
	}
	w.Header().Set("Content-Type", "application/json")
	switch strings.TrimPrefix(r.URL.Path, "/console") {
	case "/auth/device/code":
		if body["client_id"] != "opencode-cli" || body["supports_org_scope"] != true {
			t.Errorf("device/code asked with %s", raw)
		}
		io.WriteString(w, `{"device_code":"dev-1","user_code":"ABCD-EFGH","verification_uri_complete":"/device?user_code=ABCD-EFGH","expires_in":600,"interval":0}`)
	case "/auth/device/token":
		switch body["grant_type"] {
		case "urn:ietf:params:oauth:grant-type:device_code":
			if body["device_code"] != "dev-1" || body["client_id"] != "opencode-cli" {
				t.Errorf("device/token asked with %s", raw)
			}
			if f.pending > 0 {
				f.pending--
				w.WriteHeader(400)
				if f.pending == 0 {
					io.WriteString(w, `{"error":"slow_down"}`)
				} else {
					io.WriteString(w, `{"error":"authorization_pending"}`)
				}
				return
			}
			org, _ := json.Marshal(f.orgID)
			io.WriteString(w, `{"access_token":"oc-access-1","refresh_token":"oc-refresh-1","expires_in":3600,"org_id":`+string(org)+`}`)
		case "refresh_token":
			f.refreshN++
			if body["client_id"] != "opencode-cli" {
				t.Errorf("refresh asked with %s", raw)
			}
			code, said := f.refresh(body)
			w.WriteHeader(code)
			io.WriteString(w, said)
		default:
			t.Errorf("device/token asked with %s", raw)
		}
	case "/api/user":
		if r.Header.Get("Authorization") != "Bearer oc-access-1" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"id":"acc_1","email":"a@example.com"}`)
	case "/api/orgs":
		if r.Header.Get("Authorization") != "Bearer oc-access-1" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `[{"id":"org_z","name":"Zeta"},{"id":"org_a","name":"Alpha"}]`)
	case "/api/v2/config":
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer oc-access-") || r.Header.Get("x-org-id") == "" {
			w.WriteHeader(401)
			io.WriteString(w, `{"_tag":"Unauthorized"}`)
			return
		}
		io.WriteString(w, `{"providers":{"opencode":{"headers":{"x-opencode-org-id":"wrk_`+r.Header.Get("x-org-id")+`"}}}}`)
	default:
		w.WriteHeader(404)
	}
}

func (f *fakeOpenCodeConsole) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asked...)
}

// waitOpenCodeSignIn waits for the sign-in under way to end.
func waitOpenCodeSignIn(t *testing.T) (string, string) {
	t.Helper()
	for range 2000 {
		if s, why := OpenCodeSignInState(); s != "pending" {
			return s, why
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the sign-in never ended")
	return "", ""
}

func saveTestOpenCodeAccount(t *testing.T, a openCodeAccount) {
	t.Helper()
	openCodeAccountMu.Lock()
	defer openCodeAccountMu.Unlock()
	if err := saveOpenCodeAccount(&a); err != nil {
		t.Fatal(err)
	}
}

// The sign-in goes as OpenCode's own device sign-in: the code and the
// page resolved against the Console, polled past pending and slow_down,
// then whose account it is and its first org by name, kept readable by
// the user alone. The GUI's state names the account and never a token.
func TestOpenCodeDeviceSignIn(t *testing.T) {
	f := newFakeOpenCodeConsole(t)
	f.pending = 2
	page, code, err := StartOpenCodeSignIn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if page != f.url[:len(f.url)-len("/console")]+"/device?user_code=ABCD-EFGH" || code != "ABCD-EFGH" {
		t.Fatalf("page %q code %q", page, code)
	}
	if s, why := waitOpenCodeSignIn(t); s != "done" {
		t.Fatalf("ended %q: %s", s, why)
	}
	want := []string{"POST /auth/device/code", "POST /auth/device/token", "POST /auth/device/token", "POST /auth/device/token", "GET /api/user", "GET /api/orgs"}
	if got := f.calls(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("asked %v", got)
	}
	a, ok := readOpenCodeAccount()
	if !ok || a.Access != "oc-access-1" || a.Refresh != "oc-refresh-1" || a.OrgID != "org_a" || a.OrgName != "Alpha" ||
		a.Email != "a@example.com" || a.AccountID != "acc_1" || a.Server != f.url {
		t.Fatalf("kept %+v", a)
	}
	if left := time.Until(time.UnixMilli(a.Expires)); left < 59*time.Minute || left > time.Hour {
		t.Fatalf("runs out in %v", left)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(openCodeAccountPath()); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("kept as %v %v", fi.Mode(), err)
		}
	}
	st := OpenCodeAccountNow()
	b, _ := json.Marshal(st)
	if !st.SignedIn || st.Email != "a@example.com" || st.Org != "Alpha" || strings.Contains(string(b), "oc-") {
		t.Fatalf("the GUI is told %s", b)
	}
	if err := SignOutOpenCodeAccount(); err != nil {
		t.Fatal(err)
	}
	if st := OpenCodeAccountNow(); st.SignedIn {
		t.Fatalf("signed out, still %+v", st)
	}
}

// The org the approval names is the account's; one not among its orgs
// ends the sign-in, as in OpenCode.
func TestOpenCodeSignInNamedOrg(t *testing.T) {
	f := newFakeOpenCodeConsole(t)
	org := "org_z"
	f.orgID = &org
	if _, _, err := StartOpenCodeSignIn(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s, why := waitOpenCodeSignIn(t); s != "done" {
		t.Fatalf("ended %q: %s", s, why)
	}
	if a, _ := readOpenCodeAccount(); a.OrgID != "org_z" || a.OrgName != "Zeta" {
		t.Fatalf("kept %+v", a)
	}

	other := "org_gone"
	f.orgID = &other
	_ = SignOutOpenCodeAccount()
	if _, _, err := StartOpenCodeSignIn(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s, why := waitOpenCodeSignIn(t); s != "failed" || !strings.Contains(why, "organization") {
		t.Fatalf("ended %q: %s", s, why)
	}
	if _, ok := readOpenCodeAccount(); ok {
		t.Fatal("a failed sign-in was kept")
	}
}

// Signed in, a request to Zen's free tier goes with the account's token
// in place of the key, and the x- headers the Console names for the
// token and its org; a paid one, at Zen or Go, keeps the key. Signed
// out it goes with the key, as before.
func TestOpenCodeAccountSignsZenFreeOnly(t *testing.T) {
	newFakeOpenCodeConsole(t)
	saveTestOpenCodeAccount(t, openCodeAccount{Access: "oc-access-1", Refresh: "r", Expires: time.Now().Add(time.Hour).UnixMilli(), OrgID: "org_a"})
	for _, x := range []struct {
		url, header string
		free        bool
	}{
		{"https://opencode.ai/inference/openai/v1/chat/completions", "Authorization", true},
		{"https://opencode.ai/inference/anthropic/v1/messages", "x-api-key", true},
		{"https://opencode.ai/zen/v1/chat/completions", "Authorization", false},
		{"https://opencode.ai/inference/go/openai/v1/chat/completions", "Authorization", false},
	} {
		req := httptest.NewRequest("POST", x.url, nil)
		if x.header == "Authorization" {
			req.Header.Set("Authorization", "Bearer sk-own")
		} else {
			req.Header.Set("x-api-key", "sk-own")
		}
		OpenCodeFreeAuth(req)
		got := strings.TrimPrefix(req.Header.Get(x.header), "Bearer ")
		if x.free && (got != "oc-access-1" || req.Header.Get("x-opencode-org-id") != "wrk_org_a" ||
			x.header == "x-api-key" && req.Header.Get("Authorization") != "") {
			t.Errorf("%s went with %v", x.url, req.Header)
		}
		if !x.free && (got != "sk-own" || req.Header.Get("x-opencode-org-id") != "") {
			t.Errorf("%s went with %v", x.url, req.Header)
		}
	}
	// the public key gives way to the account too
	req := httptest.NewRequest("POST", "https://opencode.ai/inference/openai/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer public")
	OpenCodeFreeAuth(req)
	if req.Header.Get("Authorization") != "Bearer oc-access-1" {
		t.Errorf("public went with %v", req.Header)
	}

	_ = SignOutOpenCodeAccount()
	req = httptest.NewRequest("POST", "https://opencode.ai/inference/openai/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer public")
	OpenCodeFreeAuth(req)
	if req.Header.Get("Authorization") != "Bearer public" || req.Header.Get("x-opencode-org-id") != "" {
		t.Errorf("signed out, went with %v", req.Header)
	}
}

// A token running out within five minutes is refreshed first, once for
// any number of requests at the same time, as OpenCode refreshes it: the
// new tokens kept, the org the Console names taken.
func TestOpenCodeAccountRefreshed(t *testing.T) {
	f := newFakeOpenCodeConsole(t)
	f.refresh = func(body map[string]any) (int, string) {
		if body["refresh_token"] != "oc-refresh-1" {
			return 400, `{"error":"invalid_grant"}`
		}
		time.Sleep(20 * time.Millisecond)
		return 200, `{"access_token":"oc-access-2","refresh_token":"oc-refresh-2","expires_in":3600,"org_id":"org_b"}`
	}
	saveTestOpenCodeAccount(t, openCodeAccount{Access: "oc-access-1", Refresh: "oc-refresh-1", Expires: time.Now().Add(4 * time.Minute).UnixMilli(),
		Server: f.url, OrgID: "org_a", OrgName: "Alpha"})
	var wg sync.WaitGroup
	got := make([]http.Header, 6)
	for i := range got {
		wg.Go(func() {
			req := httptest.NewRequest("POST", "https://opencode.ai/inference/openai/v1/chat/completions", nil)
			req.Header.Set("Authorization", "Bearer sk-own")
			OpenCodeFreeAuth(req)
			got[i] = req.Header
		})
	}
	wg.Wait()
	for _, h := range got {
		if h.Get("Authorization") != "Bearer oc-access-2" || h.Get("x-opencode-org-id") != "wrk_org_b" {
			t.Fatalf("went with %v", h)
		}
	}
	if f.refreshN != 1 {
		t.Fatalf("refreshed %d times", f.refreshN)
	}
	a, _ := readOpenCodeAccount()
	if a.Access != "oc-access-2" || a.Refresh != "oc-refresh-2" || a.OrgID != "org_b" || a.OrgName != "org_b" || time.Until(time.UnixMilli(a.Expires)) < 59*time.Minute {
		t.Fatalf("kept %+v", a)
	}
}

// A refresh the Console refuses as invalid_grant ends the sign-in: the
// request goes with the key, as signed out, and the GUI asks for a new
// sign-in. One that fails otherwise keeps the token while it lasts.
func TestOpenCodeAccountRefreshRefused(t *testing.T) {
	f := newFakeOpenCodeConsole(t)
	f.refresh = func(map[string]any) (int, string) { return 503, `{"error":"unavailable"}` }
	saveTestOpenCodeAccount(t, openCodeAccount{Access: "oc-access-1", Refresh: "oc-refresh-1", Expires: time.Now().Add(time.Minute).UnixMilli(), Server: f.url, OrgID: "org_a"})
	ask := func() http.Header {
		req := httptest.NewRequest("POST", "https://opencode.ai/inference/openai/v1/chat/completions", nil)
		req.Header.Set("Authorization", "Bearer sk-own")
		OpenCodeFreeAuth(req)
		return req.Header
	}
	if h := ask(); h.Get("Authorization") != "Bearer oc-access-1" {
		t.Fatalf("a failed refresh, still valid: went with %v", h)
	}
	if h := ask(); h.Get("Authorization") != "Bearer oc-access-1" || f.refreshN != 1 {
		t.Fatalf("asked again at once (%d), went with %v", f.refreshN, h)
	}

	openCodeRefreshFailed = time.Time{}
	f.refresh = func(map[string]any) (int, string) { return 400, `{"error":"invalid_grant"}` }
	if h := ask(); h.Get("Authorization") != "Bearer sk-own" || h.Get("x-opencode-org-id") != "" {
		t.Fatalf("refused: went with %v", h)
	}
	if st := OpenCodeAccountNow(); !st.SignedIn || !st.Ended {
		t.Fatalf("the GUI is told %+v", st)
	}
	n := f.refreshN
	if h := ask(); h.Get("Authorization") != "Bearer sk-own" || f.refreshN != n {
		t.Fatalf("ended, refreshed again (%d) or went with %v", f.refreshN, h)
	}
}

// Zen's 401 to the account's token has it refreshed before it goes
// again, and the request asked again signed out, as one with a Go key is.
func TestOpenCodeAccountRefusedByZen(t *testing.T) {
	f := newFakeOpenCodeConsole(t)
	f.refresh = func(map[string]any) (int, string) {
		return 200, `{"access_token":"oc-access-2","refresh_token":"oc-refresh-2","expires_in":3600}`
	}
	saveTestOpenCodeAccount(t, openCodeAccount{Access: "oc-access-1", Refresh: "oc-refresh-1", Expires: time.Now().Add(time.Hour).UnixMilli(), Server: f.url, OrgID: "org_a"})
	p := Provider{ID: "zen", Preset: "opencode-zen", Chat: "https://opencode.ai/zen/v1"}
	req := httptest.NewRequest("POST", "https://opencode.ai/inference/openai/v1/chat/completions", strings.NewReader("{}"))
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("{}")), nil }
	req.Header.Set("Authorization", "Bearer public")
	OpenCodeFreeAuth(req)
	if req.Header.Get("Authorization") != "Bearer oc-access-1" {
		t.Fatalf("went with %v", req.Header)
	}
	var again http.Header
	res, err := RetryZenFreePublic(p, Chat, req, &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader(""))},
		func(r *http.Request) (*http.Response, error) {
			again = r.Header
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(""))}, nil
		})
	if err != nil || res.StatusCode != 200 || again.Get("Authorization") != "Bearer public" || again.Get("x-opencode-org-id") != "" {
		t.Fatalf("asked again with %v: %v %v", again, res, err)
	}
	next := httptest.NewRequest("POST", "https://opencode.ai/inference/openai/v1/chat/completions", nil)
	next.Header.Set("Authorization", "Bearer public")
	OpenCodeFreeAuth(next)
	if next.Header.Get("Authorization") != "Bearer oc-access-2" || f.refreshN != 1 {
		t.Fatalf("refreshed %d times, went with %v", f.refreshN, next.Header)
	}
}

// A test binary never signs in or refreshes at the real Console.
func TestOpenCodeAccountNeverRealInTests(t *testing.T) {
	isolate(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, _, err := StartOpenCodeSignIn(context.Background()); err == nil || !strings.Contains(err.Error(), "test never") {
		t.Fatalf("signed in at the real Console: %v", err)
	}
	openCodeRefreshFailed = time.Time{}
	saveTestOpenCodeAccount(t, openCodeAccount{Access: "oc-access-1", Refresh: "oc-refresh-1", Expires: time.Now().Add(time.Minute).UnixMilli()})
	if _, err := openCodeRefresh(context.Background(), "oc-access-1"); err == nil || !strings.Contains(err.Error(), "test never") {
		t.Fatalf("refreshed at the real Console: %v", err)
	}
}
