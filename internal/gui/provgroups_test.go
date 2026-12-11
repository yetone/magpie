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
	// a rule (KaCli on Discord) is kept trimmed with the providers taken
	// out of it by hand, one named twice or as a member once; a Settings
	// save and a fold keep both, a rule too long is refused, and a group
	// without a rule has nothing taken out of it
	post("/api/providers/groups", `{"groups":[{"id":"g1","name":"中转","members":["relay"],"match":" (?i)relay|中转 ","out":["relay2","relay2","relay"," "]},{"id":"g2","name":"Official","members":["openai"],"out":["kimi"]}]}`, http.StatusOK)
	want[0].Match, want[0].Out = "(?i)relay|中转", []string{"relay2"}
	kept(want)
	post("/api/settings", `{"theme":"light"}`, http.StatusOK)
	post("/api/providers/groups/fold", `{"id":"g2","folded":false}`, http.StatusOK)
	kept(want)
	post("/api/providers/groups", `{"groups":[{"id":"g1","name":"中转","match":"`+strings.Repeat("a", 201)+`"}]}`, http.StatusBadRequest)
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

// The providers in no group have a place among the groups (chen on
// Discord): last until the page puts them elsewhere, kept by magpie with
// the groups and folded on their own. A group deleted above them leaves
// them after the same groups, a group made goes after them only while
// they aren't last, a page that doesn't send their place (a membership
// change, an older page) keeps it, and a Settings save keeps it too.
func TestProviderUngroupedKept(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	type answer struct {
		ProviderGroups          []settings.ProviderGroup
		ProviderUngroupedAt     *int
		ProviderUngroupedFolded bool
	}
	post := func(path, body string, code int) answer {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != code {
			t.Fatalf("%s %s: %d %s", path, body, rec.Code, rec.Body)
		}
		var out answer
		if code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatalf("%s: %v %s", path, err, rec.Body)
			}
		}
		return out
	}
	at := func(want int, msg string) {
		t.Helper()
		got := settings.Load().ProviderUngroupedAt
		if want < 0 && got != nil || want >= 0 && (got == nil || *got != want) {
			t.Fatalf("%s: kept at %v, want %d (-1: after every group)", msg, got, want)
		}
	}
	three := `{"id":"a","name":"A"},{"id":"b","name":"B"},{"id":"c","name":"C"}`
	if a := post("/api/providers/groups", `{"groups":[`+three+`]}`, http.StatusOK); a.ProviderUngroupedAt != nil {
		t.Fatalf("new groups put the providers in none at %d, not last", *a.ProviderUngroupedAt)
	}
	at(-1, "made")
	for _, bad := range []string{`-1`, `"1"`, `1.5`, `[]`} {
		post("/api/providers/groups", `{"groups":[`+three+`],"ungroupedAt":`+bad+`}`, http.StatusBadRequest)
	}
	at(-1, "a bad place")
	// put after A, and answered so
	if a := post("/api/providers/groups", `{"groups":[`+three+`],"ungroupedAt":1}`, http.StatusOK); a.ProviderUngroupedAt == nil || *a.ProviderUngroupedAt != 1 {
		t.Fatalf("answered %v", a.ProviderUngroupedAt)
	}
	at(1, "put after A")
	// a membership change, with no place sent, keeps it
	post("/api/providers/groups", `{"groups":[{"id":"a","name":"A","members":["x"]},{"id":"b","name":"B"},{"id":"c","name":"C"}]}`, http.StatusOK)
	at(1, "a provider moved")
	// folded on their own, and a group's fold leaves theirs be
	post("/api/providers/groups/fold", `{"ungrouped":true,"folded":true}`, http.StatusOK)
	post("/api/providers/groups/fold", `{"id":"a","folded":false}`, http.StatusOK)
	for _, bad := range []string{`{"ungrouped":true}`, `{"folded":true}`, `{"id":"a","ungrouped":true,"folded":true}`} {
		post("/api/providers/groups/fold", bad, http.StatusBadRequest)
	}
	if !settings.Load().ProviderUngroupedFolded {
		t.Fatal("their fold wasn't kept")
	}
	// a Settings save keeps both
	post("/api/settings", `{"theme":"dark"}`, http.StatusOK)
	at(1, "a Settings save")
	if !settings.Load().ProviderUngroupedFolded {
		t.Fatal("a Settings save unfolded them")
	}
	// a group made goes last, after them
	post("/api/providers/groups", `{"groups":[{"id":"a","name":"A","members":["x"]},{"id":"b","name":"B"},{"id":"c","name":"C"},{"id":"d","name":"D"}]}`, http.StatusOK)
	at(1, "a group made")
	// A deleted: before every group now
	post("/api/providers/groups", `{"groups":[{"id":"b","name":"B"},{"id":"c","name":"C"},{"id":"d","name":"D"}]}`, http.StatusOK)
	at(0, "the group above deleted")
	// put last: kept as unset, so a group made later goes above them
	post("/api/providers/groups", `{"groups":[{"id":"b","name":"B"},{"id":"c","name":"C"},{"id":"d","name":"D"}],"ungroupedAt":3}`, http.StatusOK)
	at(-1, "put last")
	post("/api/providers/groups", `{"groups":[{"id":"b","name":"B"},{"id":"c","name":"C"},{"id":"d","name":"D"},{"id":"e","name":"E"}]}`, http.StatusOK)
	at(-1, "a group made with them last")
	// after C, then every group after them deleted: last again
	post("/api/providers/groups", `{"groups":[{"id":"b","name":"B"},{"id":"c","name":"C"},{"id":"d","name":"D"},{"id":"e","name":"E"}],"ungroupedAt":2}`, http.StatusOK)
	post("/api/providers/groups", `{"groups":[{"id":"b","name":"B"},{"id":"c","name":"C"}]}`, http.StatusOK)
	at(-1, "every group under them deleted")
	post("/api/providers/groups", `{"groups":[{"id":"b","name":"B"},{"id":"c","name":"C"}],"ungroupedAt":0}`, http.StatusOK)
	// the list hands the place and the fold to the page
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("GET", "/api/providers", nil))
	var list answer
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || list.ProviderUngroupedAt == nil || *list.ProviderUngroupedAt != 0 || !list.ProviderUngroupedFolded {
		t.Fatalf("/api/providers: at %v folded %v %v", list.ProviderUngroupedAt, list.ProviderUngroupedFolded, err)
	}
}
