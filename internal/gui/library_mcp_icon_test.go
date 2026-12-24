package gui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
)

// A server's own icon goes in through the page's POST and comes back
// through its GET as an image that runs nothing; a name the store didn't
// make reaches no file.
func TestLibraryMCPIconRoutes(t *testing.T) {
	cfg := pluginsSandbox(t)
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "library.json"), []byte(`{"mcp":[{"name":"mine","transport":"stdio","command":"/opt/mine/mcp"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	const private = "private configuration beside the icons"
	if err := os.WriteFile(filepath.Join(cfg, "providers.json"), []byte(private), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	libraryRoutes(mux, nil)
	post := func(body any) *httptest.ResponseRecorder {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/library/mcp-icon", bytes.NewReader(b)))
		return w
	}
	get := func(name string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/library/mcp-icon/"+url.PathEscape(name), nil))
		return w
	}
	shown := func(w *httptest.ResponseRecorder) (icon, own string) {
		t.Helper()
		var v struct {
			MCP *struct {
				Servers []struct{ Name, Icon, OwnIcon string }
			}
			Servers []struct{ Name, Icon, OwnIcon string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatalf("%s: %s", err, w.Body.String())
		}
		list := v.Servers
		if v.MCP != nil {
			list = v.MCP.Servers
		}
		for _, s := range list {
			if s.Name == "mine" {
				return s.Icon, s.OwnIcon
			}
		}
		t.Fatalf("no server mine in %s", w.Body.String())
		return
	}

	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 600, 300))); err != nil {
		t.Fatal(err)
	}
	w := post(map[string]string{"name": "mine", "data": base64.StdEncoding.EncodeToString(pic.Bytes())})
	if w.Code != http.StatusOK {
		t.Fatalf("POST: %d %s", w.Code, w.Body.String())
	}
	icon, own := shown(w)
	if own == "" || icon != "own:"+own {
		t.Fatalf("after the POST: icon %q, own %q", icon, own)
	}
	g := get(own)
	if g.Code != http.StatusOK || g.Header().Get("Content-Type") != "image/png" ||
		!strings.Contains(g.Header().Get("Content-Security-Policy"), "default-src 'none'") ||
		g.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("GET: %d %v", g.Code, g.Header())
	}
	cfgPic, err := png.DecodeConfig(bytes.NewReader(g.Body.Bytes()))
	if err != nil || cfgPic.Width != 256 || cfgPic.Height != 128 {
		t.Fatalf("served at %dx%d (%v)", cfgPic.Width, cfgPic.Height, err)
	}
	for _, name := range []string{"../providers.json", `..\providers.json`, "../../providers.json", "providers.json", "0123456789abcdef.exe", "0123456789abcdef.png"} {
		if w := get(name); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), private) {
			t.Errorf("unsafe icon %q: status=%d body=%q", name, w.Code, w.Body.String())
		}
	}
	// not a picture: refused, the icon as it was
	if w := post(map[string]string{"name": "mine", "data": base64.StdEncoding.EncodeToString([]byte("<html><script>alert(1)</script>"))}); w.Code != http.StatusBadRequest {
		t.Fatalf("a page was taken as an icon: %d %s", w.Code, w.Body.String())
	}
	// too big for the request: refused before it is read whole
	huge := strings.Repeat("A", 3*library.MaxServerIcon)
	if w := post(map[string]string{"name": "mine", "data": huge}); w.Code != http.StatusBadRequest {
		t.Fatalf("an oversize request: %d", w.Code)
	}
	// removed: the file goes, and nothing is shown in its place
	w = post(map[string]string{"name": "mine"})
	if w.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", w.Code, w.Body.String())
	}
	if icon, own := shown(w); icon != "" || own != "" {
		t.Fatalf("after remove: icon %q, own %q", icon, own)
	}
	if g := get(strings.TrimPrefix(icon, "own:")); g.Code != http.StatusNotFound {
		t.Fatalf("the removed icon is still served: %d", g.Code)
	}
}

// A website's icon is drawn as a picture: an SVG with a script in it is
// served as an image that runs nothing, opened by itself too.
func TestSiteIconServedAsPicture(t *testing.T) {
	pluginsSandbox(t)
	icon, err := provider.StoreIcon([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/icons/"+strings.TrimPrefix(icon, "file:"), nil))
	csp := w.Header().Get("Content-Security-Policy")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/svg+xml" ||
		!strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "script-src") {
		t.Errorf("GET: %d %v", w.Code, w.Header())
	}
}

// The whole page and a change to the servers have the servers' websites
// asked for their icons (normalcoder_ on X), and say while one is; the
// glance before the whole page doesn't.
func TestLibraryAsksServerIcons(t *testing.T) {
	cfg := pluginsSandbox(t)
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "library.json"), []byte(`{"mcp":[{"name":"mine","transport":"http","url":"https://mcp.example.com/mcp"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	asked := 0
	was := askServerIcons
	askServerIcons = func(v *library.View) { asked++; v.IconsDue = true }
	t.Cleanup(func() { askServerIcons = was })
	mux := http.NewServeMux()
	libraryRoutes(mux, nil)
	for _, c := range []struct {
		method, path, body string
		want               bool
	}{
		{http.MethodGet, "/api/library?glance=1", "", false},
		{http.MethodGet, "/api/library", "", true},
		{http.MethodPost, "/api/library/mcp-icon", `{"name":"mine","data":""}`, true},
	} {
		asked = 0
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)))
		var v struct {
			IconsDue bool
			MCP      struct{ IconsDue bool }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s: %d %v %s", c.path, w.Code, err, w.Body)
		}
		if got := v.IconsDue || v.MCP.IconsDue; got != c.want || (asked == 1) != c.want {
			t.Errorf("%s: asked %d times, due %v, want %v", c.path, asked, got, c.want)
		}
	}
	// the MCP part alone, the answer of a change that touched nothing else
	asked = 0
	if v, err := mcpView(&library.Result{}); err != nil || v.MCP == nil || !v.MCP.IconsDue || asked != 1 {
		t.Errorf("the MCP part: asked %d times, %+v, %v", asked, v.MCP, err)
	}
}
