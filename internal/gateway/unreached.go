package gateway

// A subscription account's request that got no reply at all — the
// connection to the vendor's host broke before a status came back (EOF,
// reset), or was never made (a TLS handshake that timed out, a name that
// didn't resolve) — says nothing of the account. Every account of the
// subscription goes the same way, to the same host through the same proxy,
// and would have failed the same. Read as the account's failure, each one
// asked in turn rested a minute and more, and one conversation hopped
// across every account it had (Conan on Discord: six ChatGPT Team
// accounts, each "502 · failed" beside `Post
// "https://chatgpt.com/backend-api/codex/responses": EOF`, the usage
// reads timing out on the same network, with "In order" set).
//
// So such a failure rests nobody and is counted nowhere
// (restAfterMarked). The same account is asked again after a moment, on a
// new connection, as often as the last one left is (lastRetries); failing
// so each time, the way to that host is down for now, and the provider's
// other accounts that go the same way (the same proxy) are not asked the
// request. A member that goes another way — another
// provider, an account with its own proxy — still is; none left, the
// agent is told the error. A key's provider rests as before (offline.go):
// a relay's host that takes no connection is that relay's failure, and
// another member answers meanwhile.

import (
	"net/http"
	"slices"

	"github.com/yetone/magpie/internal/lazyre"
)

// noReplyErr is net/http's error for a request that got no reply, as
// magpie writes it in its own 502 (nameOnce): the method, the URL magpie
// dialled, quoted, and why (url.Error). Read in a JSON body too, its
// quotes escaped (unansweredWords is the same shape, for any why). A
// relay's own 502 names the URL it dialled behind it
// with some words of its own first ("do request failed: Post …"), which
// a key's provider may send; only an account's is read (unreached).
var noReplyErr = lazyre.New(`(?:^|[\s:"])(?:Get|Post|Put|Patch|Delete|Head|Options) \\?"[a-z]+://[^"\\\s]+\\?": ([^\n]*)`)

// linkBroke is why a request got no reply when the connection itself
// failed, in Go's words or Bun's (a plugin's fetch): it broke off (EOF,
// reset, closed), or was never made (refused, no route, a name that
// didn't resolve, a TLS handshake that failed or timed out). A reply slow
// to come (a header wait, a deadline) is not among them: the vendor was
// reached, and may be slow for the account.
var linkBroke = lazyre.New(`(?i)^EOF\b|unexpected EOF|dial (tcp|udp)|connectex|wsarecv|wsasend|i/o timeout|TLS handshake timeout|\btls: |connection (was )?(reset|refused|aborted|closed)|forcibly closed|broken pipe|no such host|network is unreachable|no route to host|server closed idle connection|http2: (client connection lost|client connection force closed|server sent GOAWAY)|Unable to connect|socket connection was closed|ConnectionRefused|ConnectionClosed|FailedToOpenSocket|ETIMEDOUT|ECONNRESET|ECONNREFUSED|ECONNABORTED|ENOTFOUND|EAI_AGAIN|ENETUNREACH|EHOSTUNREACH|EPIPE`)

// noReply says body, a 502 magpie wrote, is a request that got no reply
// because the connection failed (noReplyErr, linkBroke).
func noReply(status int, body []byte) bool {
	if status != http.StatusBadGateway {
		return false
	}
	m := noReplyErr.FindSubmatch(wordsOf(body))
	return m != nil && linkBroke.Match(m[1])
}

// unreached says c, a subscription account, failed with no reply from its
// vendor's host (noReply): the way there failed, not the account.
func unreached(c *candidate, status int, body []byte) bool {
	return c.p.Account != nil && noReply(status, body)
}

// wayOf is the way c's request goes: its provider (one host for all its
// accounts) and the proxy it goes through.
func wayOf(c *candidate) string {
	return c.p.ID + "\x00" + c.p.ProxyChoiceFor(c.model)
}

// offRoute is left without the accounts that go route's way.
func offRoute(left []candidate, route string) []candidate {
	var out []candidate
	for _, x := range left {
		if x.p.Account != nil && wayOf(&x) == route {
			continue
		}
		out = append(out, x)
	}
	return out
}

// offRouteWeighed is offRoute on a list beside its weights, the two kept
// paired (elsewhereWeighed).
func offRouteWeighed(left []candidate, w []Weighed, route string) ([]candidate, []Weighed) {
	paired := len(w) == len(left)
	var out []candidate
	var outW []Weighed
	for k, x := range left {
		if x.p.Account != nil && wayOf(&x) == route {
			continue
		}
		out = append(out, x)
		if paired {
			outW = append(outW, w[k])
		}
	}
	if !paired {
		outW = w
	}
	return out, outW
}

// offRouteBusy is busy without the accounts that go route's way.
func offRouteBusy(busy []busyTry, route string) []busyTry {
	return slices.DeleteFunc(busy, func(b busyTry) bool { return b.c.p.Account != nil && wayOf(&b.c) == route })
}
