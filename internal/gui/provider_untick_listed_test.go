package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Alex on Discord: "opencode go作为供应商时，没法取消选择免费模型". An
// OpenCode Go key whose every model was picked before 12-02 is served the
// Zen free models listed beside Go's since, and its editor shows them
// ticked. Unticked there and saved, they were back: the editor's picks
// were the ones saved, so the list they were picked from was kept and
// the free models were new again. Through the editor's own Save, as it
// sends it, they stay out, and one ticked again is served.
func TestEditorUntickOfListedSinceStays(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Cleanup(catalog.Reset)

	// models.dev as it was on 12-02 (Zen's free models under opencode),
	// and as a Go key read it before: opencode-go alone
	md, err := os.ReadFile(filepath.Join("..", "provider", "testdata", "modelsdev-opencode-2026-12-02.json"))
	if err != nil {
		t.Fatal(err)
	}
	var vendors map[string]json.RawMessage
	if err := json.Unmarshal(md, &vendors); err != nil {
		t.Fatal(err)
	}
	delete(vendors, "opencode")
	before, _ := json.Marshal(vendors)
	writeCatalog := func(b []byte) {
		t.Helper()
		os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
		if err := os.WriteFile(catalog.CachePath(), b, 0o644); err != nil {
			t.Fatal(err)
		}
		catalog.Reset()
	}
	// Go's /models as it answered on 12-01
	gl, err := os.ReadFile(filepath.Join("..", "provider", "testdata", "opencode-go-models-2026-12-01.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list struct{ Data []struct{ ID string } }
	if err := json.Unmarshal(gl, &list); err != nil {
		t.Fatal(err)
	}
	var live []catalog.Model
	for _, m := range list.Data {
		live = append(live, catalog.Model{ID: m.ID})
	}
	if err := catalog.SaveLive("go", provider.OpenCodeGoChat, live); err != nil {
		t.Fatal(err)
	}

	writeCatalog(before)
	goKey := provider.Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go",
		Chat: provider.OpenCodeGoChat, Responses: provider.OpenCodeGoChat, Anthropic: provider.OpenCodeGoAnthropic}
	var own []string
	for _, m := range goKey.Available() {
		own = append(own, m.ID)
	}
	goKey.Models = own // every model Go listed, picked
	if err := provider.Save(goKey); err != nil {
		t.Fatal(err)
	}
	writeCatalog(md)

	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	shown := func() (chosen []string, on map[string]bool) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
		var got struct {
			Providers []struct {
				ID     string
				Chosen []string
				Models []struct {
					ID string
					On bool
				}
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		for _, p := range got.Providers {
			if p.ID == "go" {
				on = map[string]bool{}
				for _, m := range p.Models {
					on[m.ID] = m.On
				}
				return p.Chosen, on
			}
		}
		t.Fatalf("go not listed: %s", w.Body)
		return nil, nil
	}
	save := func(models []string) {
		t.Helper()
		b, _ := json.Marshal(models)
		// the editor's Save of a preset's key provider, as app.js sends it
		body := `{"id":"go","from":"go","name":"OpenCode Go","preset":"opencode-go","key":"","chat":"","responses":"","anthropic":"","gemini":"","catalog":"opencode-go","models":` +
			string(b) + `,"headers":{},"new":false,"noModels":false,"bestInFamily":false,"freeOnly":false,"unlisted":false}`
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("save: %d %s", w.Code, w.Body)
		}
	}

	chosen, on := shown()
	var zen []string
	for _, id := range chosen {
		if !slices.Contains(own, id) {
			zen = append(zen, id)
		}
	}
	if !slices.Contains(zen, "hy4-flash-free") || !on["hy4-flash-free"] {
		t.Fatalf("Zen's free models aren't shown ticked beside every model picked: chosen %v", chosen)
	}

	// every one of them unticked
	save(own)
	chosen, on = shown()
	for _, id := range zen {
		if slices.Contains(chosen, id) || on[id] {
			t.Errorf("%s unticked and saved, back ticked: chosen %v", id, chosen)
		}
	}
	p, err := provider.Find("go")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range p.Exposed() {
		if slices.Contains(zen, m.ID) {
			t.Errorf("%s unticked, still served to agents", m.ID)
		}
	}
	for _, id := range own {
		if !on[id] {
			t.Errorf("Go's %s, picked, is off", id)
		}
	}

	// one ticked again
	save(append(slices.Clone(own), "hy4-flash-free"))
	chosen, on = shown()
	if !on["hy4-flash-free"] || !slices.Contains(chosen, "hy4-flash-free") {
		t.Errorf("hy4-flash-free ticked again, not on: chosen %v", chosen)
	}
	for _, id := range zen {
		if id != "hy4-flash-free" && on[id] {
			t.Errorf("%s, left unticked, came back with hy4-flash-free: chosen %v", id, chosen)
		}
	}
}
