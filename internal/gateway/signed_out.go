package gateway

// An account signed out in a pool (gaubeebangeel on X: "accounts that are
// signed out, or whose subscription has expired, still seem to get
// requests"): provider.SignedOut tells which ones are, by the marks their
// own code keeps. restLast puts each behind every other candidate, kept
// for when nothing else is left, so a mark that went stale is still
// asked; a conversation that was on one goes on elsewhere (affineAt:
// "gone"), under Strict too, where it would only be refused; and a
// request one refuses goes on to the next at once, unrested
// (failureOf: failAuth), the others Strict left out included.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/yetone/magpie/internal/provider"
)

// signedOutBehind says whether order[i] is an account signed out while
// one that isn't leads: restLast put it behind every such one, and
// spreading a conversation, taking a turn or keeping one never brings it
// forward past them.
func signedOutBehind(order []Weighed, i int) bool {
	return i > 0 && i < len(order) && order[i].SignedOut && !order[0].SignedOut
}

// signedOutRefused is whether c's failed reply is its sign-in's: refused
// with 401 or 403 while its own code marks it signed out (a plugin's
// account the plugin just told so, a Copilot token GitHub just refused,
// signedOutReply's local 401), or a plugin's 502 that marked it, the
// host's answer to a renewal its plugin says was refused
// (X-Magpie-Sign-In: expired).
func signedOutRefused(c candidate, status int) bool {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
	case status == http.StatusBadGateway && c.p.IsPlugin():
	default:
		return false
	}
	return provider.SignedOut()(c.p)
}

// signedOutReply is the 401 a request is answered with when its account
// couldn't be signed for, the account marked signed out by that (a
// refresh the vendor refused, a GitHub token refused at the trade): in
// the account's own words, without asking the vendor.
func signedOutReply(req *http.Request, why string) *http.Response {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{
		"message": why, "type": "authentication_error", "code": "signed_out",
	}})
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("Content-Length", strconv.Itoa(len(b)))
	return &http.Response{
		Status: "401 Unauthorized", StatusCode: http.StatusUnauthorized,
		Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: h, Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b)), Request: req,
	}
}
