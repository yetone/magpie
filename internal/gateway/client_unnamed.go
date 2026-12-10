package gateway

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/browserext"
	"github.com/yetone/magpie/internal/usage"
)

// unnamedClient names a request usage.AgentOf (as) can only call "other"
// (no User-Agent, or a browser's that names no agent magpie knows) or an
// HTTP library (curl, python-httpx, the OpenAI SDK): the app or page that
// sent it, by what it says of itself, so Usage and the Routing page show
// it apart from the rest (TJHHHH on Discord: a row of 249 calls named
// "other" said nothing of where they came from). In order:
//
//   - the name the user gave the gateway key it carries, a label of their
//     own (not the default sharing key, nor the browser extension's): a
//     key made for one app or script names it, whatever library it uses;
//   - for "other" only, the app's own name in the headers OpenRouter asks
//     apps to send (appHeaderOf): X-Title (or X-OpenRouter-Title), else
//     the site in HTTP-Referer. An app calling from its web view, or with
//     no User-Agent, names itself there (TJHHHH on Discord: a local app's
//     calls were still "other"). Not for a library's User-Agent: a
//     routing rule the user made may name the library, and would stop
//     matching. The SDKs' X-Stainless-* headers name no app (language,
//     runtime, OS and the SDK's version only), so they are not read;
//   - for "other" only, the desktop app a browser's User-Agent names:
//     Electron puts the app's name and version before Chrome's
//     ("Mozilla/5.0 (…) AppleWebKit/537.36 (KHTML, like Gecko)
//     MyApp/1.2.0 Chrome/… Electron/… Safari/537.36");
//   - for "other" only, the web page's site, from its Origin (http or
//     https, not magpie's own address);
//   - for "other" only, the browser extension its Origin names
//     (extensionOf): an extension sends its browser's own User-Agent, so
//     nothing else tells two extensions apart (TJHHHH on Discord: an
//     Edge extension's calls were "other"). The user names it on the
//     Requests page (settings.ClientLooks);
//   - last, for a call from this computer, the app whose process holds
//     the connection (processApp), by the name the system registered it
//     under when it was installed: a Mac app's bundle, a Linux desktop
//     entry, a Windows Start menu shortcut or the program's version
//     information (TJHHHH on Discord). A runtime's or a script's call is
//     the app that started it; one from a terminal or a browser is none.
//     For a library's User-Agent ("node", "python-httpx", the OpenAI
//     SDK's) too, which says nothing of the app, unless the user named
//     the library in a setting or a routing rule (userNames), which would
//     stop matching.
//
// "" when none says anything: the request keeps as. A name that
// usage.AgentOf would read as someone else's (an agent magpie knows, an
// HTTP library, magpie) is not taken, so a key named "Codex" doesn't make
// a request Codex's.
func unnamedClient(r *http.Request, as string) string {
	if who := access.Caller(r.Context()); who.KeyName != "" && !who.Default && !who.Browser {
		if n := clientWord(who.KeyName); n != "" {
			return n
		}
	}
	if as != "other" {
		if usage.IsLibrary(as) {
			return processAppOver(r, as)
		}
		return ""
	}
	if n := appHeaderOf(r); n != "" {
		return n
	}
	if n := webAppOf(r.Header.Get("User-Agent")); n != "" {
		return n
	}
	if n := pageSiteOf(r, r.Header.Get("Origin")); n != "" {
		return n
	}
	if n := extensionOf(r.Header.Get("Origin")); n != "" {
		return n
	}
	return processApp(r)
}

// appHeaderOf is the app r names itself as for OpenRouter's app
// attribution (openrouter.ai/docs/app-attribution): its title, X-Title
// or the newer X-OpenRouter-Title ("Cherry Studio", percent-encoded when
// a web view's fetch can't send it as it is), else its site, the host of
// HTTP-Referer ("https://cherry-ai.com"), as a page's Origin names one
// (pageSiteOf). "" when it sends neither, or one that would read as
// another's (clientWord).
func appHeaderOf(r *http.Request) string {
	for _, h := range []string{"X-Title", "X-OpenRouter-Title"} {
		v := strings.TrimSpace(r.Header.Get(h))
		if strings.Contains(v, "%") {
			if d, err := url.PathUnescape(v); err == nil {
				v = d
			}
		}
		if !utf8.ValidString(v) {
			continue
		}
		if n := clientWord(v); n != "" {
			return n
		}
	}
	ref := strings.TrimSpace(r.Header.Get("HTTP-Referer"))
	if ref != "" && !strings.Contains(ref, "://") {
		ref = "https://" + ref // a bare site, as some apps send it
	}
	return pageSiteOf(r, ref)
}

