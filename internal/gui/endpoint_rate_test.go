package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A save's endpointPriceRates (@iXerol on X): each API's own rate is taken
// and /api/providers gives it back with the APIs the editor rates apart;
// left out they are kept; {} takes them all off; an API that isn't one of
// the four, or a rate of 0, out of range or past three decimals, is
// refused and nothing is written. A provider with one API has none to
// rate apart.
func TestProviderSaveEndpointPriceRates(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "router", Name: "Router", Key: "sk", Chat: "http://127.0.0.1:1/v1", Gemini: "http://127.0.0.1:1/v1beta"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "one", Name: "One", Key: "sk", Chat: "http://127.0.0.1:1/v1"}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(extra string) int {
		t.Helper()
		w := httptest.NewRecorder()
		body := `{"id":"router","from":"router","name":"Router","key":"","chat":"http://127.0.0.1:1/v1","gemini":"http://127.0.0.1:1/v1beta","icon":"generic","models":[],"headers":{}` + extra + `}`
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		return w.Code
	}
	type listedJSON struct {
		ID                 string             `json:"id"`
		EndpointPriceRates map[string]float64 `json:"endpointPriceRates"`
		RateEndpoints      []string           `json:"rateEndpoints"`
	}
	listed := func(id string) listedJSON {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
		var got struct {
			Providers []listedJSON `json:"providers"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("%v: %s", err, w.Body)
		}
		for _, p := range got.Providers {
			if p.ID == id {
				return p
			}
		}
		t.Fatalf("no %s", id)
		return listedJSON{}
	}
	if got := listed("router").RateEndpoints; !slices.Equal(got, []string{"chat", "gemini"}) {
		t.Fatalf("rateEndpoints %v", got)
	}
	if got := listed("one").RateEndpoints; got != nil {
		t.Fatalf("one API to rate apart: %v", got)
	}
	if c := post(`,"endpointPriceRates":{"gemini":0.5,"chat":1.25}`); c != 200 {
		t.Fatalf("save: %d", c)
	}
	if got := listed("router").EndpointPriceRates; len(got) != 2 || got["gemini"] != 0.5 || got["chat"] != 1.25 {
		t.Fatalf("listed %v", got)
	}
	if c := post(""); c != 200 {
		t.Fatalf("save: %d", c)
	}
	if got := listed("router").EndpointPriceRates; len(got) != 2 || got["gemini"] != 0.5 {
		t.Fatalf("left out, kept: %v", got)
	}
	for _, bad := range []string{`"gemini":0`, `"gemini":-1`, `"gemini":1001`, `"gemini":1.2345`, `"gemini":"x"`, `"google":0.5`, `"embeddings":0.5`} {
		if c := post(`,"endpointPriceRates":{` + bad + `}`); c == 200 {
			t.Fatalf("%s taken", bad)
		}
	}
	if got := listed("router").EndpointPriceRates; len(got) != 2 || got["gemini"] != 0.5 {
		t.Fatalf("a refused save changed them: %v", got)
	}
	if c := post(`,"endpointPriceRates":{}`); c != 200 {
		t.Fatalf("save: %d", c)
	}
	if got := listed("router").EndpointPriceRates; len(got) != 0 {
		t.Fatalf("{} took them off: %v", got)
	}
}
