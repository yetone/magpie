package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// zoecats (Discord, 10-25): the editor's "Set it aside when out of quota or
// rate limited" tick is saved on a provider of the user's, opens as
// saved, and is kept by a Save that leaves it out.
func TestProviderSaveLimitRestOff(t *testing.T) {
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
	off := func() bool {
		t.Helper()
		p, err := provider.Find("agg")
		if err != nil {
			t.Fatal(err)
		}
		if info := providerInfo(*p, nil); info.LimitRestOff != p.LimitRestOff {
			t.Fatalf("the editor is shown %v, saved %v", info.LimitRestOff, p.LimitRestOff)
		}
		return p.LimitRestOff
	}
	const edit = `{"id":"agg","from":"agg","name":"Aggregator","chat":"http://127.0.0.1:8317/v1","icon":"generic","models":[],"headers":{}`

	post(`{"id":"agg","name":"Aggregator","key":"sk-a","chat":"http://127.0.0.1:8317/v1","icon":"generic","new":true}`)
	if off() {
		t.Fatal("added without it, saved never resting")
	}
	post(edit + `,"limitRestOff":true}`)
	if !off() {
		t.Fatal("unticked, still rests")
	}
	post(edit + `}`)
	if !off() {
		t.Fatal("a Save that left it out turned rests back on")
	}
	post(edit + `,"limitRestOff":false}`)
	if off() {
		t.Fatal("ticked again, still never rests")
	}
	post(`{"id":"agg2","name":"Aggregator 2","key":"sk-b","chat":"http://127.0.0.1:8318/v1","icon":"generic","new":true,"limitRestOff":true}`)
	if p, _ := provider.Find("agg2"); p == nil || !p.LimitRestOff {
		t.Fatal("added unticked, saved resting")
	}
}

// #1421 (LoneFireBlossom): the editor's "Longest rest for a limit" and "Ask
// again in place" are saved on a provider of the user's, shown as saved,
// and kept by a Save that leaves them out (a page from before them).
func TestProviderSaveLimitRestCapAndRetryInPlace(t *testing.T) {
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
	saved := func() (int, bool) {
		t.Helper()
		p, err := provider.Find("agg")
		if err != nil {
			t.Fatal(err)
		}
		if info := providerInfo(*p, nil); info.LimitRestCap != p.LimitRestCap || info.RetryInPlaceOff != p.RetryInPlaceOff {
			t.Fatalf("the editor is shown %d %v, saved %d %v", info.LimitRestCap, info.RetryInPlaceOff, p.LimitRestCap, p.RetryInPlaceOff)
		}
		return p.LimitRestCap, p.RetryInPlaceOff
	}
	const edit = `{"id":"agg","from":"agg","name":"Aggregator","chat":"http://127.0.0.1:8317/v1","icon":"generic","models":[],"headers":{}`

	post(`{"id":"agg","name":"Aggregator","key":"sk-a","chat":"http://127.0.0.1:8317/v1","icon":"generic","new":true}`)
	if c, off := saved(); c != 0 || off {
		t.Fatalf("added without them, saved cap %d, retry in place off %v", c, off)
	}
	post(edit + `,"limitRestCap":30,"retryInPlaceOff":true}`)
	if c, off := saved(); c != 30 || !off {
		t.Fatalf("set, saved cap %d, retry in place off %v", c, off)
	}
	post(edit + `}`)
	if c, off := saved(); c != 30 || !off {
		t.Fatalf("a Save that left them out saved cap %d, retry in place off %v", c, off)
	}
	post(edit + `,"limitRestCap":0,"retryInPlaceOff":false}`)
	if c, off := saved(); c != 0 || off {
		t.Fatalf("set back, saved cap %d, retry in place off %v", c, off)
	}
}
