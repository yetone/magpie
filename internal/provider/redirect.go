package provider

import (
	"net/http"

	"github.com/yetone/magpie/internal/redirect"
)

// A request that carries a vendor's credential is followed through a
// redirect only to its own origin (the scheme, host and port it was sent
// to), or from http to https on the same host: redirect.Keep, which says
// what Go does without it. A redirect elsewhere is not followed, and its
// 3xx is the answer, as it came, so the caller sees where the vendor sent
// it and no credential goes there. No vendor magpie speaks to was found to
// redirect its API to another origin (a download that does is fetched by
// its own URL, unsigned), and the search APIs had this rule already
// (search_api.go, #1580).

// KeepsCredentials is redirect.Keep, the CheckRedirect of a client that
// sends a vendor's credential.
func KeepsCredentials(next *http.Request, via []*http.Request) error {
	return redirect.Keep(next, via)
}

// SameOrigin is redirect.SameOrigin: whether a redirect from scheme://host
// to toScheme://toHost may carry a credential.
func SameOrigin(scheme, host, toScheme, toHost string) bool {
	return redirect.SameOrigin(scheme, host, toScheme, toHost)
}

// Keyed is redirect.Keyed: c with KeepsCredentials after c's own
// CheckRedirect, for a request that carries a vendor's credential.
func Keyed(c *http.Client) *http.Client { return redirect.Keyed(c) }
