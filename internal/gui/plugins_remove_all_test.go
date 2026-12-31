package gui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The dialog's tick, "Delete its settings too", is all: true in what
// plugins/remove is sent. Without it the plugin's settings are kept, as an
// older page asks.
func TestPluginRemoveWithItsSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	t.Setenv("PATH", t.TempDir())
	oldRemove, oldAll := removePlugin, removePluginAll
	t.Cleanup(func() { removePlugin, removePluginAll = oldRemove, oldAll })
	var got []string
	removePlugin = func(_ context.Context, spec string) error { got = append(got, "kept "+spec); return nil }
	removePluginAll = func(_ context.Context, spec string) error { got = append(got, "all "+spec); return nil }
	mux := http.NewServeMux()
	pluginRoutes(mux, nil)
	for _, body := range []string{`{"spec":"a"}`, `{"spec":"b","all":true}`, `{"spec":"c","all":false}`} {
		mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/plugins/remove", strings.NewReader(body)))
	}
	if want := []string{"kept a", "all b", "kept c"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
