package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// An image or video model disabled in Settings › Models is refused by its
// route, so no list to pick from offers it, as none offers a disabled chat,
// embedding or audio model: a routing group's Add a model, a gateway key's
// models and Settings' image and video models still did (found over
// cheez_ai's report on X). The one picked in Settings stays, to show what
// is picked.
func TestDisabledImageAndVideoModelsAreNotOffered(t *testing.T) {
	sandboxHome(t)
	p := provider.Provider{ID: "pix", Name: "Pix", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-5.5"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "gpt-5.5"}, {ID: "gpt-image-2", Draws: true}, {ID: "gpt-image-off", Draws: true},
		{ID: "vid", Films: true}, {ID: "vid-off", Films: true}, {ID: "tts-off", Serves: catalog.ServesSpeech}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	callerKeyRoutes(mux)
	offered := func() (key, group, picks []string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/caller-keys/models", nil))
		var l struct{ Models []keyModelJSON }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &l) != nil {
			t.Fatal(w.Code, w.Body)
		}
		for _, m := range l.Models {
			key = append(key, m.ID)
		}
		for _, m := range groupsState().Drawers {
			group = append(group, m.ID)
		}
		st := settingsState()
		for _, m := range append(st.ImageGenModels, st.VideoGenModels...) {
			picks = append(picks, m.ID)
		}
		return key, group, picks
	}
	key, group, picks := offered()
	for _, id := range []string{"pix/gpt-image-2", "pix/gpt-image-off", "pix/vid", "pix/vid-off", "pix/tts-off"} {
		if !slices.Contains(key, id) {
			t.Fatalf("enabled, a key isn't offered %s: %v", id, key)
		}
	}
	if !slices.Contains(group, "pix/gpt-image-off") {
		t.Fatalf("enabled, a group isn't offered gpt-image-off: %v", group)
	}
	if !slices.Contains(picks, "pix/gpt-image-off") || !slices.Contains(picks, "pix/vid-off") {
		t.Fatalf("enabled, Settings doesn't offer the image and video models: %v", picks)
	}
	if err := provider.SetDisabledModels([]string{"pix/*-off"}); err != nil {
		t.Fatal(err)
	}
	key, group, picks = offered()
	for _, id := range []string{"pix/gpt-image-off", "pix/vid-off", "pix/tts-off"} {
		if slices.Contains(key, id) {
			t.Errorf("disabled, a key is still offered %s", id)
		}
	}
	if slices.Contains(group, "pix/gpt-image-off") {
		t.Error("disabled, a group is still offered gpt-image-off")
	}
	for _, id := range []string{"pix/gpt-image-off", "pix/vid-off"} {
		if slices.Contains(picks, id) {
			t.Errorf("disabled, Settings still offers %s", id)
		}
	}
	if !slices.Contains(key, "pix/gpt-image-2") || !slices.Contains(key, "pix/vid") || !slices.Contains(group, "pix/gpt-image-2") ||
		!slices.Contains(picks, "pix/gpt-image-2") || !slices.Contains(picks, "pix/vid") {
		t.Errorf("the others: a key is offered %v, a group %v, Settings %v", key, group, picks)
	}
	st := settings.Load()
	st.ImageGen, st.VideoGen = "pix/gpt-image-off", "pix/vid-off"
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if _, _, picks = offered(); !slices.Contains(picks, "pix/gpt-image-off") || !slices.Contains(picks, "pix/vid-off") {
		t.Errorf("picked, then disabled: Settings doesn't show the pick: %v", picks)
	}
}
