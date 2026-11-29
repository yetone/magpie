package gui

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

// Kettu's icon is the app's own 64px PNG inside an SVG, as Bob's and
// FlowDown's are: a "-color" name is drawn as an image, never a mask,
// and needs no entry in app.js's pngIcons.
func TestKettuClientIconServed(t *testing.T) {
	w := httptest.NewRecorder()
	http.FileServer(http.FS(staticFS())).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/icons/kettu-color.svg", nil))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("Kettu embedded icon response = %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	m := regexp.MustCompile(`href="data:image/png;base64,([^"]+)"`).FindSubmatch(w.Body.Bytes())
	if m == nil {
		t.Fatalf("Kettu's SVG holds no PNG: %.200s", w.Body.String())
	}
	b, err := base64.StdEncoding.DecodeString(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	config, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || config.Width != 64 || config.Height != 64 {
		t.Fatalf("Kettu icon dimensions = %dx%d, error = %v", config.Width, config.Height, err)
	}
	if icon, ok := pageIconOf("kettu-color"); !ok || icon.Mono {
		t.Fatalf("Kettu Usage icon missing or treated as a mask: %+v %v", icon, ok)
	}
}
