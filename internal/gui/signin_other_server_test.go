package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// A server that names another one's sign-in as its own is refused in the
// reader's language, with both named (mcpauth.OtherResourceError).
func TestMCPSignInForAnotherServerIsSaid(t *testing.T) {
	sandboxHome(t)
	const other = "https://mcp.vendor.example/mcp"
	var up *httptest.Server
	up = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/.well-known/oauth-protected-resource") {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"resource": other, "authorization_servers": []string{up.URL}})
			return
		}
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+up.URL+`/.well-known/oauth-protected-resource"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(up.Close)
	if _, err := library.SaveServer("", library.Server{Name: "stranger", Transport: "http", URL: up.URL + "/mcp"}); err != nil {
		t.Fatal(err)
	}
	w := &openCounter{}
	rec := httptest.NewRecorder()
	Handler(w, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/library/mcp-signin", strings.NewReader(`{"name":"stranger"}`)))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	if rec.Code != http.StatusBadRequest || out["code"] != "other_resource" || out["said"] != otherResourceSaid ||
		out["host"] != strings.TrimPrefix(up.URL, "http://") || out["resource"] != other {
		t.Errorf("answered %d %v", rec.Code, out)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.opened) != 0 {
		t.Errorf("opened %q", w.opened)
	}
	words, err := os.ReadFile("assets/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	key, _ := json.Marshal(otherResourceSaid)
	if n := strings.Count(string(words), string(key)+":"); n != 5 {
		t.Errorf("i18n.js has %q in %d languages, want zh, zh-TW, ja, de and ko", otherResourceSaid, n)
	}
}
