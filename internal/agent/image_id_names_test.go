package agent

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// #8645 (imty42): with Model IDs as names on, omp's models.yml named the
// chat models by their ids but its image models still "GPT Image ·
// ChatGPT". Every agent magpie writes image models into names them as its
// chat models: omp's models.yml, Pi's extension and Alma's provider, by
// the id under Model IDs as names, by the name the user gave one, and as
// before with the switch off.
func TestImageModelsFollowModelIDsAsNames(t *testing.T) {
	home := piExtensionHome(t)
	const img = "art/gpt-image-2"
	names := func() (inOmp, inPi, inAlma string) {
		t.Helper()
		for _, m := range ompProviderAt("http://127.0.0.1:3425", "18.15.0").Models {
			if m.ID == img {
				inOmp = m.Name
			}
		}
		p := pi(home)
		if err := p.Field("model").Set(magpieID + "/mixed/deepseek-v4.1-flash"); err != nil {
			t.Fatal(err)
		}
		if m, ok := hasModel(readPiExtension(t, piExtensionPath(p.Dir)).Images, img); ok {
			inPi = m.Name
		}
		_, known := almaModels()
		for _, k := range known {
			if k["id"] == img {
				inAlma, _ = k["name"].(string)
			}
		}
		return
	}
	check := func(when, want string) {
		t.Helper()
		if o, p, a := names(); o != want || p != want || a != want {
			t.Errorf("%s: omp %q, pi %q, alma %q, want %q", when, o, p, a, want)
		}
	}
	check("on", "GPT Image 2 · Art")
	if err := provider.SetSuffixMode(provider.SuffixID); err != nil {
		t.Fatal(err)
	}
	check("Model IDs as names", img)
	// an image model is named in Settings' file (it is no chat model of
	// its provider's list, which SetModelName checks)
	if err := settings.Edit(func(s *settings.Settings) error {
		s.ModelNames = map[string]string{img: "Painter"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check("named by the user", "Painter")
}
