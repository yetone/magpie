package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// abcd___1 on Discord: a provider's models picked by a pattern, as a
// routing group's are. The editor is shown the patterns and the models of
// the list they match now beside the picks, a Save that leaves the
// patterns out keeps them and [] clears them, and groups/patterns asked
// for a provider reads a pattern over the list its editor holds.
func TestProviderEditorPatterns(t *testing.T) {
	sandboxHome(t)
	mux, groups := http.NewServeMux(), http.NewServeMux()
	providerRoutes(mux, nil)
	groupPatternsRoute(groups)
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		m := mux
		if strings.HasPrefix(path, "/api/groups/") {
			m = groups
		}
		m.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}
	info := func() providerJSON {
		t.Helper()
		p, err := provider.Find("oc")
		if err != nil {
			t.Fatal(err)
		}
		return providerInfo(*p, nil)
	}
	base := `"id":"oc","name":"OC","key":"sk-oc","chat":"http://127.0.0.1:9/v1","icon":"generic"`
	// its list kept before it is saved, so nothing asks the vendor for it
	if err := catalog.SaveLive("oc", "http://127.0.0.1:9/v1", []catalog.Model{{ID: "glm-5"}, {ID: "kimi-k3"}, {ID: "glm-6", Free: true}}); err != nil {
		t.Fatal(err)
	}
	post("/api/provider/save", `{`+base+`,"new":true}`)

	post("/api/provider/save", `{`+base+`,"from":"oc","models":["kimi-k3"],"match":["*glm*"],"headers":{}}`)
	if got := info(); !slices.Equal(got.Chosen, []string{"kimi-k3"}) || !slices.Equal(got.Match, []string{"*glm*"}) || !slices.Equal(got.Matched, []string{"glm-5", "glm-6"}) {
		t.Fatalf("the editor is shown chosen %v, match %v, matched %v", got.Chosen, got.Match, got.Matched)
	}
	post("/api/provider/save", `{`+base+`,"from":"oc","models":["kimi-k3"],"headers":{}}`)
	if got := info(); !slices.Equal(got.Match, []string{"*glm*"}) {
		t.Fatalf("a Save that left the patterns out changed them: %v", got.Match)
	}
	post("/api/provider/save", `{`+base+`,"from":"oc","models":["kimi-k3"],"match":[],"headers":{}}`)
	if got := info(); len(got.Match) != 0 || len(got.Matched) != 0 {
		t.Fatalf("match [] kept %v (%v)", got.Match, got.Matched)
	}

	// an unsaved list, as a new provider's editor holds it
	w := post("/api/groups/patterns", `{"patterns":["*glm*","free:*","re:glm","oc/glm-5"],"provider":"new","models":[{"id":"glm-5"},{"id":"kimi-k3","free":true},{"id":"zai/glm-6"}]}`)
	var got struct{ Patterns []patternSaid }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Patterns) != 4 {
		t.Fatalf("%s", w.Body)
	}
	if g := got.Patterns[0]; !slices.Equal(g.Models, []string{"glm-5", "zai/glm-6"}) {
		t.Errorf("*glm*: %+v", g)
	}
	if g := got.Patterns[1]; !slices.Equal(g.Models, []string{"kimi-k3"}) {
		t.Errorf("free:*: %+v", g)
	}
	if g := got.Patterns[2]; len(g.Models) != 0 || g.Meant != "re:.*glm.*" || !slices.Equal(g.MeantModels, []string{"glm-5", "zai/glm-6"}) {
		t.Errorf("re:glm: %+v", g)
	}
	if g := got.Patterns[3]; g.Refused != "id" {
		t.Errorf("a model's id is refused as a group's is: %+v", g)
	}
}
