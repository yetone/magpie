package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// 南京最清纯 on Discord: Qwen (China)'s embedding models couldn't be
// ticked in its editor. Its embedding, rerank and audio models are ticked
// there now, as its image models are: those unticked are saved as
// HiddenAPIModels, kept by a Save that leaves them out and cleared by [],
// on a custom provider and on a preset's (Qwen (China)'s editor saves
// through its preset). Settings › Models › Speech leaves an unticked one
// out of its choices, but the one picked.
func TestAPIModelsHidden(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	models := []catalog.Model{{ID: "qwen3.7-max"}, {ID: "img-a", Draws: true},
		{ID: "qwen3.7-text-embedding-flash", Serves: catalog.ServesEmbedding}, {ID: "qwen3.7-text-embedding", Serves: catalog.ServesEmbedding},
		{ID: "qwen3.7-text-rerank", Serves: catalog.ServesRerank},
		{ID: "qwen3-tts-flash", Serves: catalog.ServesSpeech}, {ID: "qwen3-tts-flash-realtime", Serves: catalog.ServesSpeech}}
	info := func(id string) providerJSON {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		out := providerInfo(*p, nil)
		if !slices.Equal(out.HiddenAPIModels, p.HiddenAPIModels) {
			t.Fatalf("%s: the editor is shown %v, saved %v", id, out.HiddenAPIModels, p.HiddenAPIModels)
		}
		return out
	}

	for _, c := range []struct{ id, base, url string }{
		{"apis", `"id":"apis","name":"APIs","key":"sk-f","chat":"https://apis.example/v1","icon":"generic"`, "https://apis.example/v1"},
		{"qwen-cn", `"id":"qwen-cn","preset":"qwen-cn","key":"sk-q"`, ""},
	} {
		post(`{` + c.base + `,"new":true}`)
		p, err := provider.Find(c.id)
		if err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(c.id, p.Chat, models); err != nil {
			t.Fatal(err)
		}
		got := info(c.id)
		if !slices.Equal(got.EmbedIDs, []string{"qwen3.7-text-embedding-flash", "qwen3.7-text-embedding"}) || !slices.Contains(got.SpeechIDs, "qwen3-tts-flash") || len(got.HiddenAPIModels) != 0 {
			t.Fatalf("%s: embedding %v, speech %v, hidden %v", c.id, got.EmbedIDs, got.SpeechIDs, got.HiddenAPIModels)
		}
		post(`{` + c.base + `,"from":"` + c.id + `","models":[],"headers":{},"hiddenApiModels":["qwen3.7-text-embedding-flash","qwen3-tts-flash"],"hiddenDrawers":["img-a"]}`)
		if got := info(c.id); !slices.Equal(got.HiddenAPIModels, []string{"qwen3.7-text-embedding-flash", "qwen3-tts-flash"}) {
			t.Fatalf("%s: saved %v", c.id, got.HiddenAPIModels)
		}
		post(`{` + c.base + `,"from":"` + c.id + `","models":[],"headers":{}}`)
		if got := info(c.id); !slices.Equal(got.HiddenAPIModels, []string{"qwen3.7-text-embedding-flash", "qwen3-tts-flash"}) {
			t.Fatalf("%s: a Save that left them out changed them: %v", c.id, got.HiddenAPIModels)
		}
		if c.id == "apis" {
			refs := func(picked string) (ids []string) {
				for _, r := range audioRefs(catalog.ServesSpeech, picked) {
					if strings.HasPrefix(r.ID, "apis/") {
						ids = append(ids, r.ID)
					}
				}
				return ids
			}
			if got := refs(""); !slices.Equal(got, []string{"apis/qwen3-tts-flash-realtime"}) {
				t.Fatalf("Speech offers %v", got)
			}
			if got := refs("apis/qwen3-tts-flash"); !slices.Equal(got, []string{"apis/qwen3-tts-flash", "apis/qwen3-tts-flash-realtime"}) {
				t.Fatalf("Speech with the unticked one picked offers %v", got)
			}
		}
		post(`{` + c.base + `,"from":"` + c.id + `","models":[],"headers":{},"hiddenApiModels":[]}`)
		if got := info(c.id); len(got.HiddenAPIModels) != 0 || !slices.Equal(got.HiddenDrawers, []string{"img-a"}) {
			t.Fatalf("%s: [] kept %v, or touched images %v", c.id, got.HiddenAPIModels, got.HiddenDrawers)
		}
	}
}
