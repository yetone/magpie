package gui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

// The page's files go out to be asked for again by their content's hash,
// so a browser or a cache in front of `magpie web` never keeps an older
// version's app.js under a newer page (Jorben on Discord); an unchanged
// one comes back as a 304, and boot.js and the API keep their own rules.
func TestPageFilesRevalidate(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	srv := webPageHandler(t, webHost{}, nil)
	get := func(path, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, r)
		return rec
	}
	tags := map[string]string{}
	for _, p := range []string{"/", "/app.js", "/app.css", "/i18n.js", "/icons/openai.svg"} {
		rec := get(p, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", p, rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s: Cache-Control %q, want no-cache", p, cc)
		}
		etag := rec.Header().Get("ETag")
		if etag == "" {
			t.Errorf("%s: no ETag to ask for it again by", p)
			continue
		}
		tags[p] = etag
		if again := get(p, etag); again.Code != http.StatusNotModified {
			t.Errorf("%s asked again with its ETag: %d, want 304", p, again.Code)
		}
		if again := get(p, `"another-version"`); again.Code != http.StatusOK || again.Body.Len() == 0 {
			t.Errorf("%s asked with an older ETag: %d, %d bytes, want the file", p, again.Code, again.Body.Len())
		}
	}
	if tags["/app.js"] != "" && tags["/app.js"] == tags["/app.css"] {
		t.Errorf("app.js and app.css share the ETag %s: it isn't their content's", tags["/app.js"])
	}
	if cc := get("/boot.js", "").Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("boot.js: Cache-Control %q, want no-store", cc)
	}
	if rec := get("/wails/runtime.js", ""); rec.Code != http.StatusNotFound || rec.Header().Get("ETag") != "" {
		t.Errorf("magpie web has no Wails runtime: %d, ETag %q", rec.Code, rec.Header().Get("ETag"))
	}
}

// A cache in front of `magpie web` that kept a page file from before they
// were sent to be asked for again goes on serving it whatever magpie says
// now: a Docker user behind an HTTPS proxy had v0.1.630's page run
// v0.1.582's app.js and routing.js, in a private window too. app.js
// stopped at its first lines over an element the page no longer had
// (#moreSubs), routing.js then on app.js's pinOf, and the page was blank
// under its tabs. The page names each of its own scripts and styles by its
// content's hash, so a new version's page asks for new addresses, which no
// cache holds; boot.js, which the API writes each time, keeps its own.
func TestPageNamesItsFilesByContent(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	srv := webPageHandler(t, webHost{}, nil)
	get := func(path, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, r)
		return rec
	}
	page := get("/", "")
	if page.Code != http.StatusOK {
		t.Fatalf("/: %d", page.Code)
	}
	if ct := page.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("/: Content-Type %q", ct)
	}
	body := page.Body.String()
	// its words files are named in its language too (onelang_test.go)
	for _, f := range []string{"app.js", "plugins.js", "plugins/routing/client.js", "plugins/routing/routing.css", "plugins/sessions/client.js", "plugins/sessions/sessions.css", "plugins/library/client.js", "plugins/library/library.css", "context.js", "compat.js", "app.css", "context.css"} {
		b, err := fs.ReadFile(staticFS(), f)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		want := f + "?v=" + hex.EncodeToString(sum[:6])
		if !strings.Contains(body, `"`+want+`"`) {
			t.Errorf("the page doesn't name %s by its content (%s)", f, want)
			continue
		}
		if rec := get("/"+want, ""); rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), b) {
			t.Errorf("/%s: %d, %d bytes, want the file", want, rec.Code, rec.Body.Len())
		}
	}
	if !strings.Contains(body, `src="boot.js?v=`+url.QueryEscape(Version)+`"`) {
		t.Error("boot.js is the API's, named with the version serving it so a page reloading after an update asks for a new one")
	}
	if again := get("/", page.Header().Get("ETag")); again.Code != http.StatusNotModified {
		t.Errorf("/ asked again with its ETag: %d, want 304", again.Code)
	}
}

