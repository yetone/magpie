package gui

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// SeraphHsing and tmr11235 on X: the Gateway page listed the chat models
// alone, and an embedding model's route was only in a tooltip in its
// provider's editor. /api/providers' gateway.media lists every model of
// another kind by kind with its route, the ones /v1/models?kind= lists
// for a caller held to nothing, so the page offers none the gateway
// doesn't serve: an unticked one, one disabled in Settings › Models, one
// of a provider switched off, Select none's audio and an embedding model
// whose keys are held to an API without /embeddings are left out. An
// OpenAI key's Decisions models are a kind too (new_niu_ma on X: gpt-6-luna
// ticked on one was found nowhere on the page), Select none's as well.
func TestGatewayMediaIsWhatTheGatewayLists(t *testing.T) {
	sandboxHome(t)
	ms := []catalog.Model{{ID: "text"},
		{ID: "img-a", Name: "Image A", Draws: true}, {ID: "img-hidden", Draws: true}, {ID: "img-off", Draws: true},
		{ID: "vid-a", Films: true}, {ID: "vid-hidden", Films: true}, {ID: "vid-off", Films: true},
		{ID: "emb-a", Serves: catalog.ServesEmbedding}, {ID: "emb-hidden", Serves: catalog.ServesEmbedding}, {ID: "emb-off", Serves: catalog.ServesEmbedding},
		{ID: "rr-a", Serves: catalog.ServesRerank},
		{ID: "stt-a", Serves: catalog.ServesTranscription}, {ID: "stt-off", Serves: catalog.ServesTranscription},
		{ID: "tts-a", Serves: catalog.ServesSpeech}, {ID: "tts-hidden", Serves: catalog.ServesSpeech}}
	for _, p := range []provider.Provider{
		{ID: "apis", Name: "APIs", Chat: "https://apis.example/v1", Key: "k", Models: []string{"text"},
			HiddenDrawers: []string{"img-hidden"}, HiddenVideomakers: []string{"vid-hidden"}, HiddenAPIModels: []string{"emb-hidden", "tts-hidden", "dec-hidden"},
			Decisions: "https://dec.example/v1", DecisionIDs: []string{"dec-hidden", "dec-off"}},
		{ID: "gone", Name: "Gone", Chat: "https://gone.example/v1", Key: "k", Models: []string{"text"}, Off: true, Decisions: "https://dec.example/v1"},
		{ID: "luna", Name: "OpenAI Decisions API", Chat: "https://api.openai.com/v1", Key: "k", NoModels: true},
		{ID: "none", Name: "None", Chat: "https://none.example/v1", Key: "k", NoModels: true},
		// its one key held to Gemini's API, which has no /embeddings (#9957)
		{ID: "gem", Name: "Gem", Chat: "https://gem.example/v1", Key: "k", KeyProtocol: provider.Gemini, Models: []string{"text"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(p.ID, p.Chat, ms); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SetDisabledModels([]string{"apis/img-off", "apis/vid-off", "apis/emb-off", "apis/stt-off", "apis/dec-off"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.SetDisabledModels(nil) })

	h := gateway.New().Handler()
	want := map[string][]string{}
	for kind := range gateway.MediaPaths {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/v1/models?kind="+kind, nil))
		var l struct{ Data []struct{ ID string } }
		if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || w.Code != 200 {
			t.Fatalf("?kind=%s: %d %s", kind, w.Code, w.Body)
		}
		for _, m := range l.Data {
			want[kind] = append(want[kind], m.ID)
		}
	}
	got := map[string][]string{}
	for _, m := range providersState().Gateway.Media {
		if m.Path != gateway.MediaPaths[m.Kind] || m.Provider != strings.Split(m.ID, "/")[0] {
			t.Errorf("%s: %+v", m.ID, m)
		}
		if m.ID == "apis/img-a" && m.Name != "Image A" {
			t.Errorf("img-a is named %q", m.Name)
		}
		got[m.Kind] = append(got[m.Kind], m.ID)
	}
	for kind := range gateway.MediaPaths {
		slices.Sort(want[kind])
		slices.Sort(got[kind])
		if !slices.Equal(got[kind], want[kind]) {
			t.Errorf("%s: the page lists %v, /v1/models?kind=%s %v", kind, got[kind], kind, want[kind])
		}
	}
	// what the gateway serves of APIs': one of each kind, the rest
	// unticked or disabled; Select none's provider serves no audio
	for kind, id := range map[string]string{"image": "apis/img-a", "video": "apis/vid-a", "embedding": "apis/emb-a",
		"rerank": "apis/rr-a", "transcription": "apis/stt-a", "speech": "apis/tts-a", "decision": "apis/gpt-6-luna"} {
		var apis []string
		for _, g := range got[kind] {
			if strings.HasPrefix(g, "apis/") {
				apis = append(apis, g)
			}
			if strings.HasPrefix(g, "gone/") || strings.HasPrefix(g, "none/") && (kind == "transcription" || kind == "speech") || g == "gem/emb-a" {
				t.Errorf("%s: the page lists %s", kind, g)
			}
		}
		if !slices.Equal(apis, []string{id}) {
			t.Errorf("%s: the page lists %v of APIs', want %s", kind, apis, id)
		}
	}
	if !slices.Contains(got["decision"], "luna/gpt-6-luna") {
		t.Errorf("a key kept for Decisions, nothing ticked to chat with: %v", got["decision"])
	}
}
