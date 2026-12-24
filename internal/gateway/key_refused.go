package gateway

import (
	"net/http"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// keyRefusedWords are a vendor's own words, at the start of its error or
// after a relay's short lead ("Provider returned error: "), for an API key
// it doesn't take: Google's "API key not valid. Please pass a valid API
// key.", "API key expired. Please renew the API key." and "API Key not
// found. Please pass a valid API key.", xAI's "Incorrect API key provided:
// …", and the plain "Invalid API key". Further on in a message they may be
// about something the request named, such as a tool server's key.
var keyRefusedWords = lazyre.New(`(?i)^.{0,40}?(?:\bAPI[ _-]?key (?:is |has )?(?:not valid|invalid|expired|not found)\b|\b(?:invalid|incorrect) API[ _-]?key\b|\bpass a valid API key\b)`)

// keyRefusedCodes are the same said by the error's code alone.
var keyRefusedCodes = lazyre.New(`"(?:API_KEY_INVALID|invalid_api_key)"`)

// keyRefused says a vendor refused the request's API key with the status of
// a request it can't read: Google's Gemini API answers a bad or expired key
// 400 INVALID_ARGUMENT, xAI 400 too, where others say 401. Read as the
// request's own fault, it ended a group at the dead key, the members after
// it unasked, and the key was asked again by every request (st on Discord).
func keyRefused(status int, body []byte) bool {
	if status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
		return false
	}
	body = errScanBytes(provider.Unechoed(body))
	return keyRefusedCodes.Match(body) || keyRefusedWords.MatchString(provider.VendorWords(body))
}
