package gateway

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// retryRules are the user's say in how a failed request is asked again
// (#10287, HeavenZhi on X): Settings' RetryCount, RetryCodes and
// PassCodes, each a provider's own over it when set. They change when
// and how often the existing asks happen (passingFor, holdWriter.failed),
// never how: the pauses, a Retry-After, a rest and what is never asked
// again stay magpie's.
type retryRules struct {
	// count is how many more times the last one left is asked again in
	// place, -1 for magpie's own (lastRetries, rateRetries)
	count int
	// retry are the statuses asked again, retrySet whether the user gave
	// any: unset, magpie decides (retryable, passing)
	retry    []settings.CodeSpan
	retrySet bool
	// pass are the statuses handed to the agent at once
	pass []settings.CodeSpan
}

// parsedCodes keeps each list of codes read, a list being read on every
// failure: a list ParseCodes refuses (written by hand) is no list.
var parsedCodes sync.Map // string → []settings.CodeSpan

func codesOf(s string) []settings.CodeSpan {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	if v, ok := parsedCodes.Load(s); ok {
		return v.([]settings.CodeSpan)
	}
	spans, _ := settings.ParseCodes(s)
	parsedCodes.Store(s, spans)
	return spans
}

// rulesOf are p's retry rules: its own, each over Settings' when set.
func rulesOf(p provider.Provider) retryRules {
	s := settings.Ref()
	r := retryRules{count: -1}
	if n := p.RetryCount; n != nil {
		r.count = min(max(*n, 0), settings.RetryCountMost)
	} else if n := s.RetryCount; n != nil {
		r.count = min(max(*n, 0), settings.RetryCountMost)
	}
	retry := p.RetryCodes
	if strings.TrimSpace(retry) == "" {
		retry = s.RetryCodes
	}
	r.retry = codesOf(retry)
	r.retrySet = len(r.retry) > 0
	pass := p.PassCodes
	if strings.TrimSpace(pass) == "" {
		pass = s.PassCodes
	}
	r.pass = codesOf(pass)
	return r
}

// passes says a failure at code goes to the agent as it came: nothing
// asks it again, of this one or another.
func (r retryRules) passes(code int) bool {
	return code >= 400 && settings.CodesHave(r.pass, code)
}

// leftOut says a failure at code isn't asked again in place: a list of
// codes to retry is set without it, or it passes. Another account or
// member is still asked, as magpie would, for its own reasons.
func (r retryRules) leftOut(code int) bool {
	return r.passes(code) || r.retrySet && code >= 400 && !settings.CodesHave(r.retry, code)
}

// listed says the user asked for code to be asked again.
func (r retryRules) listed(code int) bool {
	return r.retrySet && !r.passes(code) && settings.CodesHave(r.retry, code)
}

// most is how many times the last one left is asked again, magpie's own
// being own.
func (r retryRules) most(own int) int {
	if r.count >= 0 {
		return r.count
	}
	return own
}

// asksAgain says whether the again'th ask again in place (from 0) of a
// failure magpie asks again as own says is
// within the rules: magpie's kind of failure and a count of the user's.
// own is passing, or passingFor's own. Whatever the count, a pause is
// no shorter than magpie's own for that ask, a Retry-After, or
// longestPause after magpie's own run out, and a wait longer than
// longestPause isn't waited for here (a rest and a patience are).
func (r retryRules) asksAgain(status int, header http.Header, body []byte, again int, own func(int) (time.Duration, bool)) (time.Duration, bool) {
	if r.leftOut(status) {
		return 0, false
	}
	if r.count < 0 && !r.listed(status) {
		return own(again)
	}
	if r.count >= 0 && again >= r.count {
		return 0, false
	}
	if wait, ok := own(again); ok {
		return wait, true
	}
	if r.count < 0 && again >= lastRetries {
		// a code only the user listed, asked as often as a busy one
		return 0, false
	}
	// past magpie's own asks, or a code only the user listed: a kind
	// magpie asks again at all (its first ask), or one the user listed
	// that is no refusal of the request's content or the account
	if _, ok := own(0); !ok && !(r.listed(status) && userMayRetry(status, body)) {
		return 0, false
	}
	if bodyHas(body, emptyReply) {
		// a model that answered nothing was asked again already
		// (emptyRetries): once, as magpie does
		return 0, false
	}
	if askedInFull(header) {
		return 0, false
	}
	wait := min(retryPause<<min(again, 16), longestPause)
	if d := retryAfter(header, time.Now()); d > 0 {
		wait = max(wait, d)
	}
	if wait > longestPause {
		return 0, false
	}
	return wait, true
}

// userMayRetry says a failure magpie doesn't ask again may be at the
// user's word (RetryCodes): not a refusal of what the request says (a
// content or safety filter, a policy, a region's law), nor of the
// account (its sign-in, its money, its plan, a restriction), nor a
// request too long for the model, none of which a second ask changes,
// and some of which an account is flagged for asking again.
func userMayRetry(status int, body []byte) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusUnavailableForLegalReasons, http.StatusRequestEntityTooLarge:
		return false
	}
	body = provider.Unechoed(body) // the vendor's words, not an echoed request (#10873)
	if _, refused := policyRefusal(body); refused {
		return false
	}
	words := wordsOf(body)
	if promptRefused(status, body) || keyRefused(status, body) || protectionRefused(status, body) || zdrRefused(status, body) || retentionRefused(status, body) || legalRefused(status, body) ||
		restrictedSaid(status, body) || overflowed(status, words) || tooLong(status, string(words)) ||
		moneySaid(body) || walled(body) || bodyHas(body, didNotStream) || bodyHas(body, cutVoidWords) ||
		bodyHas(body, tooLongToHold) {
		return false
	}
	switch failure(status, body) {
	case failQuota, failCredit, failRestricted:
		return false
	}
	return true
}
