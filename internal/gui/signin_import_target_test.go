package gui

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// xjdata on X: POST /api/signin/import takes an optional proxy and
// target (email and workspace) for ChatGPT and Claude accounts. A sign-in
// for an account magpie doesn't have is "rejected", nothing asked of
// ChatGPT; a proxy or target for another subscription is refused.
func TestSigninImportTarget(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	// nothing here reaches ChatGPT: a rejected sign-in is never refreshed
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = importNoNetwork(func(r *http.Request) (*http.Response, error) {
		if r.URL.Hostname() == "127.0.0.1" { // the state's own looks at this computer
			return old.RoundTrip(r)
		}
		t.Errorf("asked %s", r.URL)
		return nil, errors.New("no network")
	})
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/signin/import", strings.NewReader(string(b))))
		return w
	}
	part := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	id := "h." + part(map[string]any{"email": "b@example.com", "https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "ws-b"}}) + ".s"
	file, _ := json.Marshal(map[string]any{"tokens": map[string]any{"id_token": id, "access_token": "a", "refresh_token": "r", "account_id": "ws-b"}})

	w := post(map[string]any{"agent": "codex", "files": []string{string(file)}, "proxy": "direct",
		"target": map[string]string{"email": "b@example.com", "workspace": "ws-b"}})
	var out struct {
		Results []struct{ User, Status, Error string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); w.Code != 200 || err != nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(out.Results) != 1 || out.Results[0].Status != "rejected" || out.Results[0].User != "b@example.com" {
		t.Fatalf("%s", w.Body)
	}

	if w := post(map[string]any{"agent": "codex", "files": []string{string(file)}, "target": map[string]string{"email": "b@example.com"}}); w.Code != 400 {
		t.Fatalf("a target without its workspace: %d %s", w.Code, w.Body)
	}
	if w := post(map[string]any{"agent": "codex", "files": []string{string(file)}, "proxy": "ftp://x"}); w.Code != 400 {
		t.Fatalf("a proxy magpie can't use: %d %s", w.Code, w.Body)
	}
	if w := post(map[string]any{"agent": "antigravity", "files": []string{"{}"}, "proxy": "direct"}); w.Code != 400 || !strings.Contains(w.Body.String(), "ChatGPT and Claude") {
		t.Fatalf("a proxy for another subscription: %d %s", w.Code, w.Body)
	}
}

type importNoNetwork func(*http.Request) (*http.Response, error)

func (f importNoNetwork) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
