package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// The Providers page's own groups (#7230) are kept in settings.json, where
// another browser and a new image on the same /config find them: made,
// renamed, moved into and out of, folded and deleted through their routes;
// a save of the Settings page and a save of the groups from a page that
// hasn't heard of a fold leave it be; and nothing it can't keep is kept.
func TestProviderGroupsKept(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	post := func(path, body string, code int) []settings.ProviderGroup {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != code {
			t.Fatalf("%s %s: %d %s", path, body, rec.Code, rec.Body)
		}
		if code != http.StatusOK {
			return nil
		}
		var out struct{ ProviderGroups []settings.ProviderGroup }
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v %s", path, err, rec.Body)
		}
		return out.ProviderGroups
	}
	kept := func(want []settings.ProviderGroup) {
		t.Helper()
		if got := settings.Load().ProviderGroups; !reflect.DeepEqual(got, want) {
			t.Fatalf("kept %+v, want %+v", got, want)
		}
	}
	kept(nil)
	for _, bad := range []string{
		`{}`,
		`{"groups":[{"id":"","name":"A"}]}`,
		`{"groups":[{"id":"a","name":"  "}]}`,
		`{"groups":[{"id":"a","name":"A"},{"id":"a","name":"B"}]}`,
		`{"groups":[{"id":"a","name":"` + strings.Repeat("名", 65) + `"}]}`,
	} {
		post("/api/providers/groups", bad, http.StatusBadRequest)
	}
	kept(nil)

	// made with two providers; one named twice stays in the first only
	got := post("/api/providers/groups", `{"groups":[{"id":"g1","name":" Relays ","members":["relay","kimi"]},{"id":"g2","name":"Official","members":["kimi","openai"]}]}`, http.StatusOK)
	want := []settings.ProviderGroup{{ID: "g1", Name: "Relays", Members: []string{"relay", "kimi"}}, {ID: "g2", Name: "Official", Members: []string{"openai"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("answered %+v", got)
	}
	kept(want)
	// folded, and a Settings save keeps it
	post("/api/providers/groups/fold", `{"id":"g1","folded":true}`, http.StatusOK)
	post("/api/providers/groups/fold", `{"id":"nope","folded":true}`, http.StatusNotFound)
	post("/api/providers/groups/fold", `{"id":"g1"}`, http.StatusBadRequest)
	want[0].Folded = true
	kept(want)
	post("/api/settings", `{"theme":"dark"}`, http.StatusOK)
	kept(want)
	// renamed, a provider moved out, from a page that saw g1 open
	post("/api/providers/groups", `{"groups":[{"id":"g1","name":"中转","members":["relay"]},{"id":"g2","name":"Official","members":["openai"]}]}`, http.StatusOK)
	want = []settings.ProviderGroup{{ID: "g1", Name: "中转", Members: []string{"relay"}, Folded: true}, {ID: "g2", Name: "Official", Members: []string{"openai"}}}
	kept(want)
	// the list hands them to the page
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("GET", "/api/providers", nil))
	var list struct{ ProviderGroups []settings.ProviderGroup }
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || !reflect.DeepEqual(list.ProviderGroups, want) {
		t.Fatalf("/api/providers groups %+v %v", list.ProviderGroups, err)
	}
	// every group deleted: none kept, and the list says none
	post("/api/providers/groups", `{"groups":[]}`, http.StatusOK)
	kept(nil)
	rec = httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("GET", "/api/providers", nil))
	if strings.Contains(rec.Body.String(), "providerGroups") {
		t.Fatal("no groups, but the list names some")
	}
}
