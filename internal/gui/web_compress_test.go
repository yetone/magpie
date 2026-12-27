package gui

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// `magpie web` sent its page's ~4 MB of scripts and styles, and the API's
// JSON, as they are: over a 3 Mbps link to a server every load waited for
// all of it (akic404 on Discord). A browser that takes gzip gets them
// gzipped, a client that doesn't gets the bytes as they are, pictures
// already compressed are left alone, and a file asked for again by its
// ETag is still a 304.
func TestWebCompresses(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	srv := webHandler("3430", "0123456789abcdef-key", "", nil, webPageHandler(t, webHost{}, nil))
	cookie := &http.Cookie{Name: "magpie_web_3430", Value: "0123456789abcdef-key"}
	get := func(path, enc, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(cookie)
		if enc != "" {
			r.Header.Set("Accept-Encoding", enc)
		}
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, r)
		return rec
	}
	// what Chrome and Safari send over plain http
	const browser = "gzip, deflate"
	for _, f := range []string{"i18n.js", "app.js", "plugins/routing/client.js", "app.css", "index.html"} {
		want, err := fs.ReadFile(staticFS(), f)
		if err != nil {
			t.Fatal(err)
		}
		path := "/" + f
		if f == "index.html" {
			path, want = "/", mainPage(servedPage(spokenPage(want, readsIn(httptest.NewRequest("GET", "/", nil)))))
		}
		rec := get(path, browser, "")
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("%s to a browser that takes gzip: %d, Content-Encoding %q", path, rec.Code, rec.Header().Get("Content-Encoding"))
			continue
		}
		if rec.Body.Len()*2 > len(want) {
			t.Errorf("%s: %d bytes gzipped of %d", path, rec.Body.Len(), len(want))
		}
		zr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		got, err := io.ReadAll(zr)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s unzipped isn't the file (%d bytes of %d): %v", path, len(got), len(want), err)
		}
		if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
			t.Errorf("%s: Vary %q, a cache would hand gzip to a client that can't read it", path, rec.Header().Get("Vary"))
		}
		etag := rec.Header().Get("ETag")
		if !strings.HasSuffix(etag, `-gzip"`) {
			t.Errorf("%s gzipped keeps the ETag of other bytes: %q", path, etag)
		}
		if again := get(path, browser, etag); again.Code != http.StatusNotModified {
			t.Errorf("%s asked again with its gzipped ETag: %d, want 304", path, again.Code)
		}
		plain := get(path, "", "")
		if plain.Header().Get("Content-Encoding") != "" || !bytes.Equal(plain.Body.Bytes(), want) {
			t.Errorf("%s to a client that takes no gzip: Content-Encoding %q, %d bytes of %d", path, plain.Header().Get("Content-Encoding"), plain.Body.Len(), len(want))
		}
	}
	if rec := get("/api/state", browser, ""); rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("/api/state: %d, Content-Encoding %q, want its JSON gzipped", rec.Code, rec.Header().Get("Content-Encoding"))
	}
	if rec := get("/icons/crush.png", browser, ""); rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("a PNG: %d, Content-Encoding %q, want it as it is", rec.Code, rec.Header().Get("Content-Encoding"))
	}
	if rec := get("/icons/openai.svg", browser, ""); rec.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("an SVG is text: Content-Encoding %q, want gzip", rec.Header().Get("Content-Encoding"))
	}
	// and still behind the key
	r := httptest.NewRequest("GET", "/api/state", nil)
	r.Header.Set("Accept-Encoding", browser)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("no key: %d", rec.Code)
	}
}

