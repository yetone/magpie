package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// ati121 on GitHub (#10932, 7up6666 on X): two providers' 15 image models
// filled the key's model picker while 2 were ticked in their editors. The
// models list still offers every one (a key may be given an unticked model,
// and calling it by id works), but marks those the user unticked under
// their provider, image, video, embedding, rerank and audio alike, so the
// picker can fold them away. A model ticked under one of its kinds is
// ticked; a chat model is never marked.
func TestCallerKeyModelsMarkUnticked(t *testing.T) {
	sandboxHome(t)
	p := provider.Provider{ID: "pix", Name: "Pix", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-5.5"},
		HiddenDrawers:     []string{"gpt-image-1", "both"},
		HiddenVideomakers: []string{"vid-old"},
		HiddenAPIModels:   []string{"emb-old", "rr-old", "tts-old"}}
	live := []catalog.Model{{ID: "gpt-5.5"}, {ID: "gpt-image-2", Draws: true}, {ID: "gpt-image-1", Draws: true},
		{ID: "vid-new", Films: true}, {ID: "vid-old", Films: true},
		{ID: "both", Draws: true, Films: true},
		{ID: "emb-new", Serves: catalog.ServesEmbedding}, {ID: "emb-old", Serves: catalog.ServesEmbedding},
		{ID: "rr-old", Serves: catalog.ServesRerank}, {ID: "tts-old", Serves: catalog.ServesSpeech}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, live); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	callerKeyRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/caller-keys/models", nil))
	var l struct{ Models []keyModelJSON }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &l) != nil {
		t.Fatal(w.Code, w.Body)
	}
	got := map[string]bool{}
	for _, m := range l.Models {
		if _, dup := got[m.ID]; dup {
			t.Fatalf("%s listed twice", m.ID)
		}
		got[m.ID] = m.Unticked
	}
	for id, unticked := range map[string]bool{
		"pix/gpt-5.5": false, "pix/gpt-image-2": false, "pix/gpt-image-1": true,
		"pix/vid-new": false, "pix/vid-old": true, "pix/both": false,
		"pix/emb-new": false, "pix/emb-old": true, "pix/rr-old": true, "pix/tts-old": true,
	} {
		was, ok := got[id]
		if !ok {
			t.Fatalf("%s not offered: %v", id, got)
		}
		if was != unticked {
			t.Errorf("%s unticked = %v, want %v", id, was, unticked)
		}
	}
	if !strings.Contains(w.Body.String(), `"unticked":true`) {
		t.Fatalf("no unticked flag in the JSON: %s", w.Body)
	}
}
