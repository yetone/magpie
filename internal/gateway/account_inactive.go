package gateway

import (
	"net/http"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// inactiveCode is the code a vendor's 403 names its error by when the
// account itself is not active, and inactiveSaid the sentence that is the
// whole of what it says then: {"error":{"code":"account_inactive",
// "message":"account is not active","param":null,"type":
// "permission_error"}} (#10532, baijiu666). In an error magpie passes on,
// the provider's name comes before the sentence, and the status and the
// code after it (upstreamTold): "Name: account is not active (HTTP 403,
// account_inactive)".
//
// Only the code, or the sentence and nothing beside it: a model, a key or
// a project that isn't active is not the account's to rest for, and a
// "Your account is not active, please check your billing details" is about
// its credit.
const (
	inactiveCode = "account_inactive"
	// inactiveNamed is the code as upstreamNamed says it, for the words
	// of a held error whose shape has no place for it
	// (writeVendorErrorFrom).
	inactiveNamed = " (HTTP 403, " + inactiveCode + ")"
)

var (
	inactiveSaid = lazyre.New(`(?i)^(?:[^\n]*: )?account is not active\.?(?: \(HTTP 403\b[^)\n]*\))?(?:\n|$)`)
	inactiveTold = lazyre.New(`\(HTTP 403, account_inactive[,)]`)
)

// accountInactive says a 403 is about the account a request went by, which
// its vendor says is not active, whatever was asked. Read as a 403 that
// says nothing of why, two accounts saying it took back each other's rest
// (forbiddenAlike), and each request asked them all again (#10532: 20 of 28
// routes, 71 tries). body is the reply's own bytes, or the error as magpie
// tells it.
func accountInactive(status int, body []byte) bool {
	if status != http.StatusForbidden {
		return false
	}
	for _, k := range []string{"error.code", "code"} {
		if c := gjson.GetBytes(body, k); c.Type == gjson.String && strings.EqualFold(strings.TrimSpace(c.String()), inactiveCode) {
			return true
		}
	}
	words := []byte(strings.TrimSpace(provider.VendorWords(body)))
	return inactiveSaid.Match(words) || inactiveTold.Match(words)
}
