package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// A model list's supports_images flag (WorkBuddy2API Panel's, nukewarrior,
// #8835) survives the saved model list and reaches the gateway and both
// Codex catalogs, with the user's own image setting first.
func TestListedImageFlagReachesCatalogs(t *testing.T) {
	syncHome(t)
	oldDescribed := provider.Described
	provider.Described = nil
	t.Cleanup(func() { provider.Described = oldDescribed })
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"fixture":{"models":{
	  "gpt-6-sol":{"id":"gpt-6-sol","modalities":{"input":["text","image"]}}
	}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"object":"list","data":[
		  {"id":"cn:deepseek-v4-pro","object":"model","supports_images":true},
		  {"id":"gpt-6-sol","supports_images":false},
		  {"id":"empty-input","input_modalities":[],"supports_images":true},
		  {"id":"malformed","supports_images":"true"},
		  {"id":"healthy-neighbor","supports_images":true}
		]}`))
	}))
	defer srv.Close()
	p := provider.Provider{ID: "panel", Name: "Panel", Catalog: "fixture", Chat: srv.URL + "/v1", Key: "fixture-key",
		Models: []string{"cn:deepseek-v4-pro", "gpt-6-sol", "empty-input", "malformed", "healthy-neighbor"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	filememo.DropKind("live models")
	live, _, ok := catalog.Live(p.ID)
	if !ok || len(live) != 5 {
		t.Fatalf("saved list lost models: %+v", live)
	}
	for _, m := range live {
		if m.ID == "malformed" {
			if m.ImageInput != nil {
				t.Errorf("malformed image flag became known: %+v", m)
			}
			continue
		}
		want := m.ID == "cn:deepseek-v4-pro" || m.ID == "healthy-neighbor"
		if m.ImageInput == nil || *m.ImageInput != want || m.Images != want {
			t.Errorf("saved %s image input = %v, Images = %v; want %v", m.ID, m.ImageInput, m.Images, want)
		}
	}
	check := func(overridden bool) {
		t.Helper()
		want := map[string]bool{"panel/cn:deepseek-v4-pro": !overridden, "panel/gpt-6-sol": overridden,
			"panel/empty-input": false, "panel/malformed": false, "panel/healthy-neighbor": true}
		r := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		r.Header.Set("Authorization", "Bearer "+gateway.TokenFor("codex"))
		w := httptest.NewRecorder()
		gateway.New().Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("/v1/models: %d %s", w.Code, w.Body)
		}
		var plain struct {
			Data []struct {
				ID         string                   `json:"id"`
				Modalities struct{ Input []string } `json:"modalities"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &plain); err != nil {
			t.Fatal(err)
		}
		seen := 0
		for _, m := range plain.Data {
			if image, ok := want[m.ID]; ok {
				seen++
				if slices.Contains(m.Modalities.Input, "image") != image {
					t.Errorf("gateway %s input = %v, want images=%v", m.ID, m.Modalities.Input, image)
				}
			}
		}
		if seen != len(want) {
			t.Errorf("gateway kept %d reported models, want %d", seen, len(want))
		}
		for _, path := range []struct {
			name   string
			models []catalog.Model
		}{{"agent", magpieModels("codex")}, {"provider", provider.CodexListed()}} {
			var got struct {
				Models []struct {
					Slug  string   `json:"slug"`
					Input []string `json:"input_modalities"`
				} `json:"models"`
			}
			if err := json.Unmarshal(codexcat.Catalog(path.models), &got); err != nil {
				t.Fatal(err)
			}
			seen := 0
			for _, m := range got.Models {
				if image, ok := want[m.Slug]; ok {
					seen++
					if slices.Contains(m.Input, "image") != image {
						t.Errorf("%s Codex %s input = %v, want images=%v", path.name, m.Slug, m.Input, image)
					}
				}
			}
			if seen != len(want) {
				t.Errorf("%s Codex kept %d reported models, want %d", path.name, seen, len(want))
			}
		}
	}
	check(false)
	for id, image := range map[string]bool{"panel/cn:deepseek-v4-pro": false, "panel/gpt-6-sol": true} {
		if err := provider.SetModelImage(id, &image); err != nil {
			t.Fatal(err)
		}
	}
	check(true)
}
