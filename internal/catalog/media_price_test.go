package catalog

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// models.dev's v2 media models as it served them on 12-13, cut to the
// ones below: OpenAI's whisper-1, tts-1, gpt-4o-transcribe,
// gpt-4o-mini-tts and gpt-image-2, xAI's grok-imagine-image and -video,
// Groq's whisper-large-v3 (OpenAI's by canonical_id), MiniMax's image-01
// and speech-02-hd, Z.ai's cogview-4, NVIDIA's free qwen-image, two of
// Cloudflare's (one by the resolution, one by the megapixel), Alibaba's
// wan2.7-videoedit (720P) and Google's gemini-2.5-flash-image.
const mediaV2_12_13 = "testdata/models.dev-v2-2026-12-13-media.json"

func useMediaV2(t *testing.T) {
	t.Helper()
	useCatalogs(t, embeddingsV1_11_23, "")
	b, err := os.ReadFile(mediaV2_12_13)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(V2Path(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	Reset()
}

func use(resolution string, parts ...any) MediaUse {
	u := MediaUse{Resolution: resolution}
	for i := 0; i+1 < len(parts); i += 2 {
		u.Set(parts[i].(string), float64(parts[i+1].(int)))
	}
	return u
}

// tmr11235 on X: a transcription or an image's call was counted at no
// cost in Usage. Each media model models.dev's v2 prices is costed by
// what the call made or heard, in the unit its price is given in, at the
// resolution it was asked at; one priced by a part the call doesn't
// count (a megapixel), or not counted, is unknown, never 0.
func TestMediaPricedByTheirUnits(t *testing.T) {
	useMediaV2(t)
	for _, c := range []struct {
		providers []string
		id        string
		use       MediaUse
		want      float64
		ok        bool
	}{
		// $0.006 a minute: 90 seconds
		{[]string{"openai"}, "whisper-1", use("", "audio.input:second", 90), 0.009, true},
		// no length counted: unknown
		{[]string{"openai"}, "whisper-1", use(""), 0, false},
		// Groq's own price, then OpenAI's for a host that has none
		{[]string{"groq"}, "whisper-large-v3", use("", "audio.input:second", 60), 0.00185, true},
		{[]string{"acme"}, "openai/whisper-1", use("", "audio.input:second", 60), 0.006, true},
		// $15 a million characters
		{[]string{"openai"}, "tts-1", use("", "text.input:character", 1000), 0.015, true},
		{[]string{"minimax"}, "speech-02-hd", use("", "text.input:character", 1000), 0.1, true},
		// tokens: text in at 0.6, audio out at 12
		{[]string{"openai"}, "gpt-4o-mini-tts", use("", "text.input", 1000, "audio.output", 10000), 0.0006 + 0.12, true},
		{[]string{"openai"}, "gpt-4o-transcribe", use("", "text.input", 0, "audio.input", 1000, "text.output", 100), 0.0025 + 0.001, true},
		// gpt-image-2's text and image tokens
		{[]string{"openai"}, "gpt-image-2", use("", "text.input", 100, "image.input", 0, "image.output", 1000), 0.0005 + 0.03, true},
		// by the image
		{[]string{"xai"}, "grok-imagine-image", use("", "image.input:image", 0, "image.output:image", 2), 0.04, true},
		{[]string{"xai"}, "grok-imagine-image", use("", "image.input:image", 1, "image.output:image", 1), 0.022, true},
		{[]string{"minimax"}, "image-01", use("", "image.output:image", 3), 0.0105, true},
		{[]string{"zai"}, "cogview-4-250304", use("", "image.output:image", 1), 0.01, true},
		// by the second, at the resolution asked
		{[]string{"xai"}, "grok-imagine-video", use("", "image.input:image", 0, "video.input:second", 0, "video.output:second", 6), 0.3, true},
		{[]string{"xai"}, "grok-imagine-video", use("720p", "image.input:image", 1, "video.input:second", 0, "video.output:second", 6), 0.002 + 0.42, true},
		{[]string{"alibaba-cn"}, "wan2.7-videoedit", use("720p", "video.input:second", 5, "video.output:second", 5), 0.0897 * 10, true},
		{[]string{"cloudflare-ai-gateway"}, "alibaba/qwen-image-3.0-pro", use("2K", "image.output:image", 1), 0.07, true},
		// free at its host, whatever it drew
		{[]string{"nvidia"}, "qwen/qwen-image", use(""), 0, true},
		// by the megapixel, which no call counts
		{[]string{"cloudflare-ai-gateway"}, "black-forest-labs/flux-2-flex", use("", "image.output:image", 1), 0, false},
	} {
		p, ok := MediaPricedBy(c.providers, c.id)
		if !ok {
			t.Errorf("%v %s: no media price", c.providers, c.id)
			continue
		}
		got, ok := p.Cost(c.use)
		if ok != c.ok || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%v %s %+v costs %v (%v), want %v (%v)", c.providers, c.id, c.use, got, ok, c.want, c.ok)
		}
	}
	if _, ok := MediaPricedBy([]string{"openai"}, "text-embedding-3-small"); ok {
		t.Error("an embedding model was priced as a media one")
	}
	if _, ok := MediaPricedBy([]string{"openai"}, "dall-e-3"); ok {
		t.Error("a model models.dev doesn't price was priced")
	}
	// and none is listed as a model to chat with
	for _, pid := range []string{"openai", "xai", "minimax"} {
		for _, m := range Provider(pid) {
			if m.ID == "whisper-1" || m.ID == "tts-1" || strings.HasPrefix(m.ID, "grok-imagine") || m.ID == "image-01" {
				t.Errorf("%s: media model %s listed as a chat model", pid, m.ID)
			}
		}
	}
}

// What a media model is chiefly billed by, which is what Cheapest first
// compares: an image by the image or its tokens, a video by the second, a
// transcription by the audio heard, speech by the characters read, not by
// the text of a prompt priced beside them.
func TestMediaChiefPart(t *testing.T) {
	useMediaV2(t)
	for _, c := range []struct {
		provider, id, part string
		price              float64
	}{
		{"openai", "whisper-1", "audio.input:second", 0.0001},
		{"openai", "gpt-4o-transcribe", "audio.input", 2.5},
		{"openai", "tts-1", "text.input:character", 15},
		{"openai", "gpt-4o-mini-tts", "audio.output", 12},
		{"openai", "gpt-image-2", "image.output", 30},
		{"xai", "grok-imagine-image", "image.output:image", 0.02},
		{"xai", "grok-imagine-video", "video.output:second", 0.05},
		{"cloudflare-ai-gateway", "black-forest-labs/flux-2-flex", "image.output:megapixel", 0.05},
	} {
		p, ok := MediaPricedBy([]string{c.provider}, c.id)
		if !ok {
			t.Errorf("%s %s: no media price", c.provider, c.id)
			continue
		}
		if part, price, ok := p.Chief(); !ok || part != c.part || math.Abs(price-c.price) > 1e-9 {
			t.Errorf("%s %s is billed by %q at %v (%v), want %q at %v", c.provider, c.id, part, price, ok, c.part, c.price)
		}
	}
}

// Sync asks v2 for the media models too, and a v2 file kept before magpie
// read them is fetched again at once, not a day later.
func TestV2MediaKindsFetched(t *testing.T) {
	useCatalogs(t, "", "")
	media, err := os.ReadFile(mediaV2_12_13)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api.json":
			b, _ := os.ReadFile(embeddingsV1_11_23)
			w.Write(b)
		case "/experimental/v2.0/api.json":
			kinds = strings.Split(r.URL.Query().Get("type"), ",")
			w.Write(media)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	was := modelsDevURL
	modelsDevURL = srv.URL + "/api.json"
	t.Cleanup(func() { modelsDevURL = was; labsTried.Store(false); v2Tried.Store(false) })

	// a v2 file of embedding models alone, as magpie kept before
	b, err := os.ReadFile(embeddingsV2_11_23)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(CachePath()), 0o755)
	if err := os.WriteFile(CachePath(), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(V2Path(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	v2Tried.Store(false)
	if !v2Missing() {
		t.Fatal("a v2 file without the media models isn't fetched again")
	}
	if err := Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"embedding", "decision", "image", "video", "transcription", "speech"} {
		if !slices.Contains(kinds, k) {
			t.Errorf("v2 asked for %v, not %s", kinds, k)
		}
	}
	v2Tried.Store(false)
	if v2Missing() {
		t.Error("a v2 file with the media models is fetched again")
	}
	if _, ok := MediaPricedBy([]string{"openai"}, "whisper-1"); !ok {
		t.Error("whisper-1 unpriced after a Sync")
	}
}
