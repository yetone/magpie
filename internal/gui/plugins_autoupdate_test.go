package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// Each plugin's Automatic updates switch (@ApocalypseYun on X): a row of
// /api/plugins says whether magpie updates it by itself, magpie's default
// with no choice made (the community's on, anyone else's off), and
// /api/plugins/autoupdate keeps the user's choice either way, "" giving
// it back to the default. A pinned one says so, and takes no choice.
func TestPluginsAutoUpdateRoute(t *testing.T) {
	bun := testenv.Bun(t)
	dir := t.TempDir()
	testenv.SetHome(t, dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	t.Cleanup(plugin.Settle)
	const (
		ours      = "@magpie-community/opencode-zed-auth"
		theirs    = "opencode-gemini-auth"
		pinned    = "opencode-pinned-auth"
		gitPinned = "github:owner/repo#0123456789abcdef0123456789abcdef01234567"
	)
	list := filepath.Join(filepath.Dir(plugin.Dir()), "plugins.json")
	if err := os.MkdirAll(filepath.Dir(list), 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"plugins":[{"spec":"` + ours + `@latest"},{"spec":"` + theirs + `@latest"},{"spec":"` + pinned + `@1.0.0"},{"spec":"` + gitPinned + `"}]}`
	if err := os.WriteFile(list, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	pluginRoutes(mux, nil)
	type row struct {
		Spec       string
		AutoUpdate string
		Auto       bool
		Pinned     bool
		Pin        string
		Head       string
	}
	do := func(path string, body any) (int, map[string]row) {
		t.Helper()
		method, rd := "GET", &bytes.Buffer{}
		if body != nil {
			method = "POST"
			_ = json.NewEncoder(rd).Encode(body)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, rd))
		if rec.Code != 200 {
			return rec.Code, nil
		}
		var s struct{ Plugins []row }
		if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		out := map[string]row{}
		for _, r := range s.Plugins {
			out[plugin.Name(r.Spec)] = r
		}
		return rec.Code, out
	}
	want := func(rows map[string]row, auto map[string]bool) {
		t.Helper()
		for name, a := range auto {
			if rows[name].Auto != a {
				t.Fatalf("%s's row = %+v, want auto %v", name, rows[name], a)
			}
		}
	}
	_, rows := do("/api/plugins", nil)
	want(rows, map[string]bool{ours: true, theirs: false, pinned: false})
	if !rows[pinned].Pinned || rows[ours].Pinned {
		t.Fatalf("pinned: %+v, %+v", rows[pinned], rows[ours])
	}
	var git row
	for _, r := range rows {
		if r.Spec == gitPinned {
			git = r
		}
	}
	if git.Spec == "" || git.Pin != "0123456789abcdef0123456789abcdef01234567" || git.Head != "" || git.Pinned {
		t.Fatalf("a git commit pin's row: %+v", git)
	}
	_, rows = do("/api/plugins/autoupdate", map[string]string{"spec": ours, "value": "off"})
	want(rows, map[string]bool{ours: false})
	_, rows = do("/api/plugins/autoupdate", map[string]string{"spec": theirs, "value": "on"})
	want(rows, map[string]bool{ours: false, theirs: true})
	if rows[ours].AutoUpdate != "off" || rows[theirs].AutoUpdate != "on" {
		t.Fatalf("the choices aren't on the rows: %+v %+v", rows[ours], rows[theirs])
	}
	// read again from the file: kept
	_, rows = do("/api/plugins", nil)
	want(rows, map[string]bool{ours: false, theirs: true})
	_, rows = do("/api/plugins/autoupdate", map[string]string{"spec": ours, "value": ""})
	want(rows, map[string]bool{ours: true})
	if code, _ := do("/api/plugins/autoupdate", map[string]string{"spec": pinned, "value": "on"}); code == 200 {
		t.Fatal("a pinned plugin took a choice")
	}
	if code, _ := do("/api/plugins/autoupdate", map[string]string{"spec": theirs, "value": "maybe"}); code == 200 {
		t.Fatal("a value magpie doesn't know was kept")
	}
}