// A page left open when magpie updates itself asks for boot.js afresh on
// its reload: the address carries the version now serving, which the
// browser never held. Named like the page's own files by content, boot.js
// kept one address across versions, and a browser answering the reload
// from its memory cache with the old one gave the page the old pageVersion
// again: servedAnew saw them differ and reloaded, every few seconds, until
// a hard reload or a new tab.
func TestBootJSAddressFollowsVersion(t *testing.T) {
	was := Version
	defer func() { Version = was }()
	Version = "0.1.4667"
	page := []byte(`<script src="boot.js"></script>`)
	got := string(versionedPage(page))
	if want := `src="boot.js?v=0.1.4667"`; !strings.Contains(got, want) {
		t.Errorf("boot.js: %s, want %s", got, want)
	}
	Version = "0.1.4668"
	if next := string(versionedPage(page)); next == got {
		t.Errorf("boot.js still names %s after the version changed", next)
	}
}

func TestBootJSAddressKeepsVersionAsOneQueryValue(t *testing.T) {
	was := Version
	t.Cleanup(func() { Version = was })
	for _, version := range []string{"", "0.1.4668+local preview&x=1", `dev/branch?tag="preview"#fragment`} {
		Version = version
		page := string(versionedPage([]byte(`<script src="boot.js"></script>`)))
		address := strings.TrimSuffix(strings.TrimPrefix(page, `<script src="`), `"></script>`)
		u, err := url.Parse(address)
		if err != nil {
			t.Fatalf("version %q: %v", version, err)
		}
		if u.Path != "boot.js" || u.Fragment != "" || len(u.Query()) != 1 || u.Query().Get("v") != version || strings.ContainsAny(address, `"<>&`) {
			t.Errorf("version %q escaped outside its query value: %s", version, page)
		}
	}
}

func TestVersionedBootJSKeepsNoStore(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	srv := webPageHandler(t, webHost{}, nil)
	page := string(versionedPage([]byte(`<script src="boot.js"></script>`)))
	address := "/" + strings.TrimSuffix(strings.TrimPrefix(page, `<script src="`), `"></script>`)
	legacy := httptest.NewRecorder()
	srv.ServeHTTP(legacy, httptest.NewRequest("GET", "/boot.js", nil))
	req := httptest.NewRequest("GET", address, nil)
	req.Header.Set("If-None-Match", `"old-boot"`)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("ETag") != "" || !bytes.Equal(rec.Body.Bytes(), legacy.Body.Bytes()) {
		t.Fatalf("versioned boot: status=%d, headers=%v, same body=%v", rec.Code, rec.Header(), bytes.Equal(rec.Body.Bytes(), legacy.Body.Bytes()))
	}
}

// The modules the page imports once it runs (import("./appearance.js"))
// are named by their content's hash too, through the page's import map:
// by their bare names a reload asked for each of them again, one round
// trip apiece after the settings came in, and a Settings tab showed its
// labels tenths of a second before their switches and pickers on a link
// to magpie web (chen on Discord). Each address the map gives is the file,
// kept for good; the map comes before the page's first script, as a
// browser takes it only there.
func TestPageMapsModulesByContent(t *testing.T) {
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
	body := get("/").Body.String()
	const open = `<script type="importmap">`
	at := strings.Index(body, open)
	if at < 0 {
		t.Fatal("the page has no import map")
	}
	if first := strings.Index(body, "<script"); first != at {
		t.Errorf("a script comes before the import map: %q", body[first:min(first+60, len(body))])
	}
	end := strings.Index(body[at:], "</script>")
	var m struct{ Imports map[string]string }
	if err := json.Unmarshal([]byte(body[at+len(open):at+end]), &m); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"appearance.js", "navpages.js", "navorder.js", "generalmore.js", "autobackup.js", "plugins/routing/client.js", "pageshare.js", "plugins/usage/annual/open.js", "plugins/usage/annual/player.js"} {
		b, err := fs.ReadFile(staticFS(), f)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		if got, want := m.Imports["./"+f], "./"+f+"?v="+hex.EncodeToString(sum[:6]); got != want {
			t.Errorf("./%s maps to %q, want %q", f, got, want)
		}
	}
	n := 0
	for k, v := range m.Imports {
		if !strings.HasPrefix(k, "./") || !strings.HasSuffix(k, ".js") || !strings.HasPrefix(v, k+"?v=") {
			t.Errorf("%s → %s", k, v)
			continue
		}
		if n++; n > 40 {
			continue
		}
		rec := get(strings.TrimPrefix(v, "."))
		b, _ := fs.ReadFile(staticFS(), strings.TrimPrefix(k, "./"))
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), b) || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("%s: %d, Cache-Control %q, the file: %v", v, rec.Code, rec.Header().Get("Cache-Control"), bytes.Equal(rec.Body.Bytes(), b))
		}
	}
	if n < 100 {
		t.Errorf("the map names %d scripts", n)
	}
}
