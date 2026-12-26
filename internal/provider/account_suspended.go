package provider

// Some vendors say in so many words that they suspended or banned the
// account a request went by. That is the account's, not the request's nor
// its credit's, and nothing it is sent changes it, so the gateway leaves it
// out until the user checks it again (failRestricted, disabledRest).
//
// Read by the vendor's own code or sentence, from that vendor alone:
// "suspended" is credit's in most other places (creditWords).

import (
	"bytes"
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lazyre"
)

// suspendedSaid is what magpie adds, after the vendor's name, to its
// refusal of an account it suspended (SuspendedHint).
const suspendedSaid = " has suspended this account: it isn't asked again until you press Check again on it in magpie, and other accounts and providers are used meanwhile"

// SuspendedHint is the hint for an account vendor suspended.
func SuspendedHint(vendor string) string { return vendor + suspendedSaid }

// SaysSuspended says b ends in a SuspendedHint, whoever passed it on:
// magpie's own words, which no vendor says.
func SaysSuspended(b []byte) bool { return bytes.Contains(b, []byte(suspendedSaid)) }

// kiroSuspended is Kiro's 403 for an account it locked:
// {"message":"Your User ID (…) temporarily is suspended. We detected
// unusual user activity and locked it as a security precaution. To restore
// your access, please contact our support team to verify your identity: …",
// "reason":"TEMPORARILY_SUSPENDED"} (kirodotdev/Kiro#12197, #4556, #6632,
// tanu360/kiro-reverse-api#7), which the plugin passes on as "<message>
// (<reason>)". An older one has no reason. It stays until Kiro's support
// lifts it.
var kiroSuspended = lazyre.New(`(?i)\bTEMPORARILY_SUSPENDED\b|\byour user id\b.{0,160}\bsuspended\b`)

// autoclawBanned is AutoClaw's 403 for an account it banned, on every
// route: {"code":410004,"message":"The account has been banned"} (小八 on
// Discord), which the plugin passes on with the code (accountRefusal).
var autoclawBanned = lazyre.New(`(?i)\baccount has been banned\b|"code"\s*:\s*"?410004\b`)

// SuspendedBy is the vendor that says it suspended the account p's request
// went by, or "": by its own words, or by magpie's hint, as the refusal it
// tells on keeps the vendor's sentence and the hint, not always the code.
func (p *Provider) SuspendedBy(status int, body []byte) string {
	if status < http.StatusBadRequest {
		return ""
	}
	vendor, said := "", (*lazyre.RE)(nil)
	switch strings.TrimSuffix(p.PluginProvider(), "-plugin") {
	case "kiro":
		vendor, said = "Kiro", kiroSuspended
	case "autoclaw":
		vendor, said = "AutoClaw", autoclawBanned
	default:
		if !p.XAI() {
			return ""
		}
		vendor, said = "xAI", xaiSuspended
	}
	if w := catalog.Words(body); said.Match(w) || bytes.Contains(w, []byte(SuspendedHint(vendor))) {
		return vendor
	}
	return ""
}

// TurnedAway says p refused the account its request went by, whatever was
// asked: suspended (SuspendedBy), or not let at its chat API (XAIDenied).
func (p *Provider) TurnedAway(status int, body []byte) bool {
	return p.SuspendedBy(status, body) != "" || p.XAIDenied(status, body)
}

// TurnedAwayHint is the hint for a refusal of the account (TurnedAway), ""
// for any other reply, and for one that says it already.
func (p *Provider) TurnedAwayHint(status int, body []byte) string {
	if hint := p.suspendedHint(status, body); hint != "" {
		return hint
	}
	return p.xaiHint(status, body)
}

// suspendedHint is the hint for a vendor's refusal of an account it
// suspended, "" for any other reply, and for one that says it already.
func (p *Provider) suspendedHint(status int, body []byte) string {
	vendor := p.SuspendedBy(status, body)
	if vendor == "" || SaysSuspended(body) {
		return ""
	}
	return SuspendedHint(vendor)
}
