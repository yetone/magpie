package gui

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// A page that sends its frame to its own local service (window-warmup's
// boot.js, page-usage-board) puts the service's document in a frame of
// the desktop window. The service's frame-ancestors decides whether it
// may be there, and the window on macOS and Linux is wails://localhost
// (ownWindow). A `*` source matches network schemes only, so a service
// that says `frame-ancestors *`, meaning anyone may frame it, is refused
// there: the system WebKit leaves the frame blank, with no error the
// window can see, and the service is asked for `/` and nothing else
// (maohy915 on X: 窗口预热 opened empty on a Mac; #6607, #7619). In a
// browser (magpie web proxies the service) and on Windows
// (http://wails.localhost) the same page works.
//
// The window can't look into the frame, so it asks here: once a page
// said hello, framedRefusal reads the headers the service's root sends
// and tells the window when they keep this window out while letting
// another of magpie's windows in. A service that refuses every frame
// ('none', as ua-switcher's root does for a page it serves elsewhere)
// is taken as meaning it, and nothing is said.

// framedWait is how long the service has to send its headers.
const framedWait = 3 * time.Second

// framedRefusal is the frame-ancestors p's service sends at its root when
// it keeps window, the origin of the window asking (wails://localhost),
// out of its frame and lets another of magpie's windows in; "" when it
// doesn't, when p has no service, or when the service didn't answer (not
// known, so nothing is said).
func framedRefusal(ctx context.Context, p *pluginPage, window *url.URL) string {
	port := p.servicePort()
	if port <= 0 || window == nil {
		return ""
	}
	self := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	ctx, cancel := context.WithTimeout(ctx, framedWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, self.String()+"/", nil)
	if err != nil {
		return ""
	}
	// as the frame asks for it: a navigation, which carries no Origin
	req.Header.Set("Sec-Fetch-Dest", "iframe")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Accept", "text/html")
	res, err := (&http.Client{
		Transport:     pageServiceTransport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}).Do(req)
	if err != nil {
		return ""
	}
	res.Body.Close()
	policies := res.Header.Values("Content-Security-Policy")
	if ok, said := frameAncestorsAllow(policies, window, self); !said || ok {
		return ""
	}
	gw := gateway.Port()
	for _, other := range []string{"http://wails.localhost", "http://127.0.0.1:" + gw, "http://localhost:" + gw} {
		o, _ := url.Parse(other)
		if o.String() == window.String() {
			continue
		}
		if ok, _ := frameAncestorsAllow(policies, o, self); ok {
			return frameAncestors(policies)
		}
	}
	return ""
}

// frameAncestors is the first frame-ancestors directive in policies, as
// sent.
func frameAncestors(policies []string) string {
	for _, d := range directives(policies) {
		if f := strings.Fields(d); len(f) > 0 && strings.EqualFold(f[0], "frame-ancestors") {
			return strings.Join(f, " ")
		}
	}
	return ""
}

// directives are every policy's directives: a header's value can hold
// several policies, comma-separated.
func directives(policies []string) []string {
	var out []string
	for _, v := range policies {
		for _, policy := range strings.Split(v, ",") {
			out = append(out, strings.Split(policy, ";")...)
		}
	}
	return out
}

// frameAncestorsAllow is whether policies (Content-Security-Policy
// headers of a document whose origin is self) let a frame whose ancestor
// is at ancestor show it, and whether any of them says frame-ancestors
// at all. Every policy that says it must allow it (CSP3 §6.4.2).
func frameAncestorsAllow(policies []string, ancestor, self *url.URL) (allowed, said bool) {
	allowed = true
	for _, v := range policies {
		for _, policy := range strings.Split(v, ",") {
			for _, d := range strings.Split(policy, ";") {
				f := strings.Fields(d)
				if len(f) == 0 || !strings.EqualFold(f[0], "frame-ancestors") {
					continue
				}
				said = true
				ok := false
				for _, src := range f[1:] {
					if sourceMatches(src, ancestor, self) {
						ok = true
						break
					}
				}
				allowed = allowed && ok
				break // a policy's first frame-ancestors is the one it has
			}
		}
	}
	return allowed, said
}

// sourceMatches is whether the source expression src matches u, in a
// policy of a document at self (CSP3 §6.7.2.8, for frame-ancestors: no
// paths, no nonces or hashes).
func sourceMatches(src string, u, self *url.URL) bool {
	src = strings.ToLower(src)
	scheme := strings.ToLower(u.Scheme)
	switch {
	case src == "*":
		// network schemes, or the document's own; never wails:
		return scheme == "http" || scheme == "https" || scheme == "ws" || scheme == "wss" || scheme == strings.ToLower(self.Scheme)
	case src == "'self'":
		return schemeMatches(strings.ToLower(self.Scheme), scheme) && strings.EqualFold(u.Hostname(), self.Hostname()) && portOf(u) == portOf(self)
	case strings.HasPrefix(src, "'"):
		return false // 'none', and keywords that don't apply here
	case strings.HasSuffix(src, ":") && !strings.Contains(src, "/"):
		return schemeMatches(strings.TrimSuffix(src, ":"), scheme)
	}
	// a host source: [scheme://]host[:port][/path]
	rest := src
	if s, r, ok := strings.Cut(src, "://"); ok {
		if !schemeMatches(s, scheme) {
			return false
		}
		rest = r
	} else if self := strings.ToLower(self.Scheme); self == "http" || self == "https" {
		if scheme != "http" && scheme != "https" {
			return false
		}
	} else if scheme != self {
		return false
	}
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		rest = rest[:i]
	}
	host, port := rest, ""
	if i := strings.LastIndexByte(rest, ':'); i >= 0 {
		host, port = rest[:i], rest[i+1:]
	}
	h := strings.ToLower(u.Hostname())
	switch {
	case host == "*":
	case strings.HasPrefix(host, "*."):
		if !strings.HasSuffix(h, host[1:]) {
			return false
		}
	case host != h:
		return false
	}
	switch {
	case port == "*":
		return true
	case port == "":
		return u.Port() == "" || portOf(u) == defaultPort(scheme)
	default:
		return port == portOf(u)
	}
}

// schemeMatches is whether a source's scheme a takes a URL's b: the same,
// or its secure form.
func schemeMatches(a, b string) bool {
	return a == b || a == "http" && b == "https" || a == "ws" && (b == "wss" || b == "http" || b == "https") || a == "wss" && b == "https"
}

// portOf is u's port, or its scheme's own when it names none ("" for a
// scheme without one, as wails:).
func portOf(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	return defaultPort(strings.ToLower(u.Scheme))
}

func defaultPort(scheme string) string {
	switch scheme {
	case "http", "ws":
		return "80"
	case "https", "wss":
		return "443"
	}
	return ""
}

// windowOrigin is the origin of the desktop window r came from, or nil
// for a browser's page (magpie web), whose service is proxied by this
// server and framed on its own origin.
func windowOrigin(r *http.Request) *url.URL {
	scheme, _ := r.Context().Value(windowSchemeKey{}).(string)
	if scheme == "" || r.Host == "" {
		return nil
	}
	return &url.URL{Scheme: scheme, Host: r.Host}
}
