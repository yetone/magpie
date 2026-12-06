package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// Only DashScope's Z-Image family selects its native multimodal API.
func TestDashScopeZImageFamily(t *testing.T) {
	p := provider.Provider{Preset: "qwen-cn"}
	for _, c := range []struct {
		model string
		want  bool
	}{
		{"z-image", true},
		{"z-image-turbo", true},
		{"Z-Image-Turbo", true},
		{"z-images", false},
		{"not-z-image-turbo", false},
		{"wan2.2-t2i-flash", false},
		{"qwen3.8-max", false},
	} {
		if got := dashScopeDraws(p, c.model); got != c.want {
			t.Errorf("dashScopeDraws(%q) = %v, want %v", c.model, got, c.want)
		}
	}
	if dashScopeDraws(provider.Provider{}, "z-image-turbo") {
		t.Error("a relay's Z-Image selected DashScope's native API")
	}
}

// The reported z-image-turbo request must reach DashScope's native API,
// rather than a Chat endpoint that returns the prompt with no picture.
// A relay serving the same model stays on the OpenAI images API.
func TestZImageRoutesByProvider(t *testing.T) {
	for _, c := range []struct {
		name, preset, path string
	}{
		{"DashScope", "qwen-cn", "/api/v1/services/aigc/multimodal-generation/generation"},
		{"relay", "", "/compatible-mode/v1/images/generations"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			var mu sync.Mutex
			var paths, bodies []string
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				paths, bodies = append(paths, r.URL.Path), append(bodies, string(body))
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v1/services/aigc/multimodal-generation/generation":
					io.WriteString(w, dashScopeOneImage)
				case "/compatible-mode/v1/images/generations":
					io.WriteString(w, `{"data":[{"url":"generated.png"}]}`)
				case "/compatible-mode/v1/chat/completions":
					io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"一只纸船"}}]}`)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			t.Cleanup(up.Close)
			if err := provider.Save(provider.Provider{ID: "drawing", Name: "Drawing", Preset: c.preset, Chat: up.URL + "/compatible-mode/v1", Key: "test-key", Models: []string{"z-image-turbo"}}); err != nil {
				t.Fatal(err)
			}
			code, _, raw := postImages(t, New(), "/v1/images/generations", "application/json", `{"model":"drawing/z-image-turbo","prompt":"一只纸船","size":"1024x1024"}`)
			mu.Lock()
			defer mu.Unlock()
			if code != http.StatusOK || len(imageURLs(t, raw)) != 1 {
				t.Fatalf("%d %s (asked %v)", code, raw, paths)
			}
			if len(paths) != 1 || paths[0] != c.path {
				t.Fatalf("asked %v, want only %s", paths, c.path)
			}
			body := gjson.Parse(bodies[0])
			if body.Get("model").String() != "z-image-turbo" {
				t.Fatalf("sent %s", bodies[0])
			}
			if c.preset != "" && (body.Get("input.messages.0.content.0.text").String() != "一只纸船" ||
				body.Get("parameters.size").String() != "1024*1024" || body.Get("parameters.watermark").Raw != "false") {
				t.Fatalf("native body %s", bodies[0])
			}
		})
	}
}
