package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/settings"
)

// A library is served as an artifact's files are: at this computer's own
// name, to another computer only while magpie is on the network, and
// under the page's sandbox, so an SVG the user keeps there runs no script
// at the gateway's origin when it is opened. The manifest names the
// user's own files to a program on this computer, not to a page.
func TestArtifactLibsGuarded(t *testing.T) {
	h := artifacts(t)
	dir := filepath.Join(artifact.Dir(), "_libs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "my-logo.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>fetch("/v1/models")</script></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	svg, manifest, chart := ArtifactLibsPath+"my-logo.svg", ArtifactLibsPath+"manifest.json", ArtifactLibsPath+"chart.js"

	// a page rebound to 127.0.0.1 by its DNS has its own name as Host
	for _, p := range []string{svg, manifest, chart} {
		if w := pageGetAt(h, p, "127.0.0.1:50001", "evil.example:3425"); w.Code != http.StatusForbidden {
			t.Errorf("%s at another name: %d", p, w.Code)
		}
	}
	for _, p := range []string{svg, manifest, chart} {
		w := pageGet(h, p)
		csp := w.Header().Get("Content-Security-Policy")
		if w.Code != http.StatusOK || !strings.HasPrefix(csp, "sandbox ") || strings.Contains(csp, "allow-same-origin") {
			t.Errorf("%s: %d, Content-Security-Policy %q", p, w.Code, csp)
		}
	}

	// the user's file is the page's to use, its name not a website's to list
	if w := pageGet(h, manifest); !strings.Contains(w.Body.String(), "my-logo.svg") {
		t.Errorf("a program here doesn't see the user's file: %s", w.Body)
	}
	if w := pageGet(h, manifest, "Origin", "null", "Sec-Fetch-Mode", "cors"); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "my-logo.svg") || !strings.Contains(w.Body.String(), "chart.js") {
		t.Errorf("a sandboxed frame's manifest: %d %s", w.Code, w.Body)
	}
	if w := pageGet(h, svg, "Origin", "null", "Sec-Fetch-Mode", "cors"); w.Code != http.StatusOK || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("a page's own read: %d", w.Code)
	}

	// another computer: nothing until magpie is on the network
	const away = "192.168.1.9:5000"
	if w := pageGetAt(h, chart, away, "192.168.1.2:3425"); w.Code != http.StatusForbidden {
		t.Errorf("off the network: %d", w.Code)
	}
	st := settings.Load()
	st.LAN = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if w := pageGetAt(h, chart, away, "192.168.1.2:3425"); w.Code != http.StatusOK {
		t.Errorf("on the network: %d %s", w.Code, w.Body)
	}
	if w := pageGetAt(h, manifest, away, "192.168.1.2:3425"); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "my-logo.svg") {
		t.Errorf("another computer's manifest: %d %s", w.Code, w.Body)
	}
}

// pageGetAt is a browser's GET of path from another address, naming
// magpie host.
func pageGetAt(h http.Handler, path, from, host string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.RemoteAddr = from
	r.Host = host
	r.Header.Set("User-Agent", "Mozilla/5.0")
	r.Header.Set("Sec-Fetch-Mode", "navigate")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
