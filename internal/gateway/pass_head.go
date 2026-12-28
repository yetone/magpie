package gateway

import (
	"net/http"
	"slices"
	"strings"
)

// passHead gives a caller the headers of an answer magpie passes on as it
// came, from a vendor's API or an MCP server, without those skip names.
//
// magpie's address is an origin like any site's, and one that may ask the
// gateway without a key on this computer (foreignPage). Any web page can
// send the browser to a route that passes an answer on: a link or a frame
// carries no Origin, so corsGuard has nothing to judge. An HTML answer
// would then run there as magpie's own page and could spend the user's
// subscriptions. So what is passed on is never a page of magpie's
// (notAPage), and what it says to a browser about magpie's own origin
// stays behind (originHeader). A program reads none of these.
func passHead(w http.ResponseWriter, from http.Header, skip func(k string) bool) {
	h := w.Header()
	for k, vs := range from {
		if c := http.CanonicalHeaderKey(k); originHeader(c) || skip != nil && skip(c) {
			continue
		}
		if k == "Vary" {
			// beside the Origin corsAnswered put there
			h[k] = append(slices.Clone(h[k]), vs...)
			continue
		}
		h[k] = slices.Clone(vs)
	}
	notAPage(h)
}

// notAPage has a browser that opens this answer run nothing in it: the
// document gets an origin of its own and no script, and what isn't said to
// be a page or a script isn't taken for one.
func notAPage(h http.Header) {
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("X-Content-Type-Options", "nosniff")
}

// originHeader: k, in its canonical form, tells a browser something about
// the origin that answered, which is magpie's and not the vendor's: who may
// read the reply (corsAnswered says that), its cookies, and what the page
// may do.
func originHeader(k string) bool {
	switch k {
	case "Set-Cookie", "Clear-Site-Data", "Service-Worker-Allowed", "Refresh",
		"Content-Security-Policy", "Content-Security-Policy-Report-Only", "X-Content-Type-Options":
		return true
	}
	return strings.HasPrefix(k, "Access-Control-")
}
