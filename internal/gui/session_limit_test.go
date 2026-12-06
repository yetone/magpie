package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The editor's save sets how many conversations each of a provider's keys
// or accounts serves at once (gakiclin1 on X), shows it in the providers'
// state, keeps it when a save leaves it out, takes 0 or null for no
// limit, and refuses one out of range.
func TestSessionsSave(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "or", Name: "OpenRouter", Chat: "https://example.invalid/v1", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		return w
	}
	limit := func() int {
		got, err := provider.Find("or")
		if err != nil {
			t.Fatal(err)
		}
		return got.MaxSessions
	}
	const base = `{"id":"or","name":"OpenRouter","chat":"https://example.invalid/v1"`
	if w := post(base + `,"maxSessions":3}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if n := limit(); n != 3 {
		t.Fatalf("saved %d", n)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
	var state providersJSON
	if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	shown := -1
	for _, q := range state.Providers {
		if q.ID == "or" {
			shown = q.MaxSessions
		}
	}
	if shown != 3 {
		t.Fatalf("shown %d", shown)
	}
	if w := post(base + `,"maxRPM":5}`); w.Code != 200 || limit() != 3 {
		t.Fatalf("a form without it: %d, limit %d", w.Code, limit())
	}
	for _, bad := range []string{`"maxSessions":-1`, `"maxSessions":1001`, `"maxSessions":"x"`, `"maxSessions":2.5`} {
		if w := post(base + `,` + bad + `}`); w.Code == 200 {
			t.Fatalf("%s taken", bad)
		}
	}
	if limit() != 3 {
		t.Fatalf("a refused save changed it: %d", limit())
	}
	if w := post(base + `,"maxSessions":0}`); w.Code != 200 || limit() != 0 {
		t.Fatalf("0: %d, limit %d", w.Code, limit())
	}
	post(base + `,"maxSessions":2}`)
	if w := post(base + `,"maxSessions":null}`); w.Code != 200 || limit() != 0 {
		t.Fatalf("null: %d, limit %d", w.Code, limit())
	}
}
