package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Provider or namespace prefixes containing image/video keywords (such as
// a Remote magpie upstream provider named "tokenflux") must not misclassify
// chat models as image or video models (#10826).
func TestPrefixKeywordsDoNotMisclassify(t *testing.T) {
	chatPrefixed := []string{
		"tokenflux/GPT_Azure/gpt-6.2-sol",
		"tokenflux/GPT_Astra/gpt-6.3-astra",
		"flux-relay/claude-sonnet-4",
		"banana/gpt-5",
		"image-hub/deepseek-v4",
		"imagine-proxy/qwen-3",
		"dall-e-mirror/gpt-5-mini",
		"seedream-gw/claude-opus-4",
		"sora-proxy/gpt-5",
		"audio-hub/gpt-5",
	}
	for _, id := range chatPrefixed {
		if DrawsID(id) {
			t.Errorf("DrawsID(%q) = true, want false", id)
		}
		if ImagesAPI(id) {
			t.Errorf("ImagesAPI(%q) = true, want false", id)
		}
		if FilmsID(id) {
			t.Errorf("FilmsID(%q) = true, want false", id)
		}
		if !textModel(mdModel{ID: id}) {
			t.Errorf("textModel(%q) = false, want true", id)
		}
	}

	// Prefix containing "video" must not suppress a real image model's bare name.
	if !DrawsID("video-proxy/gpt-image-1") || !ImagesAPI("video-proxy/gpt-image-1") {
		t.Errorf("video-proxy/gpt-image-1 should remain an image model")
	}
	if namesVideo("video-proxy/gpt-image-1") {
		t.Errorf("namesVideo(video-proxy/gpt-image-1) = true, want false")
	}

	// Genuine namespaced image and video models keep their classification.
	for _, id := range []string{
		"black-forest-labs/FLUX.1-schnell",
		"tokenflux/flux-2-pro",
		"xai/grok-imagine-image",
		"alibaba/z-image-turbo",
	} {
		if !DrawsID(id) || !ImagesAPI(id) {
			t.Errorf("%q: DrawsID=%v ImagesAPI=%v, want true/true", id, DrawsID(id), ImagesAPI(id))
		}
	}
	if !FilmsID("openai/sora-2") || !FilmsID("office/openai/sora-2-pro") {
		t.Errorf("namespaced sora models should still match FilmsID")
	}
}

// When fetching from another magpie (X-Magpie-Drawers: 1), trust upstream's
// explicit kind field rather than re-running DrawsID/FilmsID heuristics on
// provider-prefixed IDs (#10826). Duplicate chat + kind:"image" rows (e.g.
// hybrid Google models) still retain Draws: true after Unique.
func TestFetchRemoteMagpieTrustsKind(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[
			{"id":"tokenflux/GPT_Azure/gpt-6.2-sol"},
			{"id":"custom/my-image-chat"},
			{"id":"sora-relay/gpt-6"},
			{"id":"tokenflux/custom-gen","kind":"image"},
			{"id":"sora-relay/clip-1","kind":"video"},
			{"id":"antigravity/gemini-3.1-flash-image"},
			{"id":"antigravity/gemini-3.1-flash-image","kind":"image"}
		]}`)
	}))
	defer srv.Close()

	ms, err := FetchURL(context.Background(), srv.URL+"/v1/models", "", false, map[string]string{"X-Magpie-Drawers": "1"})
	if err != nil {
		t.Fatal(err)
	}
	ms = Unique(ms)
	kind := kindsOf(ms)
	want := map[string]string{
		"tokenflux/GPT_Azure/gpt-6.2-sol":    "chat",
		"custom/my-image-chat":               "chat",
		"sora-relay/gpt-6":                   "chat",
		"tokenflux/custom-gen":               "image",
		"sora-relay/clip-1":                  "video",
		"antigravity/gemini-3.1-flash-image": "image",
	}
	for id, w := range want {
		if kind[id] != w {
			t.Errorf("%s: got %q, want %q", id, kind[id], w)
		}
	}
}
