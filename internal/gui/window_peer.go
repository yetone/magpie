package gui

import (
	"bytes"
	"context"
	"crypto/subtle"
	"net/http"
	"runtime"
	"strconv"
)

// windowSchemeKey carries the native transport scheme, which Wails removes
// from r.URL before handing the request to us. Network headers cannot set it.
type windowSchemeKey struct{}

// ownWindow serves the app's own windows. Wails hands their requests over
// with no RemoteAddr and fills in 192.0.2.1:1234 (TEST-NET-1), so the
// allow list took the desktop window for a computer at 192.0.2.1 and
// asked for that address to be added (Mathresearcher on Discord). Only
// the webview reaches this handler, never the network, so its requests
// come from this computer: loopback.
func ownWindow(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "127.0.0.1:0"
		scheme := "wails"
		if runtime.GOOS == "windows" {
			scheme = "http"
		}
		r = r.WithContext(context.WithValue(r.Context(), windowSchemeKey{}, scheme))
		next.ServeHTTP(w, r)
	})
}

// windowNameHeader is the window a request comes from, which Wails puts on
// every request itself: a page can't name another. windowKeyHeader is the
// key the app's own page puts on its writes (windowPage).
const (
	windowNameHeader = "x-wails-window-name"
	windowKeyHeader  = "X-Magpie-Window"
)

// appPageOnly keeps the app's own address (wails://localhost, on Windows
// http://wails.localhost) for the app's own page. It asks for no gateway
// key, so whoever reaches it has all of magpie: its /api, and Wails' own
// /wails/runtime, which quits the app and opens addresses. It comes before
// both.
//
// The address is there for every page of every window the app opens. An
// artifact's window and another magpie's (remote_app.go) show a page from
// elsewhere, which asks the app for nothing: they get nothing. In the main
// window and the panel, a frame can hold such a page too (a plugin's, or
// where it sends its frame). It can't read an answer, but a write needs
// none, and nothing in the request says where it came from: WebKit hands a
// custom scheme's requests over with no Origin and no Sec-Fetch, and asks
// no preflight before one with a page's own headers. So a write names key,
// which only the app's page can read (windowPage).
func appPageOnly(key string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get(windowNameHeader) {
		case "main", "panel", skydiveWindow:
		default:
			http.Error(w, "this window's page isn't magpie's own", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead &&
			subtle.ConstantTimeCompare([]byte(r.Header.Get(windowKeyHeader)), []byte(key)) != 1 {
			http.Error(w, "not from magpie's own page", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// windowPage serves the app's page, and Skydive's window's, with key in it, put on every write the
// page makes, Wails' runtime's too: both ask through window.fetch. A page of
// another origin can load this one but not read it. Held in a frame, where
// clicks can be led to it, it has no key, so it writes nothing: WebKit
// doesn't hold a custom scheme's page to frame-ancestors. It is never kept:
// the key is another at the app's next start.
func windowPage(key string, next http.Handler) http.Handler {
	script := []byte(`<head><script>(() => {
  document.currentScript.remove();
  if (window !== top) return;
  const ask = window.fetch;
  window.fetch = (what, how) => {
    const to = new URL(what instanceof Request ? what.url : what, document.baseURI);
    const method = (how?.method || (what instanceof Request ? what.method : "GET")).toUpperCase();
    if (method === "GET" || method === "HEAD" || to.protocol !== location.protocol || to.host !== location.host) return ask(what, how);
    const headers = new Headers(how?.headers || (what instanceof Request ? what.headers : undefined));
    headers.set("` + windowKeyHeader + `", "` + key + `");
    return ask(what, { ...how, headers });
  };
})()</script>`)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/" && r.URL.Path != skydiveAsset {
			next.ServeHTTP(w, r)
			return
		}
		r = r.Clone(r.Context())
		for _, h := range []string{"If-None-Match", "If-Modified-Since", "Range"} {
			r.Header.Del(h)
		}
		page := &heldPage{header: w.Header(), status: http.StatusOK}
		next.ServeHTTP(page, r)
		body := page.body.Bytes()
		if page.status == http.StatusOK {
			body = bytes.Replace(body, []byte("<head>"), script, 1)
			w.Header().Del("ETag")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(page.status)
		w.Write(body)
	})
}

// heldPage keeps an answer to be written once it is whole.
type heldPage struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (p *heldPage) Header() http.Header         { return p.header }
func (p *heldPage) WriteHeader(status int)      { p.status = status }
func (p *heldPage) Write(b []byte) (int, error) { return p.body.Write(b) }
