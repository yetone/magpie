package gateway

import (
	"log"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// corsGuard lets the web pages and browser extensions the user listed
// in Settings › Network (settings.CORSOrigins, #1051) call the gateway
// from a browser: their
// preflight is answered, and their calls get the headers that let the page
// read the reply. Such a call carries an enabled gateway key — a page is
// not an agent the user started, and on loopback a call needs no key, so
// without one any script served at that origin (another dev server on
// the same port) could spend the user's subscriptions. A page not listed
// gets no CORS headers, as before, and a request with no Origin (every
// agent's) passes untouched.
//
// Any other web page is refused (403, foreignPage): on loopback a call
// needs no key and the body's Content-Type isn't checked, so a page the
// user merely visits could send a "simple" text/plain POST and spend their
// subscriptions blind. Such a page never read a reply before (no CORS
// headers), so refusing it breaks nothing that worked.
//
// An Origin of "null" is refused too (403) unless the call carries an
// enabled gateway key: any web page can send it from a sandboxed iframe,
// which is that same "simple" POST one frame away (a file:// page and an
// app's webview send it as well). A key, as for a listed origin, still
// lets such a client through; neither gets CORS headers, so a frame or a
// local page still sends blind, as before.
//
// So is a page at a subdomain of localhost (localhostSubdomain, #2256):
// Safari and other WebKit views ask the DNS for such a name, and a
// resolver that answers it serves the page from anywhere.
//
// Obsidian (appOrigin) gets the headers without being listed and without a
// key: its plugins call from app://obsidian.md, which only Obsidian's own
// window sends, and Copilot for Obsidian's streaming chat goes through
// the window's fetch, which reads no reply without them (the agent
// "obsidian" wires it keyless, shirotokiren on X).
func corsGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if !corsReads(origin) {
			if foreignPage(r, origin) {
				log.Printf("refused %s %s from the web page %s: not one listed in Settings", r.Method, r.URL.Path, origin)
				writeError(w, provider.Chat, http.StatusForbidden, "magpie doesn't answer the web page "+origin+": list it in Settings → Network and sharing → Web pages to let it call magpie with a gateway key")
				return
			}
			// an artifact's page asks for its own files from its sandbox's
			// opaque origin; it reads nothing else here (artifactPage)
			// and calls its own store, with the token only that page holds
			// (artifactDB), which spends no subscription
			if origin == "null" && (artifactPageRead(r) || artifactAPICall(r)) {
				next.ServeHTTP(w, r)
				return
			}
			if origin == "null" && !keyedCaller(r) {
				log.Printf("refused %s %s from Origin: null: a sandboxed frame or a local page, with no gateway key", r.Method, r.URL.Path)
				writeError(w, provider.Chat, http.StatusForbidden, "magpie doesn't answer a sandboxed frame or a local page (Origin: null) without a gateway key: create one in magpie's Gateway page and send it as Authorization: Bearer <key> (or x-api-key)")
				return
			}
			if localhostSubdomain(origin) && !keyedCaller(r) {
				log.Printf("refused %s %s from the web page %s: a localhost subdomain, with no gateway key", r.Method, r.URL.Path, origin)
				writeError(w, provider.Chat, http.StatusForbidden, "magpie doesn't answer the web page "+origin+" without a gateway key: Safari and other WebKit browsers ask the network's DNS for a localhost subdomain, so the page may not be on this computer. Open it at localhost or 127.0.0.1, or create a key in magpie's Gateway page and send it as Authorization: Bearer <key> (or x-api-key)")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if corsAnswered(w, r) {
			return
		}
		// lanGuard, in front of Handler on the real server, has already
		// taken the key and put magpie's own token in its place. An app's
		// window is no page: it is held to the network's rules alone, as
		// the app's own requests without an Origin are.
		if !appOrigin(origin) && !keyedCaller(r) {
			writeError(w, provider.Chat, http.StatusUnauthorized, "a web page or browser extension calls magpie with a gateway key: create one in magpie's Gateway page and send it as Authorization: Bearer <key> (or x-api-key)")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// corsReads: a page at origin reads magpie's replies: one the user listed,
// or an app's window (appOrigin).
func corsReads(origin string) bool {
	return origin != "" && (appOrigin(origin) || corsAllowed(origin))
}

// corsAnswered lets the page r came from read the reply, when it is one
// that may (corsReads), and answers its preflight, with nothing behind it
// reached; true when it did. lanGuard asks it first and corsGuard, which
// also runs without lanGuard, asks again, so each header is set, never
// added.
//
// It comes before lanGuard refuses anything (#2692): a browser hands a page
// no reply without these headers and sends no call whose preflight was
// refused, so an expired key, a magpie that isn't shared or an address off
// the allow list all read "blocked by CORS policy" on the page. A preflight
// carries no key, and no client certificate either, so it is answered as
// it comes; the call it asks after is judged as every other one.
func corsAnswered(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if !corsReads(origin) {
		return false
	}
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", origin)
	h.Set("Access-Control-Expose-Headers", SessionHeader)
	if !slices.Contains(h.Values("Vary"), "Origin") {
		h.Add("Vary", "Origin")
	}
	if !corsPreflight(r) {
		return false
	}
	h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	if asked := corsHeaders(r.Header.Get("Access-Control-Request-Headers")); asked != "" {
		h.Set("Access-Control-Allow-Headers", asked)
	}
	// Chrome asks before a public page reaches this computer
	if r.Header.Get("Access-Control-Request-Private-Network") == "true" {
		h.Set("Access-Control-Allow-Private-Network", "true")
	}
	h.Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
	return true
}

// keyedCaller: the request carries an enabled gateway key — the caller
// lanGuard recorded, or one in its own headers, which is where a handler
// called without lanGuard finds it (the web app's embedded calls, tests).
func keyedCaller(r *http.Request) bool {
	return access.Caller(r.Context()).KeyID != "" ||
		slices.ContainsFunc(callerKeys(r), func(k string) bool { _, ok := access.Authenticate(k); return ok })
}

// foreignPage: origin is an http(s) web page that is neither on this
// computer (localhost, *.localhost, 127.0.0.0/8, [::1], any port) nor the
// request's own origin (a page served at the address the request names,
// such as magpie's web app on a LAN address), so a browser sent it for a
// site elsewhere. usemagpie.ai may still read the Omarchy theme
// (omarchyTheme).
//
// Only http and https are judged. A scheme only an app or an extension
// can send — app://, file://, tauri://, vscode-webview://,
// chrome-extension:// — comes from desktop apps, editor webviews and
// browser extensions that don't enforce CORS (a webview with web security
// off, an extension holding host permissions), and no ordinary web page
// can put one on a request, so those pass as before. "null" is not one of
// them: any web page sends it from a sandboxed frame and a local file
// sends it too, which corsGuard judges (a gateway key, or 403). A
// subdomain of localhost isn't foreign here either, but corsGuard asks a
// gateway key of it (localhostSubdomain).
func foreignPage(r *http.Request, origin string) bool {
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil {
		// a browser's always parses; an unreadable http one is no page of ours
		return strings.HasPrefix(strings.ToLower(origin), "http")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return false
	}
	if hostPort(u.Host, scheme) == hostPort(r.Host, scheme) {
		return false
	}
	if r.URL.Path == "/v1/magpie/omarchy" && siteOrigin(origin) {
		return false
	}
	return true
}

// webviewOS is the system magpie runs on, which localhostSubdomain asks;
// a variable so a test can be each.
var webviewOS = runtime.GOOS

// localhostSubdomain: origin is an http(s) page at a subdomain of
// localhost (#2256, ggbdpq), which may not be on this computer. Chrome and
// Firefox resolve *.localhost to loopback by a rule of their own, but
// Safari and other WebKit views hand the name to the system resolver, and
// before macOS 26 that asks the network's DNS (WebKit bug 160504, closed
// when macOS 26 resolved it below WebKit; WebKitGTK asks whatever the
// system's resolver is). A resolver that answers — a captive portal's, a
// hostile network's — serves the page from anywhere, and it would send the
// "simple" POST Origin "null" was refused for (#2242). The request doesn't
// say which browser resolved the name, so every such page is held to a
// key. tauri.localhost and wails.localhost on Windows are left out: Tauri's
// and Wails' webviews there serve themselves at those names and their HTTP
// plugins send that Origin outside CORS, and no browser on Windows asks the
// DNS for them. On macOS and Linux those apps use tauri:// and wails://, so
// the two names are any page's there.
func localhostSubdomain(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if s := strings.ToLower(u.Scheme); s != "http" && s != "https" {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if !strings.HasSuffix(host, ".localhost") {
		return false
	}
	return webviewOS != "windows" || host != "tauri.localhost" && host != "wails.localhost"
}

// hostPort is host[:port] lower-cased with the scheme's port filled in, so
// https://a.example and a Host of a.example:443 compare equal.
func hostPort(hp, scheme string) string {
	hp = strings.ToLower(hp)
	if hp == "" {
		return ""
	}
	if h, p, err := net.SplitHostPort(hp); err == nil {
		return net.JoinHostPort(strings.Trim(h, "[]"), p)
	}
	port := "80"
	if scheme == "https" {
		port = "443"
	}
	return net.JoinHostPort(strings.Trim(hp, "[]"), port)
}

// appOrigins are the origins of desktop apps whose plugins call the
// gateway from the app's own window, under its CORS: Obsidian's
// (app://obsidian.md, the origin Copilot for Obsidian's docs give Ollama's
// OLLAMA_ORIGINS). No web page and no browser extension can send one, so
// a call that carries it is the app's, and is answered as the app's calls
// without an Origin are.
var appOrigins = []string{"app://obsidian.md"}

// appOrigin: origin is one of appOrigins.
func appOrigin(origin string) bool {
	return slices.Contains(appOrigins, strings.ToLower(strings.TrimRight(origin, "/")))
}

// corsAllowed: origin is one the user listed.
func corsAllowed(origin string) bool {
	saved := settings.Ref().CORSOrigins
	if len(saved) == 0 {
		return false
	}
	// as saved from Settings, or as written into settings.json by hand
	list, _ := settings.CleanOrigins(saved)
	o, err := settings.CleanOrigins([]string{origin})
	return err == nil && len(o) == 1 && slices.Contains(list, o[0])
}

// corsPreflight: r is a browser's CORS preflight, an OPTIONS that
// declares the actual call to come. A browser puts no key on one, which is
// why a listed origin's is answered before a key is asked (corsAnswered,
// #4931).
func corsPreflight(r *http.Request) bool {
	return r.Method == http.MethodOptions && r.Header.Get("Origin") != "" && r.Header.Get("Access-Control-Request-Method") != ""
}

// corsHeaders is a preflight's Access-Control-Request-Headers as the
// answer allows them: the header names asked for, nothing else.
func corsHeaders(asked string) string {
	var out []string
	for _, f := range strings.Split(asked, ",") {
		f = strings.TrimSpace(f)
		if f != "" && !strings.ContainsFunc(f, func(c rune) bool {
			return !(c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z')
		}) {
			out = append(out, f)
		}
	}
	return strings.Join(out, ", ")
}