// A script or stylesheet asked for by the address the page names it by,
// its content's hash, is kept by the browser for good and not asked for
// again at each load; the same file under another version's hash, or
// none, is still asked for again (TestPageFilesRevalidate).
func TestVersionedFilesKept(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	srv := webPageHandler(t, webHost{}, nil)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	page := get("/").Body.String()
	// The words files are named in a language: TestPageNamesItsLanguagesWords.
	for _, f := range []string{"app.js", "plugins/routing/client.js", "plugins.js", "app.css"} {
		b, err := fs.ReadFile(staticFS(), f)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		named := "/" + f + "?v=" + hex.EncodeToString(sum[:6])
		if !strings.Contains(page, `"`+named[1:]+`"`) {
			t.Fatalf("the page doesn't name %s", named)
		}
		if cc := get(named).Header().Get("Cache-Control"); cc != "max-age=31536000, immutable" {
			t.Errorf("%s: Cache-Control %q, want it kept for good", named, cc)
		}
		if cc := get("/" + f + "?v=000000000000").Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s under another version's hash: Cache-Control %q, want no-cache", f, cc)
		}
	}
	if cc := get("/").Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("the page: Cache-Control %q, want no-cache", cc)
	}
}

// A load asks for the page and each of its files; their ETags and the
// page's names for its files are made once, not by reading and hashing
// every file again (app.js alone is over a megabyte) at each load
// (#2278).
func TestStaticFilesHashedOnce(t *testing.T) {
	if !staticFixed {
		t.Skip("a dev build reads the files from disk each time")
	}
	app, err := fs.ReadFile(staticFS(), "app.js")
	if err != nil {
		t.Fatal(err)
	}
	h := revalidated(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	first, page := get("/app.js").Header().Get("ETag"), get("/").Body.String()
	const loads = 20
	// The least of five rounds: TotalAlloc is the whole process's, so
	// another test's goroutine still at work lands in one round, not in
	// all five (#8886).
	spent := func(load func()) uint64 {
		return leastAlloc(func() {
			runtime.GC()
		}, func() {
			for range loads {
				load()
			}
		})
	}
	// a read of app.js at each load is loads times its size
	if n := spent(func() {
		if tag := get("/app.js").Header().Get("ETag"); tag != first {
			t.Fatalf("app.js's ETag changed: %s, then %s", first, tag)
		}
	}); n > uint64(len(app)) {
		t.Errorf("%d loads of app.js allocated %d bytes, app.js is %d", loads, n, len(app))
	}
	// the page names app.js by its hash, read again at each load before;
	// what is left is the page copied out, a few times its size a load
	if n := spent(func() {
		if got := get("/").Body.String(); got != page {
			t.Fatal("the page changed between loads")
		}
	}); n > uint64(loads*len(page)*6) {
		t.Errorf("%d loads of the page allocated %d bytes, the page is %d", loads, n, len(page))
	}
}

// The API's JSON, which a page polls every few seconds, is compressed
// without a writer of the usual level built for it: such a writer, about
// 1 MB, waits in a pool that every garbage collection empties, so most
// polls built one again. The answer still arrives gzipped and whole.
func TestWebAPICompressesLight(t *testing.T) {
	var body []byte
	for i := 0; len(body) < 100<<10; i++ {
		body = fmt.Appendf(body, `{"provider":"p%d","account":"a%d@example.com","used":%d,"limit":1000},`, i%7, i, i%997)
	}
	h := webCompressed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}))
	poll := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Accept-Encoding", "gzip, deflate")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	rec := poll("/api/usage")
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding %q, want gzip", rec.Header().Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(zr); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("unzipped: %d bytes of %d, %v", len(got), len(body), err)
	}
	// each poll after a collection, as in a page left open. The least of
	// five polls: TotalAlloc is the whole process's, so another test's
	// goroutine still at work lands in one poll, not in all five (#8886).
	spent := func(path string) uint64 {
		return leastAlloc(func() {
			runtime.GC()
			runtime.GC() // a pool keeps what it held for one collection more
		}, func() {
			poll(path)
		})
	}
	// the answer is held and copied a few times on the way (about 4x its
	// size); a writer of the usual level adds over 1 MB to that
	if n := spent("/api/usage"); n > 6*uint64(len(body)) {
		t.Errorf("a poll after a collection allocated %d bytes for %d of JSON; a writer was built for it", n, len(body))
	}
}
