package provider

// xAI answers 403 {"code":"permission-denied","error":"<sentence>"} both
// for what a conversation says and for an account it turns away, and only
// the sentence tells them apart. An account it has suspended is named by
// the code (SuspendedBy): IAn2018cs on X, a Grok subscription refused
// permission-denied every few seconds, then
// personal-team-blocked:suspended, both read as any failure's 403 or as
// credit used up, so the account was asked again and again.
//
// Two of its answers are about the account whatever was asked, and end in
// a hint of magpie's (RefusalHint), which the gateway reads as the account
// restricted (failRestricted), another computer's magpie included.

import (
	"bytes"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lazyre"
)

// XAIDeniedHint is what magpie adds to xAI's refusal of an account at its
// chat endpoint (XAIDenied).
const XAIDeniedHint = "xAI turns this account away from its chat API whatever is asked, so it rests, and other accounts and providers are used meanwhile"

// xaiSuspended is the code xAI names a suspended team by, the body's own
// code or the [WKE=…] in its sentence. personal-team-blocked:suspended is
// the one seen (IAn2018cs); xAI documents none of them, and its
// personal-team-blocked:spending-limit is money, which isn't read so.
var xaiSuspended = lazyre.New(`(?i)\b[a-z]+(?:-[a-z]+)*-blocked:suspended\b`)

// xaiDenied is xAI's sentence for an account its chat endpoint isn't open
// to: "Access to the chat endpoint is denied. Please ensure you're using
// the correct credentials. If you believe this is a mistake, please log
// into console.x.ai and update the permissions, or contact support."
var xaiDenied = lazyre.New(`(?i)access to the chat endpoint is denied`)

// XAI says p's requests go to xAI itself, from an account of its own: a
// Grok subscription the community's plugin signs in, or a key on
// api.x.ai. A relay's Grok, and another computer's magpie, answer for
// accounts behind them.
func (p *Provider) XAI() bool {
	if p.IsRemoteMagpie() {
		return false
	}
	switch p.PluginProvider() {
	case "grok", "grok-plugin":
		return true
	}
	return p.Account == nil && p.VendorHost() == "api.x.ai"
}

// XAIDenied says xAI refused p at its chat endpoint, whatever was asked
// (xaiDenied).
func (p *Provider) XAIDenied(status int, body []byte) bool {
	return status >= 400 && xaiDenied.Match(catalog.Words(body)) && p.XAI()
}

// xaiHint is the hint for xAI's turning p's account away from its chat
// endpoint, "" for any other reply, and for one that says it already.
func (p *Provider) xaiHint(status int, body []byte) string {
	if !p.XAIDenied(status, body) || bytes.Contains(body, []byte(XAIDeniedHint)) {
		return ""
	}
	return XAIDeniedHint
}
