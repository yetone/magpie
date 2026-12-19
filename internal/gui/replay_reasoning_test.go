package gui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestProviderSaveKeepsReplayReasoning(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	do := func(method, path, body string) string {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	do("POST", "/api/provider/save", `{"id":"flyx","name":"flyx","chat":"http://127.0.0.1:18080/v1","key":"k","new":true,"replayReasoning":true}`)
	if p, err := provider.Find("flyx"); err != nil || !p.ReplayReasoning || !providerInfo(*p, nil).ReplayReasoning {
		t.Fatalf("new provider: %+v %v", p, err)
	}
	if !strings.Contains(do("GET", "/api/providers", ""), `"replayReasoning":true`) {
		t.Fatal("the editor isn't told replayReasoning is on")
	}
	do("POST", "/api/provider/save", `{"id":"flyx","from":"flyx","name":"flyx","chat":"http://127.0.0.1:18080/v1","key":"k"}`)
	if p, err := provider.Find("flyx"); err != nil || !p.ReplayReasoning {
		t.Fatalf("a Save omitting replayReasoning turned it off: %+v %v", p, err)
	}
	do("POST", "/api/provider/save", `{"id":"flyx","from":"flyx","name":"flyx","chat":"http://127.0.0.1:18080/v1","key":"k","replayReasoning":false}`)
	if p, err := provider.Find("flyx"); err != nil || p.ReplayReasoning {
		t.Fatalf("saved off again: %+v %v", p, err)
	}
}
