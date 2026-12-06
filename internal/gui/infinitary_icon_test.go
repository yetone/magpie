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

// Infinitary's icon is the app's own packaging/build/icon.png at 64px
// inside an SVG, as Kettu's is: a "-color" name is drawn as an image,
// never a mask, and needs no entry in app.js's pngIcons (#8465).
func TestInfinitaryClientIconServed(t *testing.T) {
	w := httptest.NewRecorder()
	http.FileServer(http.FS(staticFS())).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/icons/infinitary-color.svg", nil))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("Infinitary's icon response = %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	m := regexp.MustCompile(`href="data:image/png;base64,([^"]+)"`).FindSubmatch(w.Body.Bytes())
	if m == nil {
		t.Fatalf("Infinitary's SVG holds no PNG: %.200s", w.Body.String())
	}
	b, err := base64.StdEncoding.DecodeString(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	config, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || config.Width != 64 || config.Height != 64 {
		t.Fatalf("Infinitary's icon is %dx%d, error %v", config.Width, config.Height, err)
	}
	if icon, ok := pageIconOf("infinitary-color"); !ok || icon.Mono {
		t.Fatalf("Infinitary's Usage icon missing or drawn as a mask: %+v %v", icon, ok)
	}
}
