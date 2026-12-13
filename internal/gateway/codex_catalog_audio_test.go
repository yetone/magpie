package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// The catalog a Codex reads from the gateway says a model takes audio when
// its source lists it (models.dev's gpt-6.3-astra: text, image, audio,
// pdf) and the Codex asking knows the word by the version it asks as
// (codexcat.AudioFrom); never pdf, which fails Codex's whole config
// ("unknown variant `pdf`" in Codex 0.177.3, 慕慕珍珍 on Discord).
func TestCodexCatalogSaysAudioToACodexThatKnowsIt(t *testing.T) {
	fresh(t)
	const base = "http://127.0.0.1:9/v1"
	if err := provider.Save(provider.Provider{ID: "vox", Name: "Vox", Key: "k", Chat: base, Models: []string{"astra-6.3"}}); err != nil {
		t.Fatal(err)
	}
	// Images as models.dev's reading sets it from the "image" kind, so
	// image is the model's own here, not the gateway's describer
	if err := catalog.SaveLive("vox", base, []catalog.Model{
		{ID: "astra-6.3", Images: true, InputModalities: []string{"text", "image", "audio", "pdf"}, OutputModalities: []string{"text"}},
	}); err != nil {
		t.Fatal(err)
	}
	type entry struct {
		Slug       string   `json:"slug"`
		Modalities []string `json:"input_modalities"`
	}
	for v, want := range map[string][]string{
		"0.177.3": {"text", "image", "audio"},
		"0.145.0": {"text", "image", "audio"},
		"0.144.6": {"text", "image"},
		"":        {"text", "image"},
	} {
		w := httptest.NewRecorder()
		New().Handler().ServeHTTP(w, httptest.NewRequest("GET", CodexCatalogPath+"?client_version="+v, nil))
		var list struct {
			Models []entry `json:"models"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != 200 {
			t.Fatalf("%q: %d %v", v, w.Code, err)
		}
		i := slices.IndexFunc(list.Models, func(m entry) bool { return m.Slug == "vox/astra-6.3" })
		if i < 0 {
			t.Fatalf("%q: no vox/astra-6.3 in %d models", v, len(list.Models))
		}
		if got := list.Models[i].Modalities; !slices.Equal(got, want) {
			t.Errorf("Codex %q: input_modalities %q, want %q", v, got, want)
		}
	}
}
