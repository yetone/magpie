package catalog

import (
	"math"
	"os"
	"testing"
)

// models.dev's v2 prices of three video models as it served them on 12-30:
// Kling 3.0 (dearer with its sound, but for 4K), Google's Veo 3.1 on
// Vertex (cheaper without) and Alibaba's wan2.6-i2v-flash (priced by the
// resolution and the sound together).
const soundV2 = `{
 "klingai": {"id": "klingai", "name": "Kling", "models": {"kling-3.0": {"id": "kling-3.0", "name": "Kling VIDEO 3.0", "type": "video", "canonical_id": "kuaishou/kling-v3.0-pro",
  "cost": {"video": {"output": {"unit": "second", "price": 0.084, "overrides": [{"when": {"resolution": {"equals": "1080p"}}, "price": 0.112}, {"when": {"generate_audio": {"equals": true}}, "price": 0.126}, {"when": {"resolution": {"equals": "1080p"}, "generate_audio": {"equals": true}}, "price": 0.168}, {"when": {"resolution": {"equals": "4k"}}, "price": 0.42}, {"when": {"mode": {"equals": "motion-control"}}, "price": 0.126}, {"when": {"resolution": {"equals": "1080p"}, "mode": {"equals": "motion-control"}}, "price": 0.168}]}}}}}},
 "google-vertex": {"id": "google-vertex", "name": "Vertex", "models": {"veo-3.1-generate-001": {"id": "veo-3.1-generate-001", "name": "Veo 3.1", "type": "video",
  "cost": {"video": {"output": {"unit": "second", "price": 0.4, "overrides": [{"when": {"resolution": {"equals": "4k"}}, "price": 0.6}, {"when": {"generate_audio": {"equals": false}}, "price": 0.2}, {"when": {"resolution": {"equals": "4k"}, "generate_audio": {"equals": false}}, "price": 0.4}]}}}}}},
 "alibaba": {"id": "alibaba", "name": "Alibaba", "models": {"wan2.6-i2v-flash": {"id": "wan2.6-i2v-flash", "name": "Wan2.6 I2V Flash", "type": "video",
  "cost": {"video": {"output": {"unit": "second", "price": 0.075, "overrides": [{"when": {"resolution": {"equals": "720P"}, "generate_audio": {"equals": true}}, "price": 0.05}, {"when": {"resolution": {"equals": "1080P"}, "generate_audio": {"equals": false}}, "price": 0.0375}, {"when": {"resolution": {"equals": "720P"}, "generate_audio": {"equals": false}}, "price": 0.025}]}}}}}}
}`

// chen on Discord: a video's price that differs by its sound was read as
// the one without, whatever was asked. It is the price for the resolution
// and the sound the video was asked with; a call whose sound isn't known
// costs what it did, and a price for more than the two (a mode) is none of
// the call's.
func TestVideoPricedByItsSound(t *testing.T) {
	useCatalogs(t, embeddingsV1_11_23, "")
	if err := os.WriteFile(V2Path(), []byte(soundV2), 0o644); err != nil {
		t.Fatal(err)
	}
	Reset()
	with, without := true, false
	for _, c := range []struct {
		provider, id, res string
		sound             *bool
		want              float64 // a second
	}{
		{"klingai", "kling-3.0", "720P", &without, 0.084},
		{"klingai", "kling-3.0", "720P", &with, 0.126},
		{"klingai", "kling-3.0", "1080P", &without, 0.112},
		{"klingai", "kling-3.0", "1080P", &with, 0.168},
		{"klingai", "kling-3.0", "4K", &without, 0.42},
		{"klingai", "kling-3.0", "4K", &with, 0.42},
		{"klingai", "kling-3.0", "", &with, 0.126},
		// the sound isn't known: as before
		{"klingai", "kling-3.0", "720p", nil, 0.084},
		{"klingai", "kling-3.0", "1080p", nil, 0.112},
		{"klingai", "kling-3.0", "", nil, 0.084},
		{"google-vertex", "veo-3.1-generate-001", "4k", nil, 0.6},
		{"google-vertex", "veo-3.1-generate-001", "4k", &with, 0.6},
		{"google-vertex", "veo-3.1-generate-001", "4k", &without, 0.4},
		{"google-vertex", "veo-3.1-generate-001", "1080p", &without, 0.2},
		{"alibaba", "wan2.6-i2v-flash", "720P", nil, 0.075},
		{"alibaba", "wan2.6-i2v-flash", "720P", &with, 0.05},
		{"alibaba", "wan2.6-i2v-flash", "720P", &without, 0.025},
	} {
		sound := "unknown"
		if c.sound != nil {
			sound = map[bool]string{true: "with", false: "without"}[*c.sound]
		}
		p, ok := MediaPricedBy([]string{c.provider}, c.id)
		if !ok {
			t.Fatalf("%s %s: no media price", c.provider, c.id)
		}
		u := MediaUse{Resolution: c.res, Sound: c.sound}
		u.Set(MediaPart("video", "output", UnitSecond), 10)
		if got, ok := p.Cost(u); !ok || math.Abs(got-10*c.want) > 1e-9 {
			t.Errorf("%s at %q, sound %s: 10 seconds cost %v (%v), want %v", c.id, c.res, sound, got, ok, 10*c.want)
		}
	}
}
