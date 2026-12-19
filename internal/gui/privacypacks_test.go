package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// A privacyRules plugin's categories reach Settings › Privacy & Security as one group
// with a switch each, named in the page's language.
func TestPrivacyGroupsFromRulePacks(t *testing.T) {
	sandboxHome(t)
	dir := t.TempDir()
	pkg := map[string]any{
		"name": "rules-gui", "version": "1.0.0",
		"magpie": map[string]any{"privacyRules": map[string]any{
			"command": "rules", "name": map[string]any{"en": "Rules", "zh": "规则"},
			"categories": []any{
				map[string]any{"id": "uscc", "name": map[string]any{"en": "USCC", "zh": "统一社会信用代码"}, "label": "USCC"},
				map[string]any{"id": "plate", "name": "Plate", "label": "PLATE", "on": true},
			},
		}},
	}
	if err := os.WriteFile(filepath.Join(dir, "rules"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(pkg)
	if err := os.WriteFile(filepath.Join(dir, "package.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	l, _ := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: dir}}})
	if err := os.MkdirAll(filepath.Dir(plugin.ListPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	before := plugin.ListStamp()
	for plugin.ListStamp() == before {
		if err := os.WriteFile(plugin.ListPath(), l, 0o600); err != nil {
			t.Fatal(err)
		}
		if plugin.ListStamp() == before {
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Cleanup(func() { os.Remove(plugin.ListPath()) })

	groups := privacyGroupsState("zh")
	if len(groups) != 1 || groups[0].Name != "规则" || len(groups[0].Categories) != 2 {
		t.Fatalf("groups %+v", groups)
	}
	g := groups[0]
	if !strings.HasPrefix(g.ID, "plugin:") || g.Categories[0].Name != "统一社会信用代码" || g.Categories[0].On {
		t.Fatalf("group %+v", g)
	}
	if !strings.HasSuffix(g.Categories[1].ID, ":plate") || g.Categories[1].Name != "Plate" || !g.Categories[1].On {
		t.Fatalf("category %+v", g.Categories[1])
	}
	// a name a package doesn't translate falls back to what it does say
	if got := privacyGroupsState("fr")[0].Categories[1].Name; got != "Plate" {
		t.Fatalf("a name without fr is %q, want the package's own", got)
	}

	h := Handler(nil, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/settings", nil))
	var s settingsJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if len(s.PrivacyGroups) != 1 || len(s.PrivacyGroups[0].Categories) != 2 {
		t.Fatalf("the settings page gets %+v", s.PrivacyGroups)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"rules-gui","magpie":{"privacyRules":7}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugin.ListPath(), append(l, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := privacyGroupsState("zh")
	if len(broken) != 1 || broken[0].ID != g.ID || broken[0].Error == "" || len(broken[0].Categories) != 0 {
		t.Fatalf("invalid rule pack should show its error without switches: %+v", broken)
	}
	preview := httptest.NewRecorder()
	h.ServeHTTP(preview, httptest.NewRequest("POST", "/api/masking/preview", strings.NewReader(`{"text":"sample-private-value"}`)))
	var failure struct{ Error string }
	if err := json.Unmarshal(preview.Body.Bytes(), &failure); err != nil || preview.Code != 400 || failure.Error == "" || strings.Contains(preview.Body.String(), "sample-private-value") {
		t.Fatalf("preview returned %d %s, want a masking error without the input", preview.Code, preview.Body)
	}
}
