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
	"time"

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

// refusedAsUnsigned is whether hw's reply is a 401, whoever it is about: an
// agent reads one as its own sign-in's or key's and stops (dsh says the API
// key is invalid), though magpie's own was fine.
func refusedAsUnsigned(hw *holdWriter) bool {
	return hw.failed() && hw.code() == http.StatusUnauthorized
}

// keepFailure keeps t, the failure hw holds of one that isn't the last, as
// what the agent may be told at the end: spent when an allowance or credit
// ran out, other when it wasn't. A 401 is kept as neither (refusedAsUnsigned):
// the agent is told what the ones after it said.
func keepFailure(other, spent *Try, hw *holdWriter, t Try) (*Try, *Try) {
	switch f := failure(hw.code(), hw.errBody()); {
	case f == failQuota || f == failCredit:
		if spent == nil {
			spent = &t
		}
	case other == nil && !refusedAsUnsigned(hw):
		other = &t
	}
	return other, spent
}

// toldForUnsigned is what the agent is told in place of the 401 of the last
// one asked, signed out or its key refused (unsigned): the failure of one
// before it, or the cap those the plan left out are held at, and how long
// until that one's window renews. nil when no other could have answered, as
// signing in again is then all that helps.
func toldForUnsigned(unsigned bool, other, spent *Try, left []Weighed, model string, keyed bool) (*Try, time.Duration) {
	switch {
	case !unsigned:
		return nil, 0
	case other != nil:
		return other, 0
	case spent != nil:
		return spent, 0
	}
	held := heldAtCap(left)
	if len(held) == 0 {
		return nil, 0
	}
	msg, back := cappedError(model, toldTo(keyed, held), time.Now())
	return &Try{Status: http.StatusTooManyRequests, Error: msg}, time.Until(back)
}

// heldAtCap are those of left the plan left out only for a usage cap.
func heldAtCap(left []Weighed) []Weighed {
	var held []Weighed
	for _, w := range left {
		if w.Capped > 0 && !w.Barred && !w.Held && !w.StandIn {
			held = append(held, w)
		}
	}
	return held
}
