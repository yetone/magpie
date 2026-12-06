package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// An X user: a gallery group's opencode-go/deepseek-v4.1-flash was left
// out, with its rules, while their magpie had DeepSeek V4. The window's
// preview and import both send it to the nearest model here
// (provider.WithNear), and the user's own pick, or none, goes over it.
func TestGalleryImportSendsAMissingMemberToTheNearest(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	site := newShareSite(t)
	if err := provider.Save(provider.Provider{ID: "ds", Name: "ds", Key: "sk-k", Chat: "http://127.0.0.1:1/v1", Models: []string{"deepseek-v4-pro", "deepseek-v4-flash", "x"}}); err != nil {
		t.Fatal(err)
	}
	const missing = "opencode-go/deepseek-v4.1-flash"
	raw, _ := json.Marshal(provider.SharedGroup{Magpie: provider.ShareMark, Version: provider.ShareVersion, Group: provider.Group{
		ID: "cheap", Name: "Cheap", Members: []string{missing, "ds/x"}, Routing: provider.Ordered,
		Rules: []provider.Rule{{Use: missing, Tokens: 1000}, {Use: missing, Tokens: 2000}, {Use: "ds/x", Tokens: 9000}},
	}})
	site.mu.Lock()
	site.group = raw
	site.mu.Unlock()
	mux := http.NewServeMux()
	groupRoutes(mux)
	do := func(path string, body any) (int, string) {
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(string(raw))))
		return w.Code, w.Body.String()
	}

	code, body := do("/api/groups/preview", map[string]any{"source": sharedID, "use": map[string]string{}})
	var pv previewJSON
	_ = json.Unmarshal([]byte(body), &pv)
	if code != 200 || len(pv.Plan.Members) != 2 || pv.Plan.Members[0].Here != "ds/deepseek-v4-flash" || pv.Plan.Members[0].Near != "ds/deepseek-v4-flash" || pv.Plan.Dropped != 0 {
		t.Fatalf("preview: %d %s", code, body)
	}
	// none, the user's say
	code, body = do("/api/groups/preview", map[string]any{"source": sharedID, "use": map[string]string{missing: ""}})
	pv = previewJSON{}
	_ = json.Unmarshal([]byte(body), &pv)
	if code != 200 || pv.Plan.Members[0].Here != "" || pv.Plan.Dropped != 2 {
		t.Fatalf("preview with it left out: %d %s", code, body)
	}

	code, body = do("/api/groups/import", map[string]any{"source": sharedID, "use": map[string]string{}})
	var st groupsJSON
	_ = json.Unmarshal([]byte(body), &st)
	if code != 200 || st.Imported == nil || !slices.Equal(st.Imported.Other, []string{missing + " → ds/deepseek-v4-flash"}) || len(st.Imported.Missing) != 0 {
		t.Fatalf("import: %d %s", code, body)
	}
	if g, _, _ := provider.FindGroup(provider.GroupPrefix + st.Imported.ID); !slices.Equal(g.Members, []string{"ds/deepseek-v4-flash", "ds/x"}) || len(g.Rules) != 3 {
		t.Fatalf("imported %+v", g)
	}
}
