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

// modelCuts are what a long body's model rewrite also takes out in its
// one copy, each found again after with nothing left to do: Claude Code's
// billing line (withoutBillingLine), and the thinking display forwardOnce
// takes out for a model that isn't a Claude (withoutForeignDisplay).
type modelCuts struct{ billing, display bool }

// modelWithCuts is a long valid body, of members (lead its leading space),
// with the value of its model member made name and the cuts asked made in
// the same copy, the bytes around them as they were; ok is false when no
// cut applies, and the model alone is rewritten as before. keepLong, the
// result's members are given with it.
func modelWithCuts(body []byte, lead int, members []memberSpan, model memberSpan, name []byte, keepLong bool, cuts modelCuts) (_ []byte, _ *heldLong, ok bool) {
	raw := body[lead:]
	type edit struct {
		at, n int
		to    []byte
	}
	var buf [3]edit
	edits := append(buf[:0], edit{model.v0, model.v1 - model.v0, name})
	if cuts.billing {
		if m, to, ok := billingCut(raw, members); ok {
			edits = append(edits, edit{m.v0, m.v1 - m.v0, to})
		}
	}
	if cuts.display {
		if m, to, ok := displayCut(raw, members); ok {
			edits = append(edits, edit{m.v0, m.v1 - m.v0, to})
		}
	}
	if len(edits) == 1 {
		return nil, nil, false
	}
	// in the order they come
	for i := 1; i < len(edits); i++ {
		for k := i; k > 0 && edits[k].at < edits[k-1].at; k-- {
			edits[k], edits[k-1] = edits[k-1], edits[k]
		}
	}
	size := len(body)
	for _, e := range edits {
		size += len(e.to) - e.n
	}
	out := make([]byte, 0, size)
	out = append(out, body[:lead]...)
	at := 0
	for _, e := range edits {
		out = append(append(out, raw[at:e.at]...), e.to...)
		at = e.at + e.n
	}
	out = append(out, raw[at:]...)
	if !keepLong {
		return out, nil, true
	}
	// the later edits first, so an earlier one's offsets are still those
	// of body
	shifted := members
	for i := len(edits) - 1; i >= 0; i-- {
		shifted = shiftMembers(shifted, edits[i].at, edits[i].n, len(edits[i].to))
	}
	var done [len(buf)]bodyEdit
	for i, e := range edits {
		done[i] = bodyEdit{at: lead + e.at, old: e.n, now: len(e.to)}
	}
	seen := seenAfter(body, out, done[:len(edits)]...)
	return out, &heldLong{n: len(out), valid: true, members: shifted, seen: seen}, true
}

// billingCut is the first system member of raw, a long body's object, and
// its value as withoutBillingLine leaves it; false when it has no line,
// or nothing would be left of it.
func billingCut(raw []byte, members []memberSpan) (sys memberSpan, to []byte, ok bool) {
	for _, m := range members {
		if keyIs(raw[m.k0:m.k1], "system") {
			sys, ok = m, true
			break
		}
	}
	sysRaw := raw[sys.v0:sys.v1]
	if !ok || !bytes.Contains(sysRaw, []byte("x-anthropic-billing-header:")) {
		return sys, nil, false
	}
	cut, changed := systemWithoutBilling(gjson.Parse(bytesStr(sysRaw)))
	return sys, cut, changed && cut != nil
}

// displayCut is the thinking member of raw, a long body's object, and its
// value as withoutForeignDisplay leaves it; false when it has no display
// to take out, or when thinking or model is named twice, as what reads
// the body after may read another one than this.
func displayCut(raw []byte, members []memberSpan) (th memberSpan, to []byte, ok bool) {
	thinking, models := 0, 0
	for _, m := range members {
		switch k := raw[m.k0:m.k1]; {
		case keyIs(k, "thinking"):
			th, thinking = m, thinking+1
		case keyIs(k, "model"):
			models++
		}
	}
	if thinking != 1 || models != 1 {
		return th, nil, false
	}
	v := raw[th.v0:th.v1]
	if !bytes.Contains(v, []byte(`"display"`)) || !gjson.Parse(bytesStr(v)).Get("display").Exists() {
		return th, nil, false
	}
	to, ok = thinkingDisplayCut(v, true)
	return th, to, ok
}
