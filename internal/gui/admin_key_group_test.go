package gui

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
)

// A key group carries a change to one key onto each of its keys, so the
// management API, which leaves another managing, Memory or Library key to
// the command line and the app, can't reach one through a plain key of
// its group: not its models, limits or masking, nor by putting a key
// into its group, nor by making one there. A group of plain keys, or one
// whose only kept key is the caller's own, it still changes.
func TestAdminAPILeavesKeptKeysOfAGroup(t *testing.T) {
	sandboxHome(t)
	add := func(name string) string {
		t.Helper()
		if _, err := access.Update("add-key", access.Change{Name: name}); err != nil {
			t.Fatal(err)
		}
		keys, _ := access.List()
		return keys[len(keys)-1].ID
	}
	set := func(action string, c access.Change) {
		t.Helper()
		if _, err := access.Update(action, c); err != nil {
			t.Fatal(action, err)
		}
	}
	caller, owner, mem, plain, other, solo1, solo2, mine := add("Ops"), add("Owner"), add("Remote box"), add("Plain"), add("Other"), add("Solo 1"), add("Solo 2"), add("Mine")
	set("admin-key", access.Change{Key: caller, Admin: access.AdminLocal})
	set("admin-key", access.Change{Key: owner, Admin: access.AdminAny})
	set("memory-key", access.Change{Key: mem, Memory: true})
	set("models-key", access.Change{Key: owner, Models: []string{"anthropic/*"}})
	for _, id := range []string{owner, plain} {
		set("group-key", access.Change{Key: id, Group: "Team"})
	}
	for _, id := range []string{mem, other} {
		set("group-key", access.Change{Key: id, Group: "Remote"})
	}
	for _, id := range []string{solo1, solo2} {
		set("group-key", access.Change{Key: id, Group: "Solo"})
	}
	for _, id := range []string{caller, mine} {
		set("group-key", access.Change{Key: id, Group: "Ours"})
	}
	as := func(action, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", "/gateway-keys/"+action, strings.NewReader(body))
		r = r.WithContext(access.WithIdentity(r.Context(), access.Identity{KeyID: caller, Admin: access.AdminLocal}))
		w := httptest.NewRecorder()
		serveAdmin(w, r)
		return w
	}
	for _, c := range []struct{ action, body string }{
		{"models-key", `{"key":"` + plain + `","models":["openai/*"]}`},
		{"redact-key", `{"key":"` + plain + `","redact":"off"}`},
		{"limit-key", `{"key":"` + plain + `","limit":{"tokens":1,"period":"day"}}`},
		{"models-key", `{"key":"` + other + `","models":["google/*"]}`},
		{"group-key", `{"key":"` + solo1 + `","group":" Team "}`},
		{"add-key", `{"name":"Joiner","group":"Remote"}`},
	} {
		if w := as(c.action, c.body); w.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d, want 403 (%s)", c.action, c.body, w.Code, w.Body)
		}
	}
	keys, _ := access.List()
	for _, k := range keys {
		switch k.ID {
		case owner:
			if !slices.Equal(k.Models, []string{"anthropic/*"}) || k.Redact != "" || k.Limit != nil || len(k.More) > 0 {
				t.Errorf("the managing key was changed through its group: %+v", k)
			}
		case mem:
			if len(k.Models) > 0 {
				t.Errorf("the Memory key was changed through its group: %+v", k)
			}
		case solo1:
			if k.Group != "Solo" {
				t.Errorf("a key joined a managing key's group: %+v", k)
			}
		}
		if k.Name == "Joiner" {
			t.Errorf("a key was made in a Memory key's group: %+v", k)
		}
	}
	for _, c := range []struct{ action, body string }{
		{"models-key", `{"key":"` + solo1 + `","models":["openai/*"]}`},
		{"models-key", `{"key":"` + mine + `","models":["openai/*"]}`},
		{"rename-key", `{"key":"` + plain + `","name":"Renamed"}`},
		{"add-key", `{"name":"Joiner","group":"Solo"}`},
	} {
		if w := as(c.action, c.body); w.Code != 200 {
			t.Errorf("%s %s: %d, want 200 (%s)", c.action, c.body, w.Code, w.Body)
		}
	}
	keys, _ = access.List()
	for _, k := range keys {
		if (k.ID == solo2 || k.ID == caller) && !slices.Equal(k.Models, []string{"openai/*"}) {
			t.Errorf("a group's change didn't reach %s: %+v", k.Name, k)
		}
	}
}
