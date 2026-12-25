package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #2105 (T_t__biu on X): the provider editor's middle choice, saved as the
// page saves it: the page is told which models it takes out of the lists
// and the groups they are listed as (the chips and the Gateway page), a
// picker's search finds one as listed through its group, and an agent's
// model list names a provider all of whose models are.
func TestHideGroupedSavedAndSaid(t *testing.T) {
	home := sandboxHome(t)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	agentModelsAPI(mux)
	callerKeyRoutes(mux)
	do := func(method, path, body string, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	one := `{"id":"one","name":"One","chat":"http://127.0.0.1:1/v1","models":["A","B","C"]`
	two := `{"id":"two","name":"Two","chat":"http://127.0.0.1:2/v1","models":["A","B"]`
	do("POST", "/api/provider/save", one+`,"key":"ka","new":true}`, nil)
	do("POST", "/api/provider/save", two+`,"key":"kb","new":true}`, nil)
	do("POST", "/api/provider/save", one+`,"unlisted":false,"hideGrouped":true}`, nil)
	do("POST", "/api/provider/save", two+`,"unlisted":false,"hideGrouped":true}`, nil)

	type row struct {
		ID          string
		Unlisted    bool
		HideGrouped bool
		LeftTo      map[string][]string
	}
	rows := func() map[string]row {
		t.Helper()
		var l struct{ Providers []row }
		do("GET", "/api/providers", "", &l)
		out := map[string]row{}
		for _, p := range l.Providers {
			out[p.ID] = p
		}
		return out
	}
	rs := rows()
	if p := rs["one"]; !p.HideGrouped || p.Unlisted || len(p.LeftTo) != 2 || !slices.Equal(p.LeftTo["A"], []string{"A"}) || p.LeftTo["C"] != nil {
		t.Fatalf("one: %+v", p)
	}
	said := map[string]unlistedJSON{}
	for _, m := range state().Unlisted {
		said[m.ID] = m
	}
	if len(said) != 4 || !said["one/A"].Grouped || !slices.Equal(said["one/A"].Groups, []string{"group/auto-a"}) {
		t.Fatalf("the pickers are told %+v", said)
	}

	type left struct {
		ID       string
		Models   []string
		Unlisted bool
		Grouped  bool
		By       []string
	}
	leftOut := func(agent string) (ids []string, out []left) {
		t.Helper()
		var l struct {
			Models []agentModelJSON
			Left   []left
		}
		do("GET", "/api/agent-models/"+agent, "", &l)
		for _, m := range l.Models {
			ids = append(ids, m.ID)
		}
		slices.Sort(ids)
		return ids, l.Left
	}
	for _, agent := range []string{"codex", "pi"} {
		ids, ls := leftOut(agent)
		if !slices.Equal(ids, []string{"auto/A", "auto/B", "one/C"}) {
			t.Errorf("%s is listed %v", agent, ids)
		}
		// two has none left in the list; one has C
		if len(ls) != 1 || ls[0].ID != "two" || !ls[0].Grouped || ls[0].Unlisted || !slices.Equal(ls[0].Models, []string{"A", "B"}) || !slices.Equal(ls[0].By, []string{"A", "B"}) {
			t.Errorf("%s is told of %+v", agent, ls)
		}
	}
	// a key's picker offers each model itself: a key may be given no group
	var ks struct{ Models []keyModelJSON }
	do("GET", "/api/caller-keys/models", "", &ks)
	for _, id := range []string{"one/A", "one/B", "one/C", "two/A", "two/B"} {
		if !slices.ContainsFunc(ks.Models, func(m keyModelJSON) bool { return m.ID == id }) {
			t.Errorf("a key can't be given %s", id)
		}
	}

	// the other two choices, each putting this one away
	do("POST", "/api/provider/save", one+`,"unlisted":true,"hideGrouped":false}`, nil)
	do("POST", "/api/provider/save", two+`,"unlisted":false,"hideGrouped":false}`, nil)
	rs = rows()
	if p, q := rs["one"], rs["two"]; !p.Unlisted || p.HideGrouped || p.LeftTo != nil || q.Unlisted || q.HideGrouped || q.LeftTo != nil {
		t.Fatalf("one %+v, two %+v", p, q)
	}
	if ids, _ := leftOut("pi"); !slices.Equal(ids, []string{"auto/A", "auto/B", "two/A", "two/B"}) {
		t.Errorf("one kept for groups, two in full: %v", ids)
	}
	// a preset's editor sends no address, and is saved apart
	do("POST", "/api/provider/save", `{"id":"deepseek","preset":"deepseek","name":"DeepSeek","key":"k","new":true}`, nil)
	for _, on := range []bool{true, false} {
		do("POST", "/api/provider/save", fmt.Sprintf(`{"id":"deepseek","preset":"deepseek","name":"DeepSeek","unlisted":false,"hideGrouped":%v}`, on), nil)
		if p := rows()["deepseek"]; p.ID == "" || p.HideGrouped != on || p.Unlisted {
			t.Errorf("a preset saved %v: %+v", on, p)
		}
	}
	// a copy of one starts as every model listed
	do("POST", "/api/provider/save", two+`,"unlisted":false,"hideGrouped":true}`, nil)
	do("POST", "/api/provider/save", `{"id":"two","name":"Two copy","chat":"http://127.0.0.1:2/v1","key":"","models":["A","B"],"new":true,"copyOf":"two"}`, nil)
	if c, err := provider.Find("two-2"); err != nil || c.HideGrouped || c.Unlisted {
		t.Errorf("the copy: %+v %v", c, err)
	}
}
