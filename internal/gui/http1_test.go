package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Remote magpie has its own HTTP-version capability, without the ability
// to disable certificate verification; Save preserves either HTTP choice.
func TestProviderSaveRemoteHTTP1(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[]}`))
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "remote", Name: "Remote", Preset: provider.RemoteMagpiePreset, Chat: up.URL}); err != nil {
		t.Fatal(err)
	}
	p, _ := provider.Find("remote")
	b, _ := json.Marshal(providerInfo(*p, nil))
	var info map[string]any
	json.Unmarshal(b, &info)
	if info["takesHTTP1"] != true || info["takesInsecureTLS"] != false {
		t.Errorf("Remote capabilities: takesHTTP1=%v takesInsecureTLS=%v", info["takesHTTP1"], info["takesInsecureTLS"])
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(extra string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		body := `{"id":"remote","from":"remote","name":"Remote","preset":"remote-magpie","chat":"` + up.URL + `"` + extra + `}`
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("save %s: %d %s, want %d", extra, w.Code, w.Body.String(), want)
		}
	}
	post(`,"http1":true`, http.StatusOK)
	post("", http.StatusOK)
	p, _ = provider.Find("remote")
	if !p.HTTP1 || p.InsecureTLS {
		t.Fatalf("HTTP/1.1 not kept or TLS unchecked: %+v", p)
	}
	post(`,"insecureTLS":true`, http.StatusBadRequest)
	post(`,"http1":false`, http.StatusOK)
	p, _ = provider.Find("remote")
	if p.HTTP1 || p.InsecureTLS {
		t.Fatal("HTTP/1.1 stayed on or TLS verification changed")
	}
}

// kepner_53726: the editor's HTTP/1.1 only tick is saved on a provider of
// the user's, opens as saved, and is kept by a Save that leaves it out.
func TestProviderSaveHTTP1(t *testing.T) {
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
	h1 := func() bool {
		t.Helper()
		p, err := provider.Find("gw")
		if err != nil {
			t.Fatal(err)
		}
		if info := providerInfo(*p, nil); info.HTTP1 != p.HTTP1 {
			t.Fatalf("the editor is shown %v, saved %v", info.HTTP1, p.HTTP1)
		}
		return p.HTTP1
	}
	post(`{"id":"gw","name":"Gateway","key":"sk-g","anthropic":"https://llm.corp.example/v1","icon":"generic","new":true,"http1":true}`)
	if !h1() {
		t.Fatal("added with HTTP/1.1, saved without")
	}
	post(`{"id":"gw","from":"gw","name":"Gateway","anthropic":"https://llm.corp.example/v1","icon":"generic","models":[],"headers":{}}`)
	if !h1() {
		t.Fatal("a Save that left it out dropped it")
	}
	post(`{"id":"gw","from":"gw","name":"Gateway","anthropic":"https://llm.corp.example/v1","icon":"generic","models":[],"headers":{},"http1":false}`)
	if h1() {
		t.Fatal("unticked, still HTTP/1.1")
	}
}
