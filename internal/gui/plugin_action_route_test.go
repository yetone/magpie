package gui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// A plugin card's button, pressed on the Usage page or the panel, reaches
// the plugin for that card's account and action, and what it answered
// (its message, the page it gives, or why it failed) comes back as said.
func TestPluginActionRoute(t *testing.T) {
	sandboxHome(t)
	var asked []string
	t.Cleanup(func() { runPluginAction = runPluginActionWas })
	runPluginAction = func(_ context.Context, provider, user, id string) (plugin.ActionResult, error) {
		asked = append(asked, provider+" "+user+" "+id)
		if id == "boom" {
			return plugin.ActionResult{}, errors.New("FakeCo's resets are down")
		}
		return plugin.ActionResult{Message: "used one", URL: "https://fake.example/top-up"}, nil
	}
	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/usage/plugin-action", strings.NewReader(body)))
		return w
	}
	w := post(`{"provider":"fakeco","user":"a@fake","id":"use-reset"}`)
	var out struct{ Message, URL string }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 || out.Message != "used one" || out.URL != "https://fake.example/top-up" {
		t.Fatalf("%d %v %s", w.Code, err, w.Body)
	}
	if w = post(`{"provider":"fakeco","user":"a@fake","id":"boom"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "FakeCo's resets are down") {
		t.Fatalf("boom: %d %s", w.Code, w.Body)
	}
	// no action or no card named: nothing is asked
	for _, b := range []string{`{"provider":"fakeco","user":"a@fake"}`, `{"user":"a@fake","id":"top-up"}`, `not json`} {
		if w = post(b); w.Code != 400 {
			t.Fatalf("%s: %d %s", b, w.Code, w.Body)
		}
	}
	if strings.Join(asked, "|") != "fakeco a@fake use-reset|fakeco a@fake boom" {
		t.Fatalf("asked %q", asked)
	}
}

var runPluginActionWas = runPluginAction
