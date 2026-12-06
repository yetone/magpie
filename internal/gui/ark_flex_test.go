package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// AMC_Azi (Discord): Flex, Ark's 在线推理（低优）, is offered in the editor
// of a Volcengine provider at its pay as you go, and only there. A value
// set from the CLI opens as set, a Save that leaves it out keeps it, and
// the editor's tick saves it either way.
func TestProviderSaveFlex(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	info := func(id string) providerJSON {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		in := providerInfo(*p, nil)
		if in.Flex != p.Flex {
			t.Fatalf("%s: the editor is shown flex=%v, saved %v", id, in.Flex, p.Flex)
		}
		return in
	}

	const base = "https://ark.cn-beijing.volces.com/api/v3"
	if err := provider.Save(provider.Provider{ID: "volcengine", Name: "Volcengine Ark", Preset: "volcengine", Key: "ark-k", Chat: base, Responses: base, Catalog: "volcengine", Flex: true}); err != nil {
		t.Fatal(err)
	}
	if got := info("volcengine"); !got.TakesFlex || !got.Flex {
		t.Fatalf("pay as you go set on from the CLI: offered %v, shown %v", got.TakesFlex, got.Flex)
	}
	edit := `{"id":"volcengine","from":"volcengine","name":"Volcengine Ark","preset":"volcengine","key":"","chat":"` + base + `","responses":"` + base + `","catalog":"volcengine","models":[],"headers":{}`
	post(edit + `}`)
	if !info("volcengine").Flex {
		t.Fatal("a Save that left it out turned the CLI's on off")
	}
	post(edit + `,"flex":false}`)
	if info("volcengine").Flex {
		t.Fatal("unticked in the editor, still saved on")
	}
	post(edit + `,"flex":true}`)
	if !info("volcengine").Flex {
		t.Fatal("ticked in the editor, still saved off")
	}

	// the Coding Plan alone, and another vendor, are not offered it
	const coding = "https://ark.cn-beijing.volces.com/api/coding/v3"
	if err := provider.Save(provider.Provider{ID: "arkcoding", Name: "Ark Coding", Preset: "volcengine", Key: "ark-c", Chat: coding, Responses: coding, Anthropic: "https://ark.cn-beijing.volces.com/api/coding"}); err != nil {
		t.Fatal(err)
	}
	post(`{"id":"relay","name":"Relay","key":"sk-r","chat":"https://relay.example.com/api/v3","icon":"generic","new":true}`)
	for _, id := range []string{"arkcoding", "relay"} {
		if info(id).TakesFlex {
			t.Errorf("%s isn't Ark's pay as you go, yet offered Flex", id)
		}
	}
}
