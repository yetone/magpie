package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A model listed for Bedrock after its preset's says so ("found"), as the
// editor can't tell it from the ones served with none picked: it drew the
// found ones as served where the preset's Claude have no Messages address
// (#11158).
func TestBedrockFoundIsSaid(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	const grok = "global.xai.grok-4.7"
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"amazon-bedrock":{"models":{"`+grok+`":{"id":"`+grok+`","name":"Grok 4.7","release_date":"2026-11-20","limit":{"context":400000,"output":64000}}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	p, err := provider.FromPreset("bedrock")
	if err != nil {
		t.Fatal(err)
	}
	// nothing here asks AWS; were it asked, this proxy is no one's
	p.Key, p.Proxy, p.Anthropic = "ABSK-test", "http://127.0.0.1:1", ""
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
	var got struct {
		Providers []struct {
			ID     string      `json:"id"`
			Models []modelJSON `json:"models"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	served, found, claude := 0, 0, 0
	for _, x := range got.Providers {
		if x.ID != p.ID {
			continue
		}
		for _, m := range x.Models {
			if m.Found != (m.ID == grok) {
				t.Errorf("%s: found %v", m.ID, m.Found)
			}
			// what the editor draws as served is what is
			if m.On != (!m.NoAPI && !m.Found) {
				t.Errorf("%s: served %v, no API %v, found %v", m.ID, m.On, m.NoAPI, m.Found)
			}
			if m.On {
				served++
			}
			if m.Found {
				found++
			}
			if m.NoAPI {
				claude++
			}
		}
	}
	if served == 0 || found != 1 || claude == 0 {
		t.Errorf("%d served, %d found, %d with no address", served, found, claude)
	}
}
