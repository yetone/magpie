package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A found group the user changed says so to the Routing page (refind),
// which offers its "Restore magpie's auto-discovered group" (chen on
// Discord) for it alone, and groups/refind gives it back to magpie.
func TestGroupRefind(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, id := range []string{"a", "b"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "y"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "auto-x", Name: "Mine X", Members: []string{"a/x"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "Mine", Members: []string{"a/y"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
	offered := func(w *httptest.ResponseRecorder) map[string]bool {
		t.Helper()
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var out struct {
			Groups []struct {
				ID     string `json:"id"`
				Auto   bool   `json:"auto"`
				Refind bool   `json:"refind"`
			} `json:"groups"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		m := map[string]bool{}
		for _, g := range out.Groups {
			if g.Refind {
				m[g.ID] = true
			}
		}
		return m
	}
	if got := offered(call("GET", "/api/groups", "")); len(got) != 1 || !got["auto-x"] {
		t.Fatalf("offered for %v, want auto-x alone", got)
	}
	if got := offered(call("POST", "/api/groups/refind", `{"id":"auto-x"}`)); len(got) != 0 {
		t.Fatalf("still offered for %v", got)
	}
	if g, _, ok := provider.FindGroup("auto/x"); !ok || !g.Auto {
		t.Fatalf("not magpie's again: %+v", g)
	}
	if w := call("POST", "/api/groups/refind", `{"id":"mine"}`); w.Code == 200 {
		t.Fatalf("a group of the user's was given to magpie: %s", w.Body)
	}
}
