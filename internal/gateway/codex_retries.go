package gateway

import (
	"net/http"

	"github.com/yetone/magpie/internal/provider"
)

// policyCapacity is the ChatGPT backend's code for a model it has no room
// for under the account's policy: at a 503 Codex ends its turn on it
// unless a Retry-After came too (codex-api/src/api_bridge.rs).
const policyCapacity = "policy_capacity_unavailable"

// codexAsksAgain says r is a turn of a real Codex, which asks again by
// itself for a failure of status told as body. Codex sends a request again
// up to 4 times for a 5xx or no reply (codex-client/src/retry.rs), and all
// of that again up to 5 times for its turn (stream_max_retries,
// core/src/responses_retry.rs), then once more over HTTP when it was on
// the WebSocket: 37 requests for one turn on a backend that answers 500
// to each. magpie asking the same account again inside each of those
// multiplied them, 216 for the same turn. So an account that failed so
// isn't asked again in place for a real Codex, and the failure is told at
// once; another account, key, member or fallback left is asked first, as
// for any agent.
//
// Not a rate limit, which Codex waits out as its Retry-After says and no
// other way, nor what ends its turn: an allowance or credits used up, a
// request too long or refused, and an overload told on the stream
// (server_is_overloaded, "Selected model is at capacity"), which magpie
// still waits out for it (vendorOverloaded, #1418).
//
// Only the headers the Codex binary puts on every turn tell one
// (codexTurnHeaders): an app that goes by Codex's name alone may have no
// retries of its own and keeps magpie's. Neither does magpie's own ask for
// a compaction's summary (wantsWhole), nor another magpie's model test.
func codexAsksAgain(r *http.Request, status int, body []byte) bool {
	if !codexTurnHeaders(r.Header) || wantsWhole(r.Context()) || r.Header.Get(provider.WaitHeader) != "" {
		return false
	}
	return (status >= 500 || status == http.StatusRequestTimeout) &&
		responsesCodeFor(status, string(body)) == "server_error" &&
		!vendorOverloaded(status, body) && !bodyHas(body, policyCapacity)
}

// says is whether the user's rules speak of a failure at code: how many
// times one is asked again, or that code. They hold for every agent, a
// real Codex too (codexAsksAgain).
func (r retryRules) says(code int) bool {
	return r.count >= 0 || r.listed(code)
}
