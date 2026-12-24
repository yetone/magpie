package gui

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The README frame's Mermaid is the copy artifact pages load, at the address
// the page has always asked, and never the user's own mermaid.js in
// _libs/, which only their artifact pages take: the frame that draws a
// README runs it. Unchanged, it is a 304, gzipped for a browser or not. A
// browser on another computer has it with the page's key and not without,
// as every file of the page.
func TestReadmeMermaidServed(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	own := filepath.Join(h, ".magpie", "artifacts", "_libs")
	if err := os.MkdirAll(own, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(own, "mermaid.js"), []byte("window.own = 1"), 0o644); err != nil {
		t.Fatal(err)
	}
	const at, key = "/vendor/mermaid/mermaid.min.js", "0123456789abcdef-key"
	window := webPageHandler(t, webHost{}, nil)
	browser := webHandler("3430", key, "", nil, window)
	r := httptest.NewRequest("GET", at, nil)
	r.RemoteAddr = "192.168.1.9:50000"
	out := httptest.NewRecorder()
	if browser.ServeHTTP(out, r); out.Code == http.StatusOK || out.Body.Len() > 1<<20 {
		t.Errorf("another computer without the key: %d with %d bytes", out.Code, out.Body.Len())
	}
	for name, srv := range map[string]http.Handler{"window": window, "browser": browser} {
		get := func(etag string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("GET", at, nil)
			if name == "browser" {
				r.RemoteAddr = "192.168.1.9:50000"
				r.AddCookie(&http.Cookie{Name: "magpie_web_3430", Value: key})
				r.Header.Set("Accept-Encoding", "gzip")
			}
			if etag != "" {
				r.Header.Set("If-None-Match", etag)
			}
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, r)
			return rec
		}
		rec := get("")
		ct, etag := rec.Header().Get("Content-Type"), rec.Header().Get("ETag")
		if rec.Code != http.StatusOK || !strings.Contains(ct, "javascript") || etag == "" || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %d, %q, ETag %q, Cache-Control %q", name, rec.Code, ct, etag, rec.Header().Get("Cache-Control"))
		}
		body := rec.Body.Bytes()
		if name == "browser" {
			if len(body) > 1<<20+1<<19 {
				t.Errorf("a browser is sent %d bytes, not gzipped", len(body))
			}
			zr, err := gzip.NewReader(bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			if body, err = io.ReadAll(zr); err != nil {
				t.Fatal(err)
			}
		}
		if js := string(body); len(js) < 3<<20 || !strings.Contains(js, "__esbuild_esm_mermaid_nm") || strings.Contains(js, "window.own") {
			t.Errorf("%s: %d bytes that aren't the bundled Mermaid", name, len(js))
		}
		if again := get(etag); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
			t.Errorf("%s: asked again it is %d with %d bytes, want an empty 304", name, again.Code, again.Body.Len())
		}
	}
}

// magpie carries one Mermaid: none among the window's own files, which every
// download has beside the artifact pages' copy.
func TestOneMermaid(t *testing.T) {
	err := fs.WalkDir(staticFS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		b, err := fs.ReadFile(staticFS(), p)
		if strings.Contains(string(b), "__esbuild_esm_mermaid_nm") {
			t.Errorf("%s is a second Mermaid", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
