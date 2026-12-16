package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #10287 (HeavenZhi on X): a provider's own retries, the codes it asks
// again and those it hands the agent, are saved as the editor sends them,
// shown as saved, kept by a Save that leaves them out, back to Settings'
// at -1 and "", and a list that isn't codes is refused.
func TestProviderSaveRetryRules(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) int {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		return w.Code
	}
	saved := func() (string, string, string) {
		t.Helper()
		p, err := provider.Find("agg")
		if err != nil {
			t.Fatal(err)
		}
		info := providerInfo(*p, nil)
		count := "unset"
		if p.RetryCount != nil {
			count = string(rune('0' + *p.RetryCount))
		}
		if (info.RetryCount == nil) != (p.RetryCount == nil) || info.RetryCodes != p.RetryCodes || info.PassCodes != p.PassCodes {
			t.Fatalf("the editor is shown %v %q %q, saved %v %q %q", info.RetryCount, info.RetryCodes, info.PassCodes, p.RetryCount, p.RetryCodes, p.PassCodes)
		}
		return count, p.RetryCodes, p.PassCodes
	}
	const edit = `{"id":"agg","from":"agg","name":"Aggregator","chat":"http://127.0.0.1:8317/v1","icon":"generic","models":[],"headers":{}`

	if code := post(`{"id":"agg","name":"Aggregator","key":"sk-a","chat":"http://127.0.0.1:8317/v1","icon":"generic","new":true}`); code != 200 {
		t.Fatal(code)
	}
	if c, r, p := saved(); c != "unset" || r != "" || p != "" {
		t.Fatalf("added without them, saved %s %q %q", c, r, p)
	}
	if code := post(edit + `,"retryCount":3,"retryCodes":" 429, 500-599 ","passCodes":"400-403"}`); code != 200 {
		t.Fatal(code)
	}
	if c, r, p := saved(); c != "3" || r != "429, 500-599" || p != "400-403" {
		t.Fatalf("set, saved %s %q %q", c, r, p)
	}
	if code := post(edit + `}`); code != 200 {
		t.Fatal(code)
	}
	if c, r, p := saved(); c != "3" || r != "429, 500-599" || p != "400-403" {
		t.Fatalf("a Save that left them out saved %s %q %q", c, r, p)
	}
	for _, bad := range []string{`"retryCount":11`, `"retryCodes":"5xx"`, `"passCodes":"200"`, `"retryCodes":"503-500"`} {
		if code := post(edit + `,` + bad + `}`); code == 200 {
			t.Errorf("%s saved", bad)
		}
	}
	if c, r, p := saved(); c != "3" || r != "429, 500-599" || p != "400-403" {
		t.Fatalf("a refused Save changed them: %s %q %q", c, r, p)
	}
	if code := post(edit + `,"retryCount":-1,"retryCodes":"","passCodes":""}`); code != 200 {
		t.Fatal(code)
	}
	if c, r, p := saved(); c != "unset" || r != "" || p != "" {
		t.Fatalf("back to Settings', saved %s %q %q", c, r, p)
	}
	if code := post(edit + `,"retryCount":0}`); code != 200 {
		t.Fatal(code)
	}
	if c, _, _ := saved(); c != "0" {
		t.Fatalf("none asked again, saved %s", c)
	}
}
