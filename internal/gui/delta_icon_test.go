package gui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Delta's icon is delta.dev's own favicon.svg, one tone: drawn as a mask
// in the text colour, so it shows on the light and the dark theme alike,
// as the site's own prefers-color-scheme style draws it black or white.
func TestDeltaClientIconServed(t *testing.T) {
	w := httptest.NewRecorder()
	http.FileServer(http.FS(staticFS())).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/icons/delta.svg", nil))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("Delta's icon response = %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	body := w.Body.String()
	for _, want := range []string{`viewBox="0 0 32 32"`, `d="M15.0907 5.15945`} {
		if !strings.Contains(body, want) {
			t.Errorf("Delta's icon lacks %s: %.300s", want, body)
		}
	}
	for _, not := range []string{"<style", "<filter", "fill=\"#"} {
		if strings.Contains(body, not) {
			t.Errorf("Delta's icon has %s; a mask needs none", not)
		}
	}
	if icon, ok := pageIconOf("delta"); !ok || !icon.Mono {
		t.Fatalf("Delta's Usage icon missing or not drawn as a mask: %+v %v", icon, ok)
	}
}
