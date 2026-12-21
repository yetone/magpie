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

// #10980: the provider save API persists StreamOnly, preserves it when
// omitted, clears the opposite mode on partial updates, refuses both set
// together, and exposes streamOnly in /api/providers.
func TestProviderSaveStreamOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		return w
	}
	flags := func(id string) (off, only bool) {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		return p.StreamOff, p.StreamOnly
	}

	if w := post(`{"id":"relay","name":"Relay","key":"sk-r","chat":"http://127.0.0.1:1/v1","icon":"generic","new":true,"streamOnly":true}`); w.Code != 200 {
		t.Fatalf("new streamOnly: %d %s", w.Code, w.Body)
	}
	if off, only := flags("relay"); off || !only {
		t.Fatalf("after create: off=%v only=%v, want false true", off, only)
	}
	// Omitting both preserves saved streamOnly.
	if w := post(`{"id":"relay","from":"relay","name":"Relay","key":"","chat":"http://127.0.0.1:1/v1","icon":"generic","models":[],"headers":{}}`); w.Code != 200 {
		t.Fatalf("omit both: %d %s", w.Code, w.Body)
	}
	if off, only := flags("relay"); off || !only {
		t.Fatalf("after omit: off=%v only=%v, want false true", off, only)
	}
	// Setting both together is rejected.
	if w := post(`{"id":"relay","from":"relay","name":"Relay","key":"","chat":"http://127.0.0.1:1/v1","icon":"generic","models":[],"headers":{},"streamOff":true,"streamOnly":true}`); w.Code == 200 {
		t.Fatalf("both true succeeded: %d %s", w.Code, w.Body)
	}
	// Setting streamOff alone clears streamOnly.
	if w := post(`{"id":"relay","from":"relay","name":"Relay","key":"","chat":"http://127.0.0.1:1/v1","icon":"generic","models":[],"headers":{},"streamOff":true}`); w.Code != 200 {
		t.Fatalf("partial streamOff: %d %s", w.Code, w.Body)
	}
	if off, only := flags("relay"); !off || only {
		t.Fatalf("after streamOff: off=%v only=%v, want true false", off, only)
	}
	// Setting streamOnly alone clears streamOff.
	if w := post(`{"id":"relay","from":"relay","name":"Relay","key":"","chat":"http://127.0.0.1:1/v1","icon":"generic","models":[],"headers":{},"streamOnly":true}`); w.Code != 200 {
		t.Fatalf("partial streamOnly: %d %s", w.Code, w.Body)
	}
	if off, only := flags("relay"); off || !only {
		t.Fatalf("after streamOnly: off=%v only=%v, want false true", off, only)
	}
	// /api/providers exposes streamOnly.
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
	if w.Code != 200 {
		t.Fatalf("/api/providers: %d %s", w.Code, w.Body)
	}
	var resp struct {
		Providers []providerJSON `json:"providers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range resp.Providers {
		if p.ID == "relay" {
			found = true
			if p.StreamOff || !p.StreamOnly {
				t.Fatalf("/api/providers relay: streamOff=%v streamOnly=%v", p.StreamOff, p.StreamOnly)
			}
		}
	}
	if !found {
		t.Fatal("relay missing from /api/providers")
	}
}
