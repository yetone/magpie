package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// Check for updates is a route of its own, not one of the plugin ops: it
// answers with what npm said of each plugin (none here, so npm is never
// asked) and the list as it then stands.
func TestPluginsCheckRoute(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	mux := http.NewServeMux()
	pluginRoutes(mux, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/plugins/check", nil))
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var got struct {
		At      string
		Plugins []any
		State   *pluginsJSON
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.At == "" || got.Plugins == nil || got.State == nil || got.State.Plugins == nil {
		t.Fatalf("answered %s", rec.Body)
	}
}

// A plugin's page checks it alone (an X user: a plugin from GitHub showed
// no way to check or update it, nor when it was last checked): the route
// takes its spec, answers for it only, and refuses one not on the list.
// Each plugin's last look is in the list it answers with, a folder's
// never (it has no versions to look up). Nothing here reaches npm or
// GitHub: the folder isn't asked about, and the git one isn't checked.
func TestPluginsCheckOneRoute(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	folder := filepath.Join(dir, "my-plugin")
	const git = "github:me/opencode-x-auth"
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	list, _ := json.Marshal(map[string]any{"plugins": []map[string]string{{"spec": folder}, {"spec": git}}})
	if err := os.WriteFile(plugin.ListPath(), list, 0o600); err != nil {
		t.Fatal(err)
	}
	looks, _ := json.Marshal(map[string]any{"looked": map[string]any{
		folder: map[string]string{"at": "2026-12-01T10:00:00Z"},
		git:    map[string]string{"at": "2026-12-01T10:00:00Z", "failed": "2026-12-01T11:00:00Z", "why": "limited"},
	}})
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugin-updates.json"), looks, 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	pluginRoutes(mux, nil)
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/plugins/check", strings.NewReader(body)))
		return rec
	}

	rec := post(`{"spec":` + string(must(json.Marshal(folder))) + `}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var got struct {
		Plugins []plugin.VersionCheck
		State   struct {
			Plugins []struct {
				Spec   string
				Looked *plugin.Look
			}
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Plugins) != 1 || got.Plugins[0].Spec != folder || got.Plugins[0].Status != "folder" {
		t.Fatalf("checked %+v, want the folder alone", got.Plugins)
	}
	for _, p := range got.State.Plugins {
		switch p.Spec {
		case folder:
			if p.Looked != nil {
				t.Errorf("a folder's look: %+v", p.Looked)
			}
		case git:
			if p.Looked == nil || p.Looked.Failed.IsZero() || p.Looked.Why != "limited" || p.Looked.At.IsZero() {
				t.Errorf("%s's look: %+v", git, p.Looked)
			}
		}
	}

	if rec := post(`{"spec":"github:me/not-installed"}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "no plugin") {
		t.Errorf("a plugin not on the list: %d %s", rec.Code, rec.Body)
	}
	if rec := post(`{"spec":`); rec.Code != http.StatusBadRequest {
		t.Errorf("a broken body: %d %s", rec.Code, rec.Body)
	}
}
