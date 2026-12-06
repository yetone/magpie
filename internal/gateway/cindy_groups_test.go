package gateway

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// jnetuuuuu on X: with Model ids without the provider on, Only, Cindy
// showed none of the routing groups made in magpie. Cindy files a model
// under the maker its id names (the part before the slash, else
// deepseek-*, gpt-* …, else a nameless 对话), and Only listed each group
// by a bare id, fast for group/fast and glm-5.3 for the group magpie
// found, auto/glm-5.3, so the groups sat among the models of one maker or
// another and no row read as a group. Cindy's key is given each group by
// the id it is routed by, still in place of the rows its bare id stood
// for; a request for that id reaches the group. Another client's list is
// as Only made it.
func TestCindyGroupsKeepTheirIDsUnderOnly(t *testing.T) {
	fresh(t)
	for _, p := range []provider.Provider{
		{ID: "a", Name: "A", Key: "k", Models: []string{"glm-5.3", "only-a"}},
		{ID: "b", Name: "B", Key: "k", Models: []string{"glm-5.3", "only-b"}},
	} {
		f := &fake{t: t, ctype: "application/json", reply: `{"id":"from-` + p.ID + `","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`}
		up := httptest.NewServer(f)
		t.Cleanup(up.Close)
		p.Chat = up.URL + "/v1"
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "fast", Name: "Fast", Members: []string{"b/only-b", "a/only-a"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAutoGroups(true); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetBareIDs(true, true); err != nil {
		t.Fatal(err)
	}
	get := func(secret string) []string {
		r := httptest.NewRequest("GET", "/v1/models", nil)
		if secret != "" {
			r.Header.Set("Authorization", "Bearer "+secret)
		}
		return listedIDs(t, r)
	}

	other := get("")
	for _, id := range []string{"fast", "glm-5.3", "only-a", "only-b"} {
		if !slices.Contains(other, id) {
			t.Fatalf("another client under Only: %v, want %s", other, id)
		}
	}
	if slices.Contains(other, "group/fast") || slices.Contains(other, "auto/glm-5.3") {
		t.Fatalf("another client under Only: %v", other)
	}

	cindy := get(TokenFor("cindy"))
	// each group by its own id, where Only put its bare id
	for want, was := range map[string]string{"group/fast": "fast", "auto/glm-5.3": "glm-5.3"} {
		if i, j := slices.Index(cindy, want), slices.Index(other, was); i < 0 || i != j {
			t.Fatalf("Cindy: %v, want %s where another client has %s (%v)", cindy, want, was, other)
		}
	}
	// no group twice, and the rows the bare ids stood for still left out
	for _, id := range []string{"fast", "glm-5.3", "a/glm-5.3", "b/glm-5.3", "a/only-a", "b/only-b"} {
		if slices.Contains(cindy, id) {
			t.Fatalf("Cindy: %v has %s", cindy, id)
		}
	}
	if !slices.Contains(cindy, "only-a") || !slices.Contains(cindy, "only-b") || len(cindy) != len(other) {
		t.Fatalf("Cindy: %v, want a row for each of %v", cindy, other)
	}

	// a request for the id Cindy is given reaches the group
	for _, model := range []string{"group/fast", "auto/glm-5.3"} {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`))
		r.Header.Set("Authorization", "Bearer "+TokenFor("cindy"))
		New().Handler().ServeHTTP(rec, r)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", model, rec.Code, rec.Body.String())
		}
		if model == "group/fast" && rec.Header().Get("X-Magpie-Provider") != "b" {
			t.Fatalf("group/fast went to %q, want its first member's b", rec.Header().Get("X-Magpie-Provider"))
		}
	}
}
