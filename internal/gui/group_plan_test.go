package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// groups/plan answers where the group it is sent, drafted and unsaved,
// would send requests now under the routing picked, and saves nothing; a
// draft with no name yet is planned too.
func TestGroupPlanRoute(t *testing.T) {
	sandboxHome(t)
	if err := provider.Save(provider.Provider{ID: "acme", Name: "Acme", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"big", "small"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	for _, body := range []string{
		`{"group": {"id": "draft", "name": "Draft", "members": ["acme/small", "acme/big"], "routing": "order"}}`,
		`{"group": {"members": ["acme/small", "acme/big"], "routing": "order"}}`,
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/plan", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var got gateway.GroupPlan
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Routing != "order" || len(got.Rows) != 2 || got.Rows[0].Member != "acme/small" || got.Rows[1].Model != "big" {
			t.Fatalf("%s", w.Body)
		}
	}
	if len(provider.Groups()) != 0 {
		t.Fatal("the draft was saved")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/plan", strings.NewReader(`{"group": {"id": "draft", "name": "Draft"}}`)))
	if w.Code == 200 {
		t.Fatalf("a group with no members planned: %s", w.Body)
	}
}

// A draft's models found by its patterns are planned as the gateway
// routes them (Jiabubu on Discord): the preview under Routing lists them
// too, after those it names, or where the user placed them.
func TestGroupPlanRouteMatched(t *testing.T) {
	sandboxHome(t)
	if err := provider.Save(provider.Provider{ID: "acme", Name: "Acme", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"big", "free-a", "free-b"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	plan := func(body string) []string {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/plan", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var got gateway.GroupPlan
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range got.Rows {
			out = append(out, r.Member)
		}
		return out
	}
	if got := plan(`{"group": {"id": "draft", "name": "Draft", "members": ["acme/big"], "match": ["acme/free-*"], "routing": "order"}}`); strings.Join(got, " ") != "acme/big acme/free-a acme/free-b" {
		t.Fatalf("named, then matched: %q", got)
	}
	if got := plan(`{"group": {"id": "draft", "name": "Draft", "members": ["acme/big"], "placed": ["acme/free-b", "acme/big", "acme/free-a"], "match": ["acme/free-*"], "routing": "order"}}`); strings.Join(got, " ") != "acme/free-b acme/big acme/free-a" {
		t.Fatalf("as placed: %q", got)
	}
	if got := plan(`{"group": {"id": "draft", "name": "Draft", "match": ["acme/free-*"], "routing": "order"}}`); strings.Join(got, " ") != "acme/free-a acme/free-b" {
		t.Fatalf("patterns alone: %q", got)
	}
}

// POST /api/groups/plan previews only the accounts the drafted group is
// held to (Group.Accounts, abcd___1 on Discord).
func TestGroupPlanRouteAccounts(t *testing.T) {
	sandboxHome(t)
	if err := provider.Save(provider.Provider{
		ID: "acme", Name: "Acme", Key: "sk-one", Chat: "http://127.0.0.1:1/v1",
		Keys:   []provider.KeyAccount{{Key: "sk-two"}},
		Models: []string{"big"},
	}); err != nil {
		t.Fatal(err)
	}
	two := "acme/" + provider.KeyID("sk-two")
	mux := http.NewServeMux()
	groupRoutes(mux)
	w := httptest.NewRecorder()
	body := `{"group": {"id": "a", "name": "A", "members": ["acme/big"], "accounts": ["` + two + `"]}}`
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/plan", strings.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var got gateway.GroupPlan
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 1 || strings.Replace(got.Rows[0].ID, "#", "/", 1) != two || len(got.Out) != 0 {
		t.Fatalf("draft accounts preview: rows %+v out %+v, want only %s", got.Rows, got.Out, two)
	}
}
