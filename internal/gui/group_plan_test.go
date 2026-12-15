package gui

import (
	"encoding/json"
	"fmt"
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

// groups/patterns reads what is typed into a group's editor as the
// gateway reads a saved group's patterns: Go's regexp syntax the editor's
// JavaScript reads otherwise or refuses, and an id after "magpie/", match
// what the saved group routes to; a model's id and a regexp magpie can't
// read are refused, each saying which.
func TestGroupPatternsRoute(t *testing.T) {
	sandboxHome(t)
	if err := provider.Save(provider.Provider{ID: "acme", Name: "Acme", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"Big", "free-a", "free-b"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	ask := []string{"magpie/acme/free-*", " re:acme/(?i)BIG ", "re:(?P<p>acme)/free-a", "re:acme/[[:alpha:]]+", "re:\\Aacme/free-b\\z", "acme/Big", "re:acme/[bad", "re:acme/Big\\1", "nobody/*", "re:big", "free-*", "re:^free-a$"}
	b, _ := json.Marshal(map[string]any{"patterns": ask})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/patterns", strings.NewReader(string(b))))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var got struct{ Patterns []patternSaid }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := []patternSaid{
		{Pattern: "magpie/acme/free-*", Clean: "acme/free-*", Models: []string{"acme/free-a", "acme/free-b"}},
		{Pattern: " re:acme/(?i)BIG ", Clean: "re:acme/(?i)BIG", Models: []string{"acme/Big"}},
		{Pattern: "re:(?P<p>acme)/free-a", Clean: "re:(?P<p>acme)/free-a", Models: []string{"acme/free-a"}},
		{Pattern: "re:acme/[[:alpha:]]+", Clean: "re:acme/[[:alpha:]]+", Models: []string{"acme/Big"}},
		{Pattern: "re:\\Aacme/free-b\\z", Clean: "re:\\Aacme/free-b\\z", Models: []string{"acme/free-b"}},
		{Pattern: "acme/Big", Refused: "id"},
		{Pattern: "re:acme/[bad", Refused: "regexp"},
		{Pattern: "re:acme/Big\\1", Refused: "regexp"}, // the editor's JavaScript reads \1 as an octal escape
		{Pattern: "nobody/*", Clean: "nobody/*", Models: []string{}},
		// written over a model's name, or as grep reads a regexp: what
		// was meant is offered, and the group is read with it
		{Pattern: "re:big", Clean: "re:big", Models: []string{}, Meant: "re:.*big.*", MeantModels: []string{"acme/Big"}},
		{Pattern: "free-*", Clean: "free-*", Models: []string{}, Meant: "*/free-*", MeantModels: []string{"acme/free-a", "acme/free-b"}},
		{Pattern: "re:^free-a$", Clean: "re:^free-a$", Models: []string{}, Meant: "re:.*/free-a", MeantModels: []string{"acme/free-a"}},
	}
	if len(got.Patterns) != len(want) {
		t.Fatalf("%s", w.Body)
	}
	for i, g := range got.Patterns {
		if g.Refused != "" && g.Error == "" {
			t.Errorf("%q refused without saying why", g.Pattern)
		}
		g.Error = ""
		if g.Refused != "" {
			g.Models = nil
		}
		if gb, wb := fmt.Sprint(g), fmt.Sprint(want[i]); gb != wb {
			t.Errorf("%q:\n got %s\nwant %s", ask[i], gb, wb)
		}
		// as a group saved with it is read and routed
		if g.Clean != "" {
			grp := provider.AsRead(provider.Group{ID: "g", Name: "g", Match: []string{g.Clean}})
			if fmt.Sprint(grp.Matched) != fmt.Sprint(g.Models) && len(g.Models) > 0 {
				t.Errorf("%q: the editor says %v, the group is read with %v", ask[i], g.Models, grp.Matched)
			}
		}
		if g.Meant != "" {
			if grp := provider.AsRead(provider.Group{ID: "g", Name: "g", Match: []string{g.Meant}}); fmt.Sprint(grp.Matched) != fmt.Sprint(g.MeantModels) {
				t.Errorf("%q: the editor offers %s for %v, the group is read with %v", ask[i], g.Meant, g.MeantModels, grp.Matched)
			}
		}
	}
}
