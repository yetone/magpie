package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestDrawerObjectsAdvertiseImageOutputModalities(t *testing.T) {
	fresh(t)
	drawingRelay(t, "drawers", "image")

	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set(provider.DrawersHeader, "1")
	res := httptest.NewRecorder()
	New().Handler().ServeHTTP(res, req)
	var list struct {
		Data []struct {
			ID               string   `json:"id"`
			OutputModalities []string `json:"output_modalities"`
		}
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	for _, model := range list.Data {
		if model.ID != "drawers/image" {
			continue
		}
		if !slices.Equal(model.OutputModalities, []string{"image"}) {
			t.Fatalf("output_modalities = %#v, want [image]", model.OutputModalities)
		}
		return
	}
	t.Fatal("drawer model was not listed")
}

// #3057: a client that tells a runner from a chat model by the standard
// output_modalities finds Grok's image and video models in a
// ?kind=image,video list, each naming only what it makes.
func TestMediaRowsOutputModalities(t *testing.T) {
	grokSignedIn(t)
	newGrokMedia(t)
	res := httptest.NewRecorder()
	New().Handler().ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/v1/models?kind=image,video", nil))
	var list struct {
		Data []struct {
			ID               string   `json:"id"`
			OutputModalities []string `json:"output_modalities"`
		}
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatalf("%v: %s", err, res.Body)
	}
	want := map[string][]string{"grok/grok-imagine-image": {"image"}, "grok/grok-imagine-video": {"video"}}
	for _, m := range list.Data {
		if w, ok := want[m.ID]; ok {
			if !slices.Equal(m.OutputModalities, w) {
				t.Errorf("%s output_modalities = %#v, want %v", m.ID, m.OutputModalities, w)
			}
			delete(want, m.ID)
		}
	}
	if len(want) != 0 {
		t.Fatalf("not listed: %v in %s", want, res.Body)
	}
}
