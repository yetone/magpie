package gateway

import (
	"encoding/base64"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// mediaV2 is models.dev's v2 prices of four media models as it gave them
// on 12-13: whisper-1 by the minute of audio, tts-1 by the million
// characters, grok-imagine-image by the image and grok-imagine-video by
// the second, at 720p apart.
const mediaV2 = `{
 "openai": {"id": "openai", "name": "OpenAI", "models": {
  "whisper-1": {"id": "whisper-1", "type": "transcription", "canonical_id": "openai/whisper-1", "cost": {"audio": {"input": {"price": 0.006, "unit": "minute"}}}},
  "tts-1": {"id": "tts-1", "type": "speech", "canonical_id": "openai/tts-1", "cost": {"text": {"input": {"price": 15, "unit": "character"}}}}}},
 "xai": {"id": "xai", "name": "xAI", "models": {
  "grok-imagine-image": {"id": "grok-imagine-image", "type": "image", "canonical_id": "xai/grok-imagine-image", "cost": {"image": {"input": {"price": 0.002, "unit": "image"}, "output": {"price": 0.02, "unit": "image"}}}},
  "grok-imagine-video": {"id": "grok-imagine-video", "type": "video", "canonical_id": "xai/grok-imagine-video", "cost": {"image": {"input": {"price": 0.002, "unit": "image"}}, "video": {"input": {"price": 0.01, "unit": "second"}, "output": {"price": 0.05, "unit": "second", "overrides": [{"price": 0.07, "when": {"resolution": {"equals": "720p"}}}]}}}}}}
}`

// studio is a vendor of OpenAI's media APIs: two images drawn with no
// usage said, whisper's answer with the audio's length, speech as audio.
func studio(t *testing.T) *Server {
	t.Helper()
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		switch r.URL.Path {
		case "/v1/images/generations":
			b64 := base64.StdEncoding.EncodeToString(pngBytes)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"created":1,"data":[{"b64_json":"`+b64+`"},{"b64_json":"`+b64+`"}]}`)
		case "/v1/audio/transcriptions":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"text":"Hello from the magpie.","usage":{"type":"duration","seconds":90}}`)
		case "/v1/audio/speech":
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Write([]byte("ID3\x04\x00 fake mp3"))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "studio", Name: "Studio", Chat: up.URL + "/v1", Key: "key", Models: []string{"grok-imagine-image", "whisper-1", "tts-1", "painter-x"}}); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(catalog.V2Path()), 0o755)
	if err := os.WriteFile(catalog.V2Path(), []byte(mediaV2), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	return New()
}

// tmr11235 on X: calls to transcription and image models were counted at
// no cost in Usage. Each is costed as it is recorded, by what it made or
// heard, at its model's price (here its maker's, by canonical_id): two
// images, 90 seconds of audio, 1000 characters read aloud. A model no
// catalog prices has no cost of its own, and is told unpriced in Usage.
func TestMediaCallsCostWhatTheyMade(t *testing.T) {
	s := studio(t)
	post := func(path, ctype string, body []byte) {
		t.Helper()
		if code, _, got := postAudio(t, s, path, ctype, body); code != 200 {
			t.Fatalf("%s: %d %s", path, code, got)
		}
	}
	post("/v1/images/generations", "application/json", []byte(`{"model":"studio/grok-imagine-image","prompt":"a magpie","n":2}`))
	post("/v1/images/generations", "application/json", []byte(`{"model":"studio/painter-x","prompt":"a magpie","n":2}`))
	form, ctype := audioFormBody(t, "model", "studio/whisper-1")
	post("/v1/audio/transcriptions", ctype, form)
	post("/v1/audio/speech", "application/json", []byte(`{"model":"studio/tts-1","voice":"alloy","input":"`+strings.Repeat("鹊", 1000)+`"}`))

	images := usageRows(t, "generate_content", 2)
	heard := usageRows(t, "transcriptions", 1)
	spoken := usageRows(t, "speech", 1)
	if len(images) != 2 || len(heard) != 1 || len(spoken) != 1 {
		t.Fatalf("usage rows: %d images, %d transcriptions, %d speech", len(images), len(heard), len(spoken))
	}
	for _, c := range []struct {
		rec  usage.Record
		want float64
	}{{images[0], 0.04}, {heard[0], 0.009}, {spoken[0], 0.015}} {
		if c.rec.OwnCost == nil || math.Abs(*c.rec.OwnCost-c.want) > 1e-9 {
			t.Errorf("%s %s: own cost %v, want %v", c.rec.Operation, c.rec.Model, c.rec.OwnCost, c.want)
		}
	}
	if images[1].Model != "painter-x" || images[1].OwnCost != nil {
		t.Errorf("an image of a model no catalog prices: %+v", images[1])
	}

	// in Usage: three priced at what they made, the fourth unpriced, not 0
	sum := usage.QueryPage(usage.All, usage.Filter{}, 0, 50)
	if sum.Sum.Unpriced != 1 || math.Abs(sum.Sum.Cost-0.064) > 1e-9 {
		t.Errorf("Usage counts $%v and %d unpriced, want $0.064 and 1", sum.Sum.Cost, sum.Sum.Unpriced)
	}
}

// How long an audio ran is the reply's word. Seconds no audio has cost
// nothing that can be told: the call is unpriced, and Usage still answers.
func TestTranscriptionOfNoLength(t *testing.T) {
	studio(t)
	p, err := provider.Find("studio")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		seconds string
		priced  bool
	}{{"90", true}, {"1e308", false}} {
		a := &audioForm{}
		use := a.mediaUse([]byte(`{"text":"hi","usage":{"type":"duration","seconds":`+c.seconds+`}}`), 0, 0)
		cost := mediaCost(*p, "whisper-1", time.Time{}, use)
		if (cost != nil) != c.priced {
			t.Errorf("%s seconds: cost %v, want priced: %v", c.seconds, cost, c.priced)
		}
	}
}

// A video is costed as it is started: by the seconds asked, at the
// resolution its size names, and the images it starts from.
func TestFilmUse(t *testing.T) {
	fresh(t)
	os.MkdirAll(filepath.Dir(catalog.V2Path()), 0o755)
	if err := os.WriteFile(catalog.V2Path(), []byte(mediaV2), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	mp, ok := catalog.MediaPricedBy([]string{"xai"}, "grok-imagine-video")
	if !ok {
		t.Fatal("grok-imagine-video unpriced")
	}
	for _, c := range []struct {
		f    filming
		want float64
		ok   bool
	}{
		{filming{Seconds: "6"}, 0.3, true},
		{filming{Seconds: "6", Size: "1280x720", Start: &picture{}}, 0.002 + 0.42, true},
		{filming{Seconds: "6", Size: "720p"}, 0.42, true},
		// the vendor picks the length: unknown
		{filming{}, 0, false},
	} {
		got, ok := mp.Cost(filmUse("grok-imagine-video", c.f))
		if ok != c.ok || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%+v costs %v (%v), want %v (%v)", c.f, got, ok, c.want, c.ok)
		}
	}
}
