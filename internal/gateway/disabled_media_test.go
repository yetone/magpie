package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// An image or video model disabled in Settings › Models is refused by the
// image and video routes (#1867), so no list offers it and Automatic never
// picks it: /v1/models?kind=image,video, the Magpie Image MCP's choices
// and AutoDrawer/AutoVideomaker leave it out, as /v1/models?kind=embedding
// leaves out a disabled embedding model (apiListed).
func TestDisabledMediaModelsLeaveTheLists(t *testing.T) {
	grokSignedIn(t)
	newGrokMedia(t)
	const image, video = "grok/grok-imagine-image", "grok/grok-imagine-video"
	listed := func() []string {
		t.Helper()
		w := httptest.NewRecorder()
		New().Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models?kind=image,video", nil))
		var l struct{ Data []struct{ ID string } }
		if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var ids []string
		for _, m := range l.Data {
			ids = append(ids, m.ID)
		}
		return ids
	}
	got := listed()
	if !slices.Contains(got, image) || !slices.Contains(got, video) {
		t.Fatalf("enabled: ?kind=image,video = %v", got)
	}
	if AutoDrawer() != image || AutoVideomaker() != video {
		t.Fatalf("enabled: Automatic draws with %q, films with %q", AutoDrawer(), AutoVideomaker())
	}

	if err := provider.SetDisabledModels([]string{image, video}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.SetDisabledModels(nil) })
	if got := listed(); slices.Contains(got, image) || slices.Contains(got, video) {
		t.Errorf("disabled: ?kind=image,video still lists them: %v", got)
	}
	if d, v := AutoDrawer(), AutoVideomaker(); d == image || v == video {
		t.Errorf("disabled: Automatic draws with %q, films with %q", d, v)
	}
	for _, films := range []bool{false, true} {
		if all, _ := mediaModels(films); slices.Contains(all, image) || slices.Contains(all, video) {
			t.Errorf("disabled: the image MCP offers %v", all)
		}
	}
}
