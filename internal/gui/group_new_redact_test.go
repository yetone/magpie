package gui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Settings › Privacy & Security's "New routing groups" (bxgz233 on X),
// from the page's save to a group made: the editor is told what a new one
// starts as, a save that says nothing of masking starts so, Follow
// providers picked in the editor is kept, and so is the setting by a page
// that doesn't know of it. The admin API's create starts as the page's.
func TestNewGroupsMaskedFromTheSettingsPage(t *testing.T) {
	adminGroupsHome(t)
	h := Handler(nil, nil)
	post := func(path, body string) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", path, body, w.Code, w.Body)
		}
	}
	if groupsState().Defaults.Redact {
		t.Fatal("on before it was set")
	}
	post("/api/groups/save", `{"id":"before","name":"Before","members":["a/m1"],"redact":""}`)

	post("/api/settings", `{"theme":"dark","redact":true,"redactNewGroups":true}`)
	if !settings.Load().RedactNewGroups || !groupsState().Defaults.Redact {
		t.Fatal("not saved, or the editor isn't told")
	}
	post("/api/settings", `{"theme":"light","redact":true}`)
	if !settings.Load().RedactNewGroups {
		t.Fatal("a page that doesn't know of it turned it off")
	}
	// the Routing page's own defaults are saved without it
	post("/api/groups/defaults", `{"sink":true}`)
	if !settings.Load().RedactNewGroups {
		t.Fatal("the groups' defaults turned it off")
	}

	post("/api/groups/save", `{"id":"silent","name":"Silent","members":["a/m1"],"redact":""}`)
	post("/api/groups/save", `{"id":"follows","name":"Follows","members":["a/m1"],"redact":"follow"}`)
	post("/api/groups/copy", `{"id":"before","name":"Copied"}`)
	adminGroupsOf(t, adminDo(t, "POST", "/routing-groups/create", `{"id":"api","members":["a/m1"]}`))
	for id, want := range map[string]string{"before": "", "silent": provider.RedactOn, "follows": "", "copied": "", "api": provider.RedactOn} {
		if g := storedGroup(id); g.ID != id || g.Redact != want {
			t.Errorf("%s: %q %q, want %q", id, g.ID, g.Redact, want)
		}
	}

	post("/api/settings", `{"theme":"light","redact":true,"redactNewGroups":false}`)
	if settings.Load().RedactNewGroups || groupsState().Defaults.Redact {
		t.Fatal("not turned off")
	}
}