// extensionOf names the browser extension origin is, by the start of its
// id: "extension-" and the id's first 8 characters, which the browser's
// extensions page shows at the head of the id (Chrome's and Edge's
// chrome-extension://<32 letters>, Firefox's moz-extension://<uuid>,
// Safari's safari-web-extension://<uuid>). The id is the same for every
// call of one extension, and one extension's apart from another's. ""
// for an origin of no extension, and for magpie's own (browserext.ID),
// whose calls are magpie's.
func extensionOf(origin string) string {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "extension" && !strings.HasSuffix(scheme, "-extension") {
		return ""
	}
	id := strings.ToLower(u.Hostname())
	if id == browserext.ID || strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return ""
	}
	id = strings.ReplaceAll(id, "-", "")
	if len(id) < 8 {
		return ""
	}
	return clientWord("extension-" + id[:8])
}

// clientWord is s as a client's name a record can keep: one word, as
// usage.AgentOf reads a record's agent back (up to a space or a "/"), so
// "Home Assistant" is "Home-Assistant"; "#" and "@" too, which other ids
// are cut at (agent@wsl:distro, provider#key). "" for a name that would be read
// as another's, or says nothing.
func clientWord(s string) string {
	var b strings.Builder
	dash := false
	for _, c := range strings.TrimSpace(s) {
		switch {
		case unicode.IsSpace(c) || c == '/' || c == '\\' || c == '#' || c == '@':
			dash = b.Len() > 0
		case unicode.IsControl(c) || c == '(' || c == ')' || c == ',' || c == ';':
		default:
			if dash {
				b.WriteByte('-')
				dash = false
			}
			b.WriteRune(c)
		}
	}
	n := b.String()
	if r := []rune(n); len(r) > 48 {
		n = string(r[:48])
	}
	l := strings.ToLower(n)
	if n == "" || l == "other" || l == "mozilla" || strings.HasPrefix(l, "magpie") ||
		usage.IsLibrary(n) || usage.IsAgent(n) || usage.AgentOf(n) != n {
		return ""
	}
	return n
}

// browserWords are the products a browser's or a webview's User-Agent
// lists of its own engine, lower-cased: what is left is the app's.
var browserWords = map[string]bool{
	"mozilla": true, "applewebkit": true, "khtml": true, "gecko": true, "like": true,
	"chrome": true, "chromium": true, "headlesschrome": true, "safari": true, "version": true, "mobile": true,
	"firefox": true, "electron": true, "edg": true, "edge": true, "edga": true, "edgios": true,
	"opr": true, "opera": true, "crios": true, "fxios": true, "yabrowser": true, "samsungbrowser": true,
	"ucbrowser": true, "qqbrowser": true, "mqqbrowser": true, "vivaldi": true, "brave": true,
	"trident": true, "presto": true, "duckduckgo": true, "qtwebengine": true,
	"micromessenger": true, "nettype": true, "language": true, "wv": true,
}

// webAppOf is the app a browser's User-Agent names among its products
// (outside the comments in parentheses), past the engine's own: the
// Electron app's name. "" for a plain browser, or a User-Agent that isn't
// a browser's.
func webAppOf(ua string) string {
	ua = strings.TrimSpace(ua)
	if !strings.HasPrefix(strings.ToLower(ua), "mozilla/") {
		return ""
	}
	var b strings.Builder
	depth := 0
	for _, c := range ua {
		switch {
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case depth == 0:
			b.WriteRune(c)
		}
	}
	for _, w := range strings.Fields(b.String()) {
		name, _, _ := strings.Cut(w, "/")
		if name == "" || browserWords[strings.ToLower(name)] {
			continue
		}
		if n := clientWord(name); n != "" {
			return n
		}
	}
	return ""
}

// pageSiteOf is the site of the web page origin names, its host (and
// port, for a page on this computer), or "": an origin that isn't an
// http(s) page's (an app's or an extension's scheme, "null"), magpie's own
// address, or a webview's name under .localhost.
func pageSiteOf(r *http.Request, origin string) string {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" || strings.HasSuffix(host, ".localhost") || hostPort(u.Host, scheme) == hostPort(r.Host, scheme) {
		return ""
	}
	site := host
	if p := u.Port(); p != "" && (host == "localhost" || loopbackIP(host)) {
		site = net.JoinHostPort(host, p) // a dev server on this computer is its port
	}
	return clientWord(site)
}

func loopbackIP(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
