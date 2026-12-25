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

// laincatx on X: the Routing view's Copy as text answers the group as
// text with no key in it, and Import a group adds it back as a group of
// the user's, saying what it left out; text that is no shared group is
// refused in words.
func TestGroupShareAndImport(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	const key = "sk-gui-share-secret-42"
	if err := provider.Save(provider.Provider{ID: "a", Name: "a", Key: key, Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "duo", Name: "Duo", Members: []string{"a/m1", "a/m2"}, Routing: provider.Ordered,
		Rules: []provider.Rule{{Use: "a/m2", Compact: true}}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	post := func(action string, body any) (int, groupsJSON, string) {
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/"+action, strings.NewReader(string(raw))))
		var st groupsJSON
		_ = json.Unmarshal(w.Body.Bytes(), &st)
		return w.Code, st, w.Body.String()
	}

	code, st, body := post("share", map[string]string{"id": "duo"})
	if code != 200 || !strings.Contains(st.Shared, `"routing-group"`) {
		t.Fatalf("share: %d %s", code, body)
	}
	if strings.Contains(st.Shared, key) {
		t.Fatalf("the shared text has the provider's key: %s", st.Shared)
	}

	// the same text with a member this magpie has no provider of
	shared := strings.Replace(st.Shared, `"members":["a/m1","a/m2"]`, `"members":["a/m1","a/m2","gone/m9"]`, 1)
	if shared == st.Shared {
		t.Fatalf("the members aren't spelt as expected: %s", st.Shared)
	}
	code, st, body = post("import", map[string]string{"text": shared})
	if code != 200 || st.Imported == nil || st.Imported.ID != "duo-2" || strings.Join(st.Imported.Missing, ",") != "gone/m9" {
		t.Fatalf("import: %d %s", code, body)
	}
	g, _, ok := provider.FindGroup("group/duo-2")
	if !ok || strings.Join(g.Members, ",") != "a/m1,a/m2" || len(g.Rules) != 1 {
		t.Fatalf("imported %+v", g)
	}
	if !strings.Contains(body, `"duo-2"`) {
		t.Fatalf("the answer doesn't list the group added: %s", body)
	}

	// why, for the page to say in the reader's language
	if code, _, body = post("import", map[string]string{"text": "a group, honest"}); code == 200 || !strings.Contains(body, "not a routing group shared from magpie") ||
		!strings.Contains(body, `"share":"not_shared"`) {
		t.Fatalf("bad text: %d %s", code, body)
	}
}

// A shared group's "custom/*" is taken from the provider here that serves
// the models it names, in the preview and in the import, and one the user
// left as written stays so. A later version is imported over it with the
// same, which the page doesn't have to say again.
func TestImportTakesAPatternsProvider(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	for id, models := range map[string][]string{"work": {"a", "b", "c"}, "home": {"a"}} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "sk-k", Chat: "http://127.0.0.1:1/v1", Models: models}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	do := func(path string, body map[string]any, out any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(string(raw))))
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil || w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	const text = `{"magpie":"routing-group","version":1,"group":{"id":"all","name":"All","match":["custom/*"],"placed":["custom/b","custom/a"]}}`
	var pv previewJSON
	do("/api/groups/preview", map[string]any{"text": text}, &pv)
	if p := pv.Plan.Patterns; len(p) != 1 || p[0].Here != "work/*" || p[0].Models != 3 || len(p[0].Picks) != 2 || pv.Plan.Members == nil {
		t.Fatalf("preview: %+v", pv.Plan)
	}
	for pick, want := range map[string]string{"": "work/*", "home/*": "home/*", "custom/*": "custom/*"} {
		body := map[string]any{"text": text}
		if pick != "" {
			body["use"] = map[string]string{"custom/*": pick}
		}
		var st groupsJSON
		do("/api/groups/import", body, &st)
		id := st.Imported.ID
		match := func() []string {
			g, _, _ := provider.FindGroup(provider.GroupPrefix + id)
			return g.Match
		}
		if !slices.Equal(match(), []string{want}) {
			t.Errorf("picked %q: matches %v, want %s", pick, match(), want)
		}
		next := strings.Replace(strings.Replace(text, `"id":"all"`, `"id":"`+id+`"`, 1), `"custom/a"`, `"custom/a","custom/c"`, 1)
		do("/api/groups/import", map[string]any{"text": next, "replace": true}, &st)
		if !st.Imported.Replaced || !slices.Equal(match(), []string{want}) {
			t.Errorf("picked %q: the next version matches %v, want %s", pick, match(), want)
		}
		if err := provider.DeleteGroup(id); err != nil {
			t.Fatal(err)
		}
	}
}
