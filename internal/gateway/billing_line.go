package gateway

import (
	"bytes"
	"encoding/json"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// Claude Code begins its system prompt with a billing line, a block of its
// own: x-anthropic-billing-header: cc_version=…; cc_entrypoint=…; cch=…;
// whose cch changes every turn. It is for Anthropic; any other vendor's
// model reads it as the prompt's first words, so its prefix cache
// (DeepSeek's, behind Command Code's plan) missed from the first byte on
// every turn: 4% of a day's input read from the cache, against 96–99%
// without the line (#1600, justrun1983). It goes on only to a Claude model
// asked on Anthropic's Messages API (Anthropic's own, a relay's, Bedrock's),
// as Claude Code sent it. The Claude subscription's run sends its own
// (withoutBillingHeader), and another magpie decides for the provider it
// picks.
//
// A Gemini CLI sign-in goes without it too: Code Assist was sent it as
// Gemini's first system words, so Gemini's implicit cache, which needs the
// same prefix, read nothing on any turn in Claude Code (niyezaimenglima on
// X: "缓存命中是0"). Every other Code Assist route is handed it as before.
// The built-in Antigravity account's cloak leaves it out on the way
// (antigravityCloak), and its refusal is told against the system as
// written, line and all (antigravityTurnsAway, #666). A plugin's request is
// the plugin's: Antigravity's, agy-cli's and Zed's cloaks match the line to
// the end of its line, which takes Claude Code's identity sentence after
// it, so with the line cut here that sentence reached Antigravity, and it
// answered the 429 it gives Claude Code's prompt.

// billingLine is a system block that is the billing line and nothing else.
var billingLine = lazyre.New(`^x-anthropic-billing-header:(\s*[A-Za-z_]+=[^;\s]*;)*\s*$`)

// keepsBillingLine says whether a request for model (wire, the vendor's name
// for it) asked on to keeps Claude Code's billing line: a Claude model on
// Anthropic's Messages API.
func keepsBillingLine(to provider.Protocol, model, wire string) bool {
	return to == provider.Anthropic && (anthropicModel.MatchString(model) || anthropicModel.MatchString(wire))
}

// dropsBillingLine says whether p's request for model asked on to goes
// without the billing line.
func dropsBillingLine(p provider.Provider, to provider.Protocol, model, wire string) bool {
	if to == provider.CodeAssist {
		return accountAgent(p) == "gemini"
	}
	return !p.IsRemoteMagpie() && !keepsBillingLine(to, model, wire)
}

// withoutBillingLine is an Anthropic Messages body without Claude Code's
// billing line in its system: a block that is the line is left out, and the
// line at the start of the first block or of a system string is cut from
// it. Everything else goes as it was sent, byte for byte; a body without
// the line is body itself.
func withoutBillingLine(body []byte) []byte {
	if !bodyHas(body, "x-anthropic-billing-header:") {
		return body
	}
	sys := topGet(body, "system")
	if sys.Index <= 0 || sys.IsArray() && !gjson.Valid(sys.Raw) {
		return body
	}
	out, changed := systemWithoutBilling(sys)
	if !changed {
		return body
	}
	if out == nil {
		// a system that was the line alone: none
		return withoutFields(body, "system")
	}
	res := make([]byte, 0, len(body)-len(sys.Raw)+len(out))
	res = append(res, body[:sys.Index]...)
	res = append(res, out...)
	return append(res, body[sys.Index+len(sys.Raw):]...)
}

// systemWithoutBilling is a valid system value without the billing line,
// as withoutBillingLine says, and changed true; out is nil when nothing is
// left of it. It keeps nothing of sys, which may be a view of a body.
func systemWithoutBilling(sys gjson.Result) (out []byte, changed bool) {
	switch {
	case sys.Type == gjson.String:
		cut := withoutBillingHeader(sys.Str)
		if cut == sys.Str {
			return nil, false
		}
		return billingJSON(cut), true
	case sys.IsArray():
		out = make([]byte, 1, len(sys.Raw))
		out[0] = '['
		i, kept := 0, 0
		sys.ForEach(func(_, b gjson.Result) bool {
			block := b.Raw
			text := gjson.Get(block, "text")
			first := i == 0
			i++
			if gjson.Get(block, "type").Str == "text" && text.Type == gjson.String {
				if billingLine.MatchString(text.Str) {
					changed = true
					return true
				}
				if first {
					if cut := withoutBillingHeader(text.Str); cut != text.Str && text.Index > 0 {
						if kept > 0 {
							out = append(out, ',')
						}
						out = append(out, block[:text.Index]...)
						out = append(out, billingJSON(cut)...)
						out = append(out, block[text.Index+len(text.Raw):]...)
						kept++
						changed = true
						return true
					}
				}
			}
			if kept > 0 {
				out = append(out, ',')
			}
			out = append(out, block...)
			kept++
			return true
		})
		if !changed {
			return nil, false
		}
		if kept == 0 {
			return nil, true
		}
		return append(out, ']'), true
	}
	return nil, false
}

// billingJSON is s as a JSON string, with <, > and & as they are.
func billingJSON(s string) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// modelAndBillingCut is a long valid body, of members (lead its leading
// space), with model's value as name and its first system without the
// billing line, in one copy: the two in turn copied a Claude Code request
// twice. ok is false when its system has no line to cut, or would be left
// with nothing, which withoutBillingLine does after.
func modelAndBillingCut(body []byte, lead int, members []memberSpan, model memberSpan, name []byte, keepLong bool) (_ []byte, _ *heldLong, ok bool) {
	raw := body[lead:]
	var sys memberSpan
	for _, m := range members {
		if keyIs(raw[m.k0:m.k1], "system") {
			sys, ok = m, true
			break
		}
	}
	sysRaw := raw[sys.v0:sys.v1]
	if !ok || !bytes.Contains(sysRaw, []byte("x-anthropic-billing-header:")) {
		return nil, nil, false
	}
	cut, changed := systemWithoutBilling(gjson.Parse(bytesStr(sysRaw)))
	if !changed || cut == nil {
		return nil, nil, false
	}
	// the two values in the order they come
	type edit struct {
		at, n int
		to    []byte
	}
	first, second := edit{model.v0, model.v1 - model.v0, name}, edit{sys.v0, len(sysRaw), cut}
	if second.at < first.at {
		first, second = second, first
	}
	out := make([]byte, 0, len(body)-first.n-second.n+len(first.to)+len(second.to))
	out = append(out, body[:lead+first.at]...)
	out = append(out, first.to...)
	out = append(out, body[lead+first.at+first.n:lead+second.at]...)
	out = append(out, second.to...)
	out = append(out, body[lead+second.at+second.n:]...)
	if !keepLong {
		return out, nil, true
	}
	// the later edit first, so the earlier one's offsets are still those
	// of body
	shifted := shiftMembers(members, second.at, second.n, len(second.to))
	shifted = shiftMembers(shifted, first.at, first.n, len(first.to))
	return out, &heldLong{n: len(out), valid: true, members: shifted}, true
}
