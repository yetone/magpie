package gui

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
)

// The management API sets the thinking levels a gateway key may use, and
// lists them with the key; a range upside down or a word that is no level
// changes nothing.
func TestAdminAPIKeyLevels(t *testing.T) {
	sandboxHome(t)
	for _, name := range []string{"Ops", "Laptop"} {
		if _, err := access.Update("add-key", access.Change{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	keys, _ := access.List()
	caller, id := keys[0].ID, keys[1].ID
	if _, err := access.Update("admin-key", access.Change{Key: caller, Admin: access.AdminLocal}); err != nil {
		t.Fatal(err)
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r = r.WithContext(access.WithIdentity(r.Context(), access.Identity{KeyID: caller, Admin: access.AdminLocal}))
		w := httptest.NewRecorder()
		serveAdmin(w, r)
		return w
	}
	for _, c := range []struct {
		body, lowest, highest string
		code                  int
	}{
		{`"effortMin":"low","effortMax":"medium"`, "low", "medium", 200},
		{`"effortMin":"high","effortMax":"low"`, "low", "medium", 400},
		{`"effortMax":"lots"`, "low", "medium", 400},
		{`"effortMax":"high"`, "", "high", 200},
		{`"effortMin":""`, "", "", 200},
	} {
		w := do("POST", "/gateway-keys/efforts-key", `{"key":"`+id+`",`+c.body+`}`)
		k, err := access.List()
		if err != nil {
			t.Fatal(err)
		}
		if w.Code != c.code || k[1].EffortMin != c.lowest || k[1].EffortMax != c.highest {
			t.Errorf("%s: %d %s, kept %q to %q", c.body, w.Code, w.Body, k[1].EffortMin, k[1].EffortMax)
		}
		if list := do("GET", "/gateway-keys", "").Body.String(); c.highest != "" && !strings.Contains(strings.ReplaceAll(list, " ", ""), `"effortMax":"`+c.highest+`"`) {
			t.Errorf("%s: listed as %s", c.body, list)
		}
	}
}
