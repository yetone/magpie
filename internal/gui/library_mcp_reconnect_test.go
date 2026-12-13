package gui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Library's Reconnect server, in a magpie that doesn't serve the
// gateway, asks the one that does (its router holds the connection), then
// checks the server afresh for the page and says why its tools couldn't be
// listed again (zhao_jiaxi_3261 on X).
func TestLibraryMCPReconnectAsksTheServingMagpie(t *testing.T) {
	cfg := pluginsSandbox(t)
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "library.json"), []byte(`{"mcp":[{"name":"mine","transport":"stdio","command":"/nonexistent/mine-mcp"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// this magpie serves no gateway
	prev := served.Load()
	served.Store(nil)
	t.Cleanup(func() { served.Store(prev) })
	var asked []string
	old := ownerReconnect
	ownerReconnect = func(_ context.Context, name string) error {
		asked = append(asked, name)
		return errors.New("mine exited (5)")
	}
	t.Cleanup(func() { ownerReconnect = old })
	mux := http.NewServeMux()
	libraryRoutes(mux, nil)
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/library/mcp/reconnect", strings.NewReader(body)))
		return w
	}
	if w := post(`{}`); w.Code != http.StatusBadRequest {
		t.Fatalf("no name: %d %s", w.Code, w.Body)
	}
	w := post(`{"name":"mine"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(asked) != 1 || asked[0] != "mine" {
		t.Fatalf("the serving magpie was asked for %v", asked)
	}
	var out struct {
		Servers map[string]struct{ State string }
		Error   string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Error != "mine exited (5)" {
		t.Errorf("why it wasn't listed again: %q", out.Error)
	}
	if _, ok := out.Servers["mine"]; !ok {
		t.Errorf("not checked afresh: %s", w.Body)
	}
}
