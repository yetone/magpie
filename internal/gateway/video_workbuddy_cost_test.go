package gateway

import (
	"context"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// The makers' own prices of WorkBuddy's two video models, as models.dev's
// v2 served them on 12-30.
const wbFilmsV2 = `{
 "klingai": {"id": "klingai", "name": "Kling", "models": {"kling-3.0": {"id": "kling-3.0", "name": "Kling VIDEO 3.0", "type": "video", "canonical_id": "kuaishou/kling-v3.0-pro",
  "cost": {"video": {"output": {"unit": "second", "price": 0.084, "overrides": [{"when": {"resolution": {"equals": "1080p"}}, "price": 0.112}, {"when": {"generate_audio": {"equals": true}}, "price": 0.126}, {"when": {"resolution": {"equals": "1080p"}, "generate_audio": {"equals": true}}, "price": 0.168}, {"when": {"resolution": {"equals": "4k"}}, "price": 0.42}]}}}}}},
 "minimax": {"id": "minimax", "name": "MiniMax", "models": {"MiniMax-H3": {"id": "MiniMax-H3", "name": "MiniMax H3", "type": "video", "canonical_id": "minimax/MiniMax-H3",
  "cost": {"image": {"input": {"unit": "image", "price": 0.04}}, "video": {"input": {"unit": "second", "price": 0.13, "overrides": [{"when": {"resolution": {"equals": "768P"}}, "price": 0.08}]}, "output": {"unit": "second", "price": 0.13, "overrides": [{"when": {"resolution": {"equals": "768P"}}, "price": 0.08}]}}}}}}
}`

// chen on Discord: a WorkBuddy plan's videos were counted at no cost, "1
// unpriced", since models.dev has neither of WorkBuddy's ids. Each is
// priced as its maker's own model, by the length, resolution and sound
// WorkBuddy was asked for, its config's defaults where the caller named
// none.
func TestWorkBuddyVideosPriced(t *testing.T) {
	for _, id := range []string{"workbuddy", "workbuddy-ai"} {
		t.Run(id, func(t *testing.T) {
			st := wbFilming(nil)
			p := wbSignedIn(t, id, st)
			os.MkdirAll(filepath.Dir(catalog.V2Path()), 0o755)
			if err := os.WriteFile(catalog.V2Path(), []byte(wbFilmsV2), 0o644); err != nil {
				t.Fatal(err)
			}
			catalog.Reset()
			t.Cleanup(catalog.Reset)
			if _, err := wbImageModelsOf(context.Background(), wbConfigClient, p, true); err != nil {
				t.Fatal(err)
			}
			s := New()
			for i, c := range []struct {
				model, asked string
				want         float64
			}{
				// chen's: three seconds with sound at 720P
				{"kling-video-v3", `"seconds":"3"`, 0.378},
				{"kling-video-v3", ``, 5 * 0.126},
				{"kling-video-v3", `"seconds":"3","enable_audio":false`, 3 * 0.084},
				{"kling-video-v3", `"seconds":"8","size":"1920x1080"`, 8 * 0.168},
				{"kling-video-v3", `"seconds":"8","resolution":"1080P","enable_audio":false`, 8 * 0.112},
				{"kling-video-v3", `"seconds":"3","resolution":"4K"`, 3 * 0.42},
				// its config's default is 768P, the maker's price 2K's
				{"minimax-video-h3", ``, 5 * 0.08},
				{"minimax-video-h3", `"seconds":"4","resolution":"2K"`, 4 * 0.13},
			} {
				body := `{"model":"` + id + `/` + c.model + `","prompt":"a magpie lands"`
				if c.asked != "" {
					body += "," + c.asked
				}
				if code, _, raw, _ := request(t, s, http.MethodPost, "/v1/videos", "application/json", body+"}"); code != 200 {
					t.Fatalf("%s: %d %s", body, code, raw)
				}
				recs := usage.Load(time.Time{})
				if len(recs) != i+1 {
					t.Fatalf("%s: %d calls recorded, want %d", body, len(recs), i+1)
				}
				switch rec := recs[i]; {
				case rec.OwnCost == nil:
					t.Errorf("%s: unpriced, want $%v", body, c.want)
				case math.Abs(*rec.OwnCost-c.want) > 1e-9:
					t.Errorf("%s: $%v, want $%v", body, *rec.OwnCost, c.want)
				}
			}
			// what a group's Cheapest first compares
			set := settings.Load()
			if u, ok := p.UnitPriceAt(&set, "kling-video-v3", time.Now()); !ok || u.Price != 0.084 || !strings.HasPrefix(u.By, "video.output") {
				t.Errorf("a second of kling-video-v3: %+v (%v)", u, ok)
			}
		})
	}
	// another provider's model of the same name is not WorkBuddy's
	relay := provider.Provider{ID: "relay", Chat: "https://relay.example/v1"}
	set := settings.Load()
	if c, ok := relay.MediaCost(&set, "kling-video-v3", time.Now(), catalog.MediaUse{}); ok {
		t.Errorf("a relay's kling-video-v3 costs %v", c)
	}
}
