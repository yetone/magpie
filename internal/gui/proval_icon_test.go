package gui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Proval's icon is its own mark (packages/asset/mark.svg): white shapes on
// its blue tile. A "-color" name is drawn as an image, never a mask, which
// would turn the tile into one solid square of the text colour.
func TestProvalClientIconServed(t *testing.T) {
	w := httptest.NewRecorder()
	http.FileServer(http.FS(staticFS())).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/icons/proval-color.svg", nil))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("Proval's icon response = %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	body := w.Body.String()
	for _, want := range []string{`fill="#3b82f6"`, `fill="#ffffff"`, `<circle cx="0" cy="-155" r="12"/>`} {
		if !strings.Contains(body, want) {
			t.Errorf("Proval's icon lacks %s: %.300s", want, body)
		}
	}
	if strings.Contains(body, "<filter") {
		t.Error("Proval's icon has a filter effect, which WebKit draws at 1x")
	}
	if icon, ok := pageIconOf("proval-color"); !ok || icon.Mono {
		t.Fatalf("Proval's Usage icon missing or drawn as a mask: %+v %v", icon, ok)
	}
}
