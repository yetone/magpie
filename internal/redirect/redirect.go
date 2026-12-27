// Package redirect holds what a request that carries a credential does
// when it is answered with a redirect.
//
// Go's client follows up to 10 redirects to any host, https to http
// included, and on a hop to another host drops only Authorization, Cookie
// and WWW-Authenticate: x-api-key, x-goog-api-key, api-key and headers of
// the user's own go to wherever the Location names. A 307 or 308 sends the
// body again too, and Referer tells the next host the address before it,
// with what its query holds. It keeps Authorization to another port, and
// to a subdomain, of the first host.
//
// So a client whose requests carry a credential takes one of the rules
// here as its CheckRedirect (TestEveryClientHasARule names the ones that
// don't, with why):
//
//   - Keep, for a vendor's API: followed at its own origin only. Keyed
//     gives any client the rule.
//   - KeepSecure, for a server of the user's own choice behind a proxy
//     that ends its TLS: as Keep, with http on the same host asked over
//     https.
//   - Bare, for file storage: a read is followed elsewhere, as a request
//     of nobody's.
//   - Unless, for a request that may carry no credential at all: followed
//     anywhere then, and as KeepSecure when it does.
//
// A redirect a rule doesn't follow is the answer, as it came, and Where is
// the address it names, for the words that tell the user.
package redirect

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// Keep is the CheckRedirect of a client that sends a vendor's credential:
// same-origin redirects are followed, at most 10 as Go's default, and any
// other is given back as the answer (http.ErrUseLastResponse), so the
// caller sees where the vendor sent it and no credential goes there.
func Keep(next *http.Request, via []*http.Request) error {
	if err := tooMany(via); err != nil {
		return err
	}
	if !SameOrigin(via[0].URL.Scheme, via[0].URL.Host, next.URL.Scheme, next.URL.Host) {
		return http.ErrUseLastResponse
	}
	return nil
}

// Keyed is c with Keep after c's own CheckRedirect, for a request that
// carries a credential. c is left as it is.
func Keyed(c *http.Client) *http.Client {
	if c == nil {
		c = http.DefaultClient
	}
	k := *c
	own := c.CheckRedirect
	k.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if own != nil {
			if err := own(next, via); err != nil {
				return err
			}
		}
		return Keep(next, via)
	}
	return &k
}

// KeepSecure is Keep for a server that may stand behind a proxy ending its
// TLS, and so names its own address with http (an MCP server sending /mcp
// to /mcp/, a Nextcloud): that is asked over https, as it was reached.
func KeepSecure(next *http.Request, via []*http.Request) error {
	if err := tooMany(via); err != nil {
		return err
	}
	Secure(via[0].URL, next.URL)
	return Keep(next, via)
}

// Bare is the CheckRedirect of a client that reads and writes files: a
// read sent to another origin is followed with none of the first request's
// headers but what it accepts and has already, and with no Referer. WebDAV
// servers in front of a cloud drive (Alist, OpenList) answer a GET with the
// drive's own signed address. Anything else elsewhere is given back as the
// answer, and so is a write the redirect would make a GET, at its own
// origin too: a write is never taken for done because the page it was sent
// to answered 200.
func Bare(next *http.Request, via []*http.Request) error {
	if err := tooMany(via); err != nil {
		return err
	}
	Secure(via[0].URL, next.URL)
	if !left(next, via) {
		switch via[0].Method {
		case http.MethodPut, http.MethodPost, http.MethodDelete, "MOVE":
			if next.Method != via[0].Method {
				return http.ErrUseLastResponse
			}
		}
		return nil
	}
	if m := via[0].Method; m != "" && m != http.MethodGet && m != http.MethodHead || via[0].Body != nil && via[0].Body != http.NoBody {
		return http.ErrUseLastResponse
	}
	h := http.Header{}
	for _, k := range []string{"Accept", "Accept-Encoding", "Accept-Language", "Cache-Control", "If-Modified-Since", "If-None-Match", "Range", "User-Agent"} {
		if v := next.Header.Values(k); len(v) > 0 {
			h[k] = v
		}
	}
	next.Header = h
	return nil
}

// Unless is the CheckRedirect of a client whose requests carry a
// credential when keyed says so of their headers: those are followed as
// KeepSecure's. Any other is followed anywhere, with no Referer, for the
// address it was sent to may hold a key.
func Unless(keyed func(http.Header) bool) func(*http.Request, []*http.Request) error {
	return func(next *http.Request, via []*http.Request) error {
		if keyed(via[0].Header) {
			return KeepSecure(next, via)
		}
		if err := tooMany(via); err != nil {
			return err
		}
		Secure(via[0].URL, next.URL)
		if left(next, via) {
			next.Header.Del("Referer")
		}
		return nil
	}
}

func tooMany(via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}

// left says whether the way to next goes through another origin than the
// first request's: from there on it is that origin that says where to go,
// back to the first one included.
func left(next *http.Request, via []*http.Request) bool {
	first := via[0].URL
	for _, r := range append(via[1:len(via):len(via)], next) {
		if !SameOrigin(first.Scheme, first.Host, r.URL.Scheme, r.URL.Host) {
			return true
		}
	}
	return false
}

// Secure makes to https when it is http at from's own host and port and
// from is https.
func Secure(from, to *url.URL) {
	if !strings.EqualFold(from.Scheme, "https") || !strings.EqualFold(to.Scheme, "http") {
		return
	}
	h, port := splitOrigin("https", from.Host)
	th, tport := splitOrigin("http", to.Host)
	if h == "" || h != th {
		return
	}
	switch {
	case port == "443" && tport == "80":
		// both schemes' own: the port 80 it may name goes with the http
		to.Host = strings.TrimSuffix(to.Host, ":80")
	case port != tport:
		return
	}
	to.Scheme = "https"
}

// SameOrigin says whether a redirect from scheme://host to
// toScheme://toHost may carry a credential: the same scheme, host and
// port (a port left out is the scheme's own), or http to https on the
// same host and default ports.
func SameOrigin(scheme, host, toScheme, toHost string) bool {
	scheme, toScheme = strings.ToLower(scheme), strings.ToLower(toScheme)
	h, port := splitOrigin(scheme, host)
	th, tport := splitOrigin(toScheme, toHost)
	if h == "" || h != th {
		return false
	}
	if scheme == toScheme {
		return port == tport
	}
	// an upgrade: the key went over http already, to this same host
	return scheme == "http" && toScheme == "https" && port == "80" && tport == "443"
}

func splitOrigin(scheme, host string) (string, string) {
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		h, port = host, ""
	}
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return strings.ToLower(strings.Trim(h, "[]")), port
}

// whereMost is the longest address Where gives.
const whereMost = 300

// Where is the address a redirect that wasn't followed names, "" for any
// other answer: without its login, query and fragment, any of which may
// hold a key.
func Where(res *http.Response) string {
	if res == nil || res.StatusCode/100 != 3 || res.Header.Get("Location") == "" {
		return ""
	}
	u, err := res.Location()
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	s := (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path, RawPath: u.RawPath}).String()
	if len(s) > whereMost {
		s = u.Scheme + "://" + u.Host
	}
	if len(s) > whereMost {
		return ""
	}
	return s
}
