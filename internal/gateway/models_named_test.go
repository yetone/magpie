package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// Oh-My-Pi's proxy discovery names a /v1/models row by its name, not its
// display_name, so a custom provider of omp's on magpie showed each model
// by its id (asterwyx on X). Every row a list or a lookup gives with a
// display_name names it the same in name, on every route that answers in
// /v1/models' rows and in each agent's shape there, to an agent on this
// computer and to a caller the gateway is shared with (a key from the
// LAN), while its id stays the id a request goes by. DeepSeek Harness's
// own name, the label it tells two providers' models apart by, is kept.
func TestListedModelsNamedAsShown(t *testing.T) {
	fresh(t)
	newSharedVendor(t)
	_, secrets := newCaller(t, "Mem")
	if err := settings.Save(settings.Settings{LAN: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.Save(settings.Settings{}) })
	here := httptest.NewServer(New().Handler())
	t.Cleanup(here.Close)
	lan := lanServer(t, New())
	get := func(base, path string, hs ...string) []byte {
		t.Helper()
		req, _ := http.NewRequest("GET", base+path, nil)
		for i := 0; i+1 < len(hs); i += 2 {
			req.Header.Set(hs[i], hs[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s %v: %d %s", path, hs, res.StatusCode, b)
		}
		return b
	}
	callers := map[string]struct {
		base string
		hs   []string
	}{
		"here":  {here.URL, nil},
		"cindy": {here.URL, []string{"Authorization", "Bearer " + TokenFor("cindy")}},
		"lan":   {lan.URL, []string{"Authorization", "Bearer " + secrets[0]}},
	}
	for name, c := range callers {
		for _, rt := range modelsRoutes {
			if !rt.table {
				continue
			}
			rows := modelRowsOf(t, get(c.base, rt.path, append(append([]string{}, c.hs...), rt.headers...)...))
			named := 0
			for _, m := range rows {
				d, _ := m["display_name"].(string)
				if d == "" {
					if _, ok := m["name"]; ok {
						t.Errorf("%s %s %v: %v has no display_name but a name %v", name, rt.path, rt.headers, m["id"], m["name"])
					}
					continue
				}
				named++
				if m["name"] != d {
					t.Errorf("%s %s %v: %v named %v, shown as %q", name, rt.path, rt.headers, m["id"], m["name"], d)
				}
				if m["id"] == d {
					continue
				}
				if m["id"] == m["name"] {
					t.Errorf("%s %s %v: id took the name: %v", name, rt.path, rt.headers, m)
				}
			}
			if named == 0 {
				t.Errorf("%s %s %v: no row with a display_name: %v", name, rt.path, rt.headers, rows)
			}
		}
	}
	// DeepSeek Harness keeps the name it is given apart from display_name
	for _, m := range modelRowsOf(t, get(here.URL, "/v1/models", "Authorization", "Bearer "+TokenFor("dsh"))) {
		if m["id"] == "fake/m1" && (m["name"] == "" || m["name"] == nil) {
			t.Errorf("dsh: no name of its own: %v", m)
		}
	}
}
